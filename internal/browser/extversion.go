package browser

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Which extension Chrome runs. A copy loaded by hand from ExtensionDir stays
// the one Chrome read until the person presses its reload button, though the
// files there follow the release; the app then says that it can be updated.
// The extension says its version as it connects and with every check-in, so
// this is known within a minute, and at once after a reload.

// storeOrigin is the extension of the Chrome Web Store, which Chrome updates
// by itself.
const storeOrigin = "chrome-extension://abidpnondpcdonhfeenemhncgiiliafn"

// extSeen is the extension last heard from. Version is "" for one from
// before 0.0.32, which does not say it.
type extSeen struct {
	Version string `json:"version"`
	Origin  string `json:"origin,omitempty"`
}

func (b *Browser) extVersionPath() string { return filepath.Join(b.Dir(), "extension-version.json") }

func (b *Browser) lastExt() (x extSeen, ok bool) {
	raw, err := os.ReadFile(b.extVersionPath())
	return x, err == nil && json.Unmarshal(raw, &x) == nil
}

// noteExt keeps what the extension said of itself. A check-in may come
// without an origin: the one known stays.
func (b *Browser) noteExt(version, origin string) {
	was, ok := b.lastExt()
	now := extSeen{Version: version, Origin: origin}
	if origin == "" {
		now.Origin = was.Origin
	}
	if ok && now == was {
		return
	}
	raw, _ := json.Marshal(now)
	if os.MkdirAll(b.Dir(), 0o700) == nil {
		_ = os.WriteFile(b.extVersionPath(), raw, 0o600)
	}
}

// ExtOutdated reports whether Chrome runs another version of the extension
// than the one in ExtensionDir, which its reload button loads.
func (b *Browser) ExtOutdated() bool {
	x, ok := b.lastExt()
	return ok && b.Settings.EffectiveMode() == ModeExtension && x.Origin != storeOrigin && x.Version != ExtVersion()
}
