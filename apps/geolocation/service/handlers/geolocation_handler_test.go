package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/antinvestor/common/v3/permissions"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/security/authorizer"
	connectInterceptors "github.com/pitabwire/frame/v3/security/interceptors/connect"
	"github.com/pitabwire/frame/v3/workerpool"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	geolocationv1 "github.com/antinvestor/service-profile/geolocation/v1"
	"github.com/antinvestor/service-profile/geolocation/v1/geolocationv1connect"

	aconfig "github.com/antinvestor/service-profile/apps/geolocation/config"
	"github.com/antinvestor/service-profile/apps/geolocation/service/business"
	geoevents "github.com/antinvestor/service-profile/apps/geolocation/service/events"
	"github.com/antinvestor/service-profile/apps/geolocation/service/handlers"
	"github.com/antinvestor/service-profile/apps/geolocation/service/models"
	"github.com/antinvestor/service-profile/apps/geolocation/service/observability"
	"github.com/antinvestor/service-profile/apps/geolocation/service/repository"
	geotests "github.com/antinvestor/service-profile/apps/geolocation/tests"
)

const (
	handlerTenantID    = "tenant-handlers"
	handlerPartitionID = "partition-handlers"
)

//nolint:gochecknoglobals // test fixture data
var handlerAreaGeometry = `{"type":"Polygon","coordinates":[[[32.58,0.34],[32.60,0.34],[32.60,0.36],[32.58,0.36],[32.58,0.34]]]}`

type HandlerSuite struct {
	geotests.GeolocationBaseTestSuite
}

type handlerStack struct {
	GeoServer *handlers.GeolocationServer
}

func TestHandlerSuite(t *testing.T) {
	suite.Run(t, new(HandlerSuite))
}

func (s *HandlerSuite) scopedContext(ctx context.Context, subjectID string) context.Context {
	return s.WithAuthClaims(ctx, handlerTenantID, handlerPartitionID, subjectID)
}

func newHandlerStack(ctx context.Context, svc *frame.Service) *handlerStack {
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)
	var workMan workerpool.Manager
	cfg := svc.Config().(*aconfig.GeolocationConfig)
	evtsMan := svc.EventsManager()
	metrics := observability.NewMetrics()

	pointRepo := repository.NewLocationPointRepository(ctx, dbPool, workMan)
	areaRepo := repository.NewAreaRepository(ctx, dbPool, workMan)
	geoEventRepo := repository.NewGeoEventRepository(ctx, dbPool, workMan)
	stateRepo := repository.NewGeofenceStateRepository(ctx, dbPool, workMan)
	latestPosRepo := repository.NewLatestPositionRepository(ctx, dbPool, workMan)
	routeRepo := repository.NewRouteRepository(ctx, dbPool, workMan)
	routeAssignmentRepo := repository.NewRouteAssignmentRepository(ctx, dbPool, workMan)
	routeDeviationStateRepo := repository.NewRouteDeviationStateRepository(ctx, dbPool, workMan)
	ingestionBiz := business.NewIngestionBusiness(evtsMan, pointRepo, cfg.IngestionBusinessConfig())
	areaBiz := business.NewAreaBusiness(evtsMan, areaRepo, stateRepo)
	routeBiz := business.NewRouteBusiness(evtsMan, routeRepo, routeAssignmentRepo, routeDeviationStateRepo)
	proximityBiz := business.NewProximityBusiness(latestPosRepo, areaRepo, cfg.ProximityBusinessConfig())
	trackBiz := business.NewTrackBusiness(pointRepo, geoEventRepo, stateRepo, cfg.TrackBusinessConfig())
	geofenceBiz := business.NewGeofenceBusiness(
		evtsMan,
		areaRepo,
		stateRepo,
		geoEventRepo,
		metrics,
		cfg.GeofenceBusinessConfig(),
	)
	routeDeviationBiz := business.NewRouteDeviationBusiness(
		evtsMan,
		routeRepo,
		routeDeviationStateRepo,
		metrics,
		cfg.RouteDeviationBusinessConfig(),
	)

	evtsMan.Add(geoevents.NewLocationPointConsumer(
		pointRepo,
		proximityBiz,
		geofenceBiz,
		routeDeviationBiz,
		metrics,
	))
	evtsMan.Add(geoevents.NewAreaChangeConsumer(areaBiz, stateRepo))
	evtsMan.Add(geoevents.NewRouteChangeConsumer(routeAssignmentRepo, routeDeviationStateRepo))
	evtsMan.Add(geoevents.NewGeoEventConsumer())
	evtsMan.Add(geoevents.NewRouteDeviationConsumer())

	return &handlerStack{
		GeoServer: handlers.NewGeolocationServer(
			svc,
			authorizer.NewFunctionChecker(svc.SecurityManager().GetAuthorizer(ctx), "service_geolocation"),
			ingestionBiz,
			areaBiz,
			routeBiz,
			proximityBiz,
			trackBiz,
			metrics,
			cfg.MaxRequestBodyBytes,
		),
	}
}

func (s *HandlerSuite) TestGeolocationServerFlow() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		stack := newHandlerStack(baseCtx, svc)
		ctx := s.scopedContext(baseCtx, "profile-1")
		s.SeedTenantAccess(ctx, svc, handlerTenantID, handlerPartitionID, "profile-1")
		s.SeedTenantRole(ctx, svc, handlerTenantID, handlerPartitionID, "profile-1", "owner")

		server := stack.GeoServer

		ingestResp, err := server.IngestLocations(ctx, &geolocationv1.IngestLocationsRequest{
			SubjectId: "profile-1",
			Points: []*geolocationv1.LocationPointInput{{
				DeviceId: "device-profile-1",
				Latitude: 0.3500, Longitude: 32.5900, Accuracy: 4, Timestamp: timestamppb.New(time.Now().UTC()),
			}},
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, ingestResp.GetAccepted())

		areaResp, err := server.CreateArea(ctx, &geolocationv1.CreateAreaRequest{
			Data: &geolocationv1.AreaObject{OwnerId: "owner-1", Name: "Handler Area", Geometry: handlerAreaGeometry},
		})
		require.NoError(t, err)
		areaID := areaResp.GetData().GetId()

		_, err = server.GetArea(ctx, &geolocationv1.GetAreaRequest{Id: areaID})
		require.NoError(t, err)

		updatedArea, err := server.UpdateArea(
			ctx,
			&geolocationv1.UpdateAreaRequest{Id: areaID, Name: ptr("Handler Area Updated")},
		)
		require.NoError(t, err)
		require.Equal(t, "Handler Area Updated", updatedArea.GetData().GetName())

		searchedAreas, err := server.SearchAreas(
			ctx,
			&geolocationv1.SearchAreasRequest{OwnerId: "owner-1", Limit: 10},
		)
		require.NoError(t, err)
		require.Len(t, searchedAreas.GetData(), 1)

		// Empty filter lists all areas (admin console list view).
		allAreas, err := server.SearchAreas(
			ctx,
			&geolocationv1.SearchAreasRequest{Limit: 10},
		)
		require.NoError(t, err)
		require.Len(t, allAreas.GetData(), 1)

		routeResp, err := server.CreateRoute(ctx, &geolocationv1.CreateRouteRequest{
			Data: &geolocationv1.RouteObject{
				OwnerId: "owner-1", Name: "Handler Route",
				Geometry:            `{"type":"LineString","coordinates":[[32.58,0.35],[32.60,0.35]]}`,
				DeviationThresholdM: float64Ptr(20),
			},
		})
		require.NoError(t, err)
		routeID := routeResp.GetData().GetId()

		_, err = server.GetRoute(ctx, &geolocationv1.GetRouteRequest{Id: routeID})
		require.NoError(t, err)

		updatedRoute, err := server.UpdateRoute(
			ctx,
			&geolocationv1.UpdateRouteRequest{Id: routeID, Name: ptr("Handler Route Updated")},
		)
		require.NoError(t, err)
		require.Equal(t, "Handler Route Updated", updatedRoute.GetData().GetName())

		searchedRoutes, err := server.SearchRoutes(
			ctx,
			&geolocationv1.SearchRoutesRequest{OwnerId: "owner-1", Limit: 10},
		)
		require.NoError(t, err)
		require.Len(t, searchedRoutes.GetData(), 1)

		// Empty filter lists all routes (admin console list view).
		allRoutes, err := server.SearchRoutes(
			ctx,
			&geolocationv1.SearchRoutesRequest{Limit: 10},
		)
		require.NoError(t, err)
		require.Len(t, allRoutes.GetData(), 1)

		assignResp, err := server.AssignRoute(
			ctx,
			&geolocationv1.AssignRouteRequest{SubjectId: "profile-1", RouteId: routeID},
		)
		require.NoError(t, err)
		assignmentID := assignResp.GetData().GetId()

		assignments, err := server.GetSubjectRouteAssignments(
			ctx,
			&geolocationv1.GetSubjectRouteAssignmentsRequest{SubjectId: "profile-1"},
		)
		require.NoError(t, err)
		require.Len(t, assignments.GetData(), 1)

		trackResp, err := server.GetTrack(
			ctx,
			&geolocationv1.GetTrackRequest{SubjectId: "profile-1", Limit: 10},
		)
		require.NoError(t, err)
		require.Len(t, trackResp.GetData(), 1)

		nearbyAreas, err := server.GetNearbyAreas(
			ctx,
			&geolocationv1.GetNearbyAreasRequest{Latitude: 0.35, Longitude: 32.59, RadiusMeters: 1000},
		)
		require.NoError(t, err)
		require.Len(t, nearbyAreas.GetData(), 1)

		eventsResp, err := server.GetSubjectEvents(
			ctx,
			&geolocationv1.GetSubjectEventsRequest{SubjectId: "profile-1", Limit: 10},
		)
		require.NoError(t, err)
		require.NotNil(t, eventsResp)

		subjectsResp, err := server.GetAreaSubjects(
			ctx,
			&geolocationv1.GetAreaSubjectsRequest{AreaId: areaID},
		)
		require.NoError(t, err)
		require.NotNil(t, subjectsResp)

		var nearbySubjects *geolocationv1.GetNearbySubjectsResponse
		require.Eventually(t, func() bool {
			var nearErr error
			nearbySubjects, nearErr = server.GetNearbySubjects(
				ctx,
				&geolocationv1.GetNearbySubjectsRequest{
					SubjectId:    "profile-1",
					RadiusMeters: 1000,
					Limit:        10,
				},
			)
			return nearErr == nil
		}, 5*time.Second, 100*time.Millisecond)
		require.Empty(t, nearbySubjects.GetData())

		unassignResp, err := server.UnassignRoute(
			ctx,
			&geolocationv1.UnassignRouteRequest{Id: assignmentID},
		)
		require.NoError(t, err)
		require.IsType(t, &emptypb.Empty{}, unassignResp)

		deleteRouteResp, err := server.DeleteRoute(
			ctx,
			&geolocationv1.DeleteRouteRequest{Id: routeID},
		)
		require.NoError(t, err)
		require.IsType(t, &emptypb.Empty{}, deleteRouteResp)

		deleteAreaResp, err := server.DeleteArea(ctx, &geolocationv1.DeleteAreaRequest{Id: areaID})
		require.NoError(t, err)
		require.IsType(t, &emptypb.Empty{}, deleteAreaResp)
	})
}

func (s *HandlerSuite) TestGeolocationServerAuthorization() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		stack := newHandlerStack(baseCtx, svc)
		ctx := s.scopedContext(baseCtx, "profile-2")
		s.SeedTenantAccess(ctx, svc, handlerTenantID, handlerPartitionID, "profile-2")

		server := stack.GeoServer

		resp, err := server.IngestLocations(ctx, &geolocationv1.IngestLocationsRequest{
			SubjectId: "profile-2",
			Points: []*geolocationv1.LocationPointInput{
				{DeviceId: "device-profile-2", Latitude: 0.35, Longitude: 32.59, Accuracy: 4},
			},
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, resp.GetAccepted())

		_, err = server.CreateArea(ctx, &geolocationv1.CreateAreaRequest{
			Data: &geolocationv1.AreaObject{OwnerId: "owner", Name: "x", Geometry: handlerAreaGeometry},
		})
		require.Error(t, err)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

		_, err = server.GetNearbySubjects(
			ctx,
			&geolocationv1.GetNearbySubjectsRequest{SubjectId: "someone-else"},
		)
		require.Error(t, err)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	})
}

const (
	crossSubjectTarget   = "profile-tracked"
	crossSubjectOutsider = "profile-no-role"
)

// crossSubjectDeniedRoles hold no cross-subject read permission.
func crossSubjectDeniedRoles() []string { return []string{"member", "viewer", "operator"} }

// crossSubjectAllowedRoles hold every cross-subject read permission.
func crossSubjectAllowedRoles() []string { return []string{"owner", "admin"} }

func crossSubjectCaller(role string) string { return "profile-" + role }

type subjectCall func(ctx context.Context, subjectID string) error

// seedCrossSubjectCallers gives the target and a role-less outsider tenancy
// access, and one caller per role in the service_geolocation namespace.
func (s *HandlerSuite) seedCrossSubjectCallers(ctx context.Context, svc *frame.Service) {
	for _, id := range []string{crossSubjectTarget, crossSubjectOutsider} {
		s.SeedTenantAccess(ctx, svc, handlerTenantID, handlerPartitionID, id)
	}
	for _, role := range append(crossSubjectDeniedRoles(), crossSubjectAllowedRoles()...) {
		s.SeedTenantAccess(ctx, svc, handlerTenantID, handlerPartitionID, crossSubjectCaller(role))
		s.SeedTenantRole(ctx, svc, handlerTenantID, handlerPartitionID, crossSubjectCaller(role), role)
	}
}

func requirePermissionDenied(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "got %v", err)
}

func requirePermitted(t *testing.T, err error) {
	t.Helper()
	require.NotEqual(t, connect.CodePermissionDenied, connect.CodeOf(err), "got %v", err)
	require.NotEqual(t, connect.CodeInternal, connect.CodeOf(err), "got %v", err)
}

// TestCrossSubjectReadsUseManifestPermissions exercises the self-bypass read
// RPCs against Keto loaded with the production OPL. Another subject's track,
// geofence events and route assignments are readable only by owner and admin:
// member, viewer and operator, like a caller holding no role, get
// PermissionDenied (not Internal). Reading one's own data needs no role.
func (s *HandlerSuite) TestCrossSubjectReadsUseManifestPermissions() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		server := newHandlerStack(baseCtx, svc).GeoServer
		s.seedCrossSubjectCallers(baseCtx, svc)

		calls := map[string]subjectCall{
			"GetTrack": func(ctx context.Context, subjectID string) error {
				_, err := server.GetTrack(ctx, &geolocationv1.GetTrackRequest{SubjectId: subjectID, Limit: 5})
				return err
			},
			"GetSubjectEvents": func(ctx context.Context, subjectID string) error {
				_, err := server.GetSubjectEvents(
					ctx,
					&geolocationv1.GetSubjectEventsRequest{SubjectId: subjectID, Limit: 5},
				)
				return err
			},
			"GetSubjectRouteAssignments": func(ctx context.Context, subjectID string) error {
				_, err := server.GetSubjectRouteAssignments(
					ctx,
					&geolocationv1.GetSubjectRouteAssignmentsRequest{SubjectId: subjectID},
				)
				return err
			},
		}

		for name, call := range calls {
			t.Run(name+"/other subject without any role is denied", func(t *testing.T) {
				requirePermissionDenied(t, call(s.scopedContext(baseCtx, crossSubjectOutsider), crossSubjectTarget))
			})
			t.Run(name+"/own data without any role is allowed", func(t *testing.T) {
				requirePermitted(t, call(s.scopedContext(baseCtx, crossSubjectOutsider), crossSubjectOutsider))
			})
			for _, role := range crossSubjectDeniedRoles() {
				caller := crossSubjectCaller(role)
				t.Run(name+"/other subject as "+role+" is denied", func(t *testing.T) {
					requirePermissionDenied(t, call(s.scopedContext(baseCtx, caller), crossSubjectTarget))
				})
				t.Run(name+"/own data as "+role+" is allowed", func(t *testing.T) {
					requirePermitted(t, call(s.scopedContext(baseCtx, caller), caller))
				})
			}
			for _, role := range crossSubjectAllowedRoles() {
				t.Run(name+"/other subject as "+role+" is allowed", func(t *testing.T) {
					requirePermitted(t, call(s.scopedContext(baseCtx, crossSubjectCaller(role)), crossSubjectTarget))
				})
			}
		}
	})
}

// TestSubjectListingReadsAreOwnerAdminOnly covers GetNearbySubjects and
// GetAreaSubjects. They return other subjects' ids, distances and last-seen
// times whatever subject or area is asked about, so only owner and admin may
// call them, even when the caller asks about itself.
func (s *HandlerSuite) TestSubjectListingReadsAreOwnerAdminOnly() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		server := newHandlerStack(baseCtx, svc).GeoServer
		s.seedCrossSubjectCallers(baseCtx, svc)

		calls := map[string]subjectCall{
			"GetNearbySubjects": func(ctx context.Context, subjectID string) error {
				_, err := server.GetNearbySubjects(
					ctx,
					&geolocationv1.GetNearbySubjectsRequest{SubjectId: subjectID, RadiusMeters: 100, Limit: 5},
				)
				return err
			},
			"GetAreaSubjects": func(ctx context.Context, _ string) error {
				_, err := server.GetAreaSubjects(ctx, &geolocationv1.GetAreaSubjectsRequest{AreaId: "area-any"})
				return err
			},
		}

		deniedCallers := map[string]string{"no role": crossSubjectOutsider}
		for _, role := range crossSubjectDeniedRoles() {
			deniedCallers[role] = crossSubjectCaller(role)
		}

		for name, call := range calls {
			for label, caller := range deniedCallers {
				t.Run(name+"/other subject as "+label+" is denied", func(t *testing.T) {
					requirePermissionDenied(t, call(s.scopedContext(baseCtx, caller), crossSubjectTarget))
				})
				t.Run(name+"/own subject as "+label+" is denied", func(t *testing.T) {
					requirePermissionDenied(t, call(s.scopedContext(baseCtx, caller), caller))
				})
			}
			for _, role := range crossSubjectAllowedRoles() {
				caller := crossSubjectCaller(role)
				t.Run(name+"/other subject as "+role+" is allowed", func(t *testing.T) {
					requirePermitted(t, call(s.scopedContext(baseCtx, caller), crossSubjectTarget))
				})
				t.Run(name+"/own subject as "+role+" is allowed", func(t *testing.T) {
					requirePermitted(t, call(s.scopedContext(baseCtx, caller), caller))
				})
			}
		}
	})
}

// TestInterceptorEnforcedReadsByRole runs the production function-access
// interceptor, built from the proto manifest as cmd/main.go builds it, against
// Keto with the production OPL, for the RPCs that return no other user's
// location data. Every partition role may view areas, nearby areas and route
// definitions; a caller with tenancy access but no role may not.
func (s *HandlerSuite) TestInterceptorEnforcedReadsByRole() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		s.seedCrossSubjectCallers(baseCtx, svc)

		procMap := permissions.BuildProcedureMap(
			geolocationv1.File_geolocation_v1_geolocation_proto.Services().ByName("GeolocationService"),
		)
		checker := authorizer.NewFunctionChecker(svc.SecurityManager().GetAuthorizer(baseCtx), "service_geolocation")
		guarded := connectInterceptors.NewFunctionAccessInterceptor(checker, procMap)(
			func(context.Context, connect.Spec, connect.ServerStream) error { return nil },
		)
		call := func(ctx context.Context, procedure string) error {
			return guarded(ctx, connect.Spec{Procedure: procedure}, nil)
		}

		procedures := []string{
			geolocationv1connect.GeolocationServiceGetAreaProcedure,
			geolocationv1connect.GeolocationServiceSearchAreasProcedure,
			geolocationv1connect.GeolocationServiceGetNearbyAreasProcedure,
			geolocationv1connect.GeolocationServiceGetRouteProcedure,
			geolocationv1connect.GeolocationServiceSearchRoutesProcedure,
		}
		for _, procedure := range procedures {
			require.NotEmpty(t, procMap[procedure], "%s must be enforced by the interceptor", procedure)
			for _, role := range append(crossSubjectDeniedRoles(), crossSubjectAllowedRoles()...) {
				t.Run(procedure+"/"+role+" is allowed", func(t *testing.T) {
					require.NoError(t, call(s.scopedContext(baseCtx, crossSubjectCaller(role)), procedure))
				})
			}
			t.Run(procedure+"/no role is denied", func(t *testing.T) {
				requirePermissionDenied(t, call(s.scopedContext(baseCtx, crossSubjectOutsider), procedure))
			})
		}
	})
}

// TestIngestForAnotherSubjectIsOwnerAdminOnly covers forged writes: ingesting
// points under another subject's id would fabricate that subject's track,
// geofence events and route deviations, so only owner and admin may do it.
// Every caller may ingest its own points without a role.
func (s *HandlerSuite) TestIngestForAnotherSubjectIsOwnerAdminOnly() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		server := newHandlerStack(baseCtx, svc).GeoServer
		s.seedCrossSubjectCallers(baseCtx, svc)

		ingest := func(ctx context.Context, subjectID string) error {
			_, err := server.IngestLocations(ctx, &geolocationv1.IngestLocationsRequest{
				SubjectId: subjectID,
				Points: []*geolocationv1.LocationPointInput{
					{DeviceId: "device-" + subjectID, Latitude: 0.35, Longitude: 32.59, Accuracy: 4},
				},
			})
			return err
		}

		deniedCallers := map[string]string{"no role": crossSubjectOutsider}
		for _, role := range crossSubjectDeniedRoles() {
			deniedCallers[role] = crossSubjectCaller(role)
		}
		for label, caller := range deniedCallers {
			t.Run("other subject as "+label+" is denied", func(t *testing.T) {
				requirePermissionDenied(t, ingest(s.scopedContext(baseCtx, caller), crossSubjectTarget))
			})
			t.Run("own subject as "+label+" is allowed", func(t *testing.T) {
				require.NoError(t, ingest(s.scopedContext(baseCtx, caller), caller))
			})
		}
		for _, role := range crossSubjectAllowedRoles() {
			caller := crossSubjectCaller(role)
			t.Run("other subject as "+role+" is allowed", func(t *testing.T) {
				require.NoError(t, ingest(s.scopedContext(baseCtx, caller), crossSubjectTarget))
			})
		}
	})
}

func (s *HandlerSuite) TestGeolocationServerErrorPaths() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		stack := newHandlerStack(baseCtx, svc)
		ctx := s.scopedContext(baseCtx, "profile-errors")
		s.SeedTenantAccess(ctx, svc, handlerTenantID, handlerPartitionID, "profile-errors")
		s.SeedTenantRole(ctx, svc, handlerTenantID, handlerPartitionID, "profile-errors", "owner")

		server := stack.GeoServer

		cases := []struct {
			name string
			run  func() error
			code connect.Code
		}{
			{
				name: "create invalid area",
				run: func() error {
					_, err := server.CreateArea(ctx, &geolocationv1.CreateAreaRequest{
						Data: &geolocationv1.AreaObject{
							OwnerId:  "owner",
							Name:     "x",
							Geometry: `{"type":"Point","coordinates":[32.58,0.35]}`,
						},
					})
					return err
				},
				code: connect.CodeInvalidArgument,
			},
			{
				name: "get missing area",
				run: func() error {
					_, err := server.GetArea(ctx, &geolocationv1.GetAreaRequest{Id: "missing"})
					return err
				},
				code: connect.CodeNotFound,
			},
			{
				name: "update missing area",
				run: func() error {
					_, err := server.UpdateArea(
						ctx,
						&geolocationv1.UpdateAreaRequest{Id: "missing", Name: ptr("x")},
					)
					return err
				},
				code: connect.CodeNotFound,
			},
			{
				name: "delete missing area",
				run: func() error {
					_, err := server.DeleteArea(
						ctx,
						&geolocationv1.DeleteAreaRequest{Id: "missing"},
					)
					return err
				},
				code: connect.CodeNotFound,
			},
			{
				name: "create invalid route",
				run: func() error {
					_, err := server.CreateRoute(ctx, &geolocationv1.CreateRouteRequest{
						Data: &geolocationv1.RouteObject{
							OwnerId:  "owner",
							Name:     "x",
							Geometry: `{"type":"Polygon","coordinates":[]}`,
						},
					})
					return err
				},
				code: connect.CodeInvalidArgument,
			},
			{
				name: "get missing route",
				run: func() error {
					_, err := server.GetRoute(ctx, &geolocationv1.GetRouteRequest{Id: "missing"})
					return err
				},
				code: connect.CodeNotFound,
			},
			{
				name: "update missing route",
				run: func() error {
					_, err := server.UpdateRoute(
						ctx,
						&geolocationv1.UpdateRouteRequest{Id: "missing", Name: ptr("x")},
					)
					return err
				},
				code: connect.CodeNotFound,
			},
			{
				name: "delete missing route",
				run: func() error {
					_, err := server.DeleteRoute(
						ctx,
						&geolocationv1.DeleteRouteRequest{Id: "missing"},
					)
					return err
				},
				code: connect.CodeNotFound,
			},
			{
				name: "assign route missing ids",
				run: func() error {
					_, err := server.AssignRoute(ctx, &geolocationv1.AssignRouteRequest{})
					return err
				},
				code: connect.CodeInvalidArgument,
			},
			{
				name: "unassign missing assignment",
				run: func() error {
					_, err := server.UnassignRoute(
						ctx,
						&geolocationv1.UnassignRouteRequest{Id: "missing"},
					)
					return err
				},
				code: connect.CodeNotFound,
			},
			{
				name: "nearby areas invalid radius",
				run: func() error {
					_, err := server.GetNearbyAreas(ctx, &geolocationv1.GetNearbyAreasRequest{
						Latitude: 0.35, Longitude: 32.59, RadiusMeters: models.MaxProximityRadiusMeters + 1,
					})
					return err
				},
				code: connect.CodeInvalidArgument,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.run()
				require.Error(t, err)
				require.Equal(t, tc.code, connect.CodeOf(err))
			})
		}
	})
}

func (s *HandlerSuite) TestHealthCheck() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		stack := newHandlerStack(baseCtx, svc)

		rec := httptest.NewRecorder()
		stack.GeoServer.HealthCheck(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		require.Equal(t, http.StatusOK, rec.Code)
	})
}

func TestRateLimitMiddleware(t *testing.T) {
	t.Parallel()

	result := handlers.NewRateLimitMiddleware(&handlers.RateLimiterConfig{
		RequestsPerWindow: 1,
		WindowDuration:    time.Hour,
		CleanupInterval:   time.Millisecond,
	})
	defer result.Stop()

	calls := 0
	handler := result.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "198.51.100.1:1234"

	first := httptest.NewRecorder()
	handler.ServeHTTP(first, req)
	require.Equal(t, http.StatusOK, first.Code)

	second := httptest.NewRecorder()
	handler.ServeHTTP(second, req)
	require.Equal(t, http.StatusTooManyRequests, second.Code)
	require.Equal(t, "60", second.Header().Get("Retry-After"))
	require.Equal(t, 1, calls)
}

func TestRateLimiterHelpersAndOpenAPI(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	handlers.OpenAPIHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "application/yaml", rec.Header().Get("Content-Type"))
	require.NotEmpty(t, rec.Body.Bytes())
}

func ptr[T any](value T) *T             { return &value }
func float64Ptr(value float64) *float64 { return &value }
