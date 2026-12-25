//go:build !js

package pagetest

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

func smallPNG() []byte {
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for i := range img.Pix {
		img.Pix[i] = 180
	}
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// The team messages' composer attaches a pasted image and a dropped file,
// and sends them with the message; the feed shows them.
func TestTeamMessageAttachments(t *testing.T) {
	nui.SetLang("en")
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	a, b := newApp(t, "/board?view=columns")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Team messages"); err != nil {
		t.Fatal(err)
	}
	// The board's state outlives the test: leave the Approvals tab on.
	t.Cleanup(func() { _ = tt.Click("Approvals"); tt.Frame() })
	tt.Frame()
	if err := tt.Click("Message the team"); err != nil {
		t.Fatal(err)
	}
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, smallPNG()))))
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	dir := t.TempDir()
	notes := filepath.Join(dir, "notes.txt")
	_ = os.WriteFile(notes, bytes.Repeat([]byte("n"), 2048), 0o644)
	r, ok := tt.Find("Message the team")
	if !ok || !tt.DropFiles(ui.Point{X: r.X + 20, Y: r.Y + 10}, notes) {
		t.Fatal("the composer took no files")
	}
	tt.Frame()
	if !tt.HasText("notes.txt") || !tt.HasText("2 KB") {
		t.Fatalf("no file chip: %q", tt.Texts())
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		shot(t, tt, filepath.Join(dir, "native-team-composer.png"))
	}
	if err := tt.Click("Message the team"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Here are the notes")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	w, _ := b.Source().Workspace(context.Background())
	m := w.Messages[len(w.Messages)-1]
	if m.Text != "Here are the notes" || len(m.Attachments) != 2 || m.Attachments[0].Mime != "image/png" {
		t.Fatalf("sent %+v", m)
	}
	if !tt.HasText("Image · PNG") || !tt.HasText("File · PLAIN") {
		t.Errorf("the feed shows no attachments: %q", tt.Texts())
	}
	if tt.HasText("notes.txt") {
		t.Error("the composer kept its attachments after sending")
	}
}
