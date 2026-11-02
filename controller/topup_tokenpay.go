package controller

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type tokenPayRequest struct {
	USDTAmount int64  `json:"usdt_amount"`
	Network    string `json:"network"`
}

func isTokenPayWebhookEnabled() bool {
	settings := operation_setting.GetTokenPayPaymentSetting()
	return strings.TrimSpace(settings.BaseURL) != "" && strings.TrimSpace(settings.APIToken) != ""
}

func isTokenPayTopUpEnabled() bool {
	settings := operation_setting.GetTokenPayPaymentSetting()
	return operation_setting.IsPaymentComplianceConfirmed() && settings.Enabled && isTokenPayWebhookEnabled() &&
		len(settings.Packages) > 0 && len(settings.EnabledNetworks) > 0
}

func respondTokenPayOrder(c *gin.Context, order *model.TokenPayTopUpOrder) {
	common.ApiSuccess(c, gin.H{
		"trade_no": order.TradeNo, "network": order.Network, "usdt_amount": order.RequestedUSDT,
		"balance_amount": order.PackageBalance, "address": order.ReceiveAddress,
		"payment_url": order.PaymentURL, "status": order.Status, "expires_at": order.ExpiresAt,
		"recovery_submitted": order.RecoveryHash != "",
	})
}

func RequestTokenPay(c *gin.Context) {
	var input tokenPayRequest
	if c.ShouldBindJSON(&input) != nil || !isTokenPayTopUpEnabled() {
		common.ApiErrorMsg(c, "TokenPay top-up is unavailable")
		return
	}
	settings := *operation_setting.GetTokenPayPaymentSetting()
	if err := settings.Normalize(); err != nil {
		common.ApiErrorMsg(c, "Invalid TokenPay settings")
		return
	}
	allowedNetwork := false
	for _, network := range settings.EnabledNetworks {
		if input.Network == network {
			allowedNetwork = true
			break
		}
	}
	if !allowedNetwork {
		common.ApiErrorMsg(c, "Selected TokenPay network is unavailable")
		return
	}
	item, exists := settings.FindPackage(input.USDTAmount)
	if !exists {
		common.ApiErrorMsg(c, "Selected TokenPay package is unavailable")
		return
	}
	baseURL := strings.TrimRight(service.GetCallbackAddress(), "/")
	parsedCallback, callbackErr := url.Parse(baseURL)
	if callbackErr != nil || parsedCallback.Scheme != "https" || parsedCallback.Host == "" {
		common.ApiErrorMsg(c, "Public HTTPS callback address is required")
		return
	}
	client, err := service.NewTokenPayClient(settings.BaseURL, settings.APIToken, settings.AllowPrivateURL, nil)
	if err != nil {
		common.ApiErrorMsg(c, "TokenPay is unavailable")
		return
	}
	userID := c.GetInt("id")
	if err := model.ExpireTokenPayOrders(userID, common.GetTimestamp()); err != nil {
		common.ApiErrorMsg(c, "Unable to update TokenPay order")
		return
	}
	cancelled, err := model.GetCancelledTokenPayOrders(userID, input.Network, service.TokenPayPaymentAmount(item.USDT), common.GetTimestamp())
	if err != nil {
		common.ApiErrorMsg(c, "Unable to load previous TokenPay orders")
		return
	}
	for _, previous := range cancelled {
		if err := service.CancelTokenPayInvoice(c.Request.Context(), &previous); err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay previous cancellation cleanup failed trade_no=%s error=%q", previous.TradeNo, err.Error()))
			common.ApiErrorMsg(c, "Unable to release previous payment order; try again")
			return
		}
	}
	tradeNo := fmt.Sprintf("USR%dTP%s%d", userID, common.GetRandomString(8), time.Now().Unix())
	now := time.Now().Unix()
	balance, _ := decimal.NewFromString(item.Balance)
	order := &model.TokenPayTopUpOrder{TradeNo: tradeNo, UserID: userID, Network: input.Network,
		RequestedUSDT: service.TokenPayPaymentAmount(item.USDT), PackageBalance: item.Balance,
		ProviderBaseURL: settings.BaseURL, NotifyURL: baseURL + "/api/tokenpay/webhook", RedirectURL: baseURL + "/wallet",
		OrderUserKey: service.TokenPayOrderUserKey(tradeNo, input.Network), Status: model.TokenPayOrderStatusPending,
		CreatedAt: now, ExpiresAt: now + 30*60}
	topUp := &model.TopUp{TradeNo: tradeNo, UserId: userID, Amount: balance.IntPart(), Money: float64(item.USDT),
		PaymentMethod: model.PaymentMethodTokenPay, PaymentProvider: model.PaymentProviderTokenPay,
		Status: common.TopUpStatusPending, CreateTime: now}
	if err := model.CreateTokenPayTopUp(topUp, order); err != nil {
		common.ApiErrorMsg(c, "Unable to create TokenPay top-up order")
		return
	}
	invoice, err := client.CreateOrder(c.Request.Context(), service.TokenPayCreateRequest{
		OutOrderID: tradeNo, OrderUserKey: order.OrderUserKey, ActualAmount: order.RequestedUSDT, Currency: order.Network,
		NotifyURL: order.NotifyURL, RedirectURL: order.RedirectURL,
	})
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay invoice creation failed trade_no=%s error=%q", tradeNo, err.Error()))
		if errors.Is(err, service.ErrTokenPayInvoiceInvalid) {
			if failErr := model.FailTokenPayUnissuedInvoice(order.ID, order.UserID); failErr != nil {
				common.ApiErrorMsg(c, "Unable to close invalid TokenPay invoice")
				return
			}
			common.ApiErrorMsg(c, "Unable to create an exact TokenPay invoice")
			return
		}
		respondTokenPayOrder(c, order)
		return
	}
	if err := model.SaveTokenPayInvoice(tradeNo, userID, invoice.ProviderOrderID, invoice.PayAmountUSDT,
		invoice.ReceiveAddress, invoice.PaymentURL, invoice.ExpiresAt); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay invoice save failed trade_no=%s error=%q", tradeNo, err.Error()))
		fresh, loadErr := model.GetTokenPayOrder(userID, tradeNo)
		if loadErr != nil {
			common.ApiErrorMsg(c, "Unable to load TokenPay order")
			return
		}
		if fresh.Status == model.TokenPayOrderStatusCancelled {
			if cancelErr := service.CancelTokenPayInvoice(c.Request.Context(), fresh); cancelErr != nil {
				logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay cancelled invoice cleanup failed trade_no=%s error=%q", tradeNo, cancelErr.Error()))
			}
		}
		order = fresh
		respondTokenPayOrder(c, order)
		return
	}
	order.ProviderOrderID = &invoice.ProviderOrderID
	order.ProviderAmountUSDT = invoice.PayAmountUSDT
	order.ReceiveAddress = invoice.ReceiveAddress
	order.PaymentURL = invoice.PaymentURL
	order.ExpiresAt = invoice.ExpiresAt
	order.Status = model.TokenPayOrderStatusUnpaid
	respondTokenPayOrder(c, order)
}

func GetTokenPayOrder(c *gin.Context) {
	if err := model.ExpireTokenPayOrders(c.GetInt("id"), common.GetTimestamp()); err != nil {
		common.ApiErrorMsg(c, "Unable to update TokenPay order")
		return
	}
	order, err := model.GetTokenPayOrder(c.GetInt("id"), c.Param("trade_no"))
	if err != nil {
		common.ApiErrorMsg(c, "TokenPay order not found")
		return
	}
	if order.Status == model.TokenPayOrderStatusPending {
		now := time.Now().Unix()
		if now >= order.ExpiresAt {
			if err := model.ExpireTokenPayUnissuedInvoice(order.ID, order.UserID, now); err != nil {
				common.ApiErrorMsg(c, "Unable to update TokenPay order")
				return
			}
		} else {
			settings := operation_setting.GetTokenPayPaymentSetting()
			if settings.BaseURL == order.ProviderBaseURL && settings.APIToken != "" {
				claimed, claimErr := model.ClaimTokenPayInvoiceReconciliation(order.ID, order.UserID, now)
				if claimErr != nil {
					common.ApiErrorMsg(c, "Unable to reconcile TokenPay order")
					return
				}
				if claimed {
					client, clientErr := service.NewTokenPayClient(settings.BaseURL, settings.APIToken, settings.AllowPrivateURL, nil)
					if clientErr != nil {
						logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay reconciliation client failed trade_no=%s error=%q", order.TradeNo, clientErr.Error()))
					} else {
						invoice, createErr := client.CreateOrder(c.Request.Context(), service.TokenPayCreateRequest{
							OutOrderID: order.TradeNo, OrderUserKey: order.OrderUserKey,
							ActualAmount: order.RequestedUSDT, Currency: order.Network,
							NotifyURL: order.NotifyURL, RedirectURL: order.RedirectURL,
						})
						if createErr != nil {
							logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay reconciliation failed trade_no=%s error=%q", order.TradeNo, createErr.Error()))
							if errors.Is(createErr, service.ErrTokenPayInvoiceInvalid) {
								if failErr := model.FailTokenPayUnissuedInvoice(order.ID, order.UserID); failErr != nil {
									logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay invalid invoice close failed trade_no=%s error=%q", order.TradeNo, failErr.Error()))
								}
							}
						} else if saveErr := model.SaveTokenPayInvoice(order.TradeNo, order.UserID, invoice.ProviderOrderID,
							invoice.PayAmountUSDT, invoice.ReceiveAddress, invoice.PaymentURL, invoice.ExpiresAt); saveErr != nil {
							logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay reconciliation save failed trade_no=%s error=%q", order.TradeNo, saveErr.Error()))
						}
					}
				}
			}
		}
		order, err = model.GetTokenPayOrder(c.GetInt("id"), c.Param("trade_no"))
		if err != nil {
			common.ApiErrorMsg(c, "TokenPay order not found")
			return
		}
		if order.Status == model.TokenPayOrderStatusCancelled {
			if cancelErr := service.CancelTokenPayInvoice(c.Request.Context(), order); cancelErr != nil {
				logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay cancelled reconciliation cleanup failed trade_no=%s error=%q", order.TradeNo, cancelErr.Error()))
			}
		}
	}
	if order.Status == model.TokenPayOrderStatusUnpaid && order.ProviderOrderID != nil {
		claimed, claimErr := model.ClaimTokenPayInvoiceReconciliation(order.ID, order.UserID, common.GetTimestamp())
		if claimErr != nil {
			common.ApiErrorMsg(c, "Unable to update TokenPay order")
			return
		}
		if claimed {
			if err := service.ReconcileTokenPayFailure(c.Request.Context(), order); err != nil {
				logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay failure reconciliation failed trade_no=%s error=%q", order.TradeNo, err.Error()))
			}
		}
		order, err = model.GetTokenPayOrder(c.GetInt("id"), c.Param("trade_no"))
		if err != nil {
			common.ApiErrorMsg(c, "TokenPay order not found")
			return
		}
	}
	respondTokenPayOrder(c, order)
}

func CancelTokenPayOrder(c *gin.Context) {
	userID := c.GetInt("id")
	order, err := model.GetTokenPayOrder(userID, c.Param("trade_no"))
	if err != nil || userID <= 0 {
		common.ApiErrorMsg(c, "TokenPay order not found")
		return
	}
	if err := model.CancelTokenPayOrder(order.ID, userID); err != nil {
		common.ApiErrorMsg(c, "Unable to cancel TokenPay order; refresh its payment status")
		return
	}
	order, err = model.GetTokenPayOrder(userID, order.TradeNo)
	if err != nil {
		common.ApiErrorMsg(c, "Unable to load TokenPay order")
		return
	}
	// Commit the local terminal state first so an in-flight callback cannot credit it.
	if order.Status == model.TokenPayOrderStatusCancelled {
		if cancelErr := service.CancelTokenPayInvoice(c.Request.Context(), order); cancelErr != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay provider cancellation failed trade_no=%s error=%q", order.TradeNo, cancelErr.Error()))
		}
	}
	respondTokenPayOrder(c, order)
}

func SubmitTokenPayTransaction(c *gin.Context) {
	var input struct {
		TransactionID string `json:"transaction_id"`
	}
	if c.ShouldBindJSON(&input) != nil {
		common.ApiErrorMsg(c, "Invalid TokenPay transaction claim")
		return
	}
	order, err := model.GetTokenPayOrder(c.GetInt("id"), c.Param("trade_no"))
	if err != nil || order.ProviderOrderID == nil || order.Status != model.TokenPayOrderStatusUnpaid {
		common.ApiErrorMsg(c, "TokenPay order is unavailable for review")
		return
	}
	txID, err := service.NormalizeTokenPayTransactionID(order.Network, input.TransactionID)
	if err != nil {
		common.ApiErrorMsg(c, "Invalid TokenPay transaction hash")
		return
	}
	if err := model.SaveTokenPayRecoveryClaim(order.ID, order.UserID, txID); err != nil {
		common.ApiErrorMsg(c, "Unable to submit TokenPay transaction for review")
		return
	}
	common.ApiSuccess(c, gin.H{"trade_no": order.TradeNo, "review_required": true})
}

func TokenPayWebhook(c *gin.Context) {
	if !isTokenPayWebhookEnabled() {
		c.String(http.StatusServiceUnavailable, "fail")
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, (64<<10)+1))
	if err != nil || len(body) > 64<<10 {
		c.String(http.StatusBadRequest, "fail")
		return
	}
	callback, err := service.VerifyTokenPayCallback(operation_setting.GetTokenPayPaymentSetting().APIToken, body)
	if err != nil || callback.SignatureType != "HmacSha256" || callback.OutOrderID == "" {
		c.String(http.StatusUnauthorized, "fail")
		return
	}
	if callback.Status != 1 {
		c.String(http.StatusOK, "ok")
		return
	}
	order, err := model.GetTokenPayOrder(0, callback.OutOrderID)
	if err != nil || order.ProviderOrderID == nil || callback.ID != *order.ProviderOrderID ||
		callback.OrderUserKey != order.OrderUserKey || callback.Currency != order.Network || callback.BaseCurrency != "USD" ||
		callback.CurrencyName != "USDT" || callback.IsCustomAmount || callback.IsDynamicAmount {
		c.String(http.StatusBadRequest, "fail")
		return
	}
	expectedChain := "TRON"
	if order.Network == operation_setting.TokenPayNetworkBSC {
		expectedChain = "BSC"
	} else if order.Network == operation_setting.TokenPayNetworkPolygon {
		expectedChain = "Polygon"
	}
	if callback.BlockChainName != expectedChain {
		c.String(http.StatusBadRequest, "fail")
		return
	}
	txID, err := service.NormalizeTokenPayTransactionID(order.Network, callback.BlockTransactionID)
	if err != nil {
		c.String(http.StatusBadRequest, "fail")
		return
	}
	amount, amountErr := decimal.NewFromString(callback.Amount)
	actual, actualErr := decimal.NewFromString(callback.ActualAmount)
	requested, requestedErr := decimal.NewFromString(order.RequestedUSDT)
	if amountErr != nil || actualErr != nil || requestedErr != nil || !amount.Equal(requested) || !actual.Equal(requested) {
		c.String(http.StatusBadRequest, "fail")
		return
	}
	_, err = model.SettleTokenPayTopUp(model.TokenPaySettlementInput{
		TradeNo: order.TradeNo, ProviderOrderID: callback.ID, Network: order.Network,
		ReceiveAddress: callback.ToAddress, ReceivedUSDT: callback.PayAmount, TransactionID: txID, CallerIP: c.ClientIP(),
	})
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay settlement failed trade_no=%s error=%q", order.TradeNo, err.Error()))
		if closeErr := model.FailTokenPayOrder(order.ID, order.UserID); closeErr != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("TokenPay failed order close failed trade_no=%s error=%q", order.TradeNo, closeErr.Error()))
		}
		c.String(http.StatusInternalServerError, "fail")
		return
	}
	c.String(http.StatusOK, "ok")
}
