package nui

import (
	"encoding/base64"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The attachments of a composer (the session's, the team messages'):
// images shown as thumbnails, other files as chips, each removable; added
// by the paperclip (a phone's "+"), a drop or a paste, 32 MB each at
// most. A video goes as a file.

// MaxFile is the largest file a message takes (32 MB), as the web's.
const MaxFile = 32 << 20

// Attachment is an image or a file in a composer, read and encoded.
type Attachment struct {
	Name string
	Mime string
	Size int64
	Data string // base64
	Bmp  *ui.Bitmap
	id   int // among its composer's
}

// Equal: what an attachment holds never changes.
func (a Attachment) Equal(b Attachment) bool {
	return a.id == b.id && a.Name == b.Name && a.Size == b.Size
}

func (a Attachment) Image() bool { return strings.HasPrefix(a.Mime, "image/") }

// NewAttachment makes an attachment of bytes. An image larger than the
// model looks at is scaled down to SendSide first; its thumbnail is
// decoded at the size shown (64 by 48 points), not whole.
func NewAttachment(name string, b []byte) Attachment {
	m := mimeOf(name, b)
	if strings.HasPrefix(m, "image/") {
		b, _ = shrinkForSend(m, b)
	}
	at := Attachment{Name: name, Mime: m, Size: int64(len(b)), Data: base64.StdEncoding.EncodeToString(b)}
	if at.Image() {
		at.Bmp, _ = ui.DecodeBitmapScaled(b, composerThumb)
		if at.Bmp == nil {
			at.Bmp, _ = ui.DecodeBitmap(b)
		}
	}
	return at
}

// composerThumb is the side a composer's image thumbnail (64 by 48
// points) is decoded to: enough for a 3x screen.
const composerThumb = 192

// mimeOf is a file's type by its name, else by its bytes.
func mimeOf(name string, b []byte) string {
	if m := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); m != "" {
		m, _, _ = strings.Cut(m, ";")
		return m
	}
	return http.DetectContentType(b)
}

// Attachments are a composer's: six images and ten files at most.
type Attachments struct {
	List *ui.Signal[[]Attachment]
	seq  int
}

// NewAttachments makes an empty list.
func NewAttachments() *Attachments {
	return &Attachments{List: ui.NewSignalFunc([]Attachment(nil), nil)}
}

// Add attaches an image (six at most) or a file (ten at most).
func (l *Attachments) Add(at Attachment) {
	n := 0
	for _, x := range l.List.Peek() {
		if x.Image() == at.Image() {
			n++
		}
	}
	if (at.Image() && n >= 6) || (!at.Image() && n >= 10) {
		return
	}
	l.seq++
	at.id = l.seq
	l.List.Set(append(slices.Clone(l.List.Peek()), at))
}

func (l *Attachments) remove(id int) {
	l.List.Set(slices.DeleteFunc(slices.Clone(l.List.Peek()), func(at Attachment) bool { return at.id == id }))
}

// Clear takes them all away.
func (l *Attachments) Clear() { l.List.Set(nil) }

// Files are the attachments as a message's files.
func (l *Attachments) Files() []client.FileInput {
	var out []client.FileInput
	for _, at := range l.List.Get() {
		out = append(out, client.FileInput{Name: at.Name, Data: at.Data})
	}
	return out
}

// SyncReads reads files on the caller's goroutine (view tests).
var SyncReads bool

// Async runs work off the main thread, or on the caller's goroutine with
// SyncReads (view tests: no goroutine races the frame). work hands its
// result back with App.Update.
func Async(work func()) {
	if SyncReads {
		work()
		return
	}
	go work()
}

// ReadFiles reads files dropped or picked off the main thread, then
// attaches them; a file over 32 MB is left out, and said.
func (l *Attachments) ReadFiles(a *App, paths []string) {
	if len(paths) == 0 {
		return
	}
	add := func(ats []Attachment, big string) {
		for _, at := range ats {
			l.Add(at)
		}
		if big != "" {
			a.Toast(T("{0} is larger than 32 MB.", big))
		}
	}
	read := func() ([]Attachment, string) {
		var ats []Attachment
		big := ""
		for _, path := range paths {
			fi, err := os.Stat(path)
			if err != nil || fi.IsDir() {
				continue
			}
			if fi.Size() > MaxFile {
				big = filepath.Base(path)
				continue
			}
			b, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			ats = append(ats, NewAttachment(filepath.Base(path), b))
		}
		return ats, big
	}
	if SyncReads {
		add(read())
		return
	}
	go func() {
		ats, big := read()
		a.Update(func() { add(ats, big) })
	}()
}

// Paste is a text input's OnPaste: files or an image on the clipboard
// attach; text pastes as text.
func (l *Attachments) Paste(a *App) func(text string) bool {
	c := ui.Current()
	return func(text string) bool {
		if text != "" {
			return false
		}
		data := c.Clipboard().Data(transfer.FileList, transfer.URIList, transfer.PNG)
		if files, err := data.Files(); err == nil && len(files) > 0 {
			l.ReadFiles(a, files)
			return true
		}
		if b, err := data.Read(transfer.PNG); err == nil && len(b) > 0 {
			// read off the main thread, as files are: a screenshot is
			// decoded (and scaled down) before it shows
			name := fmt.Sprintf("pasted-%d.png", time.Now().Unix())
			if SyncReads {
				l.Add(NewAttachment(name, b))
				return true
			}
			go func() {
				at := NewAttachment(name, b)
				a.Update(func() { l.Add(at) })
			}()
			return true
		}
		return false
	}
}

// Drop takes files dropped on box, and rings it while they are dragged
// over it.
func (l *Attachments) Drop(a *App, box ui.Element) {
	over := ui.NewSignal(false)
	DropFiles(box, over, func(files []string) { l.ReadFiles(a, files) })
	box.Style(s.When(over, s.BorderWidth(2), s.BorderColor(tokens.Accent)))
}

// fileDrop is what a file drop zone takes as a native transfer.
var fileDrop = transfer.DropOptions{Formats: []transfer.Format{transfer.FileList, transfer.URIList}, Operations: transfer.Copy}

// DropFiles makes e take files dragged from other apps (Finder,
// Explorer): take gets the paths dropped on it, and over (nil for none)
// tells whether files are dragged over it now. The toolkit offers files
// two ways: as a native transfer, which every platform tries first (and
// the only one macOS sends), and as a plain file drop where no element
// took the transfer; e takes both, and one drop arrives by one of them.
func DropFiles(e ui.Element, over *ui.Signal[bool], take func(files []string)) {
	hover := func(on bool) {
		if over != nil {
			over.Set(on)
		}
	}
	drop := func(files []string) {
		hover(false)
		if len(files) > 0 {
			take(files)
		}
	}
	e.OnFileDrop(drop).OnFileDragOver(hover).
		OnDataDrop(fileDrop, func(d transfer.Drop) {
			files, _ := d.Data.Files()
			drop(files)
		}).
		OnDataDragOver(func(_ transfer.Offer, on bool) { hover(on) })
}

// PickFiles opens the system's file dialog; images: the phone's photo
// library, photos and videos. Tests replace it.
var PickFiles = func(images bool) ([]string, error) {
	o := mygo.OpenDialogOptions{Multiple: true}
	if images {
		o.Filters = []mygo.FileFilter{{Name: "Images", MIMETypes: []string{"image/*"}}}
	}
	return mygo.Dialog.Open(o)
}

// Pick has the person choose files to attach.
func (l *Attachments) Pick(a *App, images bool) {
	go func() {
		paths, err := PickFiles(images)
		a.Update(func() {
			if err != nil {
				a.Toast(ErrText(err))
				return
			}
			l.ReadFiles(a, paths)
		})
	}()
}

// CapturePhoto has the person take a photo with the camera and returns
// the path of its JPEG, "" when they went back. A phone sets it; nil
// where there is no camera to ask.
var CapturePhoto func() (string, error)

// Capture attaches a photo the person takes with the camera.
func (l *Attachments) Capture(a *App) {
	capture := CapturePhoto
	if capture == nil {
		return
	}
	go func() {
		path, err := capture()
		a.Update(func() {
			if err != nil {
				a.Toast(ErrText(err))
				return
			}
			if path != "" {
				l.ReadFiles(a, []string{path})
			}
		})
	}()
}

// Video is whether the attachment is a video, which goes as a file: no
// agent watches one. Its name tells too: a phone has no table of types,
// and a QuickTime movie's bytes do not say video.
func (a Attachment) Video() bool {
	switch strings.ToLower(filepath.Ext(a.Name)) {
	case ".mov", ".mp4", ".m4v", ".webm", ".mkv", ".avi", ".3gp", ".hevc":
		return true
	}
	return strings.HasPrefix(a.Mime, "video/")
}

// AttachmentsView shows the attachments: the images as thumbnails, the
// files as chips with their sizes, each with its remove button. Under a
// video's chip a line says the agents cannot watch it.
func AttachmentsView(l *Attachments) {
	k := Tok()
	some := func(image bool) func() []Attachment {
		return func() []Attachment {
			return slices.DeleteFunc(slices.Clone(l.List.Get()), func(at Attachment) bool { return at.Image() != image })
		}
	}
	imgs, files := some(true), some(false)
	key := func(at Attachment) int { return at.id }
	ui.Show(func() bool { return len(imgs()) > 0 }, func() {
		ui.Row().Style(s.Gap(8), s.Padding(6, 0, 0, 0)).Children(func() {
			ui.For(imgs, key, func(at Attachment) {
				thumb := s.Of(s.Width(64), s.Height(48), s.Radius(8))
				ui.Box().Style(s.Width(64), s.Height(48)).Children(func() {
					if at.Bmp != nil {
						open := ui.NewSignal(false)
						ui.ButtonBase().Style(s.Width(64), s.Height(48)).Label(T("View image")).Tooltip(T("View image")).Children(func() {
							ui.Image(at.Bmp).Fit(ui.Cover).Style(thumb, s.BorderWidth(1), s.BorderColor(k.Hairline))
						}).OnClick(func() { open.Set(true) })
						attachmentLarge(at, open)
					} else {
						ui.Box().Style(thumb, s.Background(k.Well))
					}
					ui.ButtonBase().Style(s.Position(s.Absolute), s.Top(-6), s.Right(-6), s.Width(18), s.Height(18), s.Radius(9), s.Background(k.FieldBG), s.Shadow(s.BoxShadow{Spread: 1, Color: k.Hairline}), s.Align(s.Center), s.Justify(s.Center), s.TextColor(k.Text2)).Label(T("Remove")).
						Children(func() { Icon("xmark", 10) }).OnClick(func() { l.remove(at.id) })
				})
			})
		})
	})
	ui.Show(func() bool { return len(files()) > 0 }, func() {
		ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
			ui.For(files, key, func(at Attachment) { FileChip(at.Name, SizeText(at.Size), func() { l.remove(at.id) }) })
		})
		ui.Show(func() bool { return slices.ContainsFunc(files(), Attachment.Video) }, func() {
			Faint(T("Video: sent as a file; agents can't watch it"))
		})
	})
}

// attachmentLarge shows an attached image over the window while open,
// fitted, on black; Close, Escape or a click on it closes it. It shows
// the image that is sent, decoded as it opens and dropped as it closes;
// the thumbnail stands in until then. Its top row is below the window's
// title bar, which the system's buttons are on and which drags the window.
func attachmentLarge(at Attachment, open *ui.Signal[bool]) {
	c := ui.Current()
	size, safe, bar := c.Size(), c.SafeArea(), c.TitleBar()
	black := s.Background(s.RGB(14, 14, 16))
	GuardDialog(open, func(backdrop, panel ui.Element, done func()) {
		backdrop.Style(black)
		w := func() float32 { in := safe.Get(); return size.Get().Width - in.Left - in.Right }
		h := func() float32 { in := safe.Get(); return size.Get().Height - in.Top - in.Bottom }
		top := func() s.Edges { return s.Pad(max(bar.Get().Height-safe.Get().Top, 0), 0, 0, 0) }
		panel.Style(black, s.Width(w), s.Height(h), s.MaxWidth(w), s.MaxHeight(h), s.Padding(top)).Label(T("View image"))
		img := ui.NewSignal(at.Bmp)
		Async(func() {
			b, err := base64.StdEncoding.DecodeString(at.Data)
			if err != nil || len(b) == 0 {
				return
			}
			if full, err := ui.DecodeBitmap(b); err == nil {
				c.Post(func() { img.Set(full) })
			}
		})
		ui.Row().Style(s.Height(48), s.Padding(0, 10, 0, 16), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(at.Name).Style(s.FontSize(FSSm), s.TextColor(s.RGBA(255, 255, 255, .8)), s.SingleLine(true), s.Shrink(1))
			ui.Spacer()
			ui.ButtonBase().Style(s.Width(36), s.Height(36), s.Radius(18), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.RGBA(255, 255, 255, .9))).Label(T("Close")).
				Children(func() { Icon("xmark", 16) }).OnClick(done)
		})
		ui.ButtonBase().Style(s.Grow(1), s.MinHeight(0), s.Padding(8, 16, 16, 16), s.Align(s.Center), s.Justify(s.Center)).Label(T("Close")).Children(func() {
			ui.Image(func() ui.ImageSource { return img.Get() }).Fit(ui.Contain).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
		}).OnClick(done)
	})
}

// FileChip is a file attached (.fchip): its name, its size, and a remove
// button that runs remove (nil for none).
func FileChip(name, size string, remove func()) ui.Element {
	k := Tok()
	return ui.Row().Style(s.Height(28), s.MaxWidth(260), s.Padding(0, 6, 0, 9), s.Gap(6), s.Radius(8), s.Background(k.FieldBG), s.BorderWidth(1), s.BorderColor(k.Hairline), s.NoShrink(true)).Children(func() {
		Icon("doc", 13).Style(s.TextColor(k.Text2))
		ui.Text(name).Style(s.FontSize(FSSm), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1))
		if size != "" {
			Faint(size).Style(s.NoShrink(true))
		}
		if remove != nil {
			ui.ButtonBase().Style(s.Width(18), s.Height(18), s.Radius(9), s.Align(s.Center), s.Justify(s.Center), s.TextColor(k.Text3), s.Hover(s.Background(k.Hover), s.TextColor(k.Text))).Label(T("Remove")).
				Children(func() { Icon("xmark", 10) }).OnClick(remove)
		}
	})
}
