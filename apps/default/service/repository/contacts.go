package repository

import (
	"context"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/datastore/pool"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/workerpool"
	"gorm.io/gorm"

	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/internal/outbox"
)

type contactRepository struct {
	datastore.BaseRepository[*models.Contact]
}

func NewContactRepository(ctx context.Context, dbPool pool.Pool, workMan workerpool.Manager) ContactRepository {
	repo := contactRepository{
		BaseRepository: datastore.NewBaseRepository[*models.Contact](
			ctx, dbPool, workMan, func() *models.Contact { return &models.Contact{} },
		),
	}
	return &repo
}

func (cr *contactRepository) GetVerificationByID(
	ctx context.Context,
	verificationID string,
) (*models.Verification, error) {
	verification := &models.Verification{}
	err := cr.Pool().DB(ctx, false).First(verification, "id = ?", verificationID).Error
	return verification, err
}

func (cr *contactRepository) VerificationSave(ctx context.Context, verification *models.Verification) error {
	return cr.Pool().DB(ctx, false).FirstOrCreate(verification).Error
}

func (cr *contactRepository) VerificationAttemptSave(ctx context.Context, attempt *models.VerificationAttempt) error {
	return cr.Pool().DB(ctx, false).Save(attempt).Error
}

func (cr *contactRepository) GetByProfileID(ctx context.Context, profileID string) ([]*models.Contact, error) {
	// Contacts are looked up cross-tenant (e.g. building profile API responses).
	unscopedCtx := security.SkipTenancyChecksOnClaims(ctx)
	contactList := make([]*models.Contact, 0)
	err := cr.Pool().DB(unscopedCtx, true).Where("profile_id = ?", profileID).Find(&contactList).Error
	return contactList, err
}

// GetByIDFromPrimary reads from the primary connection so a contact created
// moments earlier (e.g. linking it to a new profile during CreateProfile) is
// visible. The replica-backed BaseRepository.GetByID can miss it under
// replica lag / before the request transaction commits.
func (cr *contactRepository) GetByIDFromPrimary(ctx context.Context, id string) (*models.Contact, error) {
	unscopedCtx := security.SkipTenancyChecksOnClaims(ctx)
	contact := &models.Contact{}
	err := cr.Pool().DB(unscopedCtx, false).First(contact, "id = ?", id).Error
	return contact, err
}

// GetByIDs returns contacts for the given ids (any profile attachment state).
// Order is not guaranteed; missing ids are simply absent from the result.
func (cr *contactRepository) GetByIDs(ctx context.Context, ids []string) ([]*models.Contact, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	unscopedCtx := security.SkipTenancyChecksOnClaims(ctx)
	var list []*models.Contact
	err := cr.Pool().DB(unscopedCtx, true).Where("id IN ?", ids).Find(&list).Error
	return list, err
}

func (cr *contactRepository) GetByLookupToken(
	ctx context.Context,
	lookupTokenList ...[]byte,
) ([]*models.Contact, error) {
	// Contact lookups by token are cross-tenant (the same contact detail
	// should resolve regardless of the caller's tenant).
	unscopedCtx := security.SkipTenancyChecksOnClaims(ctx)
	var contactList []*models.Contact

	if err := cr.Pool().
		DB(unscopedCtx, true).
		Where(" look_up_token IN ?", lookupTokenList).
		Find(&contactList).
		Error; err != nil {
		return nil, err
	}

	return contactList, nil
}

// Errors DelinkKeepingOne reports.
var (
	ErrLastContact      = connect.NewError(connect.CodeFailedPrecondition, "a profile must keep at least one contact")
	ErrContactNotLinked = connect.NewError(connect.CodeNotFound, "contact not found")
	ErrProfileChanged   = connect.NewError(connect.CodeAborted, "the profile changed; try again")
)

func (cr *contactRepository) DelinkKeepingOne(ctx context.Context, contactID, profileID string) error {
	return cr.Pool().DB(ctx, false).Transaction(func(tx *gorm.DB) error {
		var versions []int64
		if err := tx.Table("profiles").Where("id = ? AND deleted_at IS NULL", profileID).
			Pluck("version", &versions).Error; err != nil {
			return err
		}
		if len(versions) != 1 {
			return ErrContactNotLinked
		}
		// Claim the profile: a concurrent removal on it claims the same
		// version and changes nothing.
		res := tx.Table("profiles").Where("id = ? AND version = ?", profileID, versions[0]).
			Updates(map[string]any{"version": gorm.Expr("version + 1"), "modified_at": time.Now().UTC()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrProfileChanged
		}
		var linked int64
		if err := tx.Table("contacts").Where("profile_id = ? AND deleted_at IS NULL", profileID).
			Count(&linked).Error; err != nil {
			return err
		}
		if linked <= 1 {
			return ErrLastContact
		}
		// Table, not Model: a zero model would get a generated id from its hooks.
		res = tx.Table("contacts").Where("id = ? AND profile_id = ? AND deleted_at IS NULL", contactID, profileID).
			Updates(map[string]any{"profile_id": "", "link_source": "", "modified_at": time.Now().UTC()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrContactNotLinked
		}
		return nil
	})
}

// LinkSourceBackfill counts the links BackfillLinkSources classified.
type LinkSourceBackfill struct {
	Verified int64
	Service  int64
	Legacy   int64
}

// VerificationTrustedSince is when a checked code became proof that a
// person controls the contact: before it, people could choose their own
// codes. It is when the permission policy that stopped that was certainly
// in force, not when its change merged.
//
//nolint:gochecknoglobals // fixed point in time
var VerificationTrustedSince = time.Date(2026, time.December, 18, 15, 33, 0, 0, time.UTC)

func (cr *contactRepository) BackfillLinkSources(
	ctx context.Context,
	signInServiceProfileID string,
) (LinkSourceBackfill, error) {
	var out LinkSourceBackfill
	db := cr.Pool().DB(security.SkipTenancyChecksOnClaims(ctx), false)
	linkedUnknown := "profile_id IS NOT NULL AND profile_id <> '' AND (link_source IS NULL OR link_source = '') " +
		"AND deleted_at IS NULL"

	// A contact whose code was checked since codes became proof: sign-up by
	// code, or a person's verified contact.
	res := db.Exec(`UPDATE contacts SET link_source = ?
WHERE `+linkedUnknown+` AND EXISTS (
  SELECT 1 FROM verifications v
  WHERE v.id = contacts.verification_id AND v.verified_at >= ?)`,
		models.ContactLinkedAfterVerification, VerificationTrustedSince)
	if res.Error != nil {
		return out, res.Error
	}
	out.Verified = res.RowsAffected

	// The contact an identity-provider sign-in created with its profile:
	// the sign-in service created the profile (created_by is stamped by the
	// server from the caller's token, never from the request), recorded a
	// provider in src, never changed src afterwards, and the profile holds
	// no other contact. Contact ids, and so their creation times, derive
	// from the contact, so the single contact is what identifies it.
	res = db.Exec(`UPDATE contacts SET link_source = ?
WHERE `+linkedUnknown+` AND ? <> '' AND EXISTS (
  SELECT 1 FROM profiles p
  WHERE p.id = contacts.profile_id
    AND p.created_by = ?
    AND coalesce(p.properties->>'src', '') NOT IN ('', 'direct')
    AND NOT EXISTS (SELECT 1 FROM property_entries pe WHERE pe.profile_id = p.id AND pe.key = 'src')
    AND (SELECT count(*) FROM contacts o WHERE o.profile_id = p.id AND o.deleted_at IS NULL) = 1)`,
		models.ContactLinkedByService, signInServiceProfileID, signInServiceProfileID)
	if res.Error != nil {
		return out, res.Error
	}
	out.Service = res.RowsAffected

	res = db.Table("contacts").Where(linkedUnknown).Update("link_source", models.ContactLinkedBeforeSources)
	if res.Error != nil {
		return out, res.Error
	}
	out.Legacy = res.RowsAffected
	return out, nil
}

// keepsLegacyLink reports, inside tx, whether the person who proves
// contactID keeps profileID: the contact is its only contact, or the profile
// was created with it. ErrContactNotLinked reports that contactID is not a
// legacy link of profileID.
func keepsLegacyLink(tx *gorm.DB, contactID, profileID string) (bool, error) {
	var legacy int64
	if err := tx.Table("contacts").
		Where("id = ? AND profile_id = ? AND link_source = ? AND deleted_at IS NULL",
			contactID, profileID, models.ContactLinkedBeforeSources).
		Count(&legacy).Error; err != nil {
		return false, err
	}
	if legacy != 1 {
		return false, ErrContactNotLinked
	}
	var linked int64
	if err := tx.Table("contacts").Where("profile_id = ? AND deleted_at IS NULL", profileID).
		Count(&linked).Error; err != nil {
		return false, err
	}
	if linked <= 1 {
		return true, nil
	}
	return createdWith(tx, contactID, profileID)
}

// CreationCodeBefore and CreationCodeAfter bound when the code of a
// profile's sign-up contact was checked, around the profile's creation.
const (
	CreationCodeBefore = 15 * time.Minute
	CreationCodeAfter  = 2 * time.Minute
)

// createdWith reports whether the profile was created with the contact: a
// code sent to the contact was checked just before the profile was created,
// as a sign-up by code does, and the code was issued before the profile
// existed. Only server-written times are used: the profile's created_at
// (from its random id) and the code's issued_at and verified_at. A
// contact's own created_at derives from its deterministic id and says
// nothing.
func createdWith(tx *gorm.DB, contactID, profileID string) (bool, error) {
	var profileCreated []time.Time
	if err := tx.Table("profiles").Where("id = ?", profileID).Pluck("created_at", &profileCreated).Error; err != nil {
		return false, err
	}
	if len(profileCreated) != 1 {
		return false, nil
	}
	at := profileCreated[0]
	var checked int64
	err := tx.Table("verifications").
		Where("contact_id = ? AND deleted_at IS NULL AND verified_at BETWEEN ? AND ?",
			contactID, at.Add(-CreationCodeBefore), at.Add(CreationCodeAfter)).
		// A code issued after the profile existed is no sign-up code.
		// Codes from before issue times were recorded have none.
		Where("issued_at IS NULL OR issued_at <= ?", at).
		Count(&checked).Error
	return checked > 0, err
}

func (cr *contactRepository) KeepsLegacyLink(ctx context.Context, contactID, profileID string) (bool, error) {
	return keepsLegacyLink(cr.Pool().DB(ctx, false), contactID, profileID)
}

func (cr *contactRepository) ReclaimLegacyLink(
	ctx context.Context,
	contactID, fromProfileID, toProfileID, verificationID string,
	fact *outbox.Event,
) error {
	return cr.Pool().DB(ctx, false).Transaction(func(tx *gorm.DB) error {
		var versions []int64
		if err := tx.Table("profiles").Where("id = ? AND deleted_at IS NULL", fromProfileID).
			Pluck("version", &versions).Error; err != nil {
			return err
		}
		if len(versions) != 1 {
			return ErrContactNotLinked
		}
		// Claim the profile the contact leaves, so a contact added or
		// removed concurrently cannot change the decision below.
		res := tx.Table("profiles").Where("id = ? AND version = ?", fromProfileID, versions[0]).
			Updates(map[string]any{"version": gorm.Expr("version + 1"), "modified_at": time.Now().UTC()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrProfileChanged
		}
		keep, err := keepsLegacyLink(tx, contactID, fromProfileID)
		if err != nil {
			return err
		}
		if keep != (toProfileID == fromProfileID) {
			return ErrProfileChanged
		}
		res = tx.Table("contacts").
			Where("id = ? AND profile_id = ? AND link_source = ? AND deleted_at IS NULL",
				contactID, fromProfileID, models.ContactLinkedBeforeSources).
			Updates(map[string]any{
				"profile_id":         toProfileID,
				"link_source":        models.ContactLinkedAfterVerification,
				"verification_id":    verificationID,
				"pending_profile_id": "",
				"pending_since":      nil,
				"modified_at":        time.Now().UTC(),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrContactNotLinked
		}
		return outbox.Enqueue(tx, fact)
	})
}

// unlinked matches a contact linked to no profile.
const unlinked = "(profile_id IS NULL OR profile_id = '') AND deleted_at IS NULL"

func (cr *contactRepository) SetPending(ctx context.Context, contactID, profileID string) (bool, error) {
	now := time.Now().UTC()
	// Only one person waits at a time: the same person again, or anyone
	// once the earlier wait is older than ContactPendingTakeover.
	res := cr.Pool().DB(ctx, false).Table("contacts").
		Where("id = ? AND "+unlinked, contactID).
		Where("pending_profile_id IS NULL OR pending_profile_id = '' OR pending_profile_id = ? "+
			"OR pending_since IS NULL OR pending_since < ?", profileID, now.Add(-models.ContactPendingTakeover)).
		Updates(map[string]any{
			"pending_profile_id": profileID,
			"pending_since":      now,
			"link_source":        models.ContactLinkPending,
			"modified_at":        now,
		})
	return res.RowsAffected == 1, res.Error
}

func (cr *contactRepository) LinkPending(ctx context.Context, contactID, profileID string) (bool, error) {
	if profileID == "" {
		return false, nil
	}
	res := cr.Pool().DB(ctx, false).Table("contacts").
		Where("id = ? AND pending_profile_id = ? AND "+unlinked, contactID, profileID).
		Updates(map[string]any{
			"profile_id":         profileID,
			"pending_profile_id": "",
			"link_source":        models.ContactLinkedAfterVerification,
			"modified_at":        time.Now().UTC(),
		})
	return res.RowsAffected == 1, res.Error
}

func (cr *contactRepository) ClearPending(ctx context.Context, contactID string) error {
	return cr.Pool().DB(ctx, false).Table("contacts").
		Where("id = ?", contactID).
		Updates(map[string]any{
			"pending_profile_id": "",
			"pending_since":      nil,
			"link_source": gorm.Expr(
				"CASE WHEN profile_id IS NULL OR profile_id = '' THEN '' ELSE link_source END",
			),
			"modified_at": time.Now().UTC(),
		}).Error
}

func (cr *contactRepository) DelinkFromProfile(ctx context.Context, id, profileID string) (*models.Contact, error) {
	contact, err := cr.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if profileID != contact.ProfileID {
		return nil, connect.NewError(connect.CodeInvalidArgument, "contact profile is invalid")
	}

	contact.ProfileID = ""
	contact.LinkSource = ""

	err = cr.Pool().DB(ctx, false).Save(contact).Error
	return contact, err
}
