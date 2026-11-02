package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenPayExpiredInvoiceCannotCreditEvenWithoutStatusPolling(t *testing.T) {
	user, order := setupTokenPayOrder(t, "expired-unpolled", operation_setting.TokenPayNetworkTRON)
	require.NoError(t, DB.Model(order).Update("expires_at", time.Now().Unix()-1).Error)
	_, err := SettleTokenPayTopUp(TokenPaySettlementInput{TradeNo: order.TradeNo, ProviderOrderID: *order.ProviderOrderID,
		Network: order.Network, ReceiveAddress: order.ReceiveAddress, ReceivedUSDT: "10", TransactionID: "expired-transfer"})
	require.Error(t, err)
	fresh, err := GetTokenPayOrder(user.Id, order.TradeNo)
	require.NoError(t, err)
	assert.Equal(t, TokenPayOrderStatusFailed, fresh.Status)
	var topup TopUp
	require.NoError(t, DB.First(&topup, order.TopUpID).Error)
	assert.Equal(t, common.TopUpStatusFailed, topup.Status)
	require.NoError(t, DB.First(user, user.Id).Error)
	assert.Zero(t, user.Quota)
}

func TestTokenPayClosedInvoiceCannotReopenAndPaidInvoiceCannotBeFailed(t *testing.T) {
	for _, paid := range []bool{false, true} {
		t.Run(map[bool]string{false: "failed", true: "paid"}[paid], func(t *testing.T) {
			user, order := setupTokenPayOrder(t, "terminal", operation_setting.TokenPayNetworkTRON)
			input := TokenPaySettlementInput{TradeNo: order.TradeNo, ProviderOrderID: *order.ProviderOrderID,
				Network: order.Network, ReceiveAddress: order.ReceiveAddress, ReceivedUSDT: "10", TransactionID: "terminal-transfer"}
			if paid {
				_, err := SettleTokenPayTopUp(input)
				require.NoError(t, err)
			}
			require.NoError(t, FailTokenPayOrder(order.ID, user.Id))
			_, err := SettleTokenPayTopUp(input)
			if paid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.NoError(t, DB.First(user, user.Id).Error)
			assert.Equal(t, map[bool]int{false: 0, true: 6600}[paid], user.Quota)
			fresh, err := GetTokenPayOrder(user.Id, order.TradeNo)
			require.NoError(t, err)
			assert.Equal(t, map[bool]string{false: TokenPayOrderStatusFailed, true: TokenPayOrderStatusPaid}[paid], fresh.Status)
		})
	}
}

func TestTokenPayCancellationIsOwnedTerminalAndPreservesPaidCredit(t *testing.T) {
	for _, paid := range []bool{false, true} {
		t.Run(map[bool]string{false: "unpaid", true: "paid"}[paid], func(t *testing.T) {
			user, order := setupTokenPayOrder(t, "cancel", operation_setting.TokenPayNetworkTRON)
			input := TokenPaySettlementInput{TradeNo: order.TradeNo, ProviderOrderID: *order.ProviderOrderID,
				Network: order.Network, ReceiveAddress: order.ReceiveAddress, ReceivedUSDT: "10", TransactionID: "cancel-transfer"}
			require.Error(t, CancelTokenPayOrder(order.ID, user.Id+1))
			if paid {
				_, err := SettleTokenPayTopUp(input)
				require.NoError(t, err)
				require.Error(t, CancelTokenPayOrder(order.ID, user.Id))
			} else {
				require.NoError(t, CancelTokenPayOrder(order.ID, user.Id))
				require.NoError(t, CancelTokenPayOrder(order.ID, user.Id))
				_, err := SettleTokenPayTopUp(input)
				require.Error(t, err)
			}
			fresh, err := GetTokenPayOrder(user.Id, order.TradeNo)
			require.NoError(t, err)
			assert.Equal(t, map[bool]string{false: "cancelled", true: "paid"}[paid], fresh.Status)
			require.NoError(t, DB.First(user, user.Id).Error)
			assert.Equal(t, map[bool]int{false: 0, true: 6600}[paid], user.Quota)
			var topup TopUp
			require.NoError(t, DB.First(&topup, order.TopUpID).Error)
			assert.Equal(t, map[bool]string{false: common.TopUpStatusFailed, true: common.TopUpStatusSuccess}[paid], topup.Status)
		})
	}
}
