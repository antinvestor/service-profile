package repository

import (
	"context"
	"fmt"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/tenancy"

	"github.com/antinvestor/service-profile/apps/settings/service/models"
)

// legacyAuditDetailColumn held whole setting values in setting_audits. The
// audit stores fingerprints only, so the column is dropped.
const legacyAuditDetailColumn = "detail"

func Migrate(ctx context.Context, dbManager datastore.Manager, migrationPath string) error {
	dbPool := dbManager.GetPool(ctx, datastore.DefaultMigrationPoolName)

	// Models MUST be registered as pointers: tenancy.Tenanted is only
	// satisfied by *data.BaseModel receivers, so value-registered models
	// are silently skipped during RLS policy installation.
	err := dbManager.Migrate(ctx, dbPool, migrationPath,
		&models.SettingRef{}, &models.SettingVal{}, &models.SettingAudit{}, &models.TenantKey{},
	)
	if err != nil {
		return err
	}

	migrator := dbPool.DB(tenancy.WithFrameworkMigration(ctx), false).Migrator()
	if migrator.HasColumn(&models.SettingAudit{}, legacyAuditDetailColumn) {
		if dropErr := migrator.DropColumn(&models.SettingAudit{}, legacyAuditDetailColumn); dropErr != nil {
			return fmt.Errorf("drop setting_audits.%s: %w", legacyAuditDetailColumn, dropErr)
		}
	}
	return nil
}
