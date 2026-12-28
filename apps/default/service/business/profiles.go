package business

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"time"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/data"
	frevents "github.com/pitabwire/frame/v3/events"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/workerpool"
	"github.com/pitabwire/util"
	"gorm.io/gorm"

	"github.com/antinvestor/service-profile/apps/default/config"
	"github.com/antinvestor/service-profile/apps/default/service/events"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
	"github.com/antinvestor/service-profile/internal/outbox"
)

// ErrContactNotFound is returned when a contact lookup finds no matching contact.
var ErrContactNotFound = errors.New("contact not found")

type ProfileBusiness interface {
	GetByID(ctx context.Context, profileID string) (*profilev1.ProfileObject, error)
	GetByIDAndPartition(
		ctx context.Context,
		profileID, partitionID string,
	) (*profilev1.ProfileObject, error)
	GetByContact(ctx context.Context, detail string) (*profilev1.ProfileObject, error)
	// GetByHandle finds a profile by its handle, typed with or without "@".
	GetByHandle(ctx context.Context, handle string) (*profilev1.ProfileObject, error)

	SearchProfile(
		ctx context.Context,
		request *profilev1.SearchRequest,
	) (workerpool.JobResultPipe[[]*models.Profile], error)

	CreateProfile(
		ctx context.Context,
		request *profilev1.CreateRequest,
	) (*profilev1.ProfileObject, error)

	// EnsureBotProfile returns the bot profile a service account acts as,
	// creating it under id when missing; created reports whether it did.
	EnsureBotProfile(
		ctx context.Context,
		id, clientID, name string,
	) (profile *profilev1.ProfileObject, created bool, err error)

	UpdateProfile(
		ctx context.Context,
		request *profilev1.UpdateRequest,
	) (*profilev1.ProfileObject, error)
	UpdateProfileProperties(
		ctx context.Context,
		profileID string,
		properties data.JSONMap,
		scoped bool,
	) (*profilev1.ProfileObject, error)

	GetPropertyHistory(
		ctx context.Context,
		profileID, key, callerTenantID string,
	) ([]*models.PropertyEntry, error)

	MergeProfile(
		ctx context.Context,
		request *profilev1.MergeRequest,
	) (*profilev1.ProfileObject, error)

	AddAddress(
		ctx context.Context,
		address *profilev1.AddAddressRequest,
	) (*profilev1.ProfileObject, error)

	AddContact(
		ctx context.Context,
		contact *profilev1.AddContactRequest,
	) (*profilev1.ProfileObject, string, error)

	// GetContacts resolves one or many contact ids (standalone or attached).
	GetContacts(
		ctx context.Context,
		ids []string,
	) (found []*profilev1.ContactObject, missing []string, err error)

	// RemoveContact unlinks contactID from profileID. A profile keeps at
	// least one contact, so it can still be signed in to.
	RemoveContact(
		ctx context.Context,
		profileID, contactID string,
	) (*profilev1.ProfileObject, error)

	GetContactByID(ctx context.Context, contactID string) (*profilev1.ContactObject, error)

	VerifyContact(
		ctx context.Context,
		contactID string,
		verificationID, code string,
		expiryDuration time.Duration,
	) (string, error)
	CheckVerification(
		ctx context.Context,
		verificationID string,
		code, ipAddress string,
	) (int, bool, error)
	// ReclaimContact gives a contact whose link was never proven to the
	// person who has just checked a code a platform service sent to it.
	ReclaimContact(
		ctx context.Context,
		contactID, verificationID string,
		properties data.JSONMap,
	) (*profilev1.ProfileObject, error)
	ToAPI(ctx context.Context, profile *models.Profile) (*profilev1.ProfileObject, error)

	// ListPaymentIdentityReviews lists profiles by payment-name review
	// status ("review", "cleared", "all"), each carrying the computed
	// payment_identity property. Callers must be internal services.
	// tenantID ("" for all) narrows the list; offset is a row offset, as
	// SearchRequest.page is for profile search.
	ListPaymentIdentityReviews(
		ctx context.Context,
		tenantID, filter string,
		count, offset int,
	) ([]*profilev1.ProfileObject, error)
}

func NewProfileBusiness(_ context.Context, cfg *config.ProfileConfig, dek *config.DEK,
	eventsMan frevents.Manager,
	contactBusiness ContactBusiness, addressBusiness AddressBusiness,
	profileRepo repository.ProfileRepository,
	propertyEntryRepo repository.PropertyEntryRepository,
	accountBusiness AccountBusiness,
	opts ...ProfileBusinessOption) ProfileBusiness {
	pb := &profileBusiness{
		cfg:               cfg,
		accountBusiness:   accountBusiness,
		dek:               dek,
		contactBusiness:   contactBusiness,
		addressBusiness:   addressBusiness,
		profileRepo:       profileRepo,
		propertyEntryRepo: propertyEntryRepo,
		eventsMan:         eventsMan,
	}
	for _, opt := range opts {
		opt(pb)
	}
	return pb
}

// ProfileBusinessOption configures optional collaborators.
type ProfileBusinessOption func(*profileBusiness)

// WithPaymentIdentity enables the reserved payment-name properties.
func WithPaymentIdentity(pi PaymentIdentityBusiness) ProfileBusinessOption {
	return func(pb *profileBusiness) { pb.paymentIdentity = pi }
}

type profileBusiness struct {
	cfg             *config.ProfileConfig
	dek             *config.DEK
	contactBusiness ContactBusiness
	addressBusiness AddressBusiness
	accountBusiness AccountBusiness

	profileRepo       repository.ProfileRepository
	propertyEntryRepo repository.PropertyEntryRepository

	eventsMan frevents.Manager

	paymentIdentity PaymentIdentityBusiness
}

func (pb *profileBusiness) ToAPI(ctx context.Context,
	p *models.Profile) (*profilev1.ProfileObject, error) {
	profileObject := profilev1.ProfileObject{}
	profileObject.Id = p.ID
	profileObject.Handle = p.Handle

	profileObject.Type = models.ProfileTypeIDToEnum(p.ProfileType.UID)
	profileObject.Properties = p.Properties.ToProtoStruct()

	var contactObjects []*profilev1.ContactObject
	contactList, err := pb.contactBusiness.GetByProfile(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	for _, c := range contactList {
		// The profile's own contacts carry their verified flag: products
		// rank payment and notification contacts by it.
		contactObj, toAPIErr := c.ToAPI(pb.dek, false)
		if toAPIErr != nil {
			return nil, toAPIErr
		}
		contactObjects = append(contactObjects, contactObj)
	}
	profileObject.Contacts = contactObjects

	var addressObjects []*profilev1.AddressObject
	addressList, err := pb.addressBusiness.GetByProfile(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	for _, a := range addressList {
		address := pb.addressBusiness.ToAPI(a.Address)
		addressObjects = append(addressObjects, address)
	}
	profileObject.Addresses = addressObjects

	if pb.accountBusiness.Visible(ctx, p.ID) {
		accountList, listErr := pb.accountBusiness.ListByProfile(ctx, p.ID)
		if listErr != nil {
			return nil, listErr
		}
		profileObject.Accounts = AccountsToAPI(accountList)
	}

	return &profileObject, nil
}

func (pb *profileBusiness) GetByContact(
	ctx context.Context,
	contactData string) (*profilev1.ProfileObject, error) {
	var err error
	var contact *models.Contact

	_, contactTypeErr := ContactTypeFromDetail(ctx, contactData)
	if contactTypeErr == nil {
		contactList, detailErr := pb.contactBusiness.GetByDetail(ctx, contactData)
		if detailErr != nil {
			return nil, detailErr
		}

		if len(contactList) == 0 {
			return nil, connect.NewError(connect.CodeNotFound, ErrContactNotFound.Error()).WithCause(ErrContactNotFound)
		}
		contact = contactList[0]
	} else {
		contact, err = pb.contactBusiness.GetByID(ctx, contactData)
		if err != nil {
			return nil, err
		}
	}

	if contact.ProfileID == "" {
		profileObject := profilev1.ProfileObject{}

		profileObject.Type = profilev1.ProfileType_PERSON
		props := data.JSONMap{}
		profileObject.Properties = props.ToProtoStruct()
		contactObj, toAPIErr := contact.ToAPI(pb.dek, true)
		if toAPIErr != nil {
			return nil, toAPIErr
		}
		profileObject.Contacts = []*profilev1.ContactObject{contactObj}
		profileObject.Addresses = []*profilev1.AddressObject{}

		return &profileObject, nil
	}

	return pb.GetByID(ctx, contact.ProfileID)
}

func (pb *profileBusiness) GetByID(
	ctx context.Context,
	profileID string) (*profilev1.ProfileObject, error) {
	profile, err := pb.profileRepo.GetByID(ctx, profileID)
	if err != nil {
		return nil, err
	}

	return pb.ToAPI(ctx, profile)
}

func (pb *profileBusiness) GetByHandle(
	ctx context.Context,
	handle string) (*profilev1.ProfileObject, error) {
	normalized, err := NormalizeHandle(handle)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "handle is not valid")
	}
	profile, err := pb.profileRepo.GetByHandle(ctx, normalized)
	if err != nil {
		return nil, data.ErrorConvertToAPI(err)
	}
	return pb.ToAPI(ctx, profile)
}

func (pb *profileBusiness) SearchProfile(ctx context.Context,
	request *profilev1.SearchRequest) (workerpool.JobResultPipe[[]*models.Profile], error) {
	// "@prefix" autocompletes handles. Normalisation leaves only [a-z0-9.],
	// so the prefix needs no LIKE escaping.
	if prefix, isHandle := strings.CutPrefix(strings.TrimSpace(request.GetQuery()), "@"); isHandle {
		prefix = strings.ToLower(prefix)
		if prefix != "" && !handlePattern.MatchString(strings.TrimSuffix(prefix, ".")) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "handle search is not valid")
		}
		handleQuery := data.NewSearchQuery(
			data.WithSearchLimit(int(request.GetCount())),
			data.WithSearchOffset(int(request.GetPage())),
			data.WithSearchFiltersAndByValue(map[string]any{"handle LIKE ?": prefix + "%"}))
		return pb.profileRepo.Search(ctx, handleQuery)
	}

	query := data.NewSearchQuery(
		data.WithSearchLimit(int(request.GetCount())),
		data.WithSearchOffset(int(request.GetPage())),
		data.WithSearchFiltersOrByValue(map[string]any{
			"searchable @@ websearch_to_tsquery( 'english', ?) ": request.GetQuery(),
		}))

	result, err := pb.profileRepo.Search(ctx, query)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (pb *profileBusiness) MergeProfile(ctx context.Context,
	request *profilev1.MergeRequest) (*profilev1.ProfileObject, error) {
	if request.GetId() == request.GetMergeid() {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a profile cannot be merged into itself")
	}
	target, err := pb.profileRepo.GetByID(ctx, request.GetId())
	if err != nil {
		return nil, err
	}

	merging, err := pb.profileRepo.GetByID(ctx, request.GetMergeid())
	if err != nil {
		return nil, err
	}

	if err = checkMergeTenancy(ctx, target, merging); err != nil {
		return nil, err
	}

	for key, value := range merging.Properties {
		if value == nil || target.Properties[key] == value {
			continue
		}
		target.Properties[key] = value
	}

	// One transaction: the merged profile's accounts move to the survivor
	// as secondary accounts, the survivor's properties are saved, the merged
	// profile is deleted and profile.accounts_merged is staged. A failure at
	// any point leaves every row as it was.
	err = pb.profileRepo.Merge(ctx, target, merging, func(tx *gorm.DB) ([]*outbox.Event, error) {
		moved, moveErr := pb.accountBusiness.MoveOnMerge(tx, target, merging)
		if moveErr != nil {
			return nil, moveErr
		}
		if len(moved) == 0 {
			return nil, nil
		}
		return []*outbox.Event{AccountsMergedFact(ctx, target.GetID(), merging.GetID(), moved)}, nil
	})
	if err != nil {
		return nil, data.ErrorConvertToAPI(err)
	}

	// Payer names follow the person to the surviving profile. Best effort:
	// the merge itself has committed.
	if pb.paymentIdentity != nil {
		if moveErr := pb.paymentIdentity.MoveOnMerge(ctx, target, merging.GetID()); moveErr != nil {
			util.Log(ctx).WithError(moveErr).WithField("profile_id", target.GetID()).
				Warn("could not move payment names to the surviving profile")
		}
	}

	return pb.ToAPI(ctx, target)
}

// checkMergeTenancy allows a merge only between two profiles of the same
// tenant and partition, and, for an authenticated caller, only inside the
// caller's own tenant and partition (where profile_merge was granted). A
// profile in another tenancy is reported as not found.
func checkMergeTenancy(ctx context.Context, target, merging *models.Profile) error {
	if claims := security.ClaimsFromContext(ctx); claims != nil && claims.GetTenantID() != "" {
		for _, p := range []*models.Profile{target, merging} {
			if p.TenantID != claims.GetTenantID() || p.PartitionID != claims.GetPartitionID() {
				return connect.NewError(connect.CodeNotFound, "profile not found")
			}
		}
	}
	if target.TenantID != merging.TenantID || target.PartitionID != merging.PartitionID {
		return connect.NewError(connect.CodeFailedPrecondition,
			"profiles in different tenants or partitions cannot be merged")
	}
	return nil
}

func (pb *profileBusiness) UpdateProfile(
	ctx context.Context,
	request *profilev1.UpdateRequest) (*profilev1.ProfileObject, error) {
	requestProperties := data.JSONMap{}
	requestProperties = requestProperties.FromProtoStruct(request.GetProperties())
	return pb.UpdateProfileProperties(ctx, request.GetId(), requestProperties, request.GetScoped())
}

func (pb *profileBusiness) UpdateProfileProperties(
	ctx context.Context,
	profileID string, properties data.JSONMap, scoped bool) (*profilev1.ProfileObject, error) {
	profile, err := pb.profileRepo.GetByID(ctx, profileID)
	if err != nil {
		return nil, err
	}

	properties, cmds, err := pb.splitReservedProperties(ctx, properties, scoped)
	if err != nil {
		return nil, err
	}
	if err = pb.validateProperties(ctx, properties); err != nil {
		return nil, err
	}
	if err = rejectExternalRefChange(profile, properties); err != nil {
		return nil, err
	}
	if models.ProfileTypeIDToEnum(profile.ProfileType.UID) == profilev1.ProfileType_INSTITUTION {
		if err = pb.validateInstitutionProperties(ctx, properties); err != nil {
			return nil, err
		}
	}
	if !cmds.empty() {
		if err = pb.applyReservedCommands(ctx, profile, cmds); err != nil {
			return nil, err
		}
		if len(properties) == 0 {
			// Only reserved commands: nothing to write to the ledger.
			return pb.ToAPI(ctx, profile)
		}
	}

	// Append property entries to the ledger
	var entries []*models.PropertyEntry
	for key, value := range properties {
		entry := &models.PropertyEntry{
			ProfileID: profile.GetID(),
			Key:       key,
			Value:     fmt.Sprintf("%v", value),
			Scoped:    scoped,
		}
		entries = append(entries, entry)
	}

	if len(entries) > 0 {
		if appendErr := pb.propertyEntryRepo.AppendEntries(ctx, entries); appendErr != nil {
			return nil, data.ErrorConvertToAPI(appendErr)
		}
	}

	// For global properties, rebuild the JSONB cache from latest entries
	if !scoped {
		if err = pb.rebuildGlobalProperties(ctx, profile); err != nil {
			return nil, err
		}
		pb.reevaluateNameChange(ctx, profile, properties)
	}

	return pb.ToAPI(ctx, profile)
}

// rejectExternalRefChange enforces that external_ref is the caller's
// idempotency key from creation and never changes. A patch repeating the
// stored value is dropped (no ledger churn); any other value is refused.
func rejectExternalRefChange(profile *models.Profile, properties data.JSONMap) error {
	raw, ok := properties[PropertyExternalRef]
	if !ok {
		return nil
	}
	current, _ := profile.Properties[PropertyExternalRef].(string)
	next, _ := raw.(string)
	if strings.TrimSpace(next) != strings.TrimSpace(current) {
		return connect.NewError(connect.CodeInvalidArgument, "external_ref cannot be changed")
	}
	delete(properties, PropertyExternalRef)
	return nil
}

// rebuildGlobalProperties refreshes the profile's JSONB properties cache:
// the values the profile was created with, overlaid by the latest global
// ledger entries. The ledger records changes after creation (it is the
// history BackfillLinkSources and Reclaim read), so properties set at
// creation and never changed stay in the cache.
func (pb *profileBusiness) rebuildGlobalProperties(ctx context.Context, profile *models.Profile) error {
	latestEntries, err := pb.propertyEntryRepo.LatestGlobalByProfile(ctx, profile.GetID())
	if err != nil {
		return data.ErrorConvertToAPI(err)
	}

	newProps := data.JSONMap{}
	for k, v := range profile.Properties {
		newProps[k] = v
	}
	for _, e := range latestEntries {
		newProps[e.Key] = e.Value
	}
	profile.Properties = newProps

	affected, err := pb.profileRepo.Update(ctx, profile, "properties")
	if err != nil {
		return data.ErrorConvertToAPI(err)
	}
	// Row-level tenancy hides rows instead of failing: an update that
	// reached no row must not be reported as applied.
	if affected == 0 {
		return data.ErrorConvertToAPI(gorm.ErrRecordNotFound)
	}
	return nil
}

// reevaluateNameChange compares a new profile name with the names payments
// were made under. Best effort: the update itself has succeeded.
func (pb *profileBusiness) reevaluateNameChange(ctx context.Context, profile *models.Profile, patch data.JSONMap) {
	if pb.paymentIdentity == nil || !touchesProfileName(patch) {
		return
	}
	if err := pb.paymentIdentity.Reevaluate(ctx, profile); err != nil {
		util.Log(ctx).WithError(err).WithField("profile_id", profile.GetID()).
			Warn("could not re-evaluate payment names after a name change")
	}
}

func (pb *profileBusiness) GetByIDAndPartition(
	ctx context.Context,
	profileID, partitionID string) (*profilev1.ProfileObject, error) {
	profileObj, err := pb.GetByID(ctx, profileID)
	if err != nil {
		return nil, err
	}

	scopedEntries, scopedErr := pb.propertyEntryRepo.LatestScopedByProfileAndPartition(
		ctx,
		profileID,
		partitionID,
	)
	if scopedErr != nil {
		return nil, data.ErrorConvertToAPI(scopedErr)
	}

	if len(scopedEntries) > 0 {
		merged := profileObj.GetProperties().AsMap()
		for _, e := range scopedEntries {
			merged[e.Key] = e.Value
		}
		mergedMap := data.JSONMap(merged)
		profileObj.Properties = mergedMap.ToProtoStruct()
	}

	return profileObj, nil
}

func (pb *profileBusiness) GetPropertyHistory(
	ctx context.Context,
	profileID, key, callerTenantID string,
) ([]*models.PropertyEntry, error) {
	return pb.propertyEntryRepo.HistoryByKey(ctx, profileID, key, callerTenantID)
}

// lookupContactByDetail attempts to find a contact by detail or ID.
// Returns the contact if found, nil if not found, or an error if lookup fails.
func (pb *profileBusiness) lookupContactByDetail(
	ctx context.Context,
	contactDetail string,
) (*models.Contact, error) {
	_, contactTypeErr := ContactTypeFromDetail(ctx, contactDetail)
	if contactTypeErr != nil {
		// Not a valid contact format, try lookup by ID
		contact, err := pb.contactBusiness.GetByID(ctx, contactDetail)
		if err != nil {
			if frame.ErrorIsNotFound(err) {
				return nil, ErrContactNotFound
			}
			return nil, err
		}
		return contact, nil
	}

	// Valid contact format, lookup by detail
	contactList, detailErr := pb.contactBusiness.GetByDetail(ctx, contactDetail)
	if detailErr != nil && !frame.ErrorIsNotFound(detailErr) {
		return nil, detailErr
	}

	if len(contactList) != 0 {
		return contactList[0], nil
	}

	return nil, ErrContactNotFound
}

func (pb *profileBusiness) CreateProfile(
	ctx context.Context,
	request *profilev1.CreateRequest) (*profilev1.ProfileObject, error) {
	p, contactDetail, contactlessAllowed, err := pb.newProfileFromRequest(ctx, request)
	if err != nil {
		return nil, err
	}

	// A caller-supplied external_ref makes creation idempotent: retrying
	// after a lost response returns the profile created the first time.
	externalRef, _ := p.Properties[PropertyExternalRef].(string)
	existing, err := pb.existingExternalRefProfile(ctx, externalRef, request.GetType())
	if err != nil || existing != nil {
		return existing, err
	}

	// Look up an existing contact by email/phone or by contact id (sign-in
	// creates a profile from an unlinked contact id). A platform service
	// creating an institution may pass a non-address reference instead; it
	// is not an address to attach, so the company profile has no contact.
	contact, linked, err := pb.resolveCreateContact(ctx, contactDetail)
	if err != nil {
		return nil, err
	}
	if linked != nil {
		return linked, nil
	}
	contactless, err := pb.resolveContactless(ctx, contactDetail, contact, contactlessAllowed)
	if err != nil {
		return nil, err
	}

	account, err := pb.createProfileRow(ctx, p, request.GetType())
	if err != nil {
		winner, winnerErr := pb.externalRefConflictWinner(ctx, err, externalRef, request.GetType())
		if winnerErr != nil || winner != nil {
			return winner, winnerErr
		}
		return nil, err
	}

	if !contactless {
		contact, err = pb.ensureCreatedContact(ctx, p, contact, contactDetail)
		if err != nil {
			return nil, err
		}
	}

	if account != nil && !pb.accountBusiness.Visible(ctx, p.GetID()) {
		account = nil
	}
	return pb.profileFromCreated(p, contact, account)
}

// newProfileFromRequest builds and validates the profile row for a Create
// request. Institution (company) profiles are created by platform services
// and need no contact of their own. The CreateRequest.contact field is
// required by the wire contract (min length 3), so a platform service
// creating a company may send a non-contact reference there (or leave it
// empty on direct internal calls). A person or bot still needs a real
// contact.
func (pb *profileBusiness) newProfileFromRequest(
	ctx context.Context, request *profilev1.CreateRequest,
) (*models.Profile, string, bool, error) {
	contactDetail := strings.TrimSpace(request.GetContact())
	isInstitution := request.GetType() == profilev1.ProfileType_INSTITUTION
	contactlessAllowed := isInstitution && (IsPlatformService(ctx) || security.ClaimsFromContext(ctx) == nil)
	if contactDetail == "" && !contactlessAllowed {
		return nil, "", false, connect.NewError(connect.CodeInvalidArgument, "contact details are invalid")
	}

	p := models.Profile{}
	p.Properties = request.GetProperties().AsMap()
	if p.Properties == nil {
		p.Properties = data.JSONMap{}
	}
	if err := pb.validateProperties(ctx, p.Properties); err != nil {
		return nil, "", false, err
	}
	if isInstitution {
		if err := pb.validateInstitutionProperties(ctx, p.Properties); err != nil {
			return nil, "", false, err
		}
	}
	return &p, contactDetail, contactlessAllowed, nil
}

// existingExternalRefProfile returns the already-created profile holding
// externalRef, if any, refusing a ref used by a profile of another type.
func (pb *profileBusiness) existingExternalRefProfile(
	ctx context.Context, externalRef string, want profilev1.ProfileType,
) (*profilev1.ProfileObject, error) {
	if externalRef == "" {
		return nil, nil //nolint:nilnil // no external ref means nothing to look up
	}
	existing, err := pb.profileRepo.GetByExternalRef(ctx, externalRef)
	if err != nil {
		return nil, data.ErrorConvertToAPI(err)
	}
	if existing == nil {
		return nil, nil //nolint:nilnil // no profile with this external ref yet
	}
	if models.ProfileTypeIDToEnum(existing.ProfileType.UID) != want {
		return nil, connect.NewError(connect.CodeAlreadyExists, "external_ref is already in use")
	}
	return pb.ToAPI(ctx, existing)
}

// externalRefConflictWinner reads the winning profile when creation lost an
// external_ref race; it returns (nil, nil) for any other creation error.
func (pb *profileBusiness) externalRefConflictWinner(
	ctx context.Context, createErr error, externalRef string, want profilev1.ProfileType,
) (*profilev1.ProfileObject, error) {
	if externalRef == "" || !errors.Is(createErr, errExternalRefConflict) {
		return nil, nil //nolint:nilnil // not an external_ref conflict
	}
	return pb.existingExternalRefProfile(ctx, externalRef, want)
}

// resolveCreateContact finds an existing contact matching contactDetail, or
// the profile it already belongs to (sign-in links a new profile to one).
func (pb *profileBusiness) resolveCreateContact(
	ctx context.Context, contactDetail string,
) (*models.Contact, *profilev1.ProfileObject, error) {
	if contactDetail == "" {
		return nil, nil, nil
	}
	contact, err := pb.lookupContactByDetail(ctx, contactDetail)
	if err != nil && !errors.Is(err, ErrContactNotFound) {
		return nil, nil, err
	}
	if contact != nil && contact.ProfileID != "" {
		linked, getErr := pb.GetByID(ctx, contact.ProfileID)
		if getErr != nil {
			return nil, nil, getErr
		}
		return nil, linked, nil
	}
	return contact, nil, nil
}

// resolveContactless decides whether creation attaches no contact: a
// contactless profile for an allowed institution, or a lookup detail that is
// not a contact address. A person's invalid contact is refused.
func (pb *profileBusiness) resolveContactless(
	ctx context.Context, contactDetail string, contact *models.Contact, allowed bool,
) (bool, error) {
	if contactDetail == "" {
		return true, nil
	}
	if contact != nil {
		return false, nil
	}
	if _, typeErr := ContactTypeFromDetail(ctx, contactDetail); typeErr == nil {
		return false, nil
	}
	if allowed {
		return true, nil
	}
	return false, connect.NewError(connect.CodeInvalidArgument, "contact details are invalid")
}

// ensureCreatedContact creates the contact when it did not exist and attaches
// it to the profile created in this request.
func (pb *profileBusiness) ensureCreatedContact(
	ctx context.Context, p *models.Profile, contact *models.Contact, contactDetail string,
) (*models.Contact, error) {
	if contact == nil {
		var err error
		contact, err = pb.contactBusiness.CreateContact(ctx, contactDetail, data.JSONMap{})
		if err != nil {
			return nil, err
		}
	}
	// Link the contact to the new profile in-memory and persist just the FK,
	// then build the response from the objects we already hold. Both the
	// profile and contact were written earlier in THIS request's
	// transaction; any read-back (replica or primary) runs on a connection
	// that cannot see those uncommitted rows, so it returned "record not
	// found" and rolled the whole creation back. Avoiding read-backs lets
	// the transaction commit.
	return pb.attachCreatedContact(ctx, contact, p.GetID())
}

// createProfileRow writes a new profile of the given type, with a person's
// chain account, and their facts in one transaction (GFOS K5).
func (pb *profileBusiness) createProfileRow(
	ctx context.Context,
	p *models.Profile,
	profileType profilev1.ProfileType,
) (*models.ProfileAccount, error) {
	pt, repoErr := pb.profileRepo.GetTypeByUID(ctx, profileType)
	if repoErr != nil {
		return nil, data.ErrorConvertToAPI(repoErr)
	}

	p.ProfileType = *pt
	p.ProfileTypeID = pt.ID

	// A person owns a chain account from the moment the profile exists. The
	// account is derived before the transaction opens.
	var account *models.ProfileAccount
	if pt.UID == models.ProfileTypeIDMap[profilev1.ProfileType_PERSON] {
		p.GenID(ctx)
		var accountErr error
		account, accountErr = pb.accountBusiness.NewPrimary(ctx, p.GetID())
		if accountErr != nil {
			return nil, connect.NewError(connect.CodeUnavailable, accountErr.Error()).WithCause(accountErr)
		}
	}

	// The profile row, its account and their facts are written in one
	// transaction, so the facts are true exactly when the rows exist
	// (GFOS K5).
	createErr := pb.createWithHandle(ctx, p, account, func(created *models.Profile) []*outbox.Event {
		facts := []*outbox.Event{ProfileCreatedFact(ctx, created)}
		if account != nil {
			facts = append(facts, AccountCreatedFact(ctx, account))
		}
		return facts
	})
	if createErr != nil {
		if isExternalRefConflict(createErr) {
			return nil, errExternalRefConflict
		}
		return nil, data.ErrorConvertToAPI(createErr)
	}
	return account, nil
}

// errExternalRefConflict is returned by createProfileRow when the unique
// external_ref index lost a creation race; CreateProfile then reads the
// winner and returns it.
var errExternalRefConflict = errors.New("profile external_ref already exists")

const profileExternalRefIndex = "uq_profiles_external_ref"

func isExternalRefConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation && pgErr.ConstraintName == profileExternalRefIndex
}

// attachCreatedContact links the contact to the profile just created, when
// the caller links contacts at once. A person creating a profile for
// someone else cannot prove the contact is theirs: it waits until a code
// sent to it is checked, and nil is returned.
func (pb *profileBusiness) attachCreatedContact(
	ctx context.Context,
	contact *models.Contact,
	profileID string,
) (*models.Contact, error) {
	if LinksContactsAtOnce(ctx) {
		return pb.contactBusiness.LinkToProfile(ctx, contact, profileID)
	}
	_, err := pb.contactBusiness.MarkPending(ctx, contact, profileID)
	return nil, err
}

// profileFromCreated builds a ProfileObject from the just-created profile and
// its contact without any further reads (see CreateProfile for why).
func (pb *profileBusiness) profileFromCreated(
	p *models.Profile,
	contact *models.Contact,
	account *models.ProfileAccount,
) (*profilev1.ProfileObject, error) {
	obj := &profilev1.ProfileObject{
		Id:         p.ID,
		Handle:     p.Handle,
		Type:       models.ProfileTypeIDToEnum(p.ProfileType.UID),
		Properties: p.Properties.ToProtoStruct(),
	}
	if account != nil {
		obj.Accounts = AccountsToAPI([]*models.ProfileAccount{account})
	}
	if contact != nil {
		contactObj, err := contact.ToAPI(pb.dek, true)
		if err != nil {
			return nil, err
		}
		obj.Contacts = []*profilev1.ContactObject{contactObj}
	}
	return obj, nil
}

// func (pb *profileBusiness) UpdateProperties(db *gorm.DB, params data.JSONMap) error {
//
//	storedPropertiesMap := make(data.JSONMap)
//	attributeMap, err := p.PropertiesToSearchOn.MarshalJSON()
//	if err != nil {
//		return err
//	}
//
//	err = json.Unmarshal(attributeMap, &storedPropertiesMap)
//	if err != nil {
//		return err
//	}
//
//	for key, value := range params {
//		if value != nil && value != "" && value != storedPropertiesMap[key] {
//			storedPropertiesMap[key] = value
//		}
//	}
//
//	stringProperties, err := json.Marshal(storedPropertiesMap)
//	if err != nil {
//		return err
//	}
//
//	err = p.PropertiesToSearchOn.UnmarshalJSON(stringProperties)
//	if err != nil {
//		return err
//	}
//
//	return db.Model(p).Update("PropertiesToSearchOn", p.PropertiesToSearchOn).Error
// }

func (pb *profileBusiness) AddAddress(
	ctx context.Context,
	request *profilev1.AddAddressRequest) (*profilev1.ProfileObject, error) {
	address, err := pb.addressBusiness.CreateAddress(ctx, request.GetAddress())
	if err != nil {
		return nil, err
	}

	err = pb.addressBusiness.LinkAddressToProfile(ctx,
		request.GetId(), request.GetAddress().GetExtra(), address)
	if err != nil {
		return nil, err
	}

	return pb.GetByID(ctx, request.GetId())
}

func (pb *profileBusiness) AddContact(
	ctx context.Context,
	request *profilev1.AddContactRequest) (*profilev1.ProfileObject, string, error) {
	profileID := request.GetId()
	if profileID == "" {
		return nil, "", connect.NewError(
			connect.CodeInvalidArgument,
			"profile id is required",
		)
	}

	// Authorization is handled by the handler layer (owner check + contact_manage permission).
	// The business layer just performs the operation.
	profile, profileErr := pb.GetByID(ctx, profileID)
	if profileErr != nil {
		return nil, "", profileErr
	}

	// Check if contact already exists on this profile
	for _, contact := range profile.GetContacts() {
		if contact.GetDetail() == request.GetContact() {
			return profile, "", nil
		}
	}

	extrasMap := data.JSONMap{}

	if !LinksContactsAtOnce(ctx) {
		return pb.addPendingContact(ctx, profile, request.GetContact(), extrasMap.FromProtoStruct(request.GetExtras()))
	}

	resp, contactErr := pb.contactBusiness.CreateContact(
		ctx,
		request.GetContact(),
		extrasMap.FromProtoStruct(request.GetExtras()),
	)
	if contactErr != nil {
		return nil, "", contactErr
	}

	// Link the contact to the profile
	_, linkErr := pb.contactBusiness.UpdateContact(ctx, resp.GetID(), profileID, nil)
	if linkErr != nil {
		return nil, "", linkErr
	}

	verificationID, verifyErr := pb.sendCode(ctx, resp, "", "", 0)
	if verifyErr != nil {
		return nil, "", verifyErr
	}

	// Return updated profile with the new contact included
	updatedProfile, getErr := pb.GetByID(ctx, profileID)
	if getErr != nil {
		return nil, "", getErr
	}
	return updatedProfile, verificationID, nil
}

// addPendingContact records the contact as waiting for the profile and
// sends it a code. The contact joins the profile, and can be used to sign
// in, only once that code is checked.
func (pb *profileBusiness) addPendingContact(
	ctx context.Context,
	profile *profilev1.ProfileObject,
	detail string,
	extra data.JSONMap,
) (*profilev1.ProfileObject, string, error) {
	// Refuse a contact that belongs to someone before counting the request,
	// so nobody can use up another person's code quota.
	existing, err := pb.contactBusiness.GetByDetail(ctx, detail)
	if err != nil && !frame.ErrorIsNotFound(err) {
		return nil, "", err
	}
	if len(existing) > 0 && existing[0].ProfileID != "" {
		if existing[0].ProfileID == profile.GetId() {
			return profile, "", nil
		}
		return nil, "", connect.NewError(connect.CodeAlreadyExists, "the contact is already registered")
	}
	if err = pb.contactBusiness.TakeCodeRequest(ctx, pb.contactBusiness.ContactIDForDetail(ctx, detail)); err != nil {
		return nil, "", err
	}

	contact, err := pb.contactBusiness.AddPending(ctx, detail, profile.GetId(), extra)
	if err != nil {
		return nil, "", err
	}
	if contact.ProfileID == profile.GetId() {
		return profile, "", nil
	}
	// AddContact counted this code against the request limits already.
	verificationID, err := pb.sendCode(ctx, contact, "", "", 0)
	if err != nil {
		return nil, "", err
	}
	return profile, verificationID, nil
}

func (pb *profileBusiness) RemoveContact(
	ctx context.Context,
	profileID, contactID string,
) (*profilev1.ProfileObject, error) {
	if err := pb.contactBusiness.RemoveContactKeepingOne(ctx, contactID, profileID); err != nil {
		return nil, err
	}
	return pb.GetByID(ctx, profileID)
}

func (pb *profileBusiness) GetContactByID(
	ctx context.Context,
	contactID string,
) (*profilev1.ContactObject, error) {
	contact, err := pb.contactBusiness.GetByID(ctx, contactID)
	if err != nil {
		return nil, err
	}

	contactObj, err := contact.ToAPI(pb.dek, true)
	if err != nil {
		return nil, err
	}
	return contactObj, nil
}

// GetContacts resolves one or many contact ids. Works for standalone and
// profile-attached contacts. Missing ids are returned separately.
func (pb *profileBusiness) GetContacts(
	ctx context.Context,
	ids []string,
) ([]*profilev1.ContactObject, []string, error) {
	// Normalize + dedupe request ids.
	seenReq := make(map[string]struct{}, len(ids))
	reqIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seenReq[id]; ok {
			continue
		}
		seenReq[id] = struct{}{}
		reqIDs = append(reqIDs, id)
	}
	if len(reqIDs) == 0 {
		return nil, nil, connect.NewError(
			connect.CodeInvalidArgument,
			"at least one contact id is required",
		)
	}

	contacts, err := pb.contactBusiness.GetByIDs(ctx, reqIDs)
	if err != nil {
		return nil, nil, err
	}

	found := make([]*profilev1.ContactObject, 0, len(contacts))
	foundSet := make(map[string]struct{}, len(contacts))
	for _, c := range contacts {
		obj, toErr := c.ToAPI(pb.dek, false)
		if toErr != nil {
			return nil, nil, toErr
		}
		found = append(found, obj)
		foundSet[c.GetID()] = struct{}{}
	}
	missing := make([]string, 0)
	for _, id := range reqIDs {
		if _, ok := foundSet[id]; !ok {
			missing = append(missing, id)
		}
	}
	return found, missing, nil
}

func (pb *profileBusiness) VerifyContact(
	ctx context.Context,
	contactID, verificationID, code string,
	expiryDuration time.Duration,
) (string, error) {
	contact, err := pb.contactBusiness.GetByID(ctx, contactID)
	if err != nil {
		return "", err
	}
	if err = pb.contactBusiness.TakeCodeRequest(ctx, contact.GetID()); err != nil {
		return "", err
	}
	return pb.sendCode(ctx, contact, verificationID, code, expiryDuration)
}

// sendCode issues a code for a contact whose request was already counted.
func (pb *profileBusiness) sendCode(
	ctx context.Context,
	contact *models.Contact,
	verificationID, code string,
	expiryDuration time.Duration,
) (string, error) {
	verification, err := pb.contactBusiness.VerifyContact(
		ctx,
		contact,
		verificationID,
		code,
		expiryDuration,
	)
	if err != nil {
		return "", err
	}

	return verification.GetID(), nil
}

// defaultVerificationMaxAttempts applies when the configuration sets none.
const defaultVerificationMaxAttempts = 5

func (pb *profileBusiness) maxVerificationAttempts() int {
	if pb.cfg != nil && pb.cfg.VerificationMaxAttempts > 0 {
		return pb.cfg.VerificationMaxAttempts
	}
	return defaultVerificationMaxAttempts
}

func (pb *profileBusiness) CheckVerification(
	ctx context.Context,
	verificationID string,
	code string,
	ipAddress string,
) (int, bool, error) {
	logger := util.Log(ctx).WithField("verification_id", verificationID)

	verification, verifyErr := pb.contactBusiness.GetVerification(ctx, verificationID)
	if verifyErr != nil {
		return 0, false, verifyErr
	}

	attempts, attemptsErr := pb.contactBusiness.GetVerificationAttempts(ctx, verificationID)
	if attemptsErr != nil {
		return 0, false, attemptsErr
	}

	verificationAttempts := len(attempts) + 1

	// Every check is counted on the verification row before the code is
	// compared; past the limit no code succeeds, whoever checks it.
	limit := pb.maxVerificationAttempts()
	counted, spendErr := pb.contactBusiness.SpendVerificationAttempt(ctx, verificationID, limit)
	if spendErr != nil {
		return 0, false, spendErr
	}
	if !counted && verificationAttempts <= limit {
		verificationAttempts = limit + 1
	}

	deviceID := ""
	claim := security.ClaimsFromContext(ctx)
	if claim != nil {
		deviceID = claim.DeviceID
	}

	newAttempt := &models.VerificationAttempt{
		VerificationID: verificationID,
		Data:           code,
		State:          events.AttemptStateFailed,
		DeviceID:       deviceID,
		IPAddress:      ipAddress,
		RequestID:      util.GetRequestID(ctx),
	}

	newAttempt.GenID(ctx)

	codeMatches := counted && verification.Code != "" &&
		subtle.ConstantTimeCompare([]byte(verification.Code), []byte(code)) == 1
	if codeMatches {
		newAttempt.State = events.AttemptStateSuccess
	}

	eventErr := pb.eventsMan.Emit(ctx, events.VerificationAttemptEventHandlerName, newAttempt)
	if eventErr != nil {
		logger.WithError(eventErr).Error("could not emit verification attempt event")
	}

	verificationExpired := verification.ExpiresAt.Before(time.Now())
	verified := codeMatches && !verificationExpired
	if verified {
		// Recorded now, not only when the attempt queue runs: a platform
		// service may act on the check at once (ReclaimContact).
		if markErr := pb.contactBusiness.MarkVerificationChecked(ctx, verificationID); markErr != nil {
			return 0, false, markErr
		}
	}

	return verificationAttempts, verified, nil
}
