// Package pairing holds the identities and trust records for remote access:
// the Hub's keys, each device's keys, pairing offers shown as a QR code, the
// Hub's registry of paired devices (names, permissions, revocation) and the
// Hub-signed tokens the relay checks.
//
// Every file is written 0600 under config.Home() (directory 0700).
package pairing

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Files under the Paddock home directory.
const (
	HubFile     = "hub.json"     // the Hub's keys
	DevicesFile = "devices.json" // the Hub's paired devices and open offers
	DeviceFile  = "device.json"  // this machine's device key, as a client
	HubsFile    = "hubs.json"    // the Hubs this device is paired with
)

var b64 = base64.RawURLEncoding

// EncodeKey and DecodeKey convert keys to the URL-safe base64 used in files,
// offers and tokens.
func EncodeKey(k []byte) string { return b64.EncodeToString(k) }

// DecodeKey decodes a 32-byte key.
func DecodeKey(s string) ([]byte, error) {
	k, err := b64.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(k) != 32 {
		return nil, fmt.Errorf("key is %d bytes, want 32", len(k))
	}
	return k, nil
}

// KeyPair is an X25519 key pair: the static key of a Noise handshake.
type KeyPair struct {
	Private []byte
	Public  []byte
}

// NewKeyPair makes a random X25519 key pair.
func NewKeyPair() (KeyPair, error) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return KeyPair{}, err
	}
	return KeyPair{Private: k.Bytes(), Public: k.PublicKey().Bytes()}, nil
}

func keyPairFrom(priv string) (KeyPair, error) {
	raw, err := DecodeKey(priv)
	if err != nil {
		return KeyPair{}, err
	}
	k, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return KeyPair{}, err
	}
	return KeyPair{Private: raw, Public: k.PublicKey().Bytes()}, nil
}

// DeviceID names a device by its static public key: 16 base32 characters
// of its SHA-256, so the registry and the relay agree without a lookup.
func DeviceID(pub []byte) string {
	sum := sha256.Sum256(pub)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:10]))
}

// Hub is the Hub's identity: an Ed25519 key that signs relay tokens (its
// public half, base64url, is the Hub ID and so the relay room name) and an
// X25519 key for Noise.
type Hub struct {
	Name  string
	sign  ed25519.PrivateKey
	Noise KeyPair
}

type hubFile struct {
	Name  string `json:"name"`
	Sign  string `json:"sign_seed"`
	Noise string `json:"noise_private"`
}

// LoadOrCreateHub reads dir/hub.json, creating it with new keys if missing.
func LoadOrCreateHub(dir string) (*Hub, error) {
	path := filepath.Join(dir, HubFile)
	var f hubFile
	err := withLock(path, func() error {
		if err := readJSON(path, &f); err != nil {
			return err
		}
		if f.Sign != "" {
			return nil
		}
		seed := make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			return err
		}
		kp, err := NewKeyPair()
		if err != nil {
			return err
		}
		host, _ := os.Hostname()
		f = hubFile{Name: host, Sign: EncodeKey(seed), Noise: EncodeKey(kp.Private)}
		return writeJSON(path, f)
	})
	if err != nil {
		return nil, err
	}
	seed, err := DecodeKey(f.Sign)
	if err != nil {
		return nil, fmt.Errorf("%s: sign_seed: %w", path, err)
	}
	kp, err := keyPairFrom(f.Noise)
	if err != nil {
		return nil, fmt.Errorf("%s: noise_private: %w", path, err)
	}
	return &Hub{Name: f.Name, sign: ed25519.NewKeyFromSeed(seed), Noise: kp}, nil
}

// NewHub makes an in-memory Hub identity (tests).
func NewHub(name string) (*Hub, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	kp, err := NewKeyPair()
	if err != nil {
		return nil, err
	}
	return &Hub{Name: name, sign: priv, Noise: kp}, nil
}

// ID is the Hub's public signing key, base64url: the relay room name.
func (h *Hub) ID() string { return EncodeKey(h.sign.Public().(ed25519.PublicKey)) }

// Sign signs msg with the Hub's Ed25519 key.
func (h *Hub) Sign(msg []byte) []byte { return ed25519.Sign(h.sign, msg) }

// Device is this machine's identity as a client of Hubs.
type Device struct {
	Name  string
	Noise KeyPair
}

type deviceFile struct {
	Name  string `json:"name"`
	Noise string `json:"noise_private"`
}

// LoadOrCreateDevice reads dir/device.json, creating it if missing.
func LoadOrCreateDevice(dir string) (*Device, error) {
	path := filepath.Join(dir, DeviceFile)
	var f deviceFile
	err := withLock(path, func() error {
		if err := readJSON(path, &f); err != nil {
			return err
		}
		if f.Noise != "" {
			return nil
		}
		kp, err := NewKeyPair()
		if err != nil {
			return err
		}
		host, _ := os.Hostname()
		f = deviceFile{Name: host, Noise: EncodeKey(kp.Private)}
		return writeJSON(path, f)
	})
	if err != nil {
		return nil, err
	}
	kp, err := keyPairFrom(f.Noise)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &Device{Name: f.Name, Noise: kp}, nil
}

// NewDevice makes an in-memory device identity (tests, ephemeral clients).
func NewDevice(name string) (*Device, error) {
	kp, err := NewKeyPair()
	if err != nil {
		return nil, err
	}
	return &Device{Name: name, Noise: kp}, nil
}

// ID is the device ID derived from the device's public key.
func (d *Device) ID() string { return DeviceID(d.Noise.Public) }

// ErrNotFound is returned for an unknown device, offer or Hub.
var ErrNotFound = errors.New("pairing: not found")
