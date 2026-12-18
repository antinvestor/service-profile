package repository

import (
	"context"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/workerpool"
	"gorm.io/gorm"

	"github.com/antinvestor/service-profile/apps/settings/service/models"
)

type SettingAuditRepository interface {
	datastore.BaseRepository[*models.SettingAudit]
	GetByRef(ctx context.Context, ref string) ([]models.SettingAudit, error)
	// BlankUnkeyedFingerprints removes from the trail of refs the
	// fingerprints that are a plain hash of a value, and keeps the keyed ones
	// of sealed values. A setting that still holds a value in plain text, live or
	// deleted, is left alone. It returns how many rows changed.
	BlankUnkeyedFingerprints(ctx context.Context, refs ...string) (int64, error)
}

type settingAuditRepository struct {
	datastore.BaseRepository[*models.SettingAudit]
}

func NewSettingAuditRepository(
	ctx context.Context,
	dbPool pool.Pool,
	workMan workerpool.Manager,
) SettingAuditRepository {
	return &settingAuditRepository{
		BaseRepository: datastore.NewBaseRepository[*models.SettingAudit](
			ctx, dbPool, workMan, func() *models.SettingAudit { return &models.SettingAudit{} },
		),
	}
}

func (repo *settingAuditRepository) GetByRef(ctx context.Context, ref string) ([]models.SettingAudit, error) {
	var settingAudit []models.SettingAudit
	err := repo.Pool().DB(ctx, false).Find(&settingAudit, "ref = ?", ref).Error
	if err != nil {
		return nil, err
	}
	return settingAudit, nil
}

// noPlaintextLeft selects audit rows of settings with no value in plain text,
// live or deleted: each is sealed, or deleted and cleared.
const noPlaintextLeft = `NOT EXISTS (
	SELECT 1 FROM setting_vals v
	WHERE v.ref = setting_audits.ref AND v.secret = ? AND v.detail <> ?)`

// notKeyed selects a secret row's old fingerprint that no sealed value of the
// setting ever had: sealing always records the keyed fingerprint it produced.
const notKeyed = `old_fingerprint NOT IN (
	SELECT k.new_fingerprint FROM setting_audits k WHERE k.ref = setting_audits.ref AND k.secret = ?)`

func (repo *settingAuditRepository) BlankUnkeyedFingerprints(ctx context.Context, refs ...string) (int64, error) {
	if len(refs) == 0 {
		return 0, nil
	}
	var changed int64
	err := repo.Pool().DB(ctx, false).Transaction(func(tx *gorm.DB) error {
		// The value was sealed when it was replaced: its old one was plain.
		replaced := tx.Model(&models.SettingAudit{}).
			Where("ref IN ? AND secret = ? AND old_fingerprint <> ?", refs, true, "").
			Where(notKeyed, true).Where(noPlaintextLeft, false, "").
			UpdateColumn("old_fingerprint", "")
		if replaced.Error != nil {
			return replaced.Error
		}
		plain := tx.Model(&models.SettingAudit{}).
			Where("ref IN ? AND secret = ? AND (old_fingerprint <> ? OR new_fingerprint <> ?)", refs, false, "", "").
			Where(noPlaintextLeft, false, "").
			UpdateColumns(map[string]any{"old_fingerprint": "", "new_fingerprint": ""})
		changed = replaced.RowsAffected + plain.RowsAffected
		return plain.Error
	})
	return changed, err
}
