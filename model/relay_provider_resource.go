package model

import (
	"context"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// RelayProviderResource maps a public ID to the owner and the original upstream
// route. Credential fingerprints detect rotations without storing secrets here.
type RelayProviderResource struct {
	ID                    string `gorm:"primaryKey;size:64"`
	Kind                  string `gorm:"size:24"`
	UserID                int
	TokenID               int
	Group                 string `gorm:"size:64"`
	ChannelID             int
	RouteGroup            string `gorm:"size:64"`
	ModelName             string `gorm:"size:255"`
	UpstreamModelName     string `gorm:"size:255"`
	UpstreamID            string `gorm:"size:255"`
	ProviderAccountID     int
	ChannelKeyIndex       int
	CredentialFingerprint string `gorm:"size:64"`
	HeaderFingerprint     string `gorm:"size:64"`
	InputOutputMultiplier float64
	CacheMultiplier       float64
	ExpiresAt             int64 `gorm:"index"`
}

func (resource *RelayProviderResource) Create(ctx context.Context) error {
	return DB.WithContext(ctx).Create(resource).Error
}

func GetRelayProviderResource(ctx context.Context, kind, id string, userID, tokenID int, group string) (*RelayProviderResource, error) {
	var resource RelayProviderResource
	if id == "" || len(id) > 64 || userID <= 0 || tokenID <= 0 || group == "" {
		return nil, gorm.ErrRecordNotFound
	}
	err := DB.WithContext(ctx).
		Where("id = ? AND kind = ? AND user_id = ? AND token_id = ? AND expires_at > ?", id, kind, userID, tokenID, common.GetTimestamp()).
		Take(&resource).Error
	if err != nil {
		return nil, err
	}
	// Keep the same case-sensitive scope for databases with case-insensitive collation.
	if resource.ID != id || resource.Group != group {
		return nil, gorm.ErrRecordNotFound
	}
	return &resource, nil
}

func (resource *RelayProviderResource) Delete(ctx context.Context) error {
	return DB.WithContext(ctx).Delete(resource).Error
}

func DeleteExpiredRelayProviderResources() error {
	now := common.GetTimestamp()
	for {
		var ids []string
		if err := DB.Model(&RelayProviderResource{}).Where("expires_at <= ?", now).Limit(256).Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
			return err
		}
		if err := DB.Where("id IN ? AND expires_at <= ?", ids, now).Delete(&RelayProviderResource{}).Error; err != nil {
			return err
		}
	}
}
