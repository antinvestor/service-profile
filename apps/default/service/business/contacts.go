package business

import (
	"context"
	"regexp"
	"strings"
	"time"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/data"
	frevents "github.com/pitabwire/frame/v3/events"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/util"
	"github.com/ttacon/libphonenumber"

	"github.com/antinvestor/service-profile/apps/default/config"
	"github.com/antinvestor/service-profile/apps/default/service/events"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
	"github.com/antinvestor/service-profile/internal/outbox"
)

var (
	EmailPattern = regexp.MustCompile(
		"^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$",
	)
)

type ContactBusiness interface {
	GetByID(ctx context.Context, contactID string) (*models.Contact, error)
	// GetByIDs loads one or many contacts by id (batch). Missing ids are omitted.
	GetByIDs(ctx context.Context, contactIDs []string) ([]*models.Contact, error)
	GetByDetail(ctx context.Context, detailList ...string) ([]*models.Contact, error)
	GetByDetailMap(ctx context.Context, detailList ...string) (map[string]*models.Contact, error)
	GetByProfile(ctx context.Context, profileID string) ([]*models.Contact, error)
	CreateContact(ctx context.Context, detail string, extra data.JSONMap) (*models.Contact, error)
	UpdateContact(
		ctx context.Context,
		contactID string,
		profileID string,
		extra data.JSONMap,
	) (*models.Contact, error)
	LinkToProfile(ctx context.Context, contact *models.Contact, profileID string) (*models.Contact, error)
	// MarkPending records profileID as waiting for an already-loaded
	// contact that is linked to no profile, persisting just that column.
	MarkPending(ctx context.Context, contact *models.Contact, profileID string) (*models.Contact, error)
	// AddPending finds or creates the contact for detail and records
	// profileID as waiting for it. A contact linked to another profile is
	// refused without saying whose it is.
	AddPending(ctx context.Context, detail, profileID string, extra data.JSONMap) (*models.Contact, error)
	RemoveContact(ctx context.Context, contactID, profileID string) (*models.Contact, error)
	// RemoveContactKeepingOne unlinks the contact unless it is the profile's
	// last one, safely against concurrent removals.
	RemoveContactKeepingOne(ctx context.Context, contactID, profileID string) error
	// SpendVerificationAttempt counts one check against the verification;
	// false once the limit of checks has been reached.
	SpendVerificationAttempt(ctx context.Context, verificationID string, limit int) (bool, error)
	VerifyContact(
		ctx context.Context,
		contact *models.Contact,
		verificationID string,
		code string,
		duration time.Duration,
	) (*models.Verification, error)
	GetVerification(ctx context.Context, verificationID string) (*models.Verification, error)
	// TakeCodeRequest counts a code a person asks for against the request
	// limits, refusing it once they are reached. Platform services are not
	// limited.
	TakeCodeRequest(ctx context.Context, contactID string) error
	// ContactIDForDetail is the id the contact for detail has or will have.
	ContactIDForDetail(ctx context.Context, detail string) string
	GetVerificationAttempts(ctx context.Context, verificationID string) ([]*models.VerificationAttempt, error)
	// MarkVerificationChecked records that the verification's code was
	// checked successfully, as soon as it was.
	MarkVerificationChecked(ctx context.Context, verificationID string) error
	// SpendVerificationOnReclaim marks the verification spent on a
	// reclaim; false when it was spent already.
	SpendVerificationOnReclaim(ctx context.Context, verificationID string) (bool, error)
	// ReclaimOutcome and ReclaimLegacyLink: see repository.ContactRepository.
	// The sign-in service is the configured AuthenticationServiceProfileID.
	ReclaimOutcome(ctx context.Context, contactID, profileID string) (repository.ReclaimOutcome, error)
	ReclaimLegacyLink(
		ctx context.Context,
		contactID, fromProfileID, toProfileID, verificationID string,
		fact *outbox.Event,
	) error
}

func NewContactBusiness(_ context.Context, cfg *config.ProfileConfig, dek *config.DEK,
	evtMan frevents.Manager, contactRepository repository.ContactRepository,
	verificationRepository repository.VerificationRepository) ContactBusiness {
	return &contactBusiness{
		cfg:                    cfg,
		dek:                    dek,
		eventsMan:              evtMan,
		contactRepository:      contactRepository,
		verificationRepository: verificationRepository,
	}
}

type contactBusiness struct {
	cfg                    *config.ProfileConfig
	dek                    *config.DEK
	eventsMan              frevents.Manager
	contactRepository      repository.ContactRepository
	verificationRepository repository.VerificationRepository
}

func ContactTypeFromDetail(ctx context.Context, detail string) (string, error) {
	normalizedDetail := Normalize(ctx, detail)

	if EmailPattern.MatchString(normalizedDetail) {
		return profilev1.ContactType_EMAIL.String(), nil
	}

	possibleNumber, err := libphonenumber.Parse(normalizedDetail, "")
	if err == nil && libphonenumber.IsValidNumber(possibleNumber) {
		return profilev1.ContactType_MSISDN.String(), nil
	}

	return "", connect.NewError(connect.CodeInvalidArgument, "contact details are invalid")
}

func Normalize(_ context.Context, detail string) string {
	return strings.ToLower(strings.TrimSpace(detail))
}

func (cb *contactBusiness) GetByID(ctx context.Context, contactID string) (*models.Contact, error) {
	contact, err := cb.contactRepository.GetByID(ctx, contactID)
	if err != nil {
		return nil, err
	}
	return contact, nil
}

func (cb *contactBusiness) GetByIDs(ctx context.Context, contactIDs []string) ([]*models.Contact, error) {
	// Dedupe while preserving first-seen order for stable missing detection.
	seen := make(map[string]struct{}, len(contactIDs))
	ids := make([]string, 0, len(contactIDs))
	for _, id := range contactIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return cb.contactRepository.GetByIDs(ctx, ids)
}

func (cb *contactBusiness) GetByDetail(ctx context.Context, detailList ...string) ([]*models.Contact, error) {
	var lookUpTokenList [][]byte

	for _, detail := range detailList {
		normalizedDetail := Normalize(ctx, detail)

		token := util.ComputeLookupToken(cb.dek.LookUpKey, normalizedDetail)
		lookUpTokenList = append(lookUpTokenList, token)
	}
	contact, err := cb.contactRepository.GetByLookupToken(ctx, lookUpTokenList...)
	if err != nil {
		return nil, err
	}
	return contact, nil
}

// GetByDetailMap returns a map of detail to contact for efficient bulk lookups.
func (cb *contactBusiness) GetByDetailMap(
	ctx context.Context,
	detailList ...string,
) (map[string]*models.Contact, error) {
	contacts, err := cb.GetByDetail(ctx, detailList...)
	if err != nil {
		return nil, err
	}

	// Create map for efficient O(1) lookups
	contactMap := make(map[string]*models.Contact)
	for _, contact := range contacts {
		// Decrypt the detail to use as map key
		detail, decryptErr := contact.DecryptDetail(cb.dek.KeyID, cb.dek.Key)
		if decryptErr != nil {
			// Skip contacts that can't be decrypted
			continue
		}
		contactMap[detail] = contact
	}

	return contactMap, nil
}

func (cb *contactBusiness) GetByProfile(ctx context.Context, profileID string) ([]*models.Contact, error) {
	if profileID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "profile ID is empty")
	}

	contacts, err := cb.contactRepository.GetByProfileID(ctx, profileID)
	if err != nil {
		return nil, err
	}
	return contacts, nil
}

func (cb *contactBusiness) UpdateContact(
	ctx context.Context,
	contactID string,
	profileID string,
	extra data.JSONMap,
) (*models.Contact, error) {
	// Read from the primary: UpdateContact is a read-modify-write, and during
	// CreateProfile the contact was created moments earlier — a replica read
	// can miss it (read-your-writes).
	contact, err := cb.contactRepository.GetByIDFromPrimary(ctx, contactID)
	if err != nil {
		return nil, err
	}
	if contact.ProfileID == "" {
		contact.ProfileID = profileID
		contact.LinkSource = models.ContactLinkedByService
		contact.PendingProfileID = ""
	}

	contact.Properties = contact.Properties.Update(withoutReservedKeys(extra))

	_, err = cb.contactRepository.Update(ctx, contact, "profile_id", "link_source", "pending_profile_id", "properties")
	if err != nil {
		return nil, err
	}
	return contact, nil
}

// LinkToProfile sets profile_id on an already-loaded contact and persists
// just that column. Unlike UpdateContact it does NOT re-read the contact
// first — used by CreateProfile, where the contact was created earlier in
// the same request transaction and a read-back would not yet see it.
func (cb *contactBusiness) LinkToProfile(
	ctx context.Context,
	contact *models.Contact,
	profileID string,
) (*models.Contact, error) {
	contact.ProfileID = profileID
	contact.LinkSource = models.ContactLinkedByService
	contact.PendingProfileID = ""
	if _, err := cb.contactRepository.Update(
		ctx,
		contact,
		"profile_id",
		"link_source",
		"pending_profile_id",
	); err != nil {
		return nil, err
	}
	return contact, nil
}

func (cb *contactBusiness) MarkPending(
	ctx context.Context,
	contact *models.Contact,
	profileID string,
) (*models.Contact, error) {
	now := time.Now().UTC()
	contact.PendingProfileID = profileID
	contact.PendingSince = &now
	contact.LinkSource = models.ContactLinkPending
	if _, err := cb.contactRepository.Update(
		ctx,
		contact,
		"pending_profile_id",
		"pending_since",
		"link_source",
	); err != nil {
		return nil, err
	}
	return contact, nil
}

func (cb *contactBusiness) AddPending(
	ctx context.Context,
	detail, profileID string,
	extra data.JSONMap,
) (*models.Contact, error) {
	existing, err := cb.GetByDetail(ctx, detail)
	if err != nil && !frame.ErrorIsNotFound(err) {
		return nil, err
	}
	if len(existing) == 0 {
		contact, createErr := cb.CreateContact(ctx, detail, extra)
		if createErr != nil {
			return nil, createErr
		}
		return cb.MarkPending(ctx, contact, profileID)
	}
	contact := existing[0]
	switch contact.ProfileID {
	case profileID:
		return contact, nil
	case "":
		set, setErr := cb.contactRepository.SetPending(ctx, contact.GetID(), profileID)
		if setErr != nil {
			return nil, setErr
		}
		if !set {
			return nil, connect.NewError(connect.CodeAlreadyExists, "the contact is already registered")
		}
		contact.PendingProfileID = profileID
		contact.LinkSource = models.ContactLinkPending
		return contact, nil
	default:
		return nil, connect.NewError(connect.CodeAlreadyExists, "the contact is already registered")
	}
}

// withoutReservedKeys drops keys only the server sets from caller extras.
func withoutReservedKeys(extra data.JSONMap) data.JSONMap {
	if extra == nil {
		return nil
	}
	clean := data.JSONMap{}
	for k, v := range extra {
		if k != models.ContactLinkSourceKey {
			clean[k] = v
		}
	}
	return clean
}

func (cb *contactBusiness) CreateContact(
	ctx context.Context,
	detail string,
	extra data.JSONMap,
) (*models.Contact, error) {
	extra = withoutReservedKeys(extra)
	normalizedDetail := Normalize(ctx, detail)

	contactType, err := ContactTypeFromDetail(ctx, normalizedDetail)
	if err != nil {
		return nil, err
	}

	lookupToken := util.ComputeLookupToken(cb.dek.LookUpKey, normalizedDetail)

	encryptedDetail, err := util.EncryptValue(cb.dek.Key, []byte(normalizedDetail))
	if err != nil {
		return nil, err
	}

	contact := &models.Contact{
		BaseModel:       data.BaseModel{ID: models.ContactIDFromLookupToken(lookupToken)},
		EncryptedDetail: encryptedDetail,
		EncryptionKeyID: cb.cfg.DEKActiveKeyID,
		LookUpToken:     lookupToken,
		ContactType:     contactType,
	}

	contact.Properties = contact.Properties.Update(extra)

	createErr := cb.contactRepository.Create(ctx, contact)
	if createErr != nil {
		return nil, data.ErrorConvertToAPI(createErr)
	}

	return contact, nil
}

func (cb *contactBusiness) RemoveContact(
	ctx context.Context,
	contactID, profileID string,
) (*models.Contact, error) {
	contact, err := cb.contactRepository.DelinkFromProfile(ctx, contactID, profileID)
	if err != nil {
		return nil, err
	}
	return contact, nil
}

func (cb *contactBusiness) RemoveContactKeepingOne(ctx context.Context, contactID, profileID string) error {
	return cb.contactRepository.DelinkKeepingOne(ctx, contactID, profileID)
}

func (cb *contactBusiness) SpendVerificationAttempt(
	ctx context.Context,
	verificationID string,
	limit int,
) (bool, error) {
	return cb.verificationRepository.SpendAttempt(ctx, verificationID, limit)
}

func (cb *contactBusiness) MarkVerificationChecked(ctx context.Context, verificationID string) error {
	return cb.verificationRepository.MarkChecked(ctx, verificationID)
}

func (cb *contactBusiness) SpendVerificationOnReclaim(ctx context.Context, verificationID string) (bool, error) {
	return cb.verificationRepository.SpendOnReclaim(ctx, verificationID)
}

func (cb *contactBusiness) ReclaimOutcome(
	ctx context.Context,
	contactID, profileID string,
) (repository.ReclaimOutcome, error) {
	return cb.contactRepository.ReclaimOutcome(ctx, contactID, profileID, cb.signInService())
}

// signInService is the sign-in service's profile.
func (cb *contactBusiness) signInService() string {
	if cb.cfg == nil {
		return ""
	}
	return cb.cfg.AuthenticationServiceProfileID
}

func (cb *contactBusiness) ReclaimLegacyLink(
	ctx context.Context,
	contactID, fromProfileID, toProfileID, verificationID string,
	fact *outbox.Event,
) error {
	return cb.contactRepository.ReclaimLegacyLink(
		ctx, contactID, fromProfileID, toProfileID, verificationID, cb.signInService(), fact)
}

func (cb *contactBusiness) GetVerification(
	ctx context.Context,
	verificationID string,
) (*models.Verification, error) {
	verification, err := cb.verificationRepository.GetByID(ctx, verificationID)
	if err != nil {
		return nil, err
	}
	return verification, nil
}

func (cb *contactBusiness) VerifyContact(
	ctx context.Context,
	contact *models.Contact,
	verificationID string,
	code string,
	durationToExpiry time.Duration,
) (*models.Verification, error) {
	if contact == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "no contact specified")
	}

	logger := util.Log(ctx).WithField("contact_id", contact.GetID())

	if durationToExpiry == 0 {
		durationToExpiry = cb.defaultVerificationExpiry(ctx)
	}

	expiryTime := time.Now().Add(durationToExpiry)

	if code == "" {
		code = util.RandomNumericString(cb.cfg.LengthOfVerificationCode)
	}

	// A code for a contact waiting to be linked is for the profile it waits
	// for: checking it links the contact to that profile only.
	// A code for a contact waiting to be linked is for the waiting profile
	// only when that profile's person asked for it. A code a platform
	// service issues (sign-in) carries the contact's own profile: empty for
	// a pending contact, so checking it can never link the pending claim.
	requestedBy, issuedBy := "", ""
	if claims := security.ClaimsFromContext(ctx); claims != nil {
		subject, _ := claims.GetSubject()
		if IsPlatformService(ctx) {
			issuedBy = subject
		} else {
			requestedBy = subject
		}
	}
	profileID := contact.ProfileID
	if profileID == "" && requestedBy != "" && requestedBy == contact.PendingProfileID {
		profileID = contact.PendingProfileID
	}
	verification := &models.Verification{
		ProfileID:   profileID,
		ContactID:   contact.ID,
		Code:        code,
		ExpiresAt:   expiryTime,
		IssuedAt:    time.Now().UTC(),
		RequestedBy: requestedBy,
		IssuedBy:    issuedBy,
	}

	verification.GenID(ctx)

	if verificationID != "" {
		verification.ID = verificationID
	}

	err := cb.eventsMan.Emit(ctx, events.VerificationEventHandlerName, verification)
	if err != nil {
		logger.WithError(err).Error("could not emit verification attempt event")
	}

	return verification, nil
}

func (cb *contactBusiness) ContactIDForDetail(ctx context.Context, detail string) string {
	return models.ContactIDFromLookupToken(util.ComputeLookupToken(cb.dek.LookUpKey, Normalize(ctx, detail)))
}

// msgTooManyCodes refuses a code request over the limits.
const msgTooManyCodes = "too many codes were requested; try again later"

// TakeCodeRequest counts a code a person asks for against the limits per
// contact and per person, in a 15-minute and a daily window. Platform
// services and in-process callers are not limited.
func (cb *contactBusiness) TakeCodeRequest(ctx context.Context, contactID string) error {
	claims := security.ClaimsFromContext(ctx)
	if claims == nil || IsPlatformService(ctx) {
		return nil
	}
	person, _ := claims.GetSubject()
	now := time.Now().UTC()
	quarter := now.Truncate(codeRequestShortWindow)
	day := now.Truncate(codeRequestDayWindow)
	// Person limits first: they are the ones a third party cannot use up
	// for someone else.
	limits := []repository.RequestLimit{
		{Key: "person:" + person + ":15m:" + quarter.Format(time.RFC3339),
			Limit: cb.cfg.VerificationRequestsPerPerson15m, WindowEnd: quarter.Add(codeRequestShortWindow)},
		{Key: "person:" + person + ":day:" + day.Format(time.DateOnly),
			Limit: cb.cfg.VerificationRequestsPerPersonDay, WindowEnd: day.Add(codeRequestDayWindow)},
		{Key: "contact:" + contactID + ":15m:" + quarter.Format(time.RFC3339),
			Limit: cb.cfg.VerificationRequestsPerContact15m, WindowEnd: quarter.Add(codeRequestShortWindow)},
		{Key: "contact:" + contactID + ":day:" + day.Format(time.DateOnly),
			Limit: cb.cfg.VerificationRequestsPerContactDay, WindowEnd: day.Add(codeRequestDayWindow)},
	}
	counted, err := cb.verificationRepository.TakeRequests(ctx, limits)
	if err != nil {
		return err
	}
	if !counted {
		return connect.NewError(connect.CodeResourceExhausted, msgTooManyCodes)
	}
	return nil
}

// Code request windows.
const (
	codeRequestShortWindow = 15 * time.Minute
	codeRequestDayWindow   = 24 * time.Hour
)

// defaultVerificationExpiry is short for a code a person asked for, and the
// configured default for platform services and in-process callers.
func (cb *contactBusiness) defaultVerificationExpiry(ctx context.Context) time.Duration {
	seconds := cb.cfg.VerificationPinExpiryTimeInSec
	if security.ClaimsFromContext(ctx) != nil && !IsPlatformService(ctx) {
		seconds = cb.cfg.VerificationSelfServiceExpiryInSec
		if seconds <= 0 {
			seconds = defaultSelfServiceExpirySeconds
		}
	}
	return time.Duration(seconds) * time.Second
}

// defaultSelfServiceExpirySeconds applies when the configuration sets none.
const defaultSelfServiceExpirySeconds = 900

func (cb *contactBusiness) GetVerificationAttempts(
	ctx context.Context,
	verificationID string,
) ([]*models.VerificationAttempt, error) {
	attempts, err := cb.verificationRepository.GetAttempts(ctx, verificationID)
	if err != nil {
		return nil, err
	}
	return attempts, nil
}
