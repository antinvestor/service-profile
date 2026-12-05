package business

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"time"

	dialectpg "github.com/pitabwire/frame/v3/datastore/dialect/postgres"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/util"
)

// Scheduler advisory-lock keys. They are stable on purpose: a rolling update
// runs old and new replicas together, and both must compete for the same key.
// Kept far from frame's migration lock (82548391244719).
const (
	// RetentionSchedulerLockID serializes retention runs across replicas.
	RetentionSchedulerLockID int64 = 74001001
	// CatchupSchedulerLockID serializes catch-up runs across replicas.
	CatchupSchedulerLockID int64 = 74001002

	advisoryLockDiscardTimeout = 2 * time.Second
)

// TryWithAdvisoryLock runs fn while this process holds
// pg_try_advisory_xact_lock(lockID) on the primary.
//
// The lock lives in a transaction on a pinned connection. Postgres releases
// it when that transaction ends and when the session drops, including when
// the pod is killed. Transaction-scoped locks stay on one server session
// behind PgBouncer in session mode. acquired is false when another session
// already holds the lock; fn is not called in that case.
//
// The transaction stays open for the whole run and is otherwise idle, so
// idle_in_transaction_session_timeout must be 0 or longer than the run.
func TryWithAdvisoryLock(
	ctx context.Context,
	dbPool pool.Pool,
	lockID int64,
	fn func(context.Context) error,
) (bool, error) {
	if dbPool == nil {
		return false, errors.New("advisory lock: nil database pool")
	}
	db := dbPool.DB(ctx, false)
	if db == nil {
		return false, errors.New("advisory lock: no primary database")
	}
	sqlDB, err := db.DB()
	if err != nil {
		return false, fmt.Errorf("advisory lock: resolve sql.DB: %w", err)
	}
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return false, fmt.Errorf("advisory lock: pin connection: %w", err)
	}

	tx, acquired, err := tryAdvisoryXactLock(ctx, conn, lockID)
	if err != nil {
		_ = conn.Close()
		return false, err
	}
	if !acquired {
		_ = conn.Close()
		return false, nil
	}

	defer releaseAdvisoryLock(ctx, conn, tx, lockID)
	if err = fn(ctx); err != nil {
		return true, err
	}
	return true, nil
}

func runAsSingleRunner(
	ctx context.Context,
	dbPool pool.Pool,
	lockID int64,
	job string,
	fn func(context.Context) error,
) error {
	acquired, err := TryWithAdvisoryLock(ctx, dbPool, lockID, fn)
	if err != nil {
		return err
	}
	if !acquired {
		util.Log(ctx).Info("scheduler run skipped; another replica holds the lock", "job", job)
	}
	return nil
}

// tryAdvisoryXactLock begins a transaction on conn and tries the lock once.
// On success the open transaction holds the lock. Otherwise the transaction
// has been rolled back.
func tryAdvisoryXactLock(ctx context.Context, conn *sql.Conn, lockID int64) (*sql.Tx, bool, error) {
	// Not bound to ctx's cancellation: database/sql would roll the
	// transaction back and drop the lock while fn is still running.
	tx, err := conn.BeginTx(context.WithoutCancel(ctx), &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, false, fmt.Errorf("advisory lock: begin: %w", err)
	}

	var acquired bool
	if err = tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock($1)", lockID).Scan(&acquired); err != nil {
		_ = tx.Rollback()
		return nil, false, fmt.Errorf("advisory lock: try lock %d: %w", lockID, err)
	}
	if !acquired {
		if err = tx.Rollback(); err != nil {
			return nil, false, fmt.Errorf("advisory lock: end unacquired lock transaction: %w", err)
		}
		return nil, false, nil
	}

	// Close the query portal so the idle lock transaction does not pin a
	// snapshot (backend_xmin) for the whole run.
	if _, err = tx.ExecContext(ctx, "CLOSE ALL"); err != nil {
		_ = tx.Rollback()
		return nil, false, fmt.Errorf("advisory lock: close portals: %w", err)
	}
	return tx, true, nil
}

// releaseAdvisoryLock ends the lock transaction, which releases the lock, and
// returns the pinned connection to the pool. A failed rollback destroys the
// session so the pool cannot reuse a connection that might still hold the lock.
func releaseAdvisoryLock(ctx context.Context, conn *sql.Conn, tx *sql.Tx, lockID int64) {
	err := tx.Rollback()
	if err == nil || errors.Is(err, sql.ErrTxDone) {
		_ = conn.Close()
		return
	}

	util.Log(ctx).WithError(err).Error(
		"ending scheduler advisory lock failed; closing session",
		"lock_id", lockID,
	)
	discardLockedSession(ctx, conn)
	_ = conn.Close()
}

func discardLockedSession(ctx context.Context, conn *sql.Conn) {
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), advisoryLockDiscardTimeout)
	defer cancel()

	rawErr := conn.Raw(func(driverConn any) error {
		unbound, ok := driverConn.(dialectpg.UnboundConn)
		if !ok || unbound.UnboundPgxConn() == nil {
			util.Log(closeCtx).Error(
				"scheduler advisory lock session has an unknown driver connection",
				"driver_conn", fmt.Sprintf("%T", driverConn),
			)
			return driver.ErrBadConn
		}
		if closeErr := unbound.UnboundPgxConn().Close(closeCtx); closeErr != nil {
			util.Log(closeCtx).WithError(closeErr).Warn("closing scheduler advisory lock session")
		}
		return driver.ErrBadConn
	})
	if rawErr != nil && !errors.Is(rawErr, driver.ErrBadConn) {
		util.Log(closeCtx).WithError(rawErr).Warn("discarding scheduler advisory lock session")
	}
}
