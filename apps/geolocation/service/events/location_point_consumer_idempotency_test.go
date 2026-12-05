package events //nolint:testpackage // suite and helpers live in this package

import (
	"testing"
	"time"

	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/stretchr/testify/require"

	geolocationv1 "github.com/antinvestor/service-profile/geolocation/v1"

	"github.com/antinvestor/service-profile/apps/geolocation/service/models"
)

func (s *EventsSuite) TestLocationPointConsumerProcessedPointIsNoop() {
	s.WithTestDependencies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		baseCtx, svc := s.CreateService(t, dep)
		stack := newEventsStack(baseCtx, svc)
		ctx := s.scopedContext(baseCtx, "subject-1")

		_, err := stack.AreaBiz.CreateArea(ctx, &models.CreateAreaRequest{
			Data: &geolocationv1.AreaObject{
				OwnerId:  "owner-1",
				Name:     "Idempotent Area",
				Geometry: eventsAreaGeometry,
			},
		})
		require.NoError(t, err)

		now := time.Now().UTC()
		point := &models.LocationPoint{
			SubjectID:       "subject-1",
			DeviceID:        "device-subject-1",
			TrueCreatedAt:   now,
			IngestedAt:      now,
			Latitude:        0.35,
			Longitude:       32.59,
			Accuracy:        4,
			Source:          models.LocationSourceGPS,
			ProcessingState: models.LocationPointProcessingStatePending,
		}
		point.TenantID = eventsTenantID
		point.PartitionID = eventsPartitionID
		point.AccessID = "access-events"
		point.GenID(ctx)
		require.NoError(t, stack.PointRepo.Create(ctx, point))

		require.NoError(t, stack.LocationPointConsumer.Execute(ctx, s.pointEvent(point)))

		processed, err := stack.PointRepo.GetByID(ctx, point.GetID())
		require.NoError(t, err)
		require.Equal(t, models.LocationPointProcessingStateProcessed, processed.ProcessingState)
		require.NotNil(t, processed.ProcessedAt)
		processedAt := *processed.ProcessedAt

		latest, err := stack.LatestPositionRepo.Get(ctx, "subject-1")
		require.NoError(t, err)
		eventsBefore, err := stack.GeoEventRepo.GetBySubject(ctx, "subject-1", nil, nil, 20, 0)
		require.NoError(t, err)
		require.NotEmpty(t, eventsBefore)

		require.NoError(t, stack.LocationPointConsumer.Execute(ctx, s.pointEvent(point)))

		again, err := stack.PointRepo.GetByID(ctx, point.GetID())
		require.NoError(t, err)
		require.Equal(t, models.LocationPointProcessingStateProcessed, again.ProcessingState)
		require.NotNil(t, again.ProcessedAt)
		require.True(t, processedAt.Equal(*again.ProcessedAt))

		latestAgain, err := stack.LatestPositionRepo.Get(ctx, "subject-1")
		require.NoError(t, err)
		require.Equal(t, latest.Version, latestAgain.Version)

		eventsAfter, err := stack.GeoEventRepo.GetBySubject(ctx, "subject-1", nil, nil, 20, 0)
		require.NoError(t, err)
		require.Len(t, eventsAfter, len(eventsBefore))

		skipped := &models.LocationPoint{
			SubjectID:       "subject-skipped",
			DeviceID:        "device-subject-skipped",
			TrueCreatedAt:   now,
			IngestedAt:      now,
			Latitude:        0.35,
			Longitude:       32.59,
			Accuracy:        4,
			Source:          models.LocationSourceGPS,
			ProcessingState: models.LocationPointProcessingStateProcessed,
		}
		skipped.TenantID = eventsTenantID
		skipped.PartitionID = eventsPartitionID
		skipped.AccessID = "access-events"
		skipped.GenID(ctx)
		require.NoError(t, stack.PointRepo.Create(ctx, skipped))

		skippedCtx := s.scopedContext(baseCtx, "subject-skipped")
		require.NoError(t, stack.LocationPointConsumer.Execute(skippedCtx, &models.LocationPointIngestedEvent{
			EventTenancy: models.EventTenancy{
				TenantID:    eventsTenantID,
				PartitionID: eventsPartitionID,
				AccessID:    "access-events",
			},
			PointID:   skipped.GetID(),
			SubjectID: skipped.SubjectID,
			DeviceID:  skipped.DeviceID,
			Latitude:  skipped.Latitude,
			Longitude: skipped.Longitude,
			Accuracy:  skipped.Accuracy,
			Timestamp: skipped.TrueCreatedAt.UnixMilli(),
		}))
		_, err = stack.LatestPositionRepo.Get(skippedCtx, "subject-skipped")
		require.Error(t, err)
	})
}
