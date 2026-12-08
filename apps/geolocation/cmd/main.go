package main

import (
	"context"
	"net/http"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/antinvestor/common/v3/permissions"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/config"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/security/authorizer"
	connectInterceptors "github.com/pitabwire/frame/v3/security/interceptors/connect"
	"github.com/pitabwire/frame/v3/setup"
	"github.com/pitabwire/util"

	geolocationv1 "github.com/antinvestor/service-profile/geolocation/v1"
	"github.com/antinvestor/service-profile/geolocation/v1/geolocationv1connect"

	aconfig "github.com/antinvestor/service-profile/apps/geolocation/config"
	"github.com/antinvestor/service-profile/apps/geolocation/service/authz"
	"github.com/antinvestor/service-profile/apps/geolocation/service/business"
	"github.com/antinvestor/service-profile/apps/geolocation/service/events"
	"github.com/antinvestor/service-profile/apps/geolocation/service/handlers"
	"github.com/antinvestor/service-profile/apps/geolocation/service/observability"
	"github.com/antinvestor/service-profile/apps/geolocation/service/repository"
	"github.com/antinvestor/service-profile/apps/geolocation/service/trustage"
)

func main() { //nolint:funlen // wiring function
	ctx := context.Background()

	cfg, err := config.LoadWithOIDC[aconfig.GeolocationConfig](ctx)
	if err != nil {
		util.Log(ctx).With("err", err).Error("could not process configs")
		return
	}

	if cfg.Name() == "" {
		cfg.ServiceName = "service_geolocation"
	}

	ctx, svc := frame.NewServiceWithContext(
		ctx,
		frame.WithConfig(&cfg),
		frame.WithDatastore(),
	)
	defer svc.Stop(ctx)
	log := svc.Log(ctx)

	dbManager := svc.DatastoreManager()

	sd := geolocationv1.File_geolocation_v1_geolocation_proto.Services().ByName("GeolocationService")
	svc.Setup().RegisterFunc(setup.NameMigrate, func(ctx context.Context) error {
		return repository.Migrate(ctx, dbManager, cfg.GetDatabaseMigrationPath())
	})
	// Trustage schedules are setup-only. Runtime never registers them.
	svc.Setup().RegisterFunc(trustage.StepName, func(ctx context.Context) error {
		return trustage.Sync(ctx, &cfg, cfg.RetentionInterval, cfg.CatchupInterval, cfg.IsRunSecurely())
	})

	if frame.ShouldRunSetup(&cfg) {
		svc.Init(ctx, frame.WithPermissionRegistration(sd))
		if setupErr := svc.RunSetupForProcess(ctx, &cfg); setupErr != nil {
			log.WithError(setupErr).Fatal("setup plan failed")
		}
		log.Info("setup plan complete — exiting")
		return
	}

	// Initialize repositories.
	dbPool := dbManager.GetPool(ctx, datastore.DefaultPoolName)

	workMan, evtsMan := svc.WorkManager(), svc.EventsManager()

	pointRepo := repository.NewLocationPointRepository(ctx, dbPool, workMan)
	areaRepo := repository.NewAreaRepository(ctx, dbPool, workMan)
	geoEventRepo := repository.NewGeoEventRepository(ctx, dbPool, workMan)
	stateRepo := repository.NewGeofenceStateRepository(ctx, dbPool, workMan)
	latestPosRepo := repository.NewLatestPositionRepository(ctx, dbPool, workMan)
	routeRepo := repository.NewRouteRepository(ctx, dbPool, workMan)
	routeAssignmentRepo := repository.NewRouteAssignmentRepository(ctx, dbPool, workMan)
	routeDeviationStateRepo := repository.NewRouteDeviationStateRepository(ctx, dbPool, workMan)

	// Initialize observability.
	metrics := observability.NewMetrics()

	// Initialize business layer with config-driven parameters.
	ingestionBiz := business.NewIngestionBusiness(evtsMan, pointRepo, cfg.IngestionBusinessConfig())
	areaBiz := business.NewAreaBusiness(evtsMan, areaRepo, stateRepo)
	geofenceBiz := business.NewGeofenceBusiness(
		evtsMan, areaRepo, stateRepo, geoEventRepo, metrics, cfg.GeofenceBusinessConfig(),
	)
	proximityBiz := business.NewProximityBusiness(
		latestPosRepo,
		areaRepo,
		cfg.ProximityBusinessConfig(),
	)
	trackBiz := business.NewTrackBusiness(
		pointRepo,
		geoEventRepo,
		stateRepo,
		cfg.TrackBusinessConfig(),
	)
	routeDeviationBiz := business.NewRouteDeviationBusiness(
		evtsMan, routeRepo, routeDeviationStateRepo, metrics,
		cfg.RouteDeviationBusinessConfig(),
	)
	routeBiz := business.NewRouteBusiness(
		evtsMan, routeRepo, routeAssignmentRepo, routeDeviationStateRepo,
	)
	retentionBiz := business.NewRetentionBusiness(business.RetentionStores{
		Points:     pointRepo,
		Events:     geoEventRepo,
		Geofence:   stateRepo,
		Deviations: routeDeviationStateRepo,
		Latest:     latestPosRepo,
	}, cfg.RetentionBusinessConfig())
	catchupBiz := business.NewCatchupBusiness(pointRepo, evtsMan, business.CatchupConfig{})

	// Setup HTTP handler with authentication and rate limiting.
	sm := svc.SecurityManager()

	auth := sm.GetAuthorizer(ctx)
	functionChecker := authorizer.NewFunctionChecker(auth, permissions.ForService(sd).Namespace)

	geoServer := handlers.NewGeolocationServer(
		svc, functionChecker, ingestionBiz, areaBiz, routeBiz, proximityBiz, trackBiz, metrics,
		cfg.MaxRequestBodyBytes,
	).WithScheduledJobs(retentionBiz, catchupBiz)

	// Rate limiter middleware.
	rl := handlers.NewRateLimitMiddleware(cfg.RateLimitConfig())
	defer rl.Stop()

	connectHandler := setupConnectServer(ctx, sm, dbPool, functionChecker, geoServer)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", geoServer.HealthCheck)
	mux.Handle("/openapi.yaml", handlers.OpenAPIHandler())
	mux.Handle("/", rl.Middleware(connectHandler))

	// Runtime: HTTP and event consumers. Schedules are registered only by the
	// setup job above. Trustage calls RunScheduledJob for each tick.
	svc.Init(ctx,
		frame.WithHTTPHandler(mux),
		frame.WithRegisterEvents(
			events.NewLocationPointConsumer(
				pointRepo, proximityBiz, geofenceBiz, routeDeviationBiz, metrics,
			),
			events.NewAreaChangeConsumer(areaBiz, stateRepo),
			events.NewRouteChangeConsumer(routeAssignmentRepo, routeDeviationStateRepo),
			events.NewGeoEventConsumer(),
			events.NewRouteDeviationConsumer(),
		),
	)

	if runErr := svc.Run(ctx, ""); runErr != nil {
		log.WithError(runErr).Fatal("could not run server")
	}
}

func setupConnectServer(
	ctx context.Context,
	sm security.Manager,
	_ pool.Pool,
	functionChecker *authorizer.FunctionChecker,
	implementation *handlers.GeolocationServer,
) http.Handler {
	authenticator := sm.GetAuthenticator(ctx)
	auth := sm.GetAuthorizer(ctx)
	tenancyAccessChecker := authorizer.NewTenancyAccessChecker(auth, authz.NamespaceTenancyAccess)
	tenancyAccessInterceptor := connectInterceptors.NewTenancyAccessInterceptor(tenancyAccessChecker)

	// Build procedure map from proto annotations and exclude self-bypass RPCs.
	sd := geolocationv1.File_geolocation_v1_geolocation_proto.Services().ByName("GeolocationService")
	procMap := permissions.BuildProcedureMap(sd)

	// Exclude RPCs whose handlers check permissions inline: the self-bypass
	// RPCs, and GetNearbySubjects/GetAreaSubjects, which always require their
	// permission because they list other subjects.
	delete(procMap, "/geolocation.v1.GeolocationService/IngestLocations")
	delete(procMap, "/geolocation.v1.GeolocationService/GetSubjectRouteAssignments")
	delete(procMap, "/geolocation.v1.GeolocationService/GetTrack")
	delete(procMap, "/geolocation.v1.GeolocationService/GetSubjectEvents")
	delete(procMap, "/geolocation.v1.GeolocationService/GetNearbySubjects")
	delete(procMap, "/geolocation.v1.GeolocationService/GetAreaSubjects")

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

	server := connect.NewServer(defaultInterceptorList...)
	geolocationv1connect.RegisterGeolocationServiceHandler(server, implementation)

	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)

	return mux
}
