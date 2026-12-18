package main

import (
	"context"

	settingspb "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/config"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/setup"
	"github.com/pitabwire/util"

	aconfig "github.com/antinvestor/service-profile/apps/settings/config"
	"github.com/antinvestor/service-profile/apps/settings/service/business"
	"github.com/antinvestor/service-profile/apps/settings/service/handlers"
	"github.com/antinvestor/service-profile/apps/settings/service/repository"
	"github.com/antinvestor/service-profile/apps/settings/service/secrets"
)

// setupStepSecrets seals plaintext credential settings and rewraps tenant
// data keys under the active KEK (business.SecretMigrator). Run it after a
// KEK rotation as well: `setup secrets`.
const setupStepSecrets = "secrets"

// keyRing loads the KEKs (SETTINGS_KEK_*). Only the runtime and the secrets
// setup step need them; the migrate and permissions steps do not.
func keyRing(cfg aconfig.SettingsConfig) (*secrets.KeyRing, error) {
	return secrets.ParseKeyRing(cfg.KEKActiveID, cfg.KEKActive, cfg.KEKPrevious)
}

func migrateSecrets(ctx context.Context, svc *frame.Service, ring *secrets.KeyRing) error {
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	workMan := svc.WorkManager()
	migrator := business.NewSecretMigrator(
		repository.NewReferenceRepository(ctx, dbPool, workMan),
		repository.NewSettingValRepository(ctx, dbPool, workMan),
		repository.NewSettingAuditRepository(ctx, dbPool, workMan),
		secrets.NewBox(ring, repository.NewTenantKeyRepository(ctx, dbPool, workMan)),
		business.SensitiveSettings(),
	)
	_, err := migrator.Run(ctx)
	return err
}

func main() {
	serviceName := "service_setting"
	ctx := context.Background()

	cfg, err := config.LoadWithOIDC[aconfig.SettingsConfig](ctx)
	if err != nil {
		util.Log(ctx).WithError(err).Fatal("could not process configs")
		return
	}

	if cfg.Name() == "" {
		cfg.ServiceName = serviceName
	}

	ctx, svc := frame.NewServiceWithContext(
		ctx,
		frame.WithConfig(&cfg),
		frame.WithDatastore(),
	)
	defer svc.Stop(ctx)
	log := svc.Log(ctx)

	settingsSD := settingspb.File_settings_v1_settings_proto.Services().ByName("SettingsService")
	svc.Setup().RegisterFunc(setup.NameMigrate, func(ctx context.Context) error {
		return repository.Migrate(ctx, svc.DatastoreManager(), cfg.GetDatabaseMigrationPath())
	})
	svc.Setup().RegisterFunc(setupStepSecrets, func(ctx context.Context) error {
		ring, ringErr := keyRing(cfg)
		if ringErr != nil {
			return ringErr
		}
		return migrateSecrets(ctx, svc, ring)
	})

	if frame.ShouldRunSetup(&cfg) {
		svc.Init(ctx, frame.WithPermissionRegistration(settingsSD))
		if setupErr := svc.RunSetupForProcess(ctx, &cfg); setupErr != nil {
			log.WithError(setupErr).Fatal("setup plan failed")
		}
		log.Info("setup plan complete — exiting")
		return
	}

	// Secret settings cannot be stored or read without the KEK: the runtime
	// refuses to start without a valid active key.
	ring, err := keyRing(cfg)
	if err != nil {
		log.WithError(err).Fatal("invalid settings key-encryption keys")
		return
	}

	// Setup Connect server
	connectHandler, err := handlers.NewHTTPHandler(ctx, svc, svc.SecurityManager().GetAuthenticator(ctx), ring)
	if err != nil {
		log.WithError(err).Fatal("could not create the settings API handler")
		return
	}

	// Setup HTTP handlers
	serviceOptions := []frame.Option{
		frame.WithHTTPHandler(connectHandler),
	}

	svc.Init(ctx, serviceOptions...)

	// Start service
	err = svc.Run(ctx, "")
	if err != nil {
		log.WithError(err).Fatal("could not run Server ")
	}
}
