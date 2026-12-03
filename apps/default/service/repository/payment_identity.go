// Copyright 2023-2026 Ant Investor Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package repository

import (
	"context"
	"errors"

	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/security"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/antinvestor/service-profile/apps/default/service/models"
)

// paymentIdentityRepository stores payment name signals and reviews.
//
// Every row carries the tenancy of the profile it describes (set by the
// business layer), and only internal service callers reach this data, so
// reads and writes skip claim-derived tenancy and filter on the profile's
// tenant explicitly where they span profiles.
type paymentIdentityRepository struct {
	pool pool.Pool
}

// NewPaymentIdentityRepository returns the payment identity repository.
func NewPaymentIdentityRepository(dbPool pool.Pool) PaymentIdentityRepository {
	return &paymentIdentityRepository{pool: dbPool}
}

func (r *paymentIdentityRepository) db(ctx context.Context, readOnly bool) *gorm.DB {
	return r.pool.DB(security.SkipTenancyChecksOnClaims(ctx), readOnly)
}

func (r *paymentIdentityRepository) Signals(
	ctx context.Context,
	profileID string,
) ([]*models.PaymentNameSignal, error) {
	var signals []*models.PaymentNameSignal
	err := r.db(ctx, false).
		Where("profile_id = ?", profileID).
		Order("last_seen_at DESC, id DESC").
		Find(&signals).Error
	return signals, err
}

func (r *paymentIdentityRepository) UpsertSignal(ctx context.Context, signal *models.PaymentNameSignal) error {
	return r.db(ctx, false).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "profile_id"}, {Name: "name_key"}},
		// deleted_at is not part of the key: a pruned (hard-deleted) name
		// simply comes back as a new row.
		DoUpdates: clause.Assignments(map[string]any{
			"name":          gorm.Expr("EXCLUDED.name"),
			"provider":      gorm.Expr("EXCLUDED.provider"),
			"contact_id":    gorm.Expr("COALESCE(NULLIF(EXCLUDED.contact_id, ''), payment_name_signals.contact_id)"),
			"last_seen_at":  gorm.Expr("GREATEST(EXCLUDED.last_seen_at, payment_name_signals.last_seen_at)"),
			"count":         gorm.Expr("payment_name_signals.count + EXCLUDED.count"),
			"first_seen_at": gorm.Expr("LEAST(EXCLUDED.first_seen_at, payment_name_signals.first_seen_at)"),
			"modified_at":   gorm.Expr("EXCLUDED.modified_at"),
		}),
	}).Create(signal).Error
}

func (r *paymentIdentityRepository) PruneSignals(ctx context.Context, profileID string, keep int) error {
	// Hard delete: data minimisation means names past the retained few
	// are gone, not soft-deleted.
	return r.db(ctx, false).Unscoped().Exec(`DELETE FROM payment_name_signals
		WHERE profile_id = ? AND id NOT IN (
			SELECT id FROM payment_name_signals WHERE profile_id = ?
			ORDER BY last_seen_at DESC, id DESC LIMIT ?)`, profileID, profileID, keep).Error
}

func (r *paymentIdentityRepository) ProfilesWithContact(
	ctx context.Context,
	tenantID, contactID string,
) ([]string, error) {
	var ids []string
	err := r.db(ctx, true).Raw(`SELECT DISTINCT s.profile_id FROM payment_name_signals s
		JOIN profiles p ON p.id = s.profile_id AND p.deleted_at IS NULL
		WHERE s.tenant_id = ? AND s.contact_id = ? AND s.deleted_at IS NULL
		ORDER BY s.profile_id`, tenantID, contactID).Scan(&ids).Error
	return ids, err
}

func (r *paymentIdentityRepository) ProfilesWithName(
	ctx context.Context,
	tenantID, nameKey string,
) ([]string, error) {
	var ids []string
	err := r.db(ctx, true).Raw(`SELECT DISTINCT s.profile_id FROM payment_name_signals s
		JOIN profiles p ON p.id = s.profile_id AND p.deleted_at IS NULL
		WHERE s.tenant_id = ? AND s.name_key = ? AND s.deleted_at IS NULL
		ORDER BY s.profile_id`, tenantID, nameKey).Scan(&ids).Error
	return ids, err
}

func (r *paymentIdentityRepository) Review(
	ctx context.Context,
	profileID string,
) (*models.PaymentIdentityReview, error) {
	review := &models.PaymentIdentityReview{}
	err := r.db(ctx, false).Where("profile_id = ?", profileID).Take(review).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil //nolint:nilnil // absent review is not an error
	}
	if err != nil {
		return nil, err
	}
	return review, nil
}

func (r *paymentIdentityRepository) SaveReview(ctx context.Context, review *models.PaymentIdentityReview) error {
	if review.GetID() == "" {
		review.GenID(ctx)
		// Two observations for one profile can race to create its first
		// review: the later one updates the row the first created.
		return r.db(ctx, false).Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "profile_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"status", "reasons", "shared_contact_profiles", "shared_name_profiles",
				"evaluated_at", "modified_at",
			}),
		}).Create(review).Error
	}
	return r.db(ctx, false).Save(review).Error
}

func (r *paymentIdentityRepository) ListReviews(
	ctx context.Context,
	tenantID string,
	statuses []string,
	limit, offset int,
) ([]*models.PaymentIdentityReview, error) {
	var reviews []*models.PaymentIdentityReview
	q := r.db(ctx, true).Order("evaluated_at DESC, id DESC").Limit(limit).Offset(offset)
	if len(statuses) > 0 {
		q = q.Where("status IN ?", statuses)
	}
	if tenantID != "" {
		q = q.Where("tenant_id = ?", tenantID)
	}
	err := q.Find(&reviews).Error
	return reviews, err
}

func (r *paymentIdentityRepository) DeleteProfileData(ctx context.Context, profileID string) error {
	return r.db(ctx, false).Transaction(func(tx *gorm.DB) error {
		if err := tx.Unscoped().Where("profile_id = ?", profileID).
			Delete(&models.PaymentNameSignal{}).Error; err != nil {
			return err
		}
		return tx.Unscoped().Where("profile_id = ?", profileID).
			Delete(&models.PaymentIdentityReview{}).Error
	})
}
