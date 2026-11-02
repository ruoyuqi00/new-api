package service

import (
	"context"
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
)

// ReconcileTokenPayFailure only closes rejected invoices. A query never grants balance.
func ReconcileTokenPayFailure(ctx context.Context, order *model.TokenPayTopUpOrder) error {
	settings := operation_setting.GetTokenPayPaymentSetting()
	if order.ProviderOrderID == nil || settings.BaseURL != order.ProviderBaseURL || settings.APIToken == "" {
		return nil
	}
	client, err := NewTokenPayClient(settings.BaseURL, settings.APIToken, settings.AllowPrivateURL, nil)
	if err != nil {
		return err
	}
	provider, err := client.QueryOrder(ctx, *order.ProviderOrderID)
	if err != nil {
		return err
	}
	if provider.Status != 2 && provider.Status != 3 && provider.Status != 4 {
		return nil
	}
	amount, amountErr := decimal.NewFromString(provider.Amount)
	actual, actualErr := decimal.NewFromString(provider.ActualAmount)
	expected, expectedErr := decimal.NewFromString(order.RequestedUSDT)
	if provider.OutOrderID != order.TradeNo || provider.OrderUserKey != order.OrderUserKey ||
		provider.Currency != order.Network || !strings.EqualFold(provider.ToAddress, order.ReceiveAddress) ||
		provider.BaseCurrency != "USD" || amountErr != nil || actualErr != nil || expectedErr != nil ||
		!amount.Equal(expected) || !actual.Equal(expected) {
		return errors.New("TokenPay failure query identity mismatch")
	}
	return model.FailTokenPayOrder(order.ID, order.UserID)
}

func CancelTokenPayInvoice(ctx context.Context, order *model.TokenPayTopUpOrder) error {
	settings := operation_setting.GetTokenPayPaymentSetting()
	if settings.BaseURL != order.ProviderBaseURL || settings.APIToken == "" {
		return errors.New("TokenPay provider configuration changed")
	}
	client, err := NewTokenPayClient(settings.BaseURL, settings.APIToken, settings.AllowPrivateURL, nil)
	if err != nil {
		return err
	}
	return client.CancelOrder(ctx, order)
}
