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
	List []Attachment
	// viewing is the image shown large (its index + 1; 0 none): a click
	// on a thumbnail opens it.
	viewing int
}

// Add attaches an image (six at most) or a file (ten at most).
func (l *Attachments) Add(at Attachment) {
	n := 0
	for _, x := range l.List {
		if x.Image() == at.Image() {
			n++
		}
	}
	if (at.Image() && n >= 6) || (!at.Image() && n >= 10) {
		return
	}
	l.List = append(l.List, at)
}

// Files are the attachments as a message's files.
func (l *Attachments) Files() []client.FileInput {
	var out []client.FileInput
	for _, at := range l.List {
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
func (l *Attachments) Paste(c *ui.Context, a *App) func(text string) bool {
	svc := c.Services()
	return func(text string) bool {
		if text != "" {
			return false
		}
		data := svc.ReadClipboardData(transfer.FileList, transfer.URIList, transfer.PNG)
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
func (l *Attachments) Drop(c *ui.Context, a *App, box ui.Element) {
	files, over := DropFiles(box)
	if len(files) > 0 {
		l.ReadFiles(a, files)
	}
	if over {
		box.Border(2, Tok(c).Accent)
	}
}

// fileDrop is what a file drop zone takes as a native transfer.
var fileDrop = transfer.DropOptions{Formats: []transfer.Format{transfer.FileList, transfer.URIList}, Operations: transfer.Copy}

// DropFiles makes e take files dragged from other apps (Finder,
// Explorer), and returns the paths dropped on it since the last frame and
// whether files are dragged over it now. The toolkit offers files two
// ways: as a native transfer, which every platform tries first (and the
// only one macOS sends), and as a plain file drop where no element took
// the transfer; e takes both, and one drop arrives by one of them.
func DropFiles(e ui.Element) (files []string, over bool) {
	files = e.DroppedFiles()
	over = e.FileDragOver()
	if d, ok := ui.DropData(e, fileDrop); ok {
		if fs, err := d.Data.Files(); err == nil {
			files = append(files, fs...)
		}
	}
	if _, ok := ui.DataDragOver(e, fileDrop); ok {
		over = true
	}
	return files, over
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
func AttachmentsView(c *ui.Context, l *Attachments) {
	k := Tok(c)
	var imgs, files []int
	for i, at := range l.List {
		if at.Image() {
			imgs = append(imgs, i)
		} else {
			files = append(files, i)
		}
	}
	remove := -1
	if len(imgs) > 0 {
		ui.Row(c).Gap(8).PaddingTop(6).Children(func() {
			for _, i := range imgs {
				at := l.List[i]
				ui.Box(c.Key(i)).Size(64, 48).Children(func() {
					if at.Bmp != nil {
						th := ui.ButtonBase(c.Key("view")).Size(64, 48).Label(T("View image")).Tooltip(T("View image"))
						th.Children(func() { ui.Image(c, at.Bmp).Size(64, 48).Fit(ui.Cover).Radius(8).Border(1, k.Hairline) })
						if th.Clicked() {
							l.viewing = i + 1
						}
					} else {
						ui.Box(c).Size(64, 48).Radius(8).Background(k.Well)
					}
					x := ui.ButtonBase(c).Absolute().Top(-6).Right(-6).Size(18, 18).Radius(9).Background(k.FieldBG).
						Shadow(0, 0, 0, 1, k.Hairline).Center().TextColor(k.Text2).Label(T("Remove"))
					x.Children(func() { Icon(c, "xmark", 10) })
					if x.Clicked() {
						remove = i
					}
				})
			}
		})
	}
	if len(files) > 0 {
		ui.Row(c).Gap(6).Wrap().Children(func() {
			for _, i := range files {
				at := l.List[i]
				if FileChip(c.Key(i), at.Name, SizeText(at.Size), true) {
					remove = i
				}
			}
		})
		if slices.ContainsFunc(files, func(i int) bool { return l.List[i].Video() }) {
			ui.Text(c, T("Video: sent as a file; agents can't watch it")).FontSize(FSXs).TextColor(k.Text3)
		}
	}
	if remove >= 0 {
		l.List = append(l.List[:remove:remove], l.List[remove+1:]...)
		l.viewing = 0
	}
	attachmentLarge(c, l)
}

// attachmentLarge shows the attached image being viewed over the window,
// fitted, on black; Close, Escape or a click on it closes it.
func attachmentLarge(c *ui.Context, l *Attachments) {
	if l.viewing <= 0 || l.viewing > len(l.List) || l.List[l.viewing-1].Bmp == nil {
		l.viewing = 0
		return
	}
	at := l.List[l.viewing-1]
	open := true
	GuardDialog(c, &open, nil, func(backdrop, panel ui.Element, closed *bool) {
		ww, wh := c.Size()
		backdrop.Background(ui.RGBA(14, 14, 16, 1)).Padding(0)
		t, r, b, lft := c.SafeArea()
		panel.Size(ww-lft-r, wh-t-b).MaxWidth(ww - lft - r).MaxHeight(wh - t - b).Background(ui.RGBA(14, 14, 16, 1)).Label(T("View image"))
		panel.Children(func() {
			ui.Row(c).Height(48).Padding(0, 10, 0, 16).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Text(c, at.Name).FontSize(FSSm).TextColor(ui.RGBA(255, 255, 255, .8)).SingleLine().Shrink(1)
				ui.Spacer(c)
				x := ui.ButtonBase(c).Size(36, 36).Radius(18).Center().TextColor(ui.RGBA(255, 255, 255, .9)).Label(T("Close"))
				x.Children(func() { Icon(c, "xmark", 16) })
				if x.Clicked() {
					*closed = true
				}
			})
			img := ui.ButtonBase(c.Key("large")).Grow(1).MinHeight(0).Padding(8, 16, 16, 16).Center().Label(T("Close"))
			img.Children(func() { ui.Image(c, at.Bmp).Grow(1).MinHeight(0).FillWidth().Fit(ui.Contain) })
			if img.Clicked() || c.Shortcut(0, ui.KeyEscape) {
				*closed = true
			}
		})
	})
	if !open {
		l.viewing = 0
	}
}

// FileChip is a file attached (.fchip): its name, its size, and a remove
// button when removable; it reports a click on that button.
func FileChip(c *ui.Context, name, size string, removable bool) bool {
	k := Tok(c)
	removed := false
	ui.Row(c).Height(28).MaxWidth(260).Padding(0, 6, 0, 9).Gap(6).Radius(8).Background(k.FieldBG).Border(1, k.Hairline).Shrink(0).Children(func() {
		Icon(c, "doc", 13).TextColor(k.Text2)
		ui.Text(c, name).FontSize(FSSm).TextColor(k.Text).SingleLine().Shrink(1)
		if size != "" {
			ui.Text(c, size).FontSize(FSXs).TextColor(k.Text3).Shrink(0)
		}
		if removable {
			x := ui.ButtonBase(c).Size(18, 18).Radius(9).Center().TextColor(k.Text3).Label(T("Remove"))
			if x.Hovered() {
				x.Background(k.Hover).TextColor(k.Text)
			}
			x.Children(func() { Icon(c, "xmark", 10) })
			removed = x.Clicked()
		}
	})
	return removed
}
