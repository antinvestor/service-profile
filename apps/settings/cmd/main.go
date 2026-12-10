package main

import (
	"context"
	"net/http"

	"buf.build/gen/go/antinvestor/settingz/connectrpc/go/v2/settings/v1/settingsv1connect"
	settingspb "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/antinvestor/common/v3/permissions"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/config"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/security/authorizer"
	connectInterceptors "github.com/pitabwire/frame/v3/security/interceptors/connect"
	"github.com/pitabwire/frame/v3/setup"
	"github.com/pitabwire/util"

	aconfig "github.com/antinvestor/service-profile/apps/settings/config"
	"github.com/antinvestor/service-profile/apps/settings/service/authz"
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
		secrets.NewBox(ring, repository.NewTenantKeyRepository(ctx, dbPool, workMan)),
		business.KnownCredentialKeys(),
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
	connectHandler := setupConnectServer(ctx, svc, ring)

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

// setupConnectServer initializes and configures the gRPC server.
func setupConnectServer(ctx context.Context, svc *frame.Service, ring *secrets.KeyRing) http.Handler {
	securityMan := svc.SecurityManager()

	authenticator := securityMan.GetAuthenticator(ctx)

	auth := securityMan.GetAuthorizer(ctx)
	tenancyAccessChecker := authorizer.NewTenancyAccessChecker(auth, authz.NamespaceTenancyAccess)
	tenancyAccessInterceptor := connectInterceptors.NewTenancyAccessInterceptor(tenancyAccessChecker)

	// Build procedure map from proto annotations — no self-bypass RPCs in settings.
	sd := settingspb.File_settings_v1_settings_proto.Services().ByName("SettingsService")
	procMap := permissions.BuildProcedureMap(sd)

	functionChecker := authorizer.NewFunctionChecker(auth, permissions.ForService(sd).Namespace)
	functionAccessInterceptor := connectInterceptors.NewFunctionAccessInterceptor(functionChecker, procMap)

	defaultInterceptorList, err := connectInterceptors.DefaultList(
		ctx,
		authenticator,
		tenancyAccessInterceptor,
		functionAccessInterceptor,
	)
	if err != nil {
		util.Log(ctx).WithError(err).Fatal("main -- Could not create default interceptors")
	}

	implementation := handlers.NewSettingsServer(ctx, svc, ring, functionChecker)

	server := connect.NewServer(defaultInterceptorList...)
	settingsv1connect.RegisterSettingsServiceHandler(server, implementation)

	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)

	return mux
}
