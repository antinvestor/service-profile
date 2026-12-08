package business_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/events"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/queue"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	geobusiness "github.com/antinvestor/service-profile/apps/geolocation/service/business"
	"github.com/antinvestor/service-profile/apps/geolocation/service/models"
	"github.com/antinvestor/service-profile/apps/geolocation/service/repository"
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

// holdSchedulerLock acquires lockID and blocks in the critical section until
// the returned release func runs. errgroup owns the extra goroutine.
func holdSchedulerLock(
	ctx context.Context,
	dbPool pool.Pool,
	lockID int64,
) (func() error, error) {
	started := make(chan struct{})
	releaseCh := make(chan struct{})
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		acquired, err := geobusiness.TryWithAdvisoryLock(groupCtx, dbPool, lockID, func(context.Context) error {
			close(started)
			select {
			case <-releaseCh:
			case <-groupCtx.Done():
			}
			return nil
		})
		if err != nil {
			return err
		}
		if !acquired {
			return errors.New("scheduler lock was not acquired")
		}
		return nil
	})

	select {
	case <-started:
		return func() error {
			close(releaseCh)
			return group.Wait()
		}, nil
	case <-groupCtx.Done():
		err := group.Wait()
		if err == nil {
			err = ctx.Err()
		}
		return nil, err
	}
}

func (s *BusinessSuite) TestAdvisoryLockReleasesWhenContextIsCancelled() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		stack := newBusinessStack(baseCtx, svc)
		ctx := s.scopedContext(baseCtx, "subject-cancel-lock")
		dbPool := stack.PointRepo.Pool()

		lockCtx, cancel := context.WithCancel(ctx)
		release, err := holdSchedulerLock(lockCtx, dbPool, geobusiness.CatchupSchedulerLockID)
		require.NoError(t, err)
		cancel()
		require.NoError(t, release())

		acquired, err := geobusiness.TryWithAdvisoryLock(
			ctx,
			dbPool,
			geobusiness.CatchupSchedulerLockID,
			func(context.Context) error { return nil },
		)
		require.NoError(t, err)
		require.True(t, acquired, "cancelling the holder must release the advisory lock")
	})
}

func (s *BusinessSuite) TestConcurrentSchedulerRuns() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		stack := newBusinessStack(baseCtx, svc)
		ctx := s.scopedContext(baseCtx, "subject-scheduler")
		dbPool := stack.PointRepo.Pool()

		assertOnlyOneSchedulerRun(ctx, t, dbPool)
		assertLockedSchedulersSkipWork(ctx, t, dbPool, stack.PointRepo)
	})
}

func assertOnlyOneSchedulerRun(ctx context.Context, t *testing.T, dbPool pool.Pool) {
	t.Helper()

	var ran atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		_, err := geobusiness.TryWithAdvisoryLock(
			groupCtx,
			dbPool,
			geobusiness.RetentionSchedulerLockID,
			func(context.Context) error {
				ran.Add(1)
				close(started)
				<-release
				return nil
			},
		)
		return err
	})
	<-started

	acquired, err := geobusiness.TryWithAdvisoryLock(
		ctx,
		dbPool,
		geobusiness.RetentionSchedulerLockID,
		func(context.Context) error {
			ran.Add(1)
			return nil
		},
	)
	require.NoError(t, err)
	require.False(t, acquired)
	require.Equal(t, int32(1), ran.Load())

	otherAcquired, err := geobusiness.TryWithAdvisoryLock(
		ctx,
		dbPool,
		geobusiness.CatchupSchedulerLockID,
		func(context.Context) error { return nil },
	)
	require.NoError(t, err)
	require.True(t, otherAcquired)

	close(release)
	require.NoError(t, group.Wait())
}

func assertLockedSchedulersSkipWork(
	ctx context.Context,
	t *testing.T,
	dbPool pool.Pool,
	pointRepo repository.LocationPointRepository,
) {
	t.Helper()

	now := time.Now().UTC().Truncate(time.Second)
	oldPoint := schedulerPoint(ctx, "subject-old", now.Add(-48*time.Hour))
	pendingPoint := schedulerPoint(ctx, "subject-pending", now)
	require.NoError(t, pointRepo.Create(ctx, oldPoint))
	require.NoError(t, pointRepo.Create(ctx, pendingPoint))

	retention := geobusiness.NewRetentionBusiness(dbPool, geobusiness.RetentionConfig{
		LocationPointRetentionDays: 1,
		GeoEventRetentionDays:      1,
		GeofenceStateStaleDays:     1,
		RetentionBatchSize:         100,
		PartitionMaintenanceMonths: 1,
		RetentionInterval:          time.Hour,
	})
	releaseRetention, err := holdSchedulerLock(ctx, dbPool, geobusiness.RetentionSchedulerLockID)
	require.NoError(t, err)
	require.NoError(t, retention.RunRetention(ctx))
	kept, err := pointRepo.GetByID(ctx, oldPoint.GetID())
	require.NoError(t, err)
	require.Equal(t, oldPoint.GetID(), kept.GetID())
	require.NoError(t, releaseRetention())

	require.NoError(t, retention.RunRetention(ctx))
	_, err = pointRepo.GetByID(ctx, oldPoint.GetID())
	require.Error(t, err)
	stillPending, err := pointRepo.GetByID(ctx, pendingPoint.GetID())
	require.NoError(t, err)
	require.Equal(t, models.LocationPointProcessingStatePending, stillPending.ProcessingState)

	emitter := &recordingEmitter{}
	catchup := geobusiness.NewCatchupBusiness(pointRepo, emitter, geobusiness.CatchupConfig{
		BatchSize: 10,
		Interval:  time.Hour,
	})
	releaseCatchup, err := holdSchedulerLock(ctx, dbPool, geobusiness.CatchupSchedulerLockID)
	require.NoError(t, err)
	require.NoError(t, catchup.RunCatchup(ctx))
	require.Equal(t, int32(0), emitter.count.Load())
	unchanged, err := pointRepo.GetByID(ctx, pendingPoint.GetID())
	require.NoError(t, err)
	require.Equal(t, models.LocationPointProcessingStatePending, unchanged.ProcessingState)
	require.NoError(t, releaseCatchup())

	require.NoError(t, catchup.RunCatchup(ctx))
	require.Equal(t, int32(1), emitter.count.Load())
	claimed, err := pointRepo.GetByID(ctx, pendingPoint.GetID())
	require.NoError(t, err)
	require.Equal(t, models.LocationPointProcessingStateQueued, claimed.ProcessingState)

	require.NoError(t, catchup.RunCatchup(ctx))
	require.Equal(t, int32(1), emitter.count.Load())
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
