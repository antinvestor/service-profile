package repository

import (
	"context"
	"errors"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/workerpool"
	"gorm.io/gorm"

	"github.com/antinvestor/service-profile/apps/settings/service/models"
)

type SettingValRepository interface {
	datastore.BaseRepository[*models.SettingVal]
	GetByRef(ctx context.Context, id ...string) ([]*models.SettingVal, error)
	// UpdateDetail writes val's value (Detail, or the sealed secret
	// columns) under optimistic locking and bumps the version. It returns
	// ErrSettingValVersionConflict when the row changed since val was read.
	UpdateDetail(ctx context.Context, val *models.SettingVal) error
	// CreateAudited inserts val and its audit row in one transaction.
	CreateAudited(ctx context.Context, val *models.SettingVal, audit *models.SettingAudit) error
	// UpdateAudited writes val's value as UpdateDetail does, and its audit
	// row, in one transaction.
	UpdateAudited(ctx context.Context, val *models.SettingVal, audit *models.SettingAudit) error
	// DeleteAudited deletes val (when not nil), its reference and writes the
	// audit row in one transaction. Deleted rows are kept; clearValue blanks
	// the plain-text value val still holds first.
	DeleteAudited(
		ctx context.Context,
		val *models.SettingVal,
		ref *models.SettingRef,
		audit *models.SettingAudit,
		clearValue bool,
	) error
	// ListPlaintextByRefs returns the values of refs that are not secret yet.
	ListPlaintextByRefs(ctx context.Context, refs ...string) ([]*models.SettingVal, error)
	// SealInPlace stores val, just sealed as a secret, and its audit row in
	// one transaction, if val is still at the version that was read. It
	// reports whether the row was updated.
	SealInPlace(ctx context.Context, val *models.SettingVal, audit *models.SettingAudit) (bool, error)
	// ListDeletedPlaintextByRefs returns the values of refs that were deleted
	// while they still held plain text.
	ListDeletedPlaintextByRefs(ctx context.Context, refs ...string) ([]*models.SettingVal, error)
	// ClearDeleted blanks the plain text of a deleted value and writes the
	// audit row in one transaction. It never touches a value that is not
	// deleted, and reports whether it cleared one.
	ClearDeleted(ctx context.Context, id string, audit *models.SettingAudit) (bool, error)
}

// ErrSettingValVersionConflict reports that a setting value was modified
// between being read and being updated.
var ErrSettingValVersionConflict = errors.New("setting value version conflict")

// valueColumns are the columns a value write touches. BaseRepository.Update
// matches on the version that was read; BeforeUpdate bumps it, so the
// version and audit columns must be part of the write.
func valueColumns() []string {
	return []string{
		"detail", "secret", "key_id", "nonce", "ciphertext", "fingerprint",
		"version", "modified_at", "modified_by",
	}
}

type settingValRepository struct {
	datastore.BaseRepository[*models.SettingVal]
}

func NewSettingValRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) SettingValRepository {
	return &settingValRepository{
		BaseRepository: datastore.NewBaseRepository[*models.SettingVal](
			ctx, dbPool, workMan, func() *models.SettingVal { return &models.SettingVal{} },
		),
	}
}

func (repo *settingValRepository) GetByRef(ctx context.Context, reference ...string) ([]*models.SettingVal, error) {
	var settingVal []*models.SettingVal
	err := repo.Pool().DB(ctx, true).Find(&settingVal, "ref IN ?", reference).Error
	if err != nil {
		return nil, err
	}
	return settingVal, nil
}

func (repo *settingValRepository) UpdateDetail(ctx context.Context, val *models.SettingVal) error {
	rows, err := repo.Update(ctx, val, valueColumns()...)
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrSettingValVersionConflict
	}
	return nil
}

func (repo *settingValRepository) ListPlaintextByRefs(
	ctx context.Context,
	refs ...string,
) ([]*models.SettingVal, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	var vals []*models.SettingVal
	err := repo.Pool().DB(ctx, false).Where("ref IN ? AND secret = ?", refs, false).Order("id").Find(&vals).Error
	if err != nil {
		return nil, err
	}
	return vals, nil
}

func (repo *settingValRepository) SealInPlace(
	ctx context.Context,
	val *models.SettingVal,
	audit *models.SettingAudit,
) (bool, error) {
	updated := false
	err := repo.Pool().DB(ctx, false).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(val).
			Where("id = ? AND version = ? AND secret = ?", val.GetID(), val.GetVersion(), false).
			Select(valueColumns()).
			Updates(val)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return nil
		}
		updated = true
		return tx.Create(audit).Error
	})
	if err != nil {
		return false, err
	}
	return updated, nil
}

func (repo *settingValRepository) CreateAudited(
	ctx context.Context,
	val *models.SettingVal,
	audit *models.SettingAudit,
) error {
	return repo.Pool().DB(ctx, false).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(val).Error; err != nil {
			return err
		}
		return tx.Create(audit).Error
	})
}

func (repo *settingValRepository) UpdateAudited(
	ctx context.Context,
	val *models.SettingVal,
	audit *models.SettingAudit,
) error {
	return repo.Pool().DB(ctx, false).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(val).
			Where("id = ? AND version = ?", val.GetID(), val.GetVersion()).
			Select(valueColumns()).
			Updates(val)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrSettingValVersionConflict
		}
		return tx.Create(audit).Error
	})
}

func (repo *settingValRepository) DeleteAudited(
	ctx context.Context,
	val *models.SettingVal,
	ref *models.SettingRef,
	audit *models.SettingAudit,
	clearValue bool,
) error {
	return repo.Pool().DB(ctx, false).Transaction(func(tx *gorm.DB) error {
		if val != nil && clearValue {
			if err := tx.Model(&models.SettingVal{}).Where("id = ?", val.GetID()).
				UpdateColumn("detail", "").Error; err != nil {
				return err
			}
		}
		if val != nil {
			if err := tx.Where("id = ?", val.GetID()).Delete(&models.SettingVal{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("id = ?", ref.GetID()).Delete(&models.SettingRef{}).Error; err != nil {
			return err
		}
		return tx.Create(audit).Error
	})
}

func (repo *settingValRepository) ListDeletedPlaintextByRefs(
	ctx context.Context,
	refs ...string,
) ([]*models.SettingVal, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	var vals []*models.SettingVal
	err := repo.Pool().DB(ctx, false).Unscoped().
		Where("ref IN ? AND deleted_at IS NOT NULL AND detail <> ?", refs, "").
		Order("id").Find(&vals).Error
	if err != nil {
		return nil, err
	}
	return vals, nil
}

func (repo *settingValRepository) ClearDeleted(
	ctx context.Context,
	id string,
	audit *models.SettingAudit,
) (bool, error) {
	cleared := false
	err := repo.Pool().DB(ctx, false).Transaction(func(tx *gorm.DB) error {
		result := tx.Unscoped().Model(&models.SettingVal{}).
			Where("id = ? AND deleted_at IS NOT NULL AND detail <> ?", id, "").
			UpdateColumn("detail", "")
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return nil
		}
		cleared = true
		return tx.Create(audit).Error
	})
	if err != nil {
		return false, err
	}
	return cleared, nil
}
