package config

import "github.com/pitabwire/frame/v3/config"

type SettingsConfig struct {
	config.ConfigurationDefault

	SecurelyRunService bool `default:"true" envconfig:"SECURELY_RUN_SERVICE"`

	// Key-encryption keys for secret settings, from a SOPS-managed Secret.
	// There is deliberately no default: the service refuses to start without
	// an active key. Keys are base64 of 32 random bytes. Previous keys
	// (comma-separated id:base64) still unwrap tenant data keys wrapped
	// before a rotation; every new wrap uses the active key.
	KEKActiveID string `env:"SETTINGS_KEK_ACTIVE_ID" envDefault:""`
	KEKActive   string `env:"SETTINGS_KEK_ACTIVE"    envDefault:""`
	KEKPrevious string `env:"SETTINGS_KEK_PREVIOUS"  envDefault:""`
}
