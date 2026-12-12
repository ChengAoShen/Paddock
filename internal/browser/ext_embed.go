package browser

import (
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
	"strings"

	"paddock/internal/proc"
)

//go:embed ext
var extFiles embed.FS

// ModeDedicated drives Paddock's isolated Chrome profile; ModeExtension drives
// tabs inside the dedicated "Paddock" tab group of the user's everyday Chrome
// via the MV3 Paddock Browser Bridge extension.
const (
	ModeDedicated = "dedicated"
	ModeExtension = "extension"
)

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
	return dir, nil
}

// LaunchForExtensionInstall materializes the Chrome extension and launches the
// user's everyday Chromium-family browser straight to chrome://extensions so
// they can load or enable the extension in one step.
func (b *Browser) LaunchForExtensionInstall(_ context.Context) (string, error) {
	dir, err := b.EnsureExtension()
	if err != nil {
		return "", err
	}
	inst, err := b.Installed()
	if err != nil {
		return dir, err
	}
	var args []string
	lower := strings.ToLower(inst.Name)
	if strings.Contains(lower, "chromium") || strings.Contains(lower, "brave") {
		args = append(args, "--load-extension="+dir)
	}
	args = append(args, "chrome://extensions")
	cmd := proc.Hide(exec.Command(inst.Path, args...))
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return dir, fmt.Errorf("open %s: %w", inst.Name, err)
	}
	return dir, nil
}
