package business

import (
	"context"
	"fmt"
	"time"

	"github.com/pitabwire/util"

	"github.com/antinvestor/service-profile/apps/geolocation/service/repository"
)

// RetentionConfig holds data retention policy configuration.
type RetentionConfig struct {
	// LocationPointRetentionDays is the number of days to retain location points.
	// Points older than this are deleted. 0 disables retention.
	LocationPointRetentionDays int
	// GeoEventRetentionDays is the number of days to retain geo events.
	// 0 disables retention.
	GeoEventRetentionDays int
	// PartitionMaintenanceMonths is accepted from configuration and is not used.
	// Creating partitions is Postgres DDL, so the retention pass does not do it.
	// The migration's default partition still accepts rows.
	PartitionMaintenanceMonths int
	// RetentionBatchSize is the maximum number of rows to delete per batch.
	RetentionBatchSize int
	// GeofenceStateStaleDays is the number of days after which a geofence_state row
	// is considered stale and can be cleaned up. 0 disables cleanup.
	GeofenceStateStaleDays int
}

// Retention defaults.
const (
	defaultLocationPointRetentionDays = 90
	defaultGeoEventRetentionDays      = 365
	defaultPartitionMaintenanceMonths = 3
	defaultRetentionBatchSize         = 10000
	defaultGeofenceStateStaleDays     = 30
)

// RetentionStores are the tables a retention pass deletes from.
type RetentionStores struct {
	Points     repository.LocationPointRepository
	Events     repository.GeoEventRepository
	Geofence   repository.GeofenceStateRepository
	Deviations repository.RouteDeviationStateRepository
	Latest     repository.LatestPositionRepository
}

// RetentionBusiness handles data lifecycle management.
type RetentionBusiness interface {
	// RunRetention deletes expired data. Overlapping passes delete the same rows once.
	RunRetention(ctx context.Context) error
}

type retentionBusiness struct {
	stores RetentionStores
	cfg    RetentionConfig
}

// NewRetentionBusiness creates a new RetentionBusiness.
func NewRetentionBusiness(stores RetentionStores, cfg RetentionConfig) RetentionBusiness {
	if cfg.LocationPointRetentionDays <= 0 {
		cfg.LocationPointRetentionDays = defaultLocationPointRetentionDays
	}
	if cfg.GeoEventRetentionDays <= 0 {
		cfg.GeoEventRetentionDays = defaultGeoEventRetentionDays
	}
	if cfg.PartitionMaintenanceMonths <= 0 {
		cfg.PartitionMaintenanceMonths = defaultPartitionMaintenanceMonths
	}
	if cfg.RetentionBatchSize <= 0 {
		cfg.RetentionBatchSize = defaultRetentionBatchSize
	}
	if cfg.GeofenceStateStaleDays <= 0 {
		cfg.GeofenceStateStaleDays = defaultGeofenceStateStaleDays
	}

	return &retentionBusiness{stores: stores, cfg: cfg}
}

// RunRetention deletes expired location points, geo events, and stale mutable state in batches.
// Deletes match on the cutoff, so two overlapping passes leave the same rows as one pass.
func (b *retentionBusiness) RunRetention(ctx context.Context) error {
	if b.cfg.LocationPointRetentionDays > 0 {
		cutoff := time.Now().AddDate(0, 0, -b.cfg.LocationPointRetentionDays)
		if err := b.deleteOlder(ctx, "location_points", cutoff, b.stores.Points.DeleteOlderThan); err != nil {
			return err
		}
	}

	if b.cfg.GeoEventRetentionDays > 0 {
		cutoff := time.Now().AddDate(0, 0, -b.cfg.GeoEventRetentionDays)
		if err := b.deleteOlder(ctx, "geo_events", cutoff, b.stores.Events.DeleteOlderThan); err != nil {
			return err
		}
	}

	if b.cfg.GeofenceStateStaleDays > 0 {
		cutoff := time.Now().AddDate(0, 0, -b.cfg.GeofenceStateStaleDays)
		if err := b.deleteOlder(ctx, "geofence_states", cutoff, b.stores.Geofence.DeleteOlderThan); err != nil {
			return err
		}
		if err := b.deleteOlder(
			ctx, "route_deviation_states", cutoff, b.stores.Deviations.DeleteOlderThan,
		); err != nil {
			return err
		}
		if err := b.deleteOlder(ctx, "latest_positions", cutoff, b.stores.Latest.DeleteOlderThan); err != nil {
			return err
		}
	}

	return nil
}

func (b *retentionBusiness) deleteOlder(
	ctx context.Context,
	table string,
	cutoff time.Time,
	deleteFn func(context.Context, time.Time, int) (int64, error),
) error {
	deleted, err := deleteFn(ctx, cutoff, b.cfg.RetentionBatchSize)
	if err != nil {
		return fmt.Errorf("retain %s: %w", table, err)
	}
	if deleted > 0 {
		util.Log(ctx).Info(table+" retention complete", "deleted", deleted, "cutoff", cutoff)
	}
	return nil
}
