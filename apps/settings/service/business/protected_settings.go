package business

import (
	"strings"

	settingsv1 "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"

	"github.com/antinvestor/service-profile/apps/settings/service/models"
)

// protectedSetting is a setting that is not secret but that only a partition's
// owners and admins may change, after a fresh login. An empty field matches
// any value; at least one must be set.
type protectedSetting struct {
	module, name, object string
}

// protectedSettings lists them all: add a setting here to protect it.
func protectedSettings() []protectedSetting {
	return []protectedSetting{
		// Which payment methods a partition offers (service-payment
		// apps/checkout partition_methods.go): its module, and its name and
		// object under any other module.
		{module: "payment_methods"},
		{name: "checkout", object: "payment_methods"},
	}
}

func (p protectedSetting) matches(module, name, object string) bool {
	same := func(want, got string) bool {
		return want == "" || strings.EqualFold(want, strings.TrimSpace(got))
	}
	return same(p.module, module) && same(p.name, name) && same(p.object, object)
}

// isProtected reports whether a write concerns a protected setting: the one
// its key names, or the stored one it resolved to. Both count, because Set's
// lookup lets a key with empty fields resolve to a fuller one.
func isProtected(key *settingsv1.Setting, stored *models.SettingRef) bool {
	for _, p := range protectedSettings() {
		if p.matches(key.GetModule(), key.GetName(), key.GetObject()) ||
			(stored != nil && p.matches(stored.Module, stored.Name, stored.Object)) {
			return true
		}
	}
	return false
}
