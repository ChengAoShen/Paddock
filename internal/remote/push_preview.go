package remote

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"

	"paddock/internal/pairing"
)

// PushPreview contains private event text. Only sealed previews cross the relay.
type PushPreview struct {
	Title   string
	English string
	Chinese string
}

func validPreviewKey(encoded string) bool {
	key, err := base64.StdEncoding.DecodeString(encoded)
	return err == nil && len(key) == 32
}

func sealPreview(hubID string, target *pairing.PushTarget, preview *PushPreview) string {
	if preview == nil || !validPreviewKey(target.PreviewKey) {
		return ""
	}
	key, _ := base64.StdEncoding.DecodeString(target.PreviewKey)
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCMWithRandomNonce(block)
	body := preview.English
	if target.Language == "zh" {
		body = preview.Chinese
	}
	plaintext, _ := json.Marshal(struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	}{previewLine(preview.Title, 64), previewLine(body, 180)})
	id := sha256.Sum256([]byte(hubID))
	aad := append([]byte("paddock-push-v1"), id[:8]...)
	return base64.StdEncoding.EncodeToString(aead.Seal(id[:8:8], nil, plaintext, aad))
}

func previewLine(s string, limit int) string {
	line, _, _ := strings.Cut(s, "\n")
	runes := []rune(strings.TrimSpace(line))
	if len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return string(runes)
}

func PreviewTitle(parts ...string) string {
	var visible []string
	for _, part := range parts {
		part = previewLine(part, 64)
		if part != "" && !slices.Contains(visible, part) {
			visible = append(visible, part)
		}
	}
	if len(visible) == 0 {
		return "Paddock"
	}
	return strings.Join(visible, " · ")
}

func NewPushPreview(title, english, chinese, detail string) *PushPreview {
	if detail = previewLine(detail, 150); detail != "" {
		english += ": " + detail
		chinese += "：" + detail
	}
	return &PushPreview{Title: title, English: english, Chinese: chinese}
}
