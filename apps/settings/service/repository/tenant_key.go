package repository

import (
	"context"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/workerpool"

	"github.com/antinvestor/service-profile/apps/settings/service/models"
)

// TenantKeyRepository stores each tenant's wrapped data-encryption key.
// Callers scope ctx to the tenant (all partitions), see secrets.Box.
type TenantKeyRepository interface {
	datastore.BaseRepository[*models.TenantKey]
	GetByTenant(ctx context.Context, tenantID string) (*models.TenantKey, error)
	// Rewrap stores a new wrap of the same DEK if key is still at the
	// version that was read; it reports whether the row was updated.
	Rewrap(ctx context.Context, key *models.TenantKey) (bool, error)
	// ListNotWrappedBy returns up to limit keys wrapped by a KEK other than kekID.
	ListNotWrappedBy(ctx context.Context, kekID string, limit int) ([]*models.TenantKey, error)
	// ListWrappedBy returns up to limit keys wrapped by KEK kekID.
	ListWrappedBy(ctx context.Context, kekID string, limit int) ([]*models.TenantKey, error)
}

type tenantKeyRepository struct {
	datastore.BaseRepository[*models.TenantKey]
}

func NewTenantKeyRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) TenantKeyRepository {
	return &tenantKeyRepository{
		BaseRepository: datastore.NewBaseRepository[*models.TenantKey](
			ctx, dbPool, workMan, func() *models.TenantKey { return &models.TenantKey{} },
		),
	}
}

func (repo *tenantKeyRepository) GetByTenant(ctx context.Context, tenantID string) (*models.TenantKey, error) {
	var key models.TenantKey
	err := repo.Pool().DB(ctx, false).Where("tenant = ?", tenantID).First(&key).Error
	if err != nil {
		return nil, err
	}
	return &key, nil
}

func (repo *tenantKeyRepository) Rewrap(ctx context.Context, key *models.TenantKey) (bool, error) {
	rows, err := repo.Update(ctx, key, "kek_id", "wrapped_dek", "version", "modified_at", "modified_by")
	if err != nil {
		return false, err
	}
	return rows == 1, nil
}

func (repo *tenantKeyRepository) ListNotWrappedBy(
	ctx context.Context,
	kekID string,
	limit int,
) ([]*models.TenantKey, error) {
	var keys []*models.TenantKey
	err := repo.Pool().DB(ctx, true).Where("kek_id <> ?", kekID).Order("id").Limit(limit).Find(&keys).Error
	if err != nil {
		return nil, err
	}
	return keys, nil
}

func (repo *tenantKeyRepository) ListWrappedBy(
	ctx context.Context,
	kekID string,
	limit int,
) ([]*models.TenantKey, error) {
	var keys []*models.TenantKey
	err := repo.Pool().DB(ctx, false).Where("kek_id = ?", kekID).Order("id").Limit(limit).Find(&keys).Error
	if err != nil {
		return nil, err
	}
	return keys, nil
}
