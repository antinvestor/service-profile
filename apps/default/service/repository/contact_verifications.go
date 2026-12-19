package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/workerpool"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/antinvestor/service-profile/apps/default/service/models"
)

type verificationRepository struct {
	datastore.BaseRepository[*models.Verification]
}

func NewVerificationRepository(
	ctx context.Context,
	dbPool pool.Pool,
	workMan workerpool.Manager,
) VerificationRepository {
	repo := verificationRepository{
		BaseRepository: datastore.NewBaseRepository[*models.Verification](
			ctx, dbPool, workMan, func() *models.Verification { return &models.Verification{} },
		),
	}
	return &repo
}

func (vr *verificationRepository) GetByID(
	ctx context.Context,
	verificationID string,
) (*models.Verification, error) {
	verification := &models.Verification{}
	err := vr.Pool().DB(ctx, false).First(verification, "id = ?", verificationID).Error
	return verification, err
}

func (vr *verificationRepository) Save(ctx context.Context, verification *models.Verification) error {
	err := vr.Pool().DB(ctx, false).Create(verification).Error
	if err != nil {
		if !strings.Contains(err.Error(), "duplicate key value violates unique constraint") {
			return err
		}
	}
	return nil
}

func (vr *verificationRepository) GetAttempts(
	ctx context.Context,
	verificationID string,
) ([]*models.VerificationAttempt, error) {
	verificationAttemptList := make([]*models.VerificationAttempt, 0)
	err := vr.Pool().DB(ctx, true).
		Preload(clause.Associations).
		Where("verification_id = ?", verificationID).
		Find(&verificationAttemptList).
		Error
	return verificationAttemptList, err
}

func (vr *verificationRepository) SpendAttempt(ctx context.Context, verificationID string, limit int) (bool, error) {
	// Table, not Model: a zero model would get a generated id from its hooks.
	res := vr.Pool().DB(ctx, false).Table("verifications").
		Where("id = ? AND attempts < ? AND deleted_at IS NULL", verificationID, limit).
		Update("attempts", gorm.Expr("attempts + 1"))
	return res.RowsAffected == 1, res.Error
}

func (vr *verificationRepository) ExpireEarlier(ctx context.Context, contactID string, issuedAt time.Time) error {
	now := time.Now().UTC()
	return vr.Pool().DB(ctx, false).Table("verifications").
		Where("contact_id = ? AND expires_at > ? AND deleted_at IS NULL", contactID, now).
		Where("issued_at IS NULL OR issued_at < ?", issuedAt).
		Where("verified_at IS NULL OR verified_at < ?", time.Unix(0, 0).UTC()).
		Updates(map[string]any{"expires_at": now, "modified_at": now}).Error
}

func (vr *verificationRepository) MarkChecked(ctx context.Context, verificationID string) error {
	now := time.Now().UTC()
	return vr.Pool().DB(ctx, false).Table("verifications").
		Where("id = ? AND deleted_at IS NULL", verificationID).
		Where("verified_at IS NULL OR verified_at < ?", time.Unix(0, 0).UTC()).
		Updates(map[string]any{"verified_at": now, "modified_at": now}).Error
}

func (vr *verificationRepository) SpendOnReclaim(ctx context.Context, verificationID string) (bool, error) {
	now := time.Now().UTC()
	res := vr.Pool().DB(ctx, false).Table("verifications").
		Where("id = ? AND reclaimed_at IS NULL AND deleted_at IS NULL", verificationID).
		Updates(map[string]any{"reclaimed_at": now, "modified_at": now})
	return res.RowsAffected == 1, res.Error
}

// RequestLimit is one counter a code request must fit under.
type RequestLimit struct {
	Key       string
	Limit     int
	WindowEnd time.Time
}

func (vr *verificationRepository) TakeRequests(ctx context.Context, limits []RequestLimit) (bool, error) {
	counted := true
	err := vr.Pool().DB(ctx, false).Transaction(func(tx *gorm.DB) error {
		for _, l := range limits {
			ok, err := takeRequest(tx, l)
			if err != nil {
				return err
			}
			if !ok {
				counted = false
				return errRequestRefused
			}
		}
		return nil
	})
	if errors.Is(err, errRequestRefused) {
		return false, nil
	}
	return counted && err == nil, err
}

// errRequestRefused rolls back the counters of a refused request.
var errRequestRefused = errors.New("code request over a limit")

// takeRequest counts one request under l inside tx: a conditional increment
// of an existing window row, or the window's first row.
func takeRequest(tx *gorm.DB, l RequestLimit) (bool, error) {
	if l.Limit < 1 {
		return false, nil
	}
	id := requestCountID(l.Key)
	increment := func() (bool, error) {
		res := tx.Table("verification_request_counts").
			Where("id = ? AND count < ?", id, l.Limit).
			Updates(map[string]any{"count": gorm.Expr("count + 1"), "modified_at": time.Now().UTC()})
		return res.RowsAffected == 1, res.Error
	}
	ok, err := increment()
	if err != nil || ok {
		return ok, err
	}
	row := &models.VerificationRequestCount{Count: 1, WindowEnd: l.WindowEnd}
	row.ID = id
	res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row)
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 1 {
		return true, nil
	}
	// The row exists: another request created it, or it is full.
	return increment()
}

func (vr *verificationRepository) DeleteExpiredRequestCounts(ctx context.Context, before time.Time) (int64, error) {
	res := vr.Pool().DB(ctx, false).Exec("DELETE FROM verification_request_counts WHERE window_end < ?", before)
	return res.RowsAffected, res.Error
}

// requestCountID fits a request key in an id column.
func requestCountID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:40]
}

func (vr *verificationRepository) SaveAttempt(
	ctx context.Context,
	verificationAttempt *models.VerificationAttempt,
) error {
	err := vr.Pool().DB(ctx, false).Create(verificationAttempt).Error
	if err != nil {
		if !strings.Contains(err.Error(), "duplicate key value violates unique constraint") {
			return err
		}
	}
	return nil
}
