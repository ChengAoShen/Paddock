package relay

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// SettingsFile is the Hub's remote settings (internal/hubserve) under the Paddock home:
// {"relay": "wss://…" | "off", "listen": ":3537"}.
const SettingsFile = "remote.json"

// Settings are where the Hub listens and which relay it uses.
type Settings struct {
	Relay  string `json:"relay,omitempty"`  // resolved: "" is no relay
	Listen string `json:"listen,omitempty"` // e.g. ":3537"
}

// LoadSettings reads remote.json under home; PADDOCK_RELAY overrides its
// relay, which relay.URL resolves (unset is DefaultURL, "off" is
// none). A missing file is the defaults.
func LoadSettings(home string) (Settings, error) {
	var s Settings
	var err error
	if b, rerr := os.ReadFile(filepath.Join(home, SettingsFile)); rerr == nil {
		if jerr := json.Unmarshal(b, &s); jerr != nil {
			err = fmt.Errorf("%s: %w", SettingsFile, jerr)
		}
	}
	if v := os.Getenv("PADDOCK_RELAY"); v != "" {
		s.Relay = v
	}
	s.Relay = URL(s.Relay)
	if s.Listen == "" {
		s.Listen = ":" + strconv.Itoa(DefaultLANPort)
	}
	return s, err
}
