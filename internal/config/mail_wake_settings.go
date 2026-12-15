package config

import (
	"os"
	"path/filepath"
	"time"

	oconfig "ofam.dev/ochazuke/config"
)

// MailWakeSettings are the keyboard guards for mailbox wake delivery.
type MailWakeSettings struct {
	QuietWindow      time.Duration
	HoldInLiveMode   bool
	GuardUnsubmitted bool
}

// LoadMailWakeSettings reads the current settings.json over safe defaults.
func LoadMailWakeSettings(configDir string) MailWakeSettings {
	out := MailWakeSettings{QuietWindow: 30 * time.Second, HoldInLiveMode: true, GuardUnsubmitted: true}
	if configDir == "" {
		return out
	}
	raw, err := os.ReadFile(filepath.Join(configDir, settingsFileName))
	if err != nil {
		return out
	}
	settings, err := oconfig.LoadSettings(raw, nil)
	if err != nil {
		return out
	}
	seconds := settings.Int("mail.wakeQuietSeconds", int(out.QuietWindow/time.Second))
	if seconds >= 0 && int64(seconds) <= int64((1<<63-1)/time.Second) {
		out.QuietWindow = time.Duration(seconds) * time.Second
	}
	out.HoldInLiveMode = settings.Bool("mail.wakeHoldInLiveMode", out.HoldInLiveMode)
	out.GuardUnsubmitted = settings.Bool("mail.wakeGuardUnsubmittedInput", out.GuardUnsubmitted)
	return out
}
