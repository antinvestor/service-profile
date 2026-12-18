package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/pitabwire/frame/v3/data"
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

func (vr *verificationRepository) TakeRequest(
	ctx context.Context,
	key string,
	limit int,
	windowEnd time.Time,
) (bool, error) {
	db := vr.Pool().DB(ctx, false)
	increment := func() (bool, error) {
		res := db.Table("verification_request_counts").
			Where("id = ? AND count < ?", requestCountID(key), limit).
			Updates(map[string]any{"count": gorm.Expr("count + 1"), "modified_at": time.Now().UTC()})
		return res.RowsAffected == 1, res.Error
	}
	counted, err := increment()
	if err != nil || counted {
		return counted, err
	}
	if limit < 1 {
		return false, nil
	}
	row := &models.VerificationRequestCount{Count: 1, WindowEnd: windowEnd}
	row.ID = requestCountID(key)
	createErr := db.Create(row).Error
	if createErr == nil {
		return true, nil
	}
	if !data.ErrorIsDuplicateKey(createErr) {
		return false, createErr
	}
	// Another request created the row first, or it is already full.
	return increment()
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
