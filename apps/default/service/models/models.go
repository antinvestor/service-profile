package models

import (
	"errors"
	"math"
	"time"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"

	"github.com/antinvestor/service-profile/apps/default/config"
)

// Profile type and relationship type constants.
const (
	// Relationship type IDs.
	RelationshipTypeMemberID      uint = 1
	RelationshipTypeAffiliatedID  uint = 2
	RelationshipTypeBlackListedID uint = 3
)

// ProfileTypeIDMap maps proto profile types to their database uid values.
// The uid column in profile_types matches the proto enum number.
//
//nolint:gochecknoglobals // This is a mapping table that needs to be global
var ProfileTypeIDMap = map[profilev1.ProfileType]uint{
	profilev1.ProfileType_PERSON:      uint(profilev1.ProfileType_PERSON.Number()),
	profilev1.ProfileType_BOT:         uint(profilev1.ProfileType_BOT.Number()),
	profilev1.ProfileType_INSTITUTION: uint(profilev1.ProfileType_INSTITUTION.Number()),
}

// RelationshipTypeIDMap maps relationship types to their respective IDs.
//
//nolint:gochecknoglobals // This is a mapping table that needs to be global
var RelationshipTypeIDMap = map[profilev1.RelationshipType]uint{
	profilev1.RelationshipType_MEMBER:       RelationshipTypeMemberID,
	profilev1.RelationshipType_AFFILIATED:   RelationshipTypeAffiliatedID,
	profilev1.RelationshipType_BLACK_LISTED: RelationshipTypeBlackListedID,
}

func ProfileTypeIDToEnum(profileTypeID uint) profilev1.ProfileType {
	for key, val := range ProfileTypeIDMap {
		if val == profileTypeID {
			return key
		}
	}
	return profilev1.ProfileType_PERSON
}

// ProfileType is global reference data: every caller reads the same rows,
// so it is not tenancy-scoped.
type ProfileType struct {
	data.BaseModel
	tenancy.UnscopedMarker
	UID         uint `sql:"unique"`
	Name        string
	Description string
}

type Profile struct {
	data.BaseModel
	Properties data.JSONMap

	// Handle is the profile's stable, unique tag (e.g. "peter.bwire"),
	// assigned at creation and never changed. Unique across all tenants,
	// deleted profiles included, so a handle is never reused.
	Handle string `gorm:"type:varchar(48);uniqueIndex:idx_profiles_handle,where:handle <> ''"`

	ProfileTypeID string `gorm:"type:varchar(50);index:profile_id"`
	ProfileType   ProfileType
}

// PropertyEntry is an append-only ledger of property changes on a profile.
// The latest entry per (profile_id, key) determines the current value.
// Scoped entries are tenant-private and excluded from the JSONB cache.
type PropertyEntry struct {
	data.BaseModel
	ProfileID string `gorm:"type:varchar(50);not null;index:idx_prop_profile,priority:1"`
	Key       string `gorm:"type:varchar(255);not null;index:idx_prop_profile_key,priority:1"`
	Value     string `gorm:"type:text;not null"`
	Scoped    bool   `gorm:"not null;default:false;index:idx_prop_tenant_scoped"`
}

type Contact struct {
	data.BaseModel

	LookUpToken     []byte `gorm:"type:bytea;uniqueIndex"`
	EncryptedDetail []byte `gorm:"type:bytea"`
	EncryptionKeyID string `gorm:"type:varchar(255)"`

	ContactType        string `gorm:"type:varchar(50)"`
	CommunicationLevel string `gorm:"type:varchar(50)"`

	Language string

	ProfileID string `gorm:"type:varchar(50);index:profile_id"`

	// PendingProfileID is the profile a person asked to add this contact
	// to. The contact is linked (ProfileID) only after a code sent to it is
	// checked, so it cannot be used to sign in before then.
	PendingProfileID string `gorm:"type:varchar(50);index:idx_contacts_pending_profile"`
	// PendingSince is when PendingProfileID was recorded. Another person may
	// take over a wait older than ContactPendingTakeover.
	PendingSince *time.Time
	// LinkSource records how ProfileID was set: ContactLinkedByService,
	// ContactLinkedAfterVerification, or empty for links made before the
	// source was recorded.
	LinkSource string `gorm:"type:varchar(20)"`

	Properties data.JSONMap

	VerificationID string `gorm:"type:varchar(50)"`
}

// ContactPendingTakeover is how long a person's unconfirmed wait on a
// contact holds before someone else may wait on it instead.
const ContactPendingTakeover = 15 * time.Minute

// How a contact came to be linked to its profile.
const (
	// ContactLinkedByService: a platform service linked it, having checked
	// the contact itself (a sign-in code, an identity provider).
	ContactLinkedByService = "service"
	// ContactLinkedAfterVerification: a person added it and then checked a
	// code sent to it.
	ContactLinkedAfterVerification = "verified"
	// ContactLinkPending: a person added the contact and it waits for a
	// code to be checked; the contact is linked to no profile yet.
	ContactLinkPending = "pending"
	// ContactLinkedBeforeSources marks a link made before the source was
	// recorded (set by the setup backfill, or reported while it has not
	// run).
	ContactLinkedBeforeSources = "legacy"
	// ContactLinkSourceKey names the link source in ContactObject.extra.
	ContactLinkSourceKey = "link_source"
	// ProfileSourceDirect is the src the sign-in service records on a
	// profile it created for a sign-up by code.
	ProfileSourceDirect = "direct"
)

func (c *Contact) DecryptDetail(decryptionKeyID string, decryptionKeyData []byte) (string, error) {
	if c.EncryptionKeyID != decryptionKeyID {
		return "", errors.New("decryption key does not match contact key id")
	}

	detailBytes, err := util.DecryptValue(decryptionKeyData, c.EncryptedDetail)
	if err != nil {
		return "", err
	}
	return string(detailBytes), nil
}

func (c *Contact) ToAPI(dek *config.DEK, partial bool) (*profilev1.ContactObject, error) {
	contactDetail, err := c.DecryptDetail(dek.KeyID, dek.Key)
	if err != nil {
		return nil, err
	}

	contactObject := profilev1.ContactObject{
		Id:     c.ID,
		Detail: contactDetail,
	}

	contactTypeID, ok := profilev1.ContactType_value[c.ContactType]
	if !ok {
		contactTypeID = int32(profilev1.ContactType_EMAIL)
	}
	contactObject.Type = profilev1.ContactType(contactTypeID)

	communicationLevel, ok := profilev1.CommunicationLevel_value[c.CommunicationLevel]
	if !ok {
		communicationLevel = int32(profilev1.CommunicationLevel_ALL)
	}
	contactObject.CommunicationLevel = profilev1.CommunicationLevel(communicationLevel)

	contactObject.Verified = false
	if !partial {
		contactObject.Verified = c.VerificationID != ""
		if c.ProfileID != "" {
			source := c.LinkSource
			if source == "" {
				source = ContactLinkedBeforeSources
			}
			extra := data.JSONMap{ContactLinkSourceKey: source}
			contactObject.Extra = extra.ToProtoStruct()
		}
	}

	return &contactObject, nil
}

type Roster struct {
	data.BaseModel

	ProfileID string   `gorm:"type:varchar(50);uniqueIndex:roster_composite_index,priority:1;index:profile_id"`
	ContactID string   `gorm:"type:varchar(50);uniqueIndex:roster_composite_index,priority:2"`
	Name      string   `gorm:"type:varchar(255);not null;default:'default';uniqueIndex:roster_composite_index,priority:3"`
	Contact   *Contact `gorm:"foreignKey:ContactID"`

	Properties data.JSONMap `gorm:"type:JSONB"`
}

func (r *Roster) ToAPI(dek *config.DEK) (*profilev1.RosterObject, error) {
	contactObj, err := r.Contact.ToAPI(dek, true)
	if err != nil {
		return nil, err
	}

	return &profilev1.RosterObject{
		Id:        r.ID,
		ProfileId: r.ProfileID,
		Contact:   contactObj,
		Extra:     r.Properties.ToProtoStruct(),
		Name:      r.Name,
	}, nil
}

type Verification struct {
	data.BaseModel
	ProfileID  string    `gorm:"type:varchar(50);index:profile_id" json:"profile_id"`
	ContactID  string    `gorm:"type:varchar(50);index:contact_id" json:"contact_id"`
	Code       string    `gorm:"type:varchar(255)"                 json:"code"`
	ExpiresAt  time.Time `                                         json:"expires_at"`
	VerifiedAt time.Time `                                         json:"verified_at"`
	// Attempts counts the codes checked against this verification.
	Attempts int `gorm:"not null;default:0" json:"-"`
	// IssuedAt is when the code was asked for. A later code for the same
	// contact ends this one, whatever order the queue stores them in.
	IssuedAt time.Time `json:"issued_at"`
	// RequestedBy is the person who asked for the code; empty when a
	// platform service did. Only a code the waiting profile asked for can
	// link a pending contact to it.
	RequestedBy string `gorm:"type:varchar(50)" json:"requested_by"`
	// IssuedBy is the platform service account (its profile id) that asked
	// for the code; empty when a person did. Only that account may reclaim
	// a contact with it.
	IssuedBy string `gorm:"type:varchar(50)" json:"issued_by"`
	// ReclaimedAt is when the verification was spent giving its contact
	// back to the person who checked it; a verification is spent once.
	ReclaimedAt *time.Time `json:"-"`
}

// VerificationRequestCount counts the codes issued for one key (a contact or
// a person) in one fixed window; the window is part of the id. It is global:
// the same person or contact is counted whatever partition asks.
type VerificationRequestCount struct {
	data.BaseModel
	tenancy.UnscopedMarker
	Count     int       `gorm:"not null;default:0"`
	WindowEnd time.Time `gorm:"not null;index:idx_verification_request_counts_window_end"`
}

// VerificationAttemptSucceeded is the State of an attempt whose code
// matched.
const VerificationAttemptSucceeded = "Success"

type VerificationAttempt struct {
	data.BaseModel
	VerificationID string `gorm:"type:varchar(50);index:verification_id"`

	Data  string `gorm:"type:varchar(250)"`
	State string `gorm:"type:varchar(10)"`

	DeviceID  string `gorm:"type:varchar(50)"`
	IPAddress string `gorm:"type:varchar(50)"`
	RequestID string `gorm:"type:varchar(50)"`
}

// Country is global reference data, read by every caller.
type Country struct {
	data.BaseModel
	tenancy.UnscopedMarker
	ISO3         string `gorm:"unique"`
	ISO2         string `              sql:"unique"`
	Name         string
	Code         int
	LatitudeAvg  float64
	LongitudeAvg float64
	City         string
}

type Address struct {
	data.BaseModel
	Name      string
	AdminUnit string

	ParentID string `gorm:"type:varchar(50);index:parent_id"`

	CountryID string `gorm:"type:varchar(50)"`
	Country   *Country

	Properties data.JSONMap
}

type ProfileAddress struct {
	data.BaseModel
	Name string

	AddressID string `gorm:"type:varchar(50);index:address_id"`
	Address   *Address

	ProfileID string `gorm:"type:varchar(50);index:profile_id"`
	Profile   *Profile
}

// RelationshipType is global reference data, read by every caller.
type RelationshipType struct {
	data.BaseModel
	tenancy.UnscopedMarker
	UID         uint `sql:"unique"`
	Name        string
	Description string
}

func RelationshipTypeIDToEnum(relationshipTypeID uint) profilev1.RelationshipType {
	for key, val := range RelationshipTypeIDMap {
		if val == relationshipTypeID {
			return key
		}
	}
	return profilev1.RelationshipType_MEMBER
}

type Relationship struct {
	data.BaseModel

	ParentObject   string `gorm:"type:varchar(50)"`
	ParentObjectID string `gorm:"type:varchar(50);index:parent_obj_id"`

	ChildObject   string `gorm:"type:varchar(50)"`
	ChildObjectID string `gorm:"type:varchar(50);index:child_obj_id"`

	RelationshipTypeID string `gorm:"type:varchar(50);index:relationship_type_id"`
	RelationshipType   *RelationshipType

	Properties data.JSONMap
}

func (r *Relationship) ToAPI() *profilev1.RelationshipObject {
	// Safe conversion from uint to int32
	var relationshipTypeValue int32
	switch {
	case r.RelationshipType == nil:
		// The type row was not loaded; report the zero type rather than fail.
		relationshipTypeValue = 0
	case r.RelationshipType.UID <= uint(math.MaxInt32):
		relationshipTypeValue = int32(r.RelationshipType.UID) // #nosec G115 -- bounds checked above
	default:
		relationshipTypeValue = math.MaxInt32
	}

	relationshipObj := &profilev1.RelationshipObject{
		Id:         r.GetID(),
		Type:       profilev1.RelationshipType(relationshipTypeValue),
		Properties: r.Properties.ToProtoStruct(),
		ChildEntry: &profilev1.EntryItem{
			ObjectName: r.ChildObject,
			ObjectId:   r.ChildObjectID,
		},
		ParentEntry: &profilev1.EntryItem{
			ObjectName: r.ParentObject,
			ObjectId:   r.ParentObjectID,
		},
	}

	return relationshipObj
}

// ProfileAccount is a chain account a profile owns. The address is derived
// from the profile's identity salt (accounts package); only the keccak hash
// of the salt is stored. A PERSON profile has one primary account per family
// and account version; accounts that arrive through a merge are secondary.
type ProfileAccount struct {
	data.BaseModel

	ProfileID string `gorm:"type:varchar(50);not null;index:idx_profile_accounts_profile"`
	Family    string `gorm:"type:varchar(16);not null"`
	// AccountVersion is the protocol account version (BaseModel already
	// uses Version for row versioning).
	AccountVersion   uint32 `gorm:"not null"`
	Address          []byte `gorm:"type:bytea;not null;uniqueIndex:idx_profile_accounts_address"`
	IdentitySaltHash []byte `gorm:"type:bytea;not null"`
	Factory          []byte `gorm:"type:bytea;not null"`
	Primary          bool   `gorm:"column:is_primary;not null;default:false"`
}
