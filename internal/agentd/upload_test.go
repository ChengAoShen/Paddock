package agentd

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveUpload(t *testing.T) {
	dir := t.TempDir()
	up := FileUpload{Name: "../../notes.md", Data: base64.StdEncoding.EncodeToString([]byte("# notes"))}
	a, err := saveUpload(dir, up)
	if err != nil {
		t.Fatal(err)
	}
	b, err := saveUpload(dir, up)
	if err != nil {
		t.Fatal(err)
	}
	if a != filepath.Join(".paddock", "attachments", "notes.md") || b != filepath.Join(".paddock", "attachments", "notes-2.md") {
		t.Fatalf("paths %q %q", a, b)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, b)); string(got) != "# notes" {
		t.Fatalf("content %q", got)
	}
	if _, err := saveUpload(dir, FileUpload{Name: ".env", Data: "eA=="}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".paddock", "attachments", "file.env")); err != nil {
		t.Fatal("a dot name is renamed:", err)
	}
}
