package business_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pitabwire/frame/v3/events"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/queue"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	geolocationv1 "github.com/antinvestor/service-profile/geolocation/v1"

	geobusiness "github.com/antinvestor/service-profile/apps/geolocation/service/business"
	"github.com/antinvestor/service-profile/apps/geolocation/service/handlers"
	"github.com/antinvestor/service-profile/apps/geolocation/service/models"
)

type recordingEmitter struct {
	count atomic.Int32
}

func (e *recordingEmitter) Add(events.EventI) {}

func (e *recordingEmitter) Get(string) (events.EventI, error) {
	return nil, errors.New("recording emitter has no handlers")
}

func (e *recordingEmitter) Emit(context.Context, string, any) error {
	e.count.Add(1)
	return nil
}

func (e *recordingEmitter) Handler() queue.SubscribeWorker { return nil }

func (e *recordingEmitter) Strict() bool { return false }

func (e *recordingEmitter) SetStrict(bool) {}

func retentionStores(stack *businessStack) geobusiness.RetentionStores {
	return geobusiness.RetentionStores{
		Points:     stack.PointRepo,
		Events:     stack.GeoEventRepo,
		Geofence:   stack.GeofenceStateRepo,
		Deviations: stack.RouteDeviationStateRepo,
		Latest:     stack.LatestPositionRepo,
	}
}

func (s *BusinessSuite) TestConcurrentRetentionMatchesOnePass() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		stack := newBusinessStack(baseCtx, svc)
		ctx := s.scopedContext(baseCtx, "subject-retention")
		retention := geobusiness.NewRetentionBusiness(retentionStores(stack), geobusiness.RetentionConfig{
			LocationPointRetentionDays: 1,
			GeoEventRetentionDays:      1,
			GeofenceStateStaleDays:     1,
			RetentionBatchSize:         2,
		})

		server := (&handlers.GeolocationServer{}).WithScheduledJobs(
			retention,
			geobusiness.NewCatchupBusiness(stack.PointRepo, &recordingEmitter{}, geobusiness.CatchupConfig{}),
		)
		now := time.Now().UTC().Truncate(time.Second)
		singleFresh := seedRetentionPoints(ctx, t, stack, "single", now)
		_, err := server.RunScheduledJob(ctx, &geolocationv1.RunScheduledJobRequest{
			Job: geolocationv1.ScheduledJob_SCHEDULED_JOB_RETENTION,
		})
		require.NoError(t, err)
		assertRetentionResult(ctx, t, stack, "single", singleFresh)

		concurrentFresh := seedRetentionPoints(ctx, t, stack, "concurrent", now)
		group, groupCtx := errgroup.WithContext(ctx)
		for range 2 {
			group.Go(func() error {
				_, runErr := server.RunScheduledJob(groupCtx, &geolocationv1.RunScheduledJobRequest{
					Job: geolocationv1.ScheduledJob_SCHEDULED_JOB_RETENTION,
				})
				return runErr
			})
		}
		require.NoError(t, group.Wait())
		assertRetentionResult(ctx, t, stack, "concurrent", concurrentFresh)
	})
}

func (s *BusinessSuite) TestConcurrentCatchupClaimsEachPointOnce() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		stack := newBusinessStack(baseCtx, svc)
		ctx := s.scopedContext(baseCtx, "subject-catchup")

		now := time.Now().UTC().Truncate(time.Second)
		const points = 8
		ids := make([]string, 0, points)
		for i := range points {
			point := schedulerPoint(ctx, "subject-catchup", now.Add(time.Duration(i)*time.Minute))
			if i == points-1 {
				point.ProcessingState = models.LocationPointProcessingStateFailed
				failedAt := now
				point.ProcessedAt = &failedAt
				point.ProcessingError = "earlier failure"
			}
			require.NoError(t, stack.PointRepo.Create(ctx, point))
			ids = append(ids, point.GetID())
		}

		emitter := &recordingEmitter{}
		catchup := geobusiness.NewCatchupBusiness(stack.PointRepo, emitter, geobusiness.CatchupConfig{
			BatchSize: points,
		})
		server := (&handlers.GeolocationServer{}).WithScheduledJobs(
			geobusiness.NewRetentionBusiness(retentionStores(stack), geobusiness.RetentionConfig{
				LocationPointRetentionDays: 1,
				GeoEventRetentionDays:      1,
				GeofenceStateStaleDays:     1,
				RetentionBatchSize:         10,
			}),
			catchup,
		)
		group, groupCtx := errgroup.WithContext(ctx)
		for range 2 {
			group.Go(func() error {
				_, runErr := server.RunScheduledJob(groupCtx, &geolocationv1.RunScheduledJobRequest{
					Job: geolocationv1.ScheduledJob_SCHEDULED_JOB_CATCHUP,
				})
				return runErr
			})
		}
		require.NoError(t, group.Wait())
		require.Equal(t, int32(points), emitter.count.Load())

		for _, id := range ids {
			claimed, err := stack.PointRepo.GetByID(ctx, id)
			require.NoError(t, err)
			require.Equal(t, models.LocationPointProcessingStateQueued, claimed.ProcessingState)
			require.Empty(t, claimed.ProcessingError)
			require.Nil(t, claimed.ProcessedAt)
		}

		_, err := server.RunScheduledJob(ctx, &geolocationv1.RunScheduledJobRequest{
			Job: geolocationv1.ScheduledJob_SCHEDULED_JOB_CATCHUP,
		})
		require.NoError(t, err)
		require.Equal(t, int32(points), emitter.count.Load())
	})
}

func seedRetentionPoints(
	ctx context.Context,
	t *testing.T,
	stack *businessStack,
	subject string,
	now time.Time,
) string {
	t.Helper()

	for i := range 5 {
		old := schedulerPoint(ctx, subject, now.AddDate(0, 0, -10).Add(time.Duration(i)*time.Minute))
		require.NoError(t, stack.PointRepo.Create(ctx, old))
	}
	fresh := schedulerPoint(ctx, subject+"-fresh", now)
	require.NoError(t, stack.PointRepo.Create(ctx, fresh))
	return fresh.GetID()
}

func assertRetentionResult(
	ctx context.Context,
	t *testing.T,
	stack *businessStack,
	subject string,
	freshID string,
) {
	t.Helper()

	kept, err := stack.PointRepo.GetByID(ctx, freshID)
	require.NoError(t, err)
	require.Equal(t, subject+"-fresh", kept.SubjectID)

	track, err := stack.PointRepo.GetTrack(
		ctx,
		subject,
		time.Now().UTC().AddDate(0, 0, -30),
		time.Now().UTC().Add(time.Hour),
		20,
		0,
	)
	require.NoError(t, err)
	require.Empty(t, track)
}

func schedulerPoint(ctx context.Context, subject string, at time.Time) *models.LocationPoint {
	point := &models.LocationPoint{
		SubjectID:       subject,
		DeviceID:        "device-" + subject,
		TrueCreatedAt:   at,
		IngestedAt:      at,
		Latitude:        0.35,
		Longitude:       32.59,
		Accuracy:        5,
		Source:          models.LocationSourceGPS,
		ProcessingState: models.LocationPointProcessingStatePending,
	}
	point.TenantID = businessTenantID
	point.PartitionID = businessPartitionID
	point.AccessID = "access-scheduler"
	point.GenID(ctx)
	return point
}
