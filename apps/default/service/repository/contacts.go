package repository

import (
	"context"
	"database/sql"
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

// ReclaimOutcome is what proving a legacy-linked contact does to its link.
type ReclaimOutcome int

const (
	// ReclaimNeedsSupport means nothing proves who the contact belongs to, so
	// it is left as it is for support to resolve.
	ReclaimNeedsSupport ReclaimOutcome = iota
	// ReclaimKeep means the profile was provably created with the contact; the
	// link is confirmed in place.
	ReclaimKeep
	// ReclaimMove means the profile was provably created with another contact,
	// so this one was added later; it moves to the person who proved it.
	ReclaimMove
)

// CreationCodeBefore bounds how long before a profile's creation the code
// of its sign-up contact was checked. CreatedAtPrecision allows for the
// profile's created_at, which comes from its id and keeps whole seconds
// only, so a code checked within that second still precedes it.
const (
	CreationCodeBefore = 15 * time.Minute
	CreatedAtPrecision = time.Second
)

// reclaimOutcome decides, inside tx, what proving contactID, a legacy link
// of profileID, does. It acts only on proof of the profile's sign-up
// contact (see creationContacts): the contact is it, or another contact
// is. A profile's having a single contact proves nothing, because a removed
// contact leaves no record of the profile it left. ErrContactNotLinked
// reports that contactID is not a legacy link of profileID.
func reclaimOutcome(tx *gorm.DB, contactID, profileID, signInService string) (ReclaimOutcome, error) {
	var legacy int64
	if err := tx.Table("contacts").
		Where("id = ? AND profile_id = ? AND link_source = ? AND deleted_at IS NULL",
			contactID, profileID, models.ContactLinkedBeforeSources).
		Count(&legacy).Error; err != nil {
		return ReclaimNeedsSupport, err
	}
	if legacy != 1 {
		return ReclaimNeedsSupport, ErrContactNotLinked
	}
	created, err := creationContacts(tx, profileID, signInService)
	if err != nil || len(created) != 1 {
		return ReclaimNeedsSupport, err
	}
	if created[0] == contactID {
		return ReclaimKeep, nil
	}
	return ReclaimMove, nil
}

// creationContacts lists the profile's linked contacts that provably
// created it at sign-up. That needs all of:
//   - the sign-in service created the profile (created_by is stamped by the
//     server from the caller's token) for a sign-up by code (src is
//     "direct"), and src was never changed afterwards. An identity-provider
//     sign-up checks no code, so a code checked near its creation proves
//     nothing about it;
//   - a code issued for the contact while it belonged to no profile (a
//     sign-up code: profile_id is empty) was checked in the CreationCodeBefore
//     before the profile was created, and issued before it. The check time
//     is that of the successful attempt CheckVerification recorded (its
//     created_at comes from the id generated during the check, whole
//     seconds), not when the attempt queue saved it; until the queue has
//     saved it, the verified_at CheckVerification set during the check;
//   - the sign-in service created no other profile between that check and
//     this profile: a sign-up creates its profile right after the check, so
//     a code another profile followed signed up that one.
//
// Only server-written values are used. A contact's own created_at derives
// from its deterministic id and says nothing.
func creationContacts(tx *gorm.DB, profileID, signInService string) ([]string, error) {
	if signInService == "" {
		return nil, nil
	}
	var profiles []struct {
		CreatedAt time.Time
	}
	if err := tx.Table("profiles").Select("created_at").
		Where("id = ? AND deleted_at IS NULL AND created_by = ?", profileID, signInService).
		Where("properties->>'src' = ?", models.ProfileSourceDirect).
		Where("NOT EXISTS (SELECT 1 FROM property_entries pe WHERE pe.profile_id = profiles.id AND pe.key = 'src')").
		Find(&profiles).Error; err != nil {
		return nil, err
	}
	if len(profiles) != 1 {
		return nil, nil
	}
	at := profiles[0].CreatedAt
	var ids []string
	err := tx.Table("contacts").
		Where("contacts.profile_id = ? AND contacts.deleted_at IS NULL", profileID).
		Where(`EXISTS (
  SELECT 1 FROM (
    SELECT v.id, v.issued_at, coalesce(
      (SELECT min(a.created_at) FROM verification_attempts a
       WHERE a.verification_id = v.id AND a.state = ? AND a.deleted_at IS NULL
         AND a.data = v.code
         AND a.created_at + interval '1 second' <= v.expires_at),
      v.verified_at) AS checked_at
    FROM verifications v
    WHERE v.contact_id = contacts.id AND v.deleted_at IS NULL
      AND coalesce(v.profile_id, '') = ''
      AND v.verified_at > ?) checked
  WHERE checked.checked_at >= ? AND checked.checked_at < ?
    AND (checked.issued_at IS NULL OR checked.issued_at < ?)
    AND NOT EXISTS (
      SELECT 1 FROM profiles o
      WHERE o.created_by = ? AND o.id <> ?
        AND o.created_at + interval '1 second' > checked.checked_at AND o.created_at < ?))`,
			models.VerificationAttemptSucceeded, time.Unix(0, 0),
			at.Add(-CreationCodeBefore), at.Add(CreatedAtPrecision), at.Add(CreatedAtPrecision),
			signInService, profileID, at).
		Order("contacts.id").
		Pluck("contacts.id", &ids).Error
	return ids, err
}

// ReclaimPreview counts legacy links by what proving each would do.
type ReclaimPreview struct {
	Keep, Move, NeedsSupport int
}

// ReclaimPreviewPageSize is how many legacy links PreviewReclaims reads in
// each of its short read-only transactions.
const ReclaimPreviewPageSize = 500

// PreviewReclaims decides the outcome of proving every legacy link, as
// ReclaimOutcome would, and counts them. It changes nothing; it sizes how
// many people support would hear from once legacy links stop signing in.
// Links are read in pages of pageSize by (profile_id, id), each page in its
// own short read-only transaction.
func (cr *contactRepository) PreviewReclaims(
	ctx context.Context,
	signInService string,
	pageSize int,
) (ReclaimPreview, error) {
	if pageSize <= 0 {
		pageSize = ReclaimPreviewPageSize
	}
	db := cr.Pool().DB(security.SkipTenancyChecksOnClaims(ctx), true)
	p := reclaimPreviewer{signInService: signInService}
	for {
		var read int
		err := db.Transaction(func(tx *gorm.DB) error {
			var err error
			read, err = p.page(tx, pageSize)
			return err
		}, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return p.counts, err
		}
		if read < pageSize {
			return p.counts, nil
		}
	}
}

// reclaimPreviewer counts legacy links page by page. The last profile's
// sign-up contacts carry over to the next page, where the same profile's
// links may continue.
type reclaimPreviewer struct {
	signInService       string
	counts              ReclaimPreview
	lastProfile, lastID string
	lastCreated         []string
}

// page counts the next page of legacy links and returns how many it read.
func (p *reclaimPreviewer) page(tx *gorm.DB, pageSize int) (int, error) {
	var links []struct {
		ID        string
		ProfileID string
	}
	q := tx.Table("contacts").Select("id, profile_id").
		Where("link_source = ? AND profile_id <> '' AND deleted_at IS NULL", models.ContactLinkedBeforeSources)
	if p.lastProfile != "" {
		q = q.Where("(profile_id, id) > (?, ?)", p.lastProfile, p.lastID)
	}
	if err := q.Order("profile_id, id").Limit(pageSize).Find(&links).Error; err != nil {
		return 0, err
	}
	for _, link := range links {
		if link.ProfileID != p.lastProfile {
			created, err := creationContacts(tx, link.ProfileID, p.signInService)
			if err != nil {
				return 0, err
			}
			p.lastProfile, p.lastCreated = link.ProfileID, created
		}
		p.lastID = link.ID
		switch {
		case len(p.lastCreated) != 1:
			p.counts.NeedsSupport++
		case p.lastCreated[0] == link.ID:
			p.counts.Keep++
		default:
			p.counts.Move++
		}
	}
	return len(links), nil
}

// ReclaimOutcome decides what proving contactID, a legacy link of
// profileID, does.
func (cr *contactRepository) ReclaimOutcome(
	ctx context.Context,
	contactID, profileID, signInService string,
) (ReclaimOutcome, error) {
	return reclaimOutcome(cr.Pool().DB(ctx, false), contactID, profileID, signInService)
}

func (cr *contactRepository) ReclaimLegacyLink(
	ctx context.Context,
	contactID, fromProfileID, toProfileID, verificationID, signInService string,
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
		outcome, err := reclaimOutcome(tx, contactID, fromProfileID, signInService)
		if err != nil {
			return err
		}
		want := ReclaimMove
		if toProfileID == fromProfileID {
			want = ReclaimKeep
		}
		if outcome != want {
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
