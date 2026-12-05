package business

import (
	"context"
	"time"

	"github.com/pitabwire/util"
)

// Schedulers runs retention and catch-up on one loop until ctx is cancelled.
// Register Run with frame.WithBackgroundConsumer so the service owns the
// goroutine and stops it on shutdown. Each pass still takes its own advisory
// lock, so only one replica does the work.
type Schedulers struct {
	retention RetentionBusiness
	catchup   CatchupBusiness
}

// NewSchedulers builds the geolocation background loop.
func NewSchedulers(retention RetentionBusiness, catchup CatchupBusiness) *Schedulers {
	return &Schedulers{retention: retention, catchup: catchup}
}

// Run performs one pass of each job immediately, then repeats them on their
// own intervals. A failed pass is logged and the loop continues. Cancellation
// returns nil so the service does not treat shutdown as a fatal background error.
func (s *Schedulers) Run(ctx context.Context) error {
	log := util.Log(ctx)

	if err := s.retention.RunRetention(ctx); err != nil {
		log.WithError(err).Error("initial retention run failed")
	}
	if err := s.catchup.RunCatchup(ctx); err != nil {
		log.WithError(err).Error("initial catchup run failed")
	}

	retentionTicker := time.NewTicker(s.retention.Interval())
	defer retentionTicker.Stop()
	catchupTicker := time.NewTicker(s.catchup.Interval())
	defer catchupTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Info("geolocation schedulers stopped")
			return nil
		case <-retentionTicker.C:
			if err := s.retention.RunRetention(ctx); err != nil {
				log.WithError(err).Error("scheduled retention run failed")
			}
		case <-catchupTicker.C:
			if err := s.catchup.RunCatchup(ctx); err != nil {
				log.WithError(err).Error("scheduled catchup run failed")
			}
		}
	}
}
