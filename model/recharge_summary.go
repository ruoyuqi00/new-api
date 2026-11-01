package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
)

type RechargeSummaryCategory struct {
	Quota int64 `json:"quota"`
	Count int64 `json:"count"`
}

type TodayRechargeSummary struct {
	Date              string                  `json:"date"`
	Timezone          string                  `json:"timezone"`
	StartTime         int64                   `json:"start_time"`
	AsOf              int64                   `json:"as_of"`
	TotalQuota        int64                   `json:"total_quota"`
	Online            RechargeSummaryCategory `json:"online"`
	Redemption        RechargeSummaryCategory `json:"redemption"`
	Admin             RechargeSummaryCategory `json:"admin"`
	UnclassifiedCount int64                   `json:"unclassified_count"`
}

// GetTodayRechargeSummary counts successful balance credits across all users.
// Payment amounts are deliberately not added together: different providers use
// different currencies, while every credited amount is expressed in quota.
func GetTodayRechargeSummary(ctx context.Context, now time.Time) (*TodayRechargeSummary, error) {
	day := now.In(time.FixedZone("Asia/Shanghai", 8*60*60))
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location()).Unix()
	end := now.Unix() + 1
	summary := &TodayRechargeSummary{Date: day.Format("2006-01-02"), Timezone: "Asia/Shanghai", StartTime: start, AsOf: now.Unix()}
	quotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
	if !quotaPerUnit.IsPositive() {
		return nil, errors.New("invalid quota conversion")
	}

	var topUps []TopUp
	if err := DB.WithContext(ctx).
		Where("status = ? AND complete_time >= ? AND complete_time < ?", common.TopUpStatusSuccess, start, end).
		Where("trade_no NOT IN (?)", DB.Model(&SubscriptionOrder{}).Select("trade_no").Where("trade_no <> ?", "")).
		Find(&topUps).Error; err != nil {
		return nil, err
	}
	ids := make([]int, 0, len(topUps))
	for _, topUp := range topUps {
		ids = append(ids, topUp.Id)
	}
	tokenPayByID := make(map[int]TokenPayTopUpOrder)
	shKeeperByID := make(map[int]SHKeeperTopUpOrder)
	if len(ids) > 0 {
		var tokenPayOrders []TokenPayTopUpOrder
		if err := DB.WithContext(ctx).Where("top_up_id IN ?", ids).Find(&tokenPayOrders).Error; err != nil {
			return nil, err
		}
		for _, order := range tokenPayOrders {
			tokenPayByID[order.TopUpID] = order
		}
		var shKeeperOrders []SHKeeperTopUpOrder
		if err := DB.WithContext(ctx).Where("top_up_id IN ?", ids).Find(&shKeeperOrders).Error; err != nil {
			return nil, err
		}
		for _, order := range shKeeperOrders {
			shKeeperByID[order.TopUpID] = order
		}
	}
	for _, topUp := range topUps {
		provider := topUp.PaymentProvider
		if provider == "" {
			provider = topUp.PaymentMethod
		}
		var quota int64
		switch provider {
		case PaymentProviderBalance:
			continue // buying a subscription using balance is not a recharge
		case PaymentProviderTokenPay:
			order, ok := tokenPayByID[topUp.Id]
			if !ok || order.UserID != topUp.UserId || order.TradeNo != topUp.TradeNo || order.Status != TokenPayOrderStatusPaid {
				return nil, fmt.Errorf("missing settled TokenPay quota for top-up %d", topUp.Id)
			}
			quota = order.PackageQuota
		case PaymentProviderSHKeeper:
			order, ok := shKeeperByID[topUp.Id]
			if !ok || order.UserID != topUp.UserId || order.TradeNo != topUp.TradeNo {
				return nil, fmt.Errorf("missing settled SHKeeper quota for top-up %d", topUp.Id)
			}
			if order.SettlementMode != SHKeeperSettlementModeFixedPackage {
				continue // legacy installment credits are counted by their own dates below
			}
			quota = order.CreditedQuota
		case PaymentProviderStripe:
			quota = decimal.NewFromFloat(topUp.Money).Mul(quotaPerUnit).IntPart()
		case PaymentProviderCreem:
			continue // automatic and manual settlements use different quota units; read actual credit audits below
		default:
			quota = decimal.NewFromInt(topUp.Amount).Mul(quotaPerUnit).IntPart()
		}
		if quota <= 0 {
			return nil, fmt.Errorf("invalid settled quota for top-up %d", topUp.Id)
		}
		summary.Online.Quota += quota
		summary.Online.Count++
	}
	var auditLogs []Log
	if err := LOG_DB.WithContext(ctx).Select("type", "quota", "content", "other").Where("type IN ? AND created_at >= ? AND created_at < ?", []int{LogTypeTopup, LogTypeManage}, start, end).Find(&auditLogs).Error; err != nil {
		return nil, err
	}
	for _, audit := range auditLogs {
		if audit.Type == LogTypeTopup {
			quota := int64(audit.Quota)
			var category *RechargeSummaryCategory
			if text, ok := strings.CutPrefix(audit.Content, "通过兑换码充值 "); ok {
				category = &summary.Redemption
				if quota <= 0 {
					amount, _, found := strings.Cut(text, "，兑换码ID ")
					var err error
					if found {
						quota, err = parseLegacyAuditQuota(amount)
					}
					if !found || err != nil {
						summary.UnclassifiedCount++
						continue
					}
				}
			} else if text, ok := strings.CutPrefix(audit.Content, "使用Creem充值成功，充值额度: "); ok {
				category = &summary.Online
				if quota <= 0 {
					amountText, _, found := strings.Cut(text, "，支付金额")
					amount, err := decimal.NewFromString(amountText)
					if !found || err != nil || !amount.Equal(amount.Truncate(0)) {
						summary.UnclassifiedCount++
						continue
					}
					quota = amount.IntPart()
				}
			} else if text, ok := strings.CutPrefix(audit.Content, "管理员补单成功，充值金额: "); ok {
				var payment struct {
					AdminInfo struct {
						PaymentMethod string `json:"payment_method"`
					} `json:"admin_info"`
				}
				if err := common.UnmarshalJsonStr(audit.Other, &payment); err != nil || payment.AdminInfo.PaymentMethod != PaymentMethodCreem {
					continue
				}
				category = &summary.Online
				if quota <= 0 {
					amount, _, found := strings.Cut(text, "，支付金额")
					var err error
					if found {
						quota, err = parseLegacyAuditQuota(amount)
					}
					if !found || err != nil {
						summary.UnclassifiedCount++
						continue
					}
				}
			} else if text, ok := strings.CutPrefix(audit.Content, "SHKeeper top-up credited: marker=shkeeper:"); ok {
				marker, balance, found := strings.Cut(text, " balance=")
				separator := strings.LastIndex(marker, ":")
				if !found || separator <= 0 {
					summary.UnclassifiedCount++
					continue
				}
				var order SHKeeperTopUpOrder
				if err := DB.WithContext(ctx).Select("settlement_mode").Where("trade_no = ?", marker[:separator]).Take(&order).Error; err != nil {
					return nil, err
				}
				if order.SettlementMode == SHKeeperSettlementModeFixedPackage {
					continue // the immutable fixed package was already counted above
				}
				category = &summary.Online
				if quota <= 0 {
					amount, err := decimal.NewFromString(balance)
					if err != nil {
						summary.UnclassifiedCount++
						continue
					}
					quota = amount.Mul(quotaPerUnit).Round(0).IntPart()
				}
			} else {
				continue
			}
			if quota <= 0 {
				summary.UnclassifiedCount++
				continue
			}
			category.Quota += quota
			category.Count++
			continue
		}
		var entry struct {
			Op struct {
				Action string          `json:"action"`
				Params json.RawMessage `json:"params"`
			} `json:"op"`
		}
		if err := common.UnmarshalJsonStr(audit.Other, &entry); err != nil {
			summary.UnclassifiedCount++
			continue
		}
		if entry.Op.Action != "user.quota_add" && entry.Op.Action != "user.quota_override" {
			continue
		}
		var params struct {
			QuotaDelta *int64 `json:"quota_delta"`
			Quota      string `json:"quota"`
			From       string `json:"from"`
			To         string `json:"to"`
		}
		if err := common.Unmarshal(entry.Op.Params, &params); err != nil {
			summary.UnclassifiedCount++
			continue
		}
		var quota int64
		if params.QuotaDelta != nil {
			quota = *params.QuotaDelta
		} else {
			var err error
			if entry.Op.Action == "user.quota_add" {
				quota, err = parseLegacyAuditQuota(params.Quota)
			} else {
				var from, to int64
				from, err = parseLegacyAuditQuota(params.From)
				if err == nil {
					to, err = parseLegacyAuditQuota(params.To)
				}
				quota = to - from
			}
			if err != nil {
				summary.UnclassifiedCount++
				continue
			}
		}
		if quota > 0 {
			summary.Admin.Quota += quota
			summary.Admin.Count++
		}
	}
	summary.TotalQuota = summary.Online.Quota + summary.Redemption.Quota + summary.Admin.Quota
	return summary, nil
}

// Historical management audits store a display string rather than raw quota.
// USD and raw-token displays can be recovered exactly; historical exchange
// rates cannot be inferred safely from a current currency setting.
func parseLegacyAuditQuota(value string) (int64, error) {
	value = strings.TrimSpace(value)
	var multiplier decimal.Decimal
	if strings.HasPrefix(value, "＄") || strings.HasPrefix(value, "$") {
		value = strings.TrimPrefix(strings.TrimPrefix(value, "＄"), "$")
		value = strings.TrimSuffix(value, " 额度")
		multiplier = decimal.NewFromFloat(common.QuotaPerUnit)
	} else if strings.HasSuffix(value, " 点额度") {
		value = strings.TrimSuffix(value, " 点额度")
		multiplier = decimal.NewFromInt(1)
	} else {
		return 0, errors.New("historical quota has no recoverable unit")
	}
	amount, err := decimal.NewFromString(value)
	if err != nil {
		return 0, err
	}
	return amount.Mul(multiplier).Round(0).IntPart(), nil
}
