package model

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupRechargeSummaryTest(t *testing.T) {
	t.Helper()
	previousDB, previousLogDB, previousQuota := DB, LOG_DB, common.QuotaPerUnit
	var err error
	DB, err = gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "main.db")), &gorm.Config{})
	require.NoError(t, err)
	LOG_DB, err = gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "log.db")), &gorm.Config{})
	require.NoError(t, err)
	common.QuotaPerUnit = 500000
	require.NoError(t, DB.AutoMigrate(&User{}, &Option{}, &AffiliateReward{}, &TopUp{}, &SubscriptionOrder{}, &Redemption{}, &TokenPayTopUpOrder{}, &SHKeeperTopUpOrder{}, &SHKeeperCreditedTransaction{}))
	require.NoError(t, LOG_DB.AutoMigrate(&Log{}))
	t.Cleanup(func() {
		for _, db := range []*gorm.DB{DB, LOG_DB} {
			sqlDB, err := db.DB()
			require.NoError(t, err)
			require.NoError(t, sqlDB.Close())
		}
		DB, LOG_DB, common.QuotaPerUnit = previousDB, previousLogDB, previousQuota
	})
}

// Protects the credited quota contract: provider prices and truncated legacy
// Amount fields must not be mistaken for actual credited balance.
func TestTodayRechargeSummaryUsesSettlementAmountsAndBeijingDay(t *testing.T) {
	setupRechargeSummaryTest(t)
	now := time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC)
	start := int64(1793462400) // 2026-11-01 00:00:00 +08:00
	topups := []TopUp{
		{UserId: 1, TradeNo: "epay", PaymentProvider: PaymentProviderEpay, Amount: 10, Money: 1, CompleteTime: start, Status: common.TopUpStatusSuccess},
		{UserId: 2, TradeNo: "stripe", PaymentProvider: PaymentProviderStripe, Amount: 999, Money: 12.5, CompleteTime: start + 1, Status: common.TopUpStatusSuccess},
		{UserId: 3, TradeNo: "creem", PaymentProvider: PaymentProviderCreem, Amount: 1250000, CompleteTime: start + 2, Status: common.TopUpStatusSuccess},
		{UserId: 4, TradeNo: "tokenpay", PaymentProvider: PaymentProviderTokenPay, Amount: 6, Money: 1, CompleteTime: start + 3, Status: common.TopUpStatusSuccess},
		{UserId: 5, TradeNo: "yesterday", Amount: 10000, CompleteTime: start - 1, Status: common.TopUpStatusSuccess},
		{UserId: 6, TradeNo: "pending", Amount: 10000, CreateTime: start + 4, Status: common.TopUpStatusPending},
		{UserId: 7, TradeNo: "future", Amount: 10000, CompleteTime: now.Unix() + 1, Status: common.TopUpStatusSuccess},
		{UserId: 8, TradeNo: "subscription", PaymentProvider: PaymentProviderBalance, Amount: 10000, CompleteTime: start + 5, Status: common.TopUpStatusSuccess},
		{UserId: 9, TradeNo: "subscription-epay", PaymentMethod: "alipay", Amount: 0, Money: 100, CompleteTime: start + 5, Status: common.TopUpStatusSuccess},
		{UserId: 10, TradeNo: "subscription-stripe", PaymentMethod: "stripe", Amount: 0, Money: 100, CompleteTime: start + 5, Status: common.TopUpStatusSuccess},
	}
	require.NoError(t, DB.Create(&topups).Error)
	require.NoError(t, DB.Create(&[]SubscriptionOrder{{TradeNo: "subscription-epay"}, {TradeNo: "subscription-stripe"}}).Error)
	require.NoError(t, DB.Create(&TokenPayTopUpOrder{TopUpID: topups[3].Id, UserID: 4, TradeNo: "tokenpay", OrderUserKey: "order-4", PackageQuota: 3300000, Status: TokenPayOrderStatusPaid}).Error)
	codes := []Redemption{
		{UserId: 1, Key: "used-code", UsedUserId: 20, Quota: 1500000, Status: common.RedemptionCodeStatusUsed, RedeemedTime: start + 6},
		{UserId: 1, Key: "unused-code", Quota: 9999999, Status: common.RedemptionCodeStatusEnabled, CreatedTime: start + 7},
		{UserId: 1, Key: "old-code", UsedUserId: 21, Quota: 9999999, Status: common.RedemptionCodeStatusUsed, RedeemedTime: start - 1},
	}
	require.NoError(t, DB.Create(&codes).Error)
	require.NoError(t, DB.Delete(&codes[0]).Error) // deleting a used code cannot erase today's recharge
	logs := []Log{
		{Type: LogTypeManage, CreatedAt: start + 8, Other: `{"op":{"action":"user.quota_add","params":{"quota":"＄999.000000 额度","quota_delta":2500000}}}`},
		{Type: LogTypeManage, CreatedAt: start + 9, Other: `{"op":{"action":"user.quota_add","params":{"quota":"＄2.000000 额度"}}}`},
		{Type: LogTypeManage, CreatedAt: start + 10, Other: `{"op":{"action":"user.quota_override","params":{"from":"＄3.000000 额度","to":"＄5.000000 额度"}}}`},
		{Type: LogTypeManage, CreatedAt: start + 11, Other: `{"op":{"action":"user.quota_subtract","params":{"quota_delta":-9000000}}}`},
		{Type: LogTypeManage, CreatedAt: start + 12, Other: `{"op":{"action":"user.quota_override","params":{"quota_delta":-1000000}}}`},
		{Type: LogTypeManage, CreatedAt: start - 1, Other: `{"op":{"action":"user.quota_add","params":{"quota_delta":9999999}}}`},
		{Type: LogTypeTopup, CreatedAt: start + 13, Quota: 9999999, Content: "duplicate textual audit is not another recharge"},
		{Type: LogTypeTopup, CreatedAt: start + 13, Quota: 1500000, Content: "通过兑换码充值 ＄3.000000 额度，兑换码ID 1"},
		{Type: LogTypeTopup, CreatedAt: start + 2, Content: "使用Creem充值成功，充值额度: 1250000，支付金额：1.00"},
		{Type: LogTypeRefund, CreatedAt: start + 14, Quota: 9999999},
		{Type: LogTypeManage, CreatedAt: start + 15, Other: `{"op":{"action":"channel.update","params":{"quota":123}}}`},
	}
	require.NoError(t, LOG_DB.Create(&logs).Error)

	summary, err := GetTodayRechargeSummary(context.Background(), now)
	require.NoError(t, err)
	assert.Equal(t, "2026-11-01", summary.Date)
	assert.Equal(t, "Asia/Shanghai", summary.Timezone)
	assert.Equal(t, start, summary.StartTime)
	assert.Equal(t, now.Unix(), summary.AsOf)
	assert.EqualValues(t, 15800000, summary.Online.Quota)
	assert.EqualValues(t, 4, summary.Online.Count)
	assert.EqualValues(t, 1500000, summary.Redemption.Quota)
	assert.EqualValues(t, 1, summary.Redemption.Count)
	assert.EqualValues(t, 4500000, summary.Admin.Quota)
	assert.EqualValues(t, 3, summary.Admin.Count)
	assert.EqualValues(t, 21800000, summary.TotalQuota)
	assert.Zero(t, summary.UnclassifiedCount)
}

func TestTodayRechargeSummaryDoesNotTreatUnparseableCreditsAsComplete(t *testing.T) {
	setupRechargeSummaryTest(t)
	now := time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC)
	require.NoError(t, LOG_DB.Create(&Log{Type: LogTypeManage, CreatedAt: now.Unix(), Other: `{"op":{"action":"user.quota_add","params":{"quota":"¥140.000000 额度"}}}`}).Error)
	summary, err := GetTodayRechargeSummary(context.Background(), now)
	require.NoError(t, err)
	assert.EqualValues(t, 1, summary.UnclassifiedCount)
	assert.Zero(t, summary.TotalQuota)
}

func TestTodayRechargeSummaryUsesSHKeeperCreditDates(t *testing.T) {
	setupRechargeSummaryTest(t)
	now := time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC)
	topups := []TopUp{
		{UserId: 1, TradeNo: "fixed", PaymentProvider: PaymentProviderSHKeeper, Amount: 999, CompleteTime: now.Unix(), Status: common.TopUpStatusSuccess},
		{UserId: 2, TradeNo: "legacy", PaymentProvider: PaymentProviderSHKeeper, Amount: 999, CompleteTime: now.Unix() - 86400, Status: common.TopUpStatusSuccess},
	}
	require.NoError(t, DB.Create(&topups).Error)
	orders := []SHKeeperTopUpOrder{
		{TopUpID: topups[0].Id, TradeNo: "fixed", UserID: 1, ExternalID: "fixed", SettlementMode: SHKeeperSettlementModeFixedPackage, CreditedQuota: 5000000},
		{TopUpID: topups[1].Id, TradeNo: "legacy", UserID: 2, ExternalID: "legacy", CreditedQuota: 1500000},
	}
	require.NoError(t, DB.Create(&orders).Error)
	require.NoError(t, DB.Create(&[]SHKeeperCreditedTransaction{
		{OrderID: orders[0].ID, TxID: "fixed-tx", Crypto: "USDT", QuotaContribution: 0, ProcessedAt: now.Unix()},
		{OrderID: orders[1].ID, TxID: "legacy-old", Crypto: "USDT", QuotaContribution: 1000000, ProcessedAt: now.Unix() - 86400},
		{OrderID: orders[1].ID, TxID: "legacy-new", Crypto: "USDT", QuotaContribution: 500000, ProcessedAt: now.Unix()},
	}).Error)
	require.NoError(t, LOG_DB.Create(&Log{Type: LogTypeTopup, CreatedAt: now.Unix(), Content: "SHKeeper top-up credited: marker=shkeeper:legacy:1500000 balance=1"}).Error)
	summary, err := GetTodayRechargeSummary(context.Background(), now)
	require.NoError(t, err)
	assert.EqualValues(t, 5500000, summary.Online.Quota)
	assert.EqualValues(t, 2, summary.Online.Count)
}

func TestTodayRechargeSummaryUsesImmutableRedemptionCredits(t *testing.T) {
	setupRechargeSummaryTest(t)
	now := time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC)
	// Editing/re-enabling the same code must not rewrite either previous credit.
	require.NoError(t, DB.Create(&Redemption{Id: 10, UserId: 1, Key: "reused", Quota: 9999999, Status: common.RedemptionCodeStatusEnabled}).Error)
	require.NoError(t, LOG_DB.Create(&[]Log{
		{Type: LogTypeTopup, CreatedAt: now.Unix(), Content: "通过兑换码充值 ＄2.000000 额度，兑换码ID 10"},
		{Type: LogTypeTopup, CreatedAt: now.Unix(), Quota: 1500000, Content: "通过兑换码充值 ¥100.000000 额度，兑换码ID 10"},
	}).Error)
	summary, err := GetTodayRechargeSummary(context.Background(), now)
	require.NoError(t, err)
	assert.EqualValues(t, 2500000, summary.Redemption.Quota)
	assert.EqualValues(t, 2, summary.Redemption.Count)
}

func TestTodayRechargeSummaryDoesNotCountUncreditedSHKeeperRounding(t *testing.T) {
	setupRechargeSummaryTest(t)
	now := time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC)
	order := SHKeeperTopUpOrder{TradeNo: "rounded", ExternalID: "rounded", LockedRate: "6.6", ReceivedUSDT: "0.02", CreditedQuota: 50000}
	require.NoError(t, DB.Create(&order).Error)
	require.NoError(t, DB.Create(&[]SHKeeperCreditedTransaction{
		{OrderID: order.ID, TxID: "yesterday", ConfirmedUSDT: "0.01", QuotaContribution: 50000, ProcessedAt: now.Unix() - 86400},
		{OrderID: order.ID, TxID: "today", ConfirmedUSDT: "0.01", QuotaContribution: 50000, ProcessedAt: now.Unix()},
	}).Error)
	// Cumulative rounding kept quota at 0.1 units: no credit audit exists today.
	summary, err := GetTodayRechargeSummary(context.Background(), now)
	require.NoError(t, err)
	assert.Zero(t, summary.Online.Quota)
	assert.Zero(t, summary.Online.Count)
}

func TestOverrideUserQuotaReturnsCurrentBalanceForAudit(t *testing.T) {
	setupRechargeSummaryTest(t)
	user := User{Username: "override-test", Quota: 100}
	require.NoError(t, DB.Create(&user).Error)
	require.NoError(t, DB.Model(&user).Update("quota", 50).Error)
	previous, err := OverrideUserQuota(user.Id, 200)
	require.NoError(t, err)
	assert.Equal(t, 50, previous)
	require.NoError(t, DB.First(&user, user.Id).Error)
	assert.Equal(t, 200, user.Quota)
}

func TestRedeemAuditRetainsExactQuotaAcrossDisplayChanges(t *testing.T) {
	setupRechargeSummaryTest(t)
	settings := operation_setting.GetGeneralSetting()
	previousDisplay := settings.QuotaDisplayType
	settings.QuotaDisplayType = operation_setting.QuotaDisplayTypeCNY
	t.Cleanup(func() { settings.QuotaDisplayType = previousDisplay })
	user := User{Username: "redemption-summary-test"}
	require.NoError(t, DB.Create(&user).Error)
	require.NoError(t, DB.Create(&Redemption{UserId: 1, Key: "raw-quota-test", Quota: 1000000, Status: common.RedemptionCodeStatusEnabled}).Error)
	_, err := Redeem("raw-quota-test", user.Id)
	require.NoError(t, err)
	var log Log
	require.NoError(t, LOG_DB.Where("type = ? AND user_id = ?", LogTypeTopup, user.Id).First(&log).Error)
	assert.Equal(t, 1000000, log.Quota)
	summary, err := GetTodayRechargeSummary(context.Background(), time.Now())
	require.NoError(t, err)
	assert.EqualValues(t, 1000000, summary.Redemption.Quota)
	assert.Zero(t, summary.UnclassifiedCount)
}

func TestTodayRechargeSummaryReturnsStorageFailure(t *testing.T) {
	setupRechargeSummaryTest(t)
	require.NoError(t, LOG_DB.Migrator().DropTable(&Log{}))
	_, err := GetTodayRechargeSummary(context.Background(), time.Now())
	require.Error(t, err)
}

func TestTodayRechargeSummaryCountsActualManualCreemCredit(t *testing.T) {
	setupRechargeSummaryTest(t)
	now := time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC)
	require.NoError(t, DB.Create(&[]TopUp{
		{TradeNo: "creem-auto", PaymentProvider: PaymentProviderCreem, Amount: 1000000, CompleteTime: now.Unix(), Status: common.TopUpStatusSuccess},
		{TradeNo: "creem-manual", PaymentProvider: PaymentProviderCreem, Amount: 10, CompleteTime: now.Unix(), Status: common.TopUpStatusSuccess},
	}).Error)
	require.NoError(t, LOG_DB.Create(&[]Log{
		{Type: LogTypeTopup, CreatedAt: now.Unix(), Content: "使用Creem充值成功，充值额度: 1000000，支付金额：1.00"},
		{Type: LogTypeTopup, CreatedAt: now.Unix(), Content: "管理员补单成功，充值金额: ＄10.000000，支付金额：1.00", Other: `{"admin_info":{"payment_method":"creem","callback_payment_method":"admin"}}`},
	}).Error)
	summary, err := GetTodayRechargeSummary(context.Background(), now)
	require.NoError(t, err)
	assert.EqualValues(t, 6000000, summary.Online.Quota)
	assert.EqualValues(t, 2, summary.Online.Count)
}
