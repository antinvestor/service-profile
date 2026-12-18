package models

import (
	settingsv1 "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"
	"github.com/pitabwire/frame/v3/data"
)

// SettingRef Table holds the templete details.
type SettingRef struct {
	data.BaseModel

	Name     string `gorm:"type:varchar(255)"`
	Object   string `gorm:"type:varchar(255)"`
	ObjectID string `gorm:"type:varchar(255)"`
	Language string `gorm:"type:varchar(255)"`
	Module   string `gorm:"type:varchar(255)"`
}

func (model *SettingRef) ToAPI() *settingsv1.Setting {
	setting := settingsv1.Setting{
		Name:     model.Name,
		Object:   model.Object,
		ObjectId: model.ObjectID,
		Lang:     model.Language,
		Module:   model.Module,
	}
	return &setting
}

// SettingVal holds the current value of a setting. Its version column is
// BaseModel.Version, which BaseRepository uses for optimistic locking; do not
// declare a separate Version field here, as it would shadow that column.
//
// A secret value is never stored in Detail: it is sealed with AES-256-GCM
// under the tenant's data key (TenantKey KeyID) into Nonce and Ciphertext,
// and Fingerprint identifies it without revealing it.
type SettingVal struct {
	data.BaseModel
	Ref    string `gorm:"type:varchar(50);unique_index"`
	Detail string `gorm:"type:text"`

	Secret      bool   `gorm:"not null;default:false"`
	KeyID       string `gorm:"type:varchar(50)"`
	Nonce       []byte
	Ciphertext  []byte
	Fingerprint string `gorm:"type:varchar(32)"`
}

// ToAPI renders the value for Get, List and Set. A secret's value is never
// included, only its fingerprint.
func (model *SettingVal) ToAPI(sRef *SettingRef) *settingsv1.SettingObject {
	response := settingsv1.SettingObject{
		Id:      model.ID,
		Key:     sRef.ToAPI(),
		Updated: model.ModifiedAt.String(),
		Secret:  model.Secret,
	}
	if model.Secret {
		response.Fingerprint = model.Fingerprint
	} else {
		response.Value = model.Detail
	}
	return &response
}

// TenantKey holds a tenant's data-encryption key, wrapped by the
// key-encryption key KEKID. There is one per tenant (Tenant is unique; it
// mirrors TenantID so the constraint does not depend on the partition the
// key was first created from).
type TenantKey struct {
	data.BaseModel

	Tenant     string `gorm:"type:varchar(50);not null;uniqueIndex:uq_tenant_keys_tenant"`
	KEKID      string `gorm:"column:kek_id;type:varchar(64);not null;index"`
	WrappedDEK []byte `gorm:"not null"`
}

func (TenantKey) TableName() string { return "tenant_keys" }

// Audit actions.
const (
	AuditActionCreate        = "create"
	AuditActionUpdate        = "update"
	AuditActionDelete        = "delete"
	AuditActionSecretRead    = "secret_read"
	AuditActionSecretMigrate = "secret_migrate"
	// AuditActionSecretClear is the setup step blanking the plain-text
	// credential of a setting that had already been deleted.
	AuditActionSecretClear = "secret_clear"
)

// SettingAudit records every change to a setting and every secret read: who,
// when, which key, and the old and new fingerprints. It never holds a value.
type SettingAudit struct {
	data.BaseModel

	Ref            string `gorm:"type:varchar(50);index"`
	Action         string `gorm:"type:varchar(20);not null"`
	Actor          string `gorm:"type:varchar(255)"`
	Module         string `gorm:"type:varchar(255)"`
	Object         string `gorm:"type:varchar(255)"`
	ObjectID       string `gorm:"type:varchar(255)"`
	Language       string `gorm:"type:varchar(255)"`
	Name           string `gorm:"type:varchar(255)"`
	Secret         bool   `gorm:"not null;default:false"`
	OldFingerprint string `gorm:"type:varchar(32)"`
	NewFingerprint string `gorm:"type:varchar(32)"`
}
