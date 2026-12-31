package business

import (
	"strings"

	settingsv1 "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"

	"github.com/antinvestor/service-profile/apps/settings/service/models"
)

// SettingMatch selects settings by key. An empty field matches any value; at
// least one must be set. Letter case and surrounding whitespace are ignored.
type SettingMatch struct {
	Module, Name, Object string
}

// protectedSettings are the settings that are not secret but that only a
// partition's owners and admins may change, after a fresh login. Add a
// setting here to protect it.
func protectedSettings() []SettingMatch {
	return []SettingMatch{
		// Which payment methods a partition offers (service-payment
		// apps/checkout partition_methods.go): its module, and its name and
		// object under any other module.
		{Module: "payment_methods"},
		{Name: "checkout", Object: "payment_methods"},
	}
}

// SensitiveSettings are the credentials the platform keeps in settings. They
// are secrets whatever a client sends and however they were stored before. Add
// a credential here to have it sealed, once its consumer reads it with
// ResolveSecret and holds setting_secret_read: Get never returns it.
func SensitiveSettings() []SettingMatch {
	return []SettingMatch{
		// Provider connections. An integration keeps each connection's
		// credential map under its SETTINGS_INTEGRATION_NAME, as module and
		// object: service-payment and service-notification
		// apps/integrations/*/config, and integrations since removed.
		{Module: "Fincra"},
		{Module: "Pawapay"},
		{Module: "Paysafe"},
		{Module: "dodo"},
		{Module: "Yellowcard"},
		{Module: "polar"},
		{Module: "Airtel"},
		{Module: "Mpesa"},
		{Module: "MtnMomo"},
		{Module: "Jenga"},
		{Module: "stripe"},
		{Module: "flutterwave"},
		{Module: "Paddle"},
		{Module: "WhatsApp"},
		{Module: "Africastalking"},
		{Module: "Email SMTP"},
		// Mailbox Service credentials: per-connection OAuth tokens/IMAP
		// passwords and provider OAuth app client secrets (service-mailbox).
		{Module: "mailbox"},
		// Channel credentials saved by the admin's partition wizard
		// (service-notification ui/lib/src/admin/notification_channel_step.dart).
		{Module: "notification", Object: "smtp_password"},
		{Module: "notification", Object: "whatsapp_app_secret"},
		{Module: "notification", Object: "whatsapp_verify_token"},
		{Module: "notification", Object: "whatsapp_access_token"},
	}
}

func (m SettingMatch) matches(module, name, object string) bool {
	same := func(want, got string) bool {
		return want == "" || strings.EqualFold(want, strings.TrimSpace(got))
	}
	return same(m.Module, module) && same(m.Name, name) && same(m.Object, object)
}

// concerns reports whether a request is about a setting in list: the one its
// key names, or the stored one it resolved to. Both count, because Set's
// lookup lets a key with empty fields resolve to a fuller one.
func concerns(list []SettingMatch, key *settingsv1.Setting, stored *models.SettingRef) bool {
	for _, m := range list {
		if m.matches(key.GetModule(), key.GetName(), key.GetObject()) || (stored != nil && m.matchesRef(stored)) {
			return true
		}
	}
	return false
}

func (m SettingMatch) matchesRef(ref *models.SettingRef) bool {
	return m.matches(ref.Module, ref.Name, ref.Object)
}

func isProtected(key *settingsv1.Setting, stored *models.SettingRef) bool {
	return concerns(protectedSettings(), key, stored)
}

func isSensitive(key *settingsv1.Setting, stored *models.SettingRef) bool {
	return concerns(SensitiveSettings(), key, stored)
}

// sameKey reports whether stored is the setting key names, field by field.
func sameKey(key *settingsv1.Setting, stored *models.SettingRef) bool {
	return stored != nil && key.GetModule() == stored.Module && key.GetName() == stored.Name &&
		key.GetObject() == stored.Object && key.GetObjectId() == stored.ObjectID && key.GetLang() == stored.Language
}

// isSecret reports whether a stored value is a secret: sealed as one, or a
// credential still in plain text.
func isSecret(ref *models.SettingRef, val *models.SettingVal) bool {
	return val != nil && (val.Secret || isSensitive(ref.ToAPI(), nil))
}

// toAPI renders a stored value. A secret's value is never included; one still
// in plain text has no fingerprint, as only a sealed value has a keyed one.
func toAPI(ref *models.SettingRef, val *models.SettingVal) *settingsv1.SettingObject {
	object := val.ToAPI(ref)
	if isSecret(ref, val) && !val.Secret {
		object.Secret = true
		object.Value = ""
	}
	return object
}
