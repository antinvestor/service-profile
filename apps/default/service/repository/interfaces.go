package repository

import (
	"context"
	"time"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/workerpool"
	"gorm.io/gorm"

	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/internal/outbox"
)

type ProfileRepository interface {
	datastore.BaseRepository[*models.Profile]
	Search(
		ctx context.Context,
		query *data.SearchQuery,
	) (workerpool.JobResultPipe[[]*models.Profile], error)

	// GetByHandle finds the profile holding a normalised handle, in any
	// tenant, as GetByID does.
	GetByHandle(ctx context.Context, handle string) (*models.Profile, error)
	// GetByExternalRef finds the profile holding external_ref in its
	// properties, in any tenant; nil when none does.
	GetByExternalRef(ctx context.Context, ref string) (*models.Profile, error)
	// HandleTaken reports whether any profile, deleted ones included, holds
	// the handle: a handle is never reused.
	HandleTaken(ctx context.Context, handle string) (bool, error)

	GetTypeByID(ctx context.Context, profileTypeID string) (*models.ProfileType, error)
	GetTypeByUID(
		ctx context.Context,
		profileType profilev1.ProfileType,
	) (*models.ProfileType, error)
	CreateWithFact(
		ctx context.Context,
		profile *models.Profile,
		fact func(*models.Profile) *outbox.Event,
	) error
	CreateWithAccount(
		ctx context.Context,
		profile *models.Profile,
		account *models.ProfileAccount,
		facts func(*models.Profile) []*outbox.Event,
	) error
	// CreatePlatformProfile persists a platform profile (a service account's
	// bot) and stages its facts in one transaction. The row has no tenant,
	// partition or access, like the bots SQL migrations seed: whoever asks
	// for it, it belongs to no tenant.
	CreatePlatformProfile(
		ctx context.Context,
		profile *models.Profile,
		facts func(*models.Profile) []*outbox.Event,
	) error
	// Merge folds merging into target in one transaction: inTx runs first
	// on that transaction (moving accounts) and returns the facts to stage;
	// then target's properties are saved and merging is deleted.
	Merge(
		ctx context.Context,
		target, merging *models.Profile,
		inTx func(tx *gorm.DB) ([]*outbox.Event, error),
	) error
}

type ContactRepository interface {
	datastore.BaseRepository[*models.Contact]
	GetByProfileID(ctx context.Context, profileID string) ([]*models.Contact, error)
	GetByLookupToken(ctx context.Context, lookUpToken ...[]byte) ([]*models.Contact, error)
	DelinkFromProfile(ctx context.Context, id, profileID string) (*models.Contact, error)

	// GetByIDFromPrimary reads from the primary connection for
	// read-your-writes (e.g. linking a just-created contact to a profile).
	GetByIDFromPrimary(ctx context.Context, id string) (*models.Contact, error)
	// GetByIDs loads contacts by id in one query (standalone or attached).
	GetByIDs(ctx context.Context, ids []string) ([]*models.Contact, error)
	// DelinkKeepingOne unlinks contactID from profileID unless it is the
	// profile's last contact. Concurrent removals on one profile cannot
	// both pass the check: each claims the profile's version.
	DelinkKeepingOne(ctx context.Context, contactID, profileID string) error
	// SetPending records profileID as the profile waiting for contactID,
	// only while the contact is linked to no profile. It reports whether
	// the contact was updated.
	SetPending(ctx context.Context, contactID, profileID string) (bool, error)
	// LinkPending links contactID to profileID when profileID is the
	// pending profile and the contact is linked to no profile. It reports
	// whether the contact was linked.
	LinkPending(ctx context.Context, contactID, profileID string) (bool, error)
	// ClearPending forgets the pending profile of contactID.
	ClearPending(ctx context.Context, contactID string) error
	// BackfillLinkSources records how existing links were made, where the
	// data shows it, and marks the rest legacy. Idempotent.
	// signInServiceProfileID is the sign-in service's profile, the only
	// creator whose provider profiles count as linked by a service.
	BackfillLinkSources(ctx context.Context, signInServiceProfileID string) (LinkSourceBackfill, error)
	// ReclaimOutcome decides what proving contactID, a legacy link of
	// profileID, does: keep it, move it, or leave it for support. Only
	// proof of the profile's sign-up contact decides; signInService is the
	// sign-in service's profile, the only creator whose sign-ups count.
	// ErrContactNotLinked reports that contactID is not a legacy link of
	// profileID.
	ReclaimOutcome(ctx context.Context, contactID, profileID, signInService string) (ReclaimOutcome, error)
	// PreviewReclaims counts, read-only, what proving each legacy link
	// would do today.
	PreviewReclaims(ctx context.Context, signInService string, pageSize int) (ReclaimPreview, error)
	// ReclaimLegacyLink links contactID, a legacy link of fromProfileID, as
	// proven by verificationID to toProfileID (equal to fromProfileID when
	// the link is confirmed in place) and stages fact, in one transaction
	// that claims fromProfileID and decides the outcome again.
	// ErrContactNotLinked or ErrProfileChanged report that the contact or
	// profile changed meanwhile.
	ReclaimLegacyLink(
		ctx context.Context,
		contactID, fromProfileID, toProfileID, verificationID, signInService string,
		fact *outbox.Event,
	) error
}

type VerificationRepository interface {
	datastore.BaseRepository[*models.Verification]

	GetAttempts(ctx context.Context, verificationID string) ([]*models.VerificationAttempt, error)
	// SpendAttempt counts one check against the verification while fewer
	// than limit have been counted. It reports whether this check was
	// counted; once the limit is reached no check is.
	SpendAttempt(ctx context.Context, verificationID string, limit int) (bool, error)
	SaveAttempt(ctx context.Context, verificationAttempt *models.VerificationAttempt) error
	// ExpireEarlier ends every unverified, unexpired verification of
	// contactID issued before issuedAt: a new code replaces the earlier ones.
	ExpireEarlier(ctx context.Context, contactID string, issuedAt time.Time) error
	// TakeRequests counts one code request under every limit, or under none:
	// a request over any limit leaves every counter as it was. It reports
	// whether the request was counted.
	TakeRequests(ctx context.Context, limits []RequestLimit) (bool, error)
	// DeleteExpiredRequestCounts removes request counters whose window
	// ended before the given time.
	DeleteExpiredRequestCounts(ctx context.Context, before time.Time) (int64, error)
	// MarkChecked records that the verification's code was checked
	// successfully, unless it already was.
	MarkChecked(ctx context.Context, verificationID string) error
	// SpendOnReclaim marks the verification spent on a reclaim. It reports
	// false when it was already spent.
	SpendOnReclaim(ctx context.Context, verificationID string) (bool, error)
}

type RosterRepository interface {
	datastore.BaseRepository[*models.Roster]
	GetByContactAndProfileID(
		ctx context.Context,
		profileID, contactID string,
	) (*models.Roster, error)
	GetByContactIDsAndProfileID(
		ctx context.Context,
		contactIDs []string,
		profileID string,
	) ([]*models.Roster, error)
	GetByContactAndProfileIDAndName(
		ctx context.Context,
		profileID, contactID, name string,
	) (*models.Roster, error)
	GetByContactIDsAndProfileIDAndName(
		ctx context.Context,
		contactIDs []string,
		profileID, name string,
	) ([]*models.Roster, error)
	Search(
		ctx context.Context,
		query *data.SearchQuery,
	) (workerpool.JobResultPipe[[]*models.Roster], error)
}

type AddressRepository interface {
	datastore.BaseRepository[*models.Address]
	GetByNameAdminUnitAndCountry(
		ctx context.Context,
		name string,
		adminUnit string,
		countryID string,
	) (*models.Address, error)

	GetByProfileID(ctx context.Context, profileID string) ([]*models.ProfileAddress, error)
	SaveLink(ctx context.Context, profileAddress *models.ProfileAddress) error
	DeleteLink(ctx context.Context, id string) error

	CountryGetByISO3(ctx context.Context, countryISO3 string) (*models.Country, error)
	CountryGetByISO2(ctx context.Context, iso2 string) (*models.Country, error)
	CountryGetByAny(ctx context.Context, c string) (*models.Country, error)
	CountryGetByName(ctx context.Context, name string) (*models.Country, error)
}

type PropertyEntryRepository interface {
	datastore.BaseRepository[*models.PropertyEntry]
	AppendEntries(ctx context.Context, entries []*models.PropertyEntry) error
	LatestGlobalByProfile(ctx context.Context, profileID string) ([]*models.PropertyEntry, error)
	LatestScopedByProfileAndPartition(
		ctx context.Context,
		profileID, partitionID string,
	) ([]*models.PropertyEntry, error)
	HistoryByKey(
		ctx context.Context,
		profileID, key, callerTenantID string,
	) ([]*models.PropertyEntry, error)
}

type RelationshipRepository interface {
	datastore.BaseRepository[*models.Relationship]
	List(ctx context.Context,
		peerName string, peerID string,
		inverseRelation bool, relatedChildrenIDs []string,
		lastRelationshipID string, count int,
	) ([]*models.Relationship, error)

	RelationshipType(
		ctx context.Context,
		relationshipType profilev1.RelationshipType,
	) (*models.RelationshipType, error)
	RelationshipTypeByID(
		ctx context.Context,
		relationshipTypeID string,
	) (*models.RelationshipType, error)
}

type ProfileAccountRepository interface {
	datastore.BaseRepository[*models.ProfileAccount]
	ListByProfileID(ctx context.Context, profileID string) ([]*models.ProfileAccount, error)
	ListByAddresses(ctx context.Context, addresses [][]byte) ([]*models.ProfileAccount, error)
	CreateWithFact(
		ctx context.Context,
		account *models.ProfileAccount,
		fact func(*models.ProfileAccount) *outbox.Event,
	) (bool, error)
	// MoveToProfile runs on the caller's transaction and never commits.
	MoveToProfile(tx *gorm.DB, from, to *models.Profile) ([]*models.ProfileAccount, error)
	PersonProfilesWithoutAccount(
		ctx context.Context,
		profileTypeID, family string,
		accountVersion uint32,
		afterID string,
		limit int,
	) ([]*models.Profile, error)
}

// PaymentIdentityRepository stores payment name signals and the review
// outcome per profile. Internal service callers only.
type PaymentIdentityRepository interface {
	// Signals returns a profile's retained payment names, newest first.
	Signals(ctx context.Context, profileID string) ([]*models.PaymentNameSignal, error)
	// UpsertSignal records a name for a profile, adding signal.Count to an
	// existing row's count.
	UpsertSignal(ctx context.Context, signal *models.PaymentNameSignal) error
	// PruneSignals hard-deletes all but the keep most recent names.
	PruneSignals(ctx context.Context, profileID string, keep int) error
	// ProfilesWithContact lists profiles (in tenantID) paid for from contactID.
	ProfilesWithContact(ctx context.Context, tenantID, contactID string) ([]string, error)
	// ProfilesWithName lists profiles (in tenantID) paid for under nameKey.
	ProfilesWithName(ctx context.Context, tenantID, nameKey string) ([]string, error)
	// Review returns the profile's review, or nil when there is none.
	Review(ctx context.Context, profileID string) (*models.PaymentIdentityReview, error)
	SaveReview(ctx context.Context, review *models.PaymentIdentityReview) error
	// ListReviews lists reviews with one of statuses (all when empty),
	// most recently evaluated first.
	// tenantID, when set, restricts the list to that tenant.
	ListReviews(
		ctx context.Context,
		tenantID string,
		statuses []string,
		limit, offset int,
	) ([]*models.PaymentIdentityReview, error)
	// DeleteProfileData hard-deletes a profile's names and review.
	DeleteProfileData(ctx context.Context, profileID string) error
}
