package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"net/http"
	"slices"
	"time"

	"buf.build/gen/go/antinvestor/notification/connectrpc/go/v2/notification/v1/notificationv1connect"
	"buf.build/gen/go/antinvestor/profile/connectrpc/go/v2/profile/v1/profilev1connect"
	profilepb "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/antinvestor/common/audit"
	apis "github.com/antinvestor/common/v3"
	"github.com/antinvestor/common/v3/connection"
	"github.com/antinvestor/common/v3/servicecatalog"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/config"
	"github.com/pitabwire/frame/v3/datastore"
	securityhttp "github.com/pitabwire/frame/v3/security/interceptors/httptor"
	"github.com/pitabwire/frame/v3/setup"
	"github.com/pitabwire/util"
	"google.golang.org/protobuf/reflect/protoreflect"

	aconfig "github.com/antinvestor/service-profile/apps/default/config"
	"github.com/antinvestor/service-profile/apps/default/service/accounts"
	"github.com/antinvestor/service-profile/apps/default/service/business"
	"github.com/antinvestor/service-profile/apps/default/service/events"
	"github.com/antinvestor/service-profile/apps/default/service/handlers"
	"github.com/antinvestor/service-profile/apps/default/service/notifications"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
	"github.com/antinvestor/service-profile/internal/outbox"
)

//go:embed spec/profile.openapi.yaml
var profileAPISpecFile []byte

func main() {
	ctx := context.Background()

	// Initialize configuration
	cfg, err := config.LoadWithOIDC[aconfig.ProfileConfig](ctx)
	if err != nil {
		util.Log(ctx).With("err", err).Error("could not process configs")
		return
	}

	if cfg.Name() == "" {
		cfg.ServiceName = "service_profile"
	}

	// Create service
	ctx, svc := frame.NewServiceWithContext(
		ctx,
		frame.WithConfig(&cfg),
		// Must precede WithDatastore: the tenancy provider reads the
		// allowlist when it is built.
		frame.WithSystemPrincipalAllowGlobal(business.SelfAccessPrincipal, events.VerificationPrincipal),
		frame.WithDatastore(),
	)
	defer svc.Stop(ctx)
	log := svc.Log(ctx)

	dbManager := svc.DatastoreManager()

	dek, dekErr := decodeDEK(cfg)
	if dekErr != nil {
		log.WithError(dekErr).Fatal("main -- Could not decode DEK encryption keys")
	}

	// Account derivation: nil (with a warning) when ACCOUNTS_SALT_FILE is
	// unset; a configuration that is present but wrong (including a missing,
	// empty or short key file) stops the process.
	deriver, deriverErr := accounts.FromConfig(ctx, &cfg)
	if deriverErr != nil {
		log.WithError(deriverErr).Fatal("main -- Could not configure profile account derivation")
	}

	// Setup plan: migrate + bootstrap seed. Permissions via setup step only.
	// DEK env required on the setup/migrate Job:
	//   DEK_ACTIVE_KEY_ID, DEK_AES256GCM_KEY, DEK_LOOKUP_TOKEN_HMACSHA256_KEY
	profileSD := profilepb.File_profile_v1_profile_proto.Services().ByName("ProfileService")
	svc.Setup().RegisterFunc(setup.NameMigrate, func(ctx context.Context) error {
		return repository.Migrate(ctx, dbManager, cfg.GetDatabaseMigrationPath())
	})
	svc.Setup().RegisterFunc(setup.NameBootstrap, func(ctx context.Context) error {
		seedDefaultData(ctx, svc, dek, deriver)
		// A legacy migrate job (argv migrate / DO_MIGRATION) runs only the
		// well-known steps, so the backfill rides on bootstrap there.
		if !frame.IsSetupMode(&cfg) {
			return backfillAccounts(ctx, svc, &cfg, deriver)
		}
		return nil
	})
	// Contacts linked before link sources were recorded get theirs.
	svc.Setup().RegisterFunc(setupStepContactLinkSources, func(ctx context.Context) error {
		return backfillContactLinkSources(ctx, svc)
	})
	// The reclaim preview is read-only and registered only when named, so
	// a bare setup run (all registered steps) leaves it out.
	if slices.Contains(frame.SetupTasksFromConfig(&cfg), setupStepReclaimPreview) {
		svc.Setup().RegisterFunc(setupStepReclaimPreview, func(ctx context.Context) error {
			return previewContactReclaims(ctx, svc)
		})
	}
	// Message templates the service sends are registered on every deploy.
	svc.Setup().RegisterFunc(notifications.SetupStepName, func(ctx context.Context) error {
		return syncNotificationTemplates(ctx, cfg)
	})
	// Code request counters whose window ended a day ago are dropped.
	svc.Setup().RegisterFunc(setupStepRequestCounters, func(ctx context.Context) error {
		return dropExpiredRequestCounters(ctx, svc)
	})
	// Every PERSON profile owns an account; profiles created before
	// accounts existed (or while no salter was configured) get theirs here.
	svc.Setup().RegisterFunc(setupStepAccountBackfill, func(ctx context.Context) error {
		return backfillAccounts(ctx, svc, &cfg, deriver)
	})

	if frame.ShouldRunSetup(&cfg) {
		svc.Init(ctx, frame.WithPermissionRegistration(profileSD))
		if setupErr := svc.RunSetupForProcess(ctx, &cfg); setupErr != nil {
			log.WithError(setupErr).Fatal("setup plan failed")
		}
		log.Info("setup plan complete — exiting")
		return
	}

	// Setup clients and services
	notificationCli, nErr := setupNotificationClient(ctx, cfg)
	if nErr != nil {
		log.WithError(nErr).Fatal("main -- Could not setup notification svc")
	}

	svc.Init(ctx, runtimeServiceOptions(ctx, svc, &cfg, profileSD, dek, notificationCli, deriver)...)

	if runErr := svc.Run(ctx, ""); runErr != nil {
		log.WithError(runErr).Fatal("could not run Server")
	}
}

// runtimeServiceOptions wires HTTP, permission registration, publishers, and queue events.
func runtimeServiceOptions(
	ctx context.Context,
	svc *frame.Service,
	cfg *aconfig.ProfileConfig,
	_ protoreflect.ServiceDescriptor,
	dek *aconfig.DEK,
	notificationCli notificationv1connect.NotificationServiceClient,
	deriver *accounts.Deriver,
) []frame.Option {
	connectHandler := setupConnectServer(ctx, svc, dek, notificationCli, deriver)

	workMan := svc.WorkManager()
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	evtsMan := svc.EventsManager()
	qMan := svc.QueueManager()
	contactRepository := repository.NewContactRepository(ctx, dbPool, workMan)

	// Durable profile facts (GFOS K5) leave through one publisher only; the
	// relay drains what the write paths staged in their own transactions.
	factEgress := outbox.EgressOptions(ctx, dbPool, qMan,
		cfg.QueueProfileEventsName, cfg.QueueProfileEventsURI,
		cfg.OutboxRelayInterval, cfg.OutboxRelayBatchSize)

	return append([]frame.Option{
		frame.WithHTTPHandler(connectHandler),
		frame.WithRegisterPublisher(
			cfg.QueueRelationshipConnectName,
			cfg.QueueRelationshipConnectURI,
		),
		frame.WithRegisterPublisher(
			cfg.QueueRelationshipDisConnectName,
			cfg.QueueRelationshipDisConnectURI,
		),
		frame.WithRegisterEvents(
			events.NewClientConnectedSetupQueue(
				ctx,
				cfg,
				qMan,
				evtsMan,
				repository.NewRelationshipRepository(ctx, dbPool, workMan),
			),
			events.NewContactVerificationQueue(
				cfg,
				contactRepository,
				repository.NewVerificationRepository(ctx, dbPool, workMan),
				notificationCli,
			),
			events.NewContactVerificationAttemptedQueue(
				contactRepository,
				repository.NewVerificationRepository(ctx, dbPool, workMan),
			),
			events.NewContactKeyRotationQueue(
				cfg, dek, contactRepository,
			),
			events.NewContactReclaimedQueue(cfg, contactRepository, notificationCli),
		),
	}, factEgress...)
}

// syncNotificationTemplates registers the service's message templates with
// the notification service. A failure is logged and does not stop the
// rollout: until a later run succeeds, those messages are only logged.
func syncNotificationTemplates(ctx context.Context, cfg aconfig.ProfileConfig) error {
	log := util.Log(ctx).WithField("step", notifications.SetupStepName)
	if cfg.NotificationSvcURI == "" {
		log.Info("notification template sync skipped: no endpoint configured")
		return nil
	}
	cli, err := setupNotificationClient(ctx, cfg)
	if err != nil {
		log.WithError(err).Error("notification template sync failed; continuing")
		return nil
	}
	registered, err := notifications.Sync(ctx, cli, notifications.All(cfg.MessageTemplateContactReclaimed))
	if err != nil {
		log.WithError(err).WithField("registered", registered).Error("notification template sync failed; continuing")
		return nil
	}
	log.WithField("registered", registered).Info("notification templates registered")
	return nil
}

// setupNotificationClient creates and configures the notification client.
func setupNotificationClient(
	ctx context.Context,
	cfg aconfig.ProfileConfig) (notificationv1connect.NotificationServiceClient, error) {
	return connection.NewServiceClient(ctx, &cfg, apis.ServiceTarget{
		Endpoint:              cfg.NotificationSvcURI,
		WorkloadAPITargetPath: cfg.NotificationServiceWorkloadAPITargetPath,
		ServiceID:             servicecatalog.ServiceNotification,
	}, notificationv1connect.NewNotificationServiceClient)
}

// decodeDEK decodes the Base64-encoded encryption keys from config into raw bytes.
func decodeDEK(cfg aconfig.ProfileConfig) (*aconfig.DEK, error) {
	key, err := base64.StdEncoding.DecodeString(cfg.DEKActiveAES256GCMKey)
	if err != nil {
		return nil, err
	}

	lookupKey, err := base64.StdEncoding.DecodeString(cfg.DEKLookupTokenHMACSHA256Key)
	if err != nil {
		return nil, err
	}

	var oldKey []byte
	if cfg.DEKOldAES256GCMKey != "" {
		oldKey, err = base64.StdEncoding.DecodeString(cfg.DEKOldAES256GCMKey)
		if err != nil {
			return nil, err
		}
	}

	return &aconfig.DEK{
		KeyID:     cfg.DEKActiveKeyID,
		Key:       key,
		OldKey:    oldKey,
		LookUpKey: lookupKey,
	}, nil
}

// seedDefaultData ensures bootstrap profiles have their encrypted contacts.
// Profile rows are created by SQL migration; this function adds contacts
// since they require application-level encryption (DEK).
//
// This runs as part of the migration job and is critical — if it fails,
// bootstrap profiles will have no contacts and user logins will create
// duplicate profiles. The migration job MUST have these env vars:
//
//	DEK_ACTIVE_KEY_ID              — identifies the active encryption key
//	DEK_AES256GCM_KEY              — AES-256-GCM key for encrypting contact details
//	DEK_LOOKUP_TOKEN_HMACSHA256_KEY — HMAC key for deterministic contact lookup tokens
func seedDefaultData(ctx context.Context, svc *frame.Service, dek *aconfig.DEK, deriver *accounts.Deriver) {
	log := util.Log(ctx)
	cfg, _ := svc.Config().(*aconfig.ProfileConfig)
	workMan := svc.WorkManager()
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	evtsMan := svc.EventsManager()

	contactRepo := repository.NewContactRepository(ctx, dbPool, workMan)
	verificationRepo := repository.NewVerificationRepository(ctx, dbPool, workMan)
	contactBiz := business.NewContactBusiness(ctx, cfg, dek, evtsMan, contactRepo, verificationRepo)

	profileRepo := repository.NewProfileRepository(ctx, dbPool, workMan)
	propertyEntryRepo := repository.NewPropertyEntryRepository(ctx, dbPool, workMan)
	addressRepo := repository.NewAddressRepository(ctx, dbPool, workMan)
	addressBiz := business.NewAddressBusiness(ctx, addressRepo)
	accountBiz := business.NewAccountBusiness(
		deriver,
		repository.NewProfileAccountRepository(ctx, dbPool, workMan),
		profileRepo,
		cfg.AccountBackfillBatchSize,
		nil,
	)
	profileBiz := business.NewProfileBusiness(
		ctx,
		cfg,
		dek,
		evtsMan,
		contactBiz,
		addressBiz,
		profileRepo,
		propertyEntryRepo,
		accountBiz,
	)

	if err := business.SeedBootstrapContacts(ctx, profileBiz, contactBiz); err != nil {
		// Soft-fail: production DBs already have bootstrap contacts. A DEK mismatch
		// (e.g. Cloud Run secrets generated after colony cutover) must not block
		// migrate+ship — that would pin identity-profile on old images forever.
		// Greenfield: fix DEK secrets and re-run setup so contacts get encrypted.
		log.WithError(err).
			Error("failed to seed bootstrap contacts — continuing migrate; check DEK env vars if greenfield")
	}
}

// setupConnectServer initializes and configures the gRPC server.
func setupConnectServer(ctx context.Context, svc *frame.Service, dek *aconfig.DEK,
	notificationCli notificationv1connect.NotificationServiceClient, deriver *accounts.Deriver) http.Handler {
	securityMan := svc.SecurityManager()

	authenticator := securityMan.GetAuthenticator(ctx)

	auth := securityMan.GetAuthorizer(ctx)

	// Audit interceptor — sends entries to audit service if configured.
	profileCfg, _ := svc.Config().(*aconfig.ProfileConfig)
	var auditInterceptor connect.ServerInterceptor
	if profileCfg != nil && profileCfg.AuditServiceURI != "" {
		auditCli, auditErr := connection.NewServiceClient(ctx, profileCfg, apis.ServiceTarget{
			Endpoint:  profileCfg.AuditServiceURI,
			ServiceID: servicecatalog.ServiceAudit,
		}, audit.NewConnectClient)
		if auditErr != nil {
			util.Log(ctx).
				WithError(auditErr).
				Warn("audit client not available — audit entries will only be logged")
			auditInterceptor = audit.NewInterceptor("service_profile", nil)
		} else {
			auditInterceptor = audit.NewInterceptor("service_profile", auditCli)
		}
	} else {
		auditInterceptor = audit.NewInterceptor("service_profile", nil)
	}

	defaultInterceptorList, functionChecker, err := handlers.NewServerInterceptors(
		ctx, authenticator, auth, auditInterceptor)
	if err != nil {
		util.Log(ctx).WithError(err).Fatal("main -- Could not create default interceptors")
	}

	implementation := handlers.NewProfileServer(ctx, svc, dek, notificationCli, functionChecker, deriver)

	server := connect.NewServer(defaultInterceptorList...)
	profilev1connect.RegisterProfileServiceHandler(server, implementation)

	publicRestHandler := securityhttp.AuthenticationMiddleware(
		implementation.NewSecureRouterV1(),
		authenticator,
	)

	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	mux.Handle("/public/", http.StripPrefix("/public", publicRestHandler))
	mux.Handle("/openapi.yaml", apis.NewOpenAPIHandler(profileAPISpecFile, nil))

	return mux
}

// Setup steps for contact links and code request counters.
const (
	setupStepContactLinkSources = "contact-link-sources"
	setupStepRequestCounters    = "verification-request-counters"
	// setupStepReclaimPreview is read-only and runs only when named: it
	// counts what proving each legacy link would do.
	setupStepReclaimPreview = "contact-reclaim-preview"
)

// previewContactReclaims logs, read-only, how many legacy links proving
// would keep in place, move, or leave for support. It logs counts only.
func previewContactReclaims(ctx context.Context, svc *frame.Service) error {
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	cfg, _ := svc.Config().(*aconfig.ProfileConfig)
	signInService := ""
	if cfg != nil {
		signInService = cfg.AuthenticationServiceProfileID
	}
	preview, err := repository.NewContactRepository(ctx, dbPool, svc.WorkManager()).
		PreviewReclaims(ctx, signInService, repository.ReclaimPreviewPageSize)
	if err != nil {
		return err
	}
	util.Log(ctx).WithFields(map[string]any{
		"keep": preview.Keep, "move": preview.Move, "needs_support": preview.NeedsSupport,
	}).Info("contact reclaim preview")
	return nil
}

// backfillContactLinkSources records how existing contact links were made.
// It logs counts only.
func backfillContactLinkSources(ctx context.Context, svc *frame.Service) error {
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	cfg, _ := svc.Config().(*aconfig.ProfileConfig)
	signInService := ""
	if cfg != nil {
		signInService = cfg.AuthenticationServiceProfileID
	}
	counts, err := repository.NewContactRepository(ctx, dbPool, svc.WorkManager()).
		BackfillLinkSources(ctx, signInService)
	if err != nil {
		return err
	}
	util.Log(ctx).WithFields(map[string]any{
		"verified": counts.Verified, "service": counts.Service, "legacy": counts.Legacy,
	}).Info("contact link sources recorded")
	return nil
}

// dropExpiredRequestCounters deletes code request counters whose window
// ended more than a day ago. It logs counts only.
func dropExpiredRequestCounters(ctx context.Context, svc *frame.Service) error {
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	removed, err := repository.NewVerificationRepository(ctx, dbPool, svc.WorkManager()).
		DeleteExpiredRequestCounts(ctx, time.Now().UTC().Add(-24*time.Hour))
	if err != nil {
		return err
	}
	util.Log(ctx).WithField("removed", removed).Info("expired code request counters dropped")
	return nil
}

// setupStepAccountBackfill derives the accounts of existing PERSON profiles.
const setupStepAccountBackfill = "account-backfill"

// backfillAccounts runs the account backfill. Without a salter it logs and
// does nothing, like profile creation.
func backfillAccounts(
	ctx context.Context,
	svc *frame.Service,
	cfg *aconfig.ProfileConfig,
	deriver *accounts.Deriver,
) error {
	workMan := svc.WorkManager()
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	accountBiz := business.NewAccountBusiness(
		deriver,
		repository.NewProfileAccountRepository(ctx, dbPool, workMan),
		repository.NewProfileRepository(ctx, dbPool, workMan),
		cfg.AccountBackfillBatchSize,
		nil,
	)
	_, err := accountBiz.Backfill(ctx)
	return err
}
