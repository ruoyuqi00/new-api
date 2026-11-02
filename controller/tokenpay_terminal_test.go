package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenPayExpiredIssuedInvoiceFailsAndRejectsDelayedCredit(t *testing.T) {
	router, user := setupTokenPayController(t, "10")
	created := decodeTokenPayControllerResponse(t, callTokenPayController(t, router, "POST", "/pay", `{"usdt_amount":10,"network":"USDT_TRC20"}`))
	require.Equal(t, true, created["success"])
	trade := created["data"].(map[string]any)["trade_no"].(string)
	order, err := model.GetTokenPayOrder(user.Id, trade)
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(order).Update("expires_at", time.Now().Unix()-1).Error)

	response := decodeTokenPayControllerResponse(t, callTokenPayController(t, router, "GET", "/order/"+trade, ""))
	require.Equal(t, true, response["success"])
	assert.Equal(t, "failed", response["data"].(map[string]any)["status"])
	var topup model.TopUp
	require.NoError(t, model.DB.First(&topup, order.TopUpID).Error)
	assert.Equal(t, common.TopUpStatusFailed, topup.Status)
	_, err = model.SettleTokenPayTopUp(model.TokenPaySettlementInput{TradeNo: trade, ProviderOrderID: *order.ProviderOrderID,
		Network: order.Network, ReceiveAddress: order.ReceiveAddress, ReceivedUSDT: "10", TransactionID: strings.Repeat("d", 64)})
	require.Error(t, err)
	require.NoError(t, model.DB.First(user, user.Id).Error)
	assert.Zero(t, user.Quota)
}

func TestTokenPayProviderFailureClosesInvoiceWithoutCrediting(t *testing.T) {
	for _, test := range []struct {
		name          string
		status        int
		wrongIdentity bool
		wantStatus    string
	}{
		{name: "expired", status: 2, wantStatus: "failed"},
		{name: "callback_failed", status: 3, wantStatus: "failed"},
		{name: "wrong_identity", status: 3, wrongIdentity: true, wantStatus: "unpaid"},
		{name: "paid_query_never_credits", status: 1, wantStatus: "unpaid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			router, user := setupTokenPayController(t, "10")
			created := decodeTokenPayControllerResponse(t, callTokenPayController(t, router, "POST", "/pay", `{"usdt_amount":10,"network":"USDT_TRC20"}`))
			require.Equal(t, true, created["success"])
			trade := created["data"].(map[string]any)["trade_no"].(string)
			order, err := model.GetTokenPayOrder(user.Id, trade)
			require.NoError(t, err)
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/Query", r.URL.Path)
				assert.Equal(t, *order.ProviderOrderID, r.URL.Query().Get("Id"))
				require.NotEmpty(t, r.URL.Query().Get("Signature"))
				userKey := order.OrderUserKey
				if test.wrongIdentity {
					userKey = "another-order"
				}
				data, marshalErr := common.Marshal(map[string]any{"success": true, "data": map[string]any{
					"Id": *order.ProviderOrderID, "OutOrderId": trade, "OrderUserKey": userKey, "Status": test.status,
					"Currency": order.Network, "ToAddress": order.ReceiveAddress, "Amount": "10", "ActualAmount": "10", "BaseCurrency": "USD",
				}})
				require.NoError(t, marshalErr)
				_, err = w.Write(data)
				require.NoError(t, err)
			}))
			defer server.Close()
			http.DefaultTransport = server.Client().Transport
			settings := operation_setting.GetTokenPayPaymentSetting()
			settings.BaseURL = server.URL
			require.NoError(t, model.DB.Model(order).Update("provider_base_url", server.URL).Error)

			response := decodeTokenPayControllerResponse(t, callTokenPayController(t, router, "GET", "/order/"+trade, ""))
			require.Equal(t, true, response["success"])
			assert.Equal(t, test.wantStatus, response["data"].(map[string]any)["status"])
			require.NoError(t, model.DB.First(user, user.Id).Error)
			assert.Zero(t, user.Quota)
		})
	}
}

func TestTokenPayDefinitiveInvoiceRejectionDoesNotTrapUserInPreparingState(t *testing.T) {
	router, user := setupTokenPayController(t, "10")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write([]byte(`{"success":false,"message":"exact amount already reserved"}`))
		require.NoError(t, err)
	}))
	defer server.Close()
	http.DefaultTransport = server.Client().Transport
	operation_setting.GetTokenPayPaymentSetting().BaseURL = server.URL
	response := decodeTokenPayControllerResponse(t, callTokenPayController(t, router, "POST", "/pay", `{"usdt_amount":10,"network":"USDT_TRC20"}`))
	assert.Equal(t, false, response["success"])
	var order model.TokenPayTopUpOrder
	require.NoError(t, model.DB.Where("user_id = ?", user.Id).First(&order).Error)
	assert.Equal(t, model.TokenPayOrderStatusFailed, order.Status)
	var topup model.TopUp
	require.NoError(t, model.DB.First(&topup, order.TopUpID).Error)
	assert.Equal(t, common.TopUpStatusFailed, topup.Status)
}
