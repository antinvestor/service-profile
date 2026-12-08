package repository_test

import (
	"context"
	"testing"
	"time"

	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/antinvestor/service-profile/apps/geolocation/service/models"
)

func (s *RepositorySuite) TestClaimPendingForProcessingIsExclusive() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		stack := newRepositoryStack(baseCtx, svc)
		ctx := s.scopedContext(baseCtx, "subject-claim")
		now := time.Now().UTC().Truncate(time.Second)

		points := make([]*models.LocationPoint, 4)
		for i := range points {
			points[i] = claimPoint(ctx, "subject-claim", now.Add(time.Duration(i)*time.Minute))
			if i == 3 {
				points[i].ProcessingState = models.LocationPointProcessingStateFailed
			}
			require.NoError(t, stack.PointRepo.Create(ctx, points[i]))
		}

		first, err := stack.PointRepo.GetPendingForProcessing(ctx, 2)
		require.NoError(t, err)
		require.Len(t, first, 2)
		require.Equal(t, points[0].GetID(), first[0].GetID())
		require.Equal(t, points[1].GetID(), first[1].GetID())
		for _, point := range first {
			require.Equal(t, models.LocationPointProcessingStateQueued, point.ProcessingState)
			reloaded, reloadErr := stack.PointRepo.GetByID(ctx, point.GetID())
			require.NoError(t, reloadErr)
			require.Equal(t, models.LocationPointProcessingStateQueued, reloaded.ProcessingState)
		}

		second, err := stack.PointRepo.GetPendingForProcessing(ctx, 2)
		require.NoError(t, err)
		require.Len(t, second, 2)
		require.Equal(t, points[2].GetID(), second[0].GetID())
		require.Equal(t, points[3].GetID(), second[1].GetID())

		empty, err := stack.PointRepo.GetPendingForProcessing(ctx, 10)
		require.NoError(t, err)
		require.Empty(t, empty)
		_, err = stack.PointRepo.GetPendingForProcessing(ctx, 0)
		require.Error(t, err)

		const concurrentPoints = 8
		for i := range concurrentPoints {
			point := claimPoint(ctx, "subject-concurrent", now.Add(time.Duration(i+10)*time.Minute))
			require.NoError(t, stack.PointRepo.Create(ctx, point))
		}

		claimed := make([][]*models.LocationPoint, 2)
		claimErrs := make([]error, 2)
		group := new(errgroup.Group)
		for i := range claimed {
			group.Go(func() error {
				batch, claimErr := stack.PointRepo.GetPendingForProcessing(ctx, concurrentPoints)
				claimed[i] = batch
				claimErrs[i] = claimErr
				return claimErr
			})
		}
		require.NoError(t, group.Wait())

		seen := make(map[string]struct{}, concurrentPoints)
		for i := range claimed {
			require.NoError(t, claimErrs[i])
			for _, point := range claimed[i] {
				_, dup := seen[point.GetID()]
				require.False(t, dup)
				seen[point.GetID()] = struct{}{}
				require.Equal(t, models.LocationPointProcessingStateQueued, point.ProcessingState)
			}
		}
		require.Len(t, seen, concurrentPoints)
	})
}

func claimPoint(ctx context.Context, subject string, at time.Time) *models.LocationPoint {
	point := &models.LocationPoint{
		SubjectID:       subject,
		DeviceID:        "device-" + subject,
		TrueCreatedAt:   at,
		IngestedAt:      at,
		Latitude:        0.35,
		Longitude:       32.59,
		Accuracy:        4,
		Source:          models.LocationSourceGPS,
		ProcessingState: models.LocationPointProcessingStatePending,
	}
	point.TenantID = repoTenantID
	point.PartitionID = repoPartitionID
	point.AccessID = "access-claim"
	point.GenID(ctx)
	return point
}
