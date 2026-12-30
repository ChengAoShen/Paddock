package browser

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"paddock/internal/proc"
)

//go:embed ext
var extFiles embed.FS

// ModeDedicated drives Paddock's isolated Chrome profile; ModeExtension drives
// tabs inside the dedicated "Paddock" tab group of the user's everyday Chrome
// via Paddock's MV3 Chrome extension.
const (
	ModeDedicated = "dedicated"
	ModeExtension = "extension"
)

// ExtVersion is the version of the extension Paddock carries.
func ExtVersion() string {
	var m struct {
		Version string `json:"version"`
	}
	raw, _ := extFiles.ReadFile("ext/manifest.json")
	_ = json.Unmarshal(raw, &m)
	return m.Version
}

// ExtensionDir is where Paddock materializes its unpacked Chrome MV3 extension.
func (b *Browser) ExtensionDir() string { return filepath.Join(b.Dir(), "extension") }

func (b *Browser) extTokenPath() string { return filepath.Join(b.Dir(), "ext-token") }

// ExtPort is the loopback port of the extension's transparent CDP bridge.
func (b *Browser) ExtPort() int {
	p := b.Port() + 1000
	if p > 65000 {
		p = 40000 + (p % 20000)
	}
	return p
}

// ExtEndpoint is the HTTP endpoint of the extension CDP bridge.
func (b *Browser) ExtEndpoint() string { return fmt.Sprintf("http://127.0.0.1:%d", b.ExtPort()) }

// ExtToken returns (creating if needed) the per-home 32-byte hex pairing token
// that authenticates the Chrome extension to Paddock's loopback bridge.
func (b *Browser) ExtToken() (string, error) {
	if raw, err := os.ReadFile(b.extTokenPath()); err == nil {
		if tok := strings.TrimSpace(string(raw)); len(tok) >= 32 {
			return tok, nil
		}
	}
	if err := os.MkdirAll(b.Dir(), 0o700); err != nil {
		return "", err
	}
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(buf[:])
	if err := os.WriteFile(b.extTokenPath(), []byte(tok+"\n"), 0o600); err != nil {
		return "", err
	}
	return tok, nil
}

// EnsureExtension writes the embedded MV3 extension files and its local
// bridge config.json into ExtensionDir(), returning the folder path.
func (b *Browser) EnsureExtension() (string, error) {
	return b.EnsureExtensionAt(fmt.Sprintf("ws://127.0.0.1:%d/ext/ws", b.ExtPort()))
}

// EnsureExtensionAt materializes the extension configured to connect to bridgeWSURL.
func (b *Browser) EnsureExtensionAt(bridgeWSURL string) (string, error) {
	dir := b.ExtensionDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tok, err := b.ExtToken()
	if err != nil {
		return "", err
	}
	err = fs.WalkDir(extFiles, "ext", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel := strings.TrimPrefix(path, "ext")
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" {
			return nil
		}
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o700)
		}
		data, err := extFiles.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o600)
	})
	if err != nil {
		return "", err
	}
	cfg, _ := json.MarshalIndent(map[string]string{
		"bridgeUrl": bridgeWSURL,
		"token":     tok,
	}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "config.json"), append(cfg, '\n'), 0o600); err != nil {
		return "", err
	}
	if err := b.writeExtensionZip(dir); err != nil {
		return "", err
	}
	return dir, nil
}

// ExtensionZip is paddock-extension.zip, the same extension as one file,
// beside the unpacked folder.
func (b *Browser) ExtensionZip() string {
	return filepath.Join(b.Dir(), "paddock-extension.zip")
}

func (b *Browser) writeExtensionZip(dir string) error {
	tmp := b.ExtensionZip() + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		w, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, b.ExtensionZip())
}

// LaunchForExtensionInstall materializes the Chrome extension (folder and
// zip) and opens the user's everyday Chromium-family browser on
// chrome://extensions, returning the folder.
func (b *Browser) LaunchForExtensionInstall(ctx context.Context) (string, error) {
	dir, err := b.EnsureExtension()
	if err != nil {
		return "", err
	}
	return dir, b.OpenExtensionsPage(ctx)
}

// OpenExtensionsPage opens chrome://extensions in the user's browser. On
// macOS the browser's own binary, started a second time, hands the URL to the
// running instance and chrome:// is dropped, so it goes through `open -a`.
func (b *Browser) OpenExtensionsPage(context.Context) error { return b.openPage("chrome://extensions") }

// StoreURL is the extension's page in the Chrome Web Store.
const StoreURL = "https://chromewebstore.google.com/detail/paddock/abidpnondpcdonhfeenemhncgiiliafn"

// OpenStorePage opens the extension's page in the Chrome Web Store, in the
// user's Chrome (their default browser may be another).
func (b *Browser) OpenStorePage(context.Context) error { return b.openPage(StoreURL) }

func (b *Browser) openPage(page string) error {
	inst, err := b.Installed()
	if err != nil {
		return err
	}
	name, args := openPageCommand(runtime.GOOS, inst, page)
	cmd := proc.Hide(exec.Command(name, args...))
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open %s: %w", inst.Name, err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// openPageCommand is the command that opens page in inst.
func openPageCommand(goos string, inst Install, page string) (string, []string) {
	if goos == "darwin" {
		if i := strings.Index(inst.Path, ".app/"); i >= 0 {
			return "open", []string{"-a", inst.Path[:i+len(".app")], page}
		}
	}
	return inst.Path, []string{page}
}
