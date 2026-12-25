package library

import (
	"embed"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The items' icons: the GitHub avatar of each one's owner, 64 px, a file
// per owner by its name in lower case, fetched when the catalog is made
// (site/tools/catalog, avatars.go). They are part of the app, so the page
// asks the network for none; an owner newer than the app has a letter.

//go:embed icons
var iconFS embed.FS

var icons = struct {
	sync.Mutex
	m map[string]ui.ImageSource // nil for an owner without one
}{m: map[string]ui.ImageSource{}}

// ownerIcon is an owner's avatar, nil when the app has none.
func ownerIcon(owner string) ui.ImageSource {
	owner = strings.ToLower(owner)
	icons.Lock()
	defer icons.Unlock()
	img, ok := icons.m[owner]
	if ok {
		return img
	}
	if b, err := iconFS.ReadFile("icons/" + owner); err == nil {
		if d, _, err := nui.DecodePicture(b, 0); err == nil {
			img = d
		}
	}
	icons.m[owner] = img
	return img
}

// ownerOf is whose avatar a catalog item has.
func ownerOf(it client.CatalogItem) string {
	if it.Icon != "" {
		return it.Icon
	}
	owner, _, _ := strings.Cut(it.Repo, "/")
	return owner
}

// itemIcon is a catalog item's icon on a tile of size.
func itemIcon(it client.CatalogItem, size float32) ui.Element {
	return iconTile(ownerOf(it), it.Name, size)
}

// iconTile is owner's avatar on a tile, or name's first letter.
func iconTile(owner, name string, size float32) ui.Element {
	k := nui.Tok()
	tile := s.Of(s.Width(size), s.Height(size), s.Radius(size*.24), s.NoShrink(true))
	if img := ownerIcon(owner); owner != "" && img != nil {
		return ui.Image(func() ui.ImageSource { return img }).Fit(ui.Cover).Style(tile, s.BorderWidth(1), s.BorderColor(k.Hairline))
	}
	letter := "?"
	for _, ch := range strings.TrimSpace(name) {
		letter = strings.ToUpper(string(ch))
		break
	}
	return ui.Box().Style(tile, s.Background(k.Well), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Text(letter).Style(s.FontSize(size*.44), s.FontWeight(650), s.TextColor(k.Text2))
	})
}
