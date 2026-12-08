package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/workerpool"
	"gorm.io/gorm"

	"github.com/antinvestor/service-profile/apps/geolocation/service/models"
)

func claimableProcessingStates() []models.LocationPointProcessingState {
	return []models.LocationPointProcessingState{
		models.LocationPointProcessingStatePending,
		models.LocationPointProcessingStateFailed,
	}
}

type locationPointRepository struct {
	datastore.BaseRepository[*models.LocationPoint]
}

// NewLocationPointRepository creates a new repository for location points.
func NewLocationPointRepository(
	ctx context.Context,
	dbPool pool.Pool,
	workMan workerpool.Manager,
) LocationPointRepository {
	return &locationPointRepository{
		BaseRepository: datastore.NewBaseRepository[*models.LocationPoint](
			ctx, dbPool, workMan, func() *models.LocationPoint { return &models.LocationPoint{} },
		),
	}
}

// GetTrack retrieves location history for a subject within a time range, ordered by timestamp descending.
func (r *locationPointRepository) GetTrack(
	ctx context.Context,
	subjectID string,
	from, to time.Time,
	limit, offset int,
) ([]*models.LocationPoint, error) {
	var points []*models.LocationPoint

	db := r.Pool().DB(ctx, true)
	query := db.Where("subject_id = ? AND true_created_at >= ? AND true_created_at <= ?", subjectID, from, to).
		Order("true_created_at DESC")

	if limit > 0 {
		query = query.Limit(limit)
	}
	if offset > 0 {
		query = query.Offset(offset)
	}

	result := query.Find(&points)
	if result.Error != nil {
		return nil, fmt.Errorf("get track for subject %s: %w", subjectID, result.Error)
	}

	return points, nil
}

func (r *locationPointRepository) GetPendingForProcessing(
	ctx context.Context,
	limit int,
) ([]*models.LocationPoint, error) {
	if limit <= 0 {
		return nil, errors.New("claim pending location points: limit must be positive")
	}

	var candidates []*models.LocationPoint
	// Primary, so a claim made by another caller is visible to this read.
	err := r.Pool().DB(ctx, false).
		Where("processing_state IN ?", claimableProcessingStates()).
		Order("ingested_at ASC").
		Limit(limit).
		Find(&candidates).Error
	if err != nil {
		return nil, fmt.Errorf("list pending location points: %w", err)
	}

	claimed := make([]*models.LocationPoint, 0, len(candidates))
	for _, point := range candidates {
		won, claimErr := r.claimForProcessing(ctx, point.GetID())
		if claimErr != nil {
			return nil, claimErr
		}
		if !won {
			continue
		}
		point.ProcessingState = models.LocationPointProcessingStateQueued
		point.ProcessingError = ""
		point.ProcessedAt = nil
		claimed = append(claimed, point)
	}
	return claimed, nil
}

// claimForProcessing moves one pending or failed point to queued.
// won is false when another caller already changed the row.
func (r *locationPointRepository) claimForProcessing(ctx context.Context, pointID string) (bool, error) {
	// SkipHooks: BaseModel.BeforeSave mints an id on an empty model, and the
	// update then matches no row. modified_at is set here because that hook
	// is what normally writes it.
	result := r.Pool().DB(ctx, false).
		Session(&gorm.Session{SkipHooks: true}).
		Model(&models.LocationPoint{}).
		Where("id = ? AND processing_state IN ?", pointID, claimableProcessingStates()).
		Updates(map[string]any{
			"processing_state": models.LocationPointProcessingStateQueued,
			"processing_error": "",
			"processed_at":     nil,
			"modified_at":      time.Now().UTC(),
		})
	if result.Error != nil {
		return false, fmt.Errorf("claim location point %s: %w", pointID, result.Error)
	}
	return result.RowsAffected == 1, nil
}

// DeleteOlderThan hard-deletes location points ingested before cutoff.
func (r *locationPointRepository) DeleteOlderThan(
	ctx context.Context,
	cutoff time.Time,
	limit int,
) (int64, error) {
	return hardDeleteOlderThan(
		ctx,
		r.Pool().DB(ctx, false),
		&models.LocationPoint{},
		"ingested_at",
		cutoff,
		limit,
	)
}

func (r *locationPointRepository) IsProcessed(ctx context.Context, pointID string) (bool, error) {
	var states []models.LocationPointProcessingState
	err := r.Pool().DB(ctx, false).
		Model(&models.LocationPoint{}).
		Where("id = ?", pointID).
		Limit(1).
		Pluck("processing_state", &states).Error
	if err != nil {
		return false, fmt.Errorf("read processing state for point %s: %w", pointID, err)
	}
	if len(states) == 0 {
		return false, nil
	}
	return states[0] == models.LocationPointProcessingStateProcessed, nil
}

func (r *locationPointRepository) MarkProcessed(
	ctx context.Context,
	pointID string,
) error {
	return r.updateProcessingState(ctx, pointID, models.LocationPointProcessingStateProcessed, "")
}

func (r *locationPointRepository) MarkFailed(
	ctx context.Context,
	pointID string,
	processingErr error,
) error {
	if processingErr == nil {
		processingErr = gorm.ErrInvalidData
	}
	return r.updateProcessingState(
		ctx,
		pointID,
		models.LocationPointProcessingStateFailed,
		processingErr.Error(),
	)
}

func (r *locationPointRepository) updateProcessingState(
	ctx context.Context,
	pointID string,
	state models.LocationPointProcessingState,
	processingErr string,
) error {
	tableName := (&models.LocationPoint{}).TableName()
	updates := map[string]any{
		"processing_state": state,
		"processing_error": processingErr,
	}
	if state == models.LocationPointProcessingStateProcessed {
		updates["processed_at"] = time.Now()
	} else {
		updates["processed_at"] = nil
	}

	result := r.Pool().DB(ctx, false).
		Table(tableName).
		Where("id = ?", pointID)
	result = result.
		Updates(updates)
	if result.Error != nil {
		return fmt.Errorf("update processing state for point %s: %w", pointID, result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("location point %s not found or deleted", pointID)
	}

	return nil
}
