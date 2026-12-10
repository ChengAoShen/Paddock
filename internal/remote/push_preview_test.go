package remote

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"paddock/internal/pairing"
)

func TestSealPreview(t *testing.T) {
	const hub = "test-hub"
	key := make([]byte, 32)
	to := &pairing.PushTarget{PreviewKey: base64.StdEncoding.EncodeToString(key), Language: "zh"}
	preview := NewPushPreview("后端 · Passkey sign-in", "Waiting for approval", "等待审批", "Edit internal/auth/passkey.go\nprivate second line")
	sealed := sealPreview(hub, to, preview)
	if sealed == sealPreview(hub, to, preview) || strings.Contains(sealed, "passkey") {
		t.Fatal("expected randomized ciphertext")
	}
	wire, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(wire) < 36 {
		t.Fatalf("invalid preview envelope: %v", err)
	}
	id := sha256.Sum256([]byte(hub))
	if string(wire[:8]) != string(id[:8]) {
		t.Fatal("wrong Hub key identifier")
	}
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	aad := append([]byte("paddock-push-v1"), wire[:8]...)
	clear, err := gcm.Open(nil, wire[8:20], wire[20:], aad)
	if err != nil {
		t.Fatal(err)
	}
	var msg struct{ Title, Body string }
	if err := json.Unmarshal(clear, &msg); err != nil || msg.Title != preview.Title || msg.Body != "等待审批：Edit internal/auth/passkey.go" {
		t.Fatalf("unexpected preview %+v: %v", msg, err)
	}
	wire[20] ^= 1
	if _, err := gcm.Open(nil, wire[8:20], wire[20:], aad); err == nil {
		t.Fatal("accepted tampered preview")
	}
	if sealPreview(hub, &pairing.PushTarget{}, preview) != "" {
		t.Fatal("sent a preview to a legacy phone")
	}
}
