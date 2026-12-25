package nui

import (
	"slices"

	s "github.com/egoist/mygo/style"

	"paddock/app/client"
)

// The Overview's widgets (docs/SPEC-界面.md §2, DESIGN-代码结构.md §三):
// each page registers the widgets it offers from its own package
// (RegisterWidgetKind in an init); the Overview (pages/home) only places
// them on its grid (kit/grid) and never draws what is in them.

// WidgetSecretaryIcon is the Icon of a widget whose tile is the Secretary
// Bot's avatar (kit.SecretaryAvatar) instead of a symbol.
const WidgetSecretaryIcon = "paddock"

// WidgetKind is a kind of widget.
type WidgetKind struct {
	Kind string
	// Name is its name, in the views' language.
	Name func() string
	// Icon is a symbol's name (nui/symbols), or WidgetSecretaryIcon; Color
	// is its tile's color.
	Icon  string
	Color s.Color
	// Page is the route a click on the widget goes to; Route, when set,
	// says it from the workspace instead.
	Page  string
	Route func(ws *client.Workspace) string
	// Phone is the route on a phone, where that is another page.
	Phone string
	// Sizes are the sizes the gallery offers ({w, h} in cells); the first
	// is what it is added at by default.
	Sizes [][2]int
	// Count is the number beside its name (wider than one cell), nil or 0
	// for none.
	Count func(ws *client.Workspace) int
	// Draw builds what it shows at w×h cells, under its head (the Overview
	// draws the card and the head). A row or button in it acts on that
	// item itself (and takes the press); a press anywhere else goes to
	// Page.
	Draw func(p *Page, ws *client.Workspace, w, h int)
	// Extra, when set, builds the right end of its head (wider than one
	// cell): a short note, a filter.
	Extra func(p *Page, ws *client.Workspace, w, h int)
}

// GallerySizes are the sizes the gallery offers when a kind names none
// (SPEC §2: 1×1, 2×1, 2×2, 4×2, 4×4).
var GallerySizes = [][2]int{{1, 1}, {2, 1}, {2, 2}, {4, 2}, {4, 4}}

// RouteOf is where a click on the widget goes, on a phone or not.
func (k WidgetKind) RouteOf(ws *client.Workspace, phone bool) string {
	if phone && k.Phone != "" {
		return k.Phone
	}
	if k.Route != nil {
		if r := k.Route(ws); r != "" {
			return r
		}
	}
	return k.Page
}

// SizesOr are its sizes, or GallerySizes.
func (k WidgetKind) SizesOr() [][2]int {
	if len(k.Sizes) > 0 {
		return k.Sizes
	}
	return GallerySizes
}

var widgetKinds []WidgetKind

// widgetOrder is the order the gallery lists kinds in (SPEC §2.1); kinds
// not in it follow in registration order.
var widgetOrder = []string{"bot", "reports", "needs", "quota", "running", "org", "routes", "timeline", "plan", "deliv", "devices", "boardcols"}

// RegisterWidgetKind adds a kind of widget (from a page package's init);
// a kind registered again replaces the first.
func RegisterWidgetKind(k WidgetKind) {
	if i := slices.IndexFunc(widgetKinds, func(o WidgetKind) bool { return o.Kind == k.Kind }); i >= 0 {
		widgetKinds[i] = k
		return
	}
	widgetKinds = append(widgetKinds, k)
	slices.SortStableFunc(widgetKinds, func(a, b WidgetKind) int { return orderOf(a.Kind) - orderOf(b.Kind) })
}

func orderOf(kind string) int {
	if i := slices.Index(widgetOrder, kind); i >= 0 {
		return i
	}
	return len(widgetOrder)
}

// WidgetKinds are the registered kinds, in the gallery's order.
func WidgetKinds() []WidgetKind { return slices.Clone(widgetKinds) }

// WidgetKindOf is the registered kind named kind.
func WidgetKindOf(kind string) (WidgetKind, bool) {
	i := slices.IndexFunc(widgetKinds, func(o WidgetKind) bool { return o.Kind == kind })
	if i < 0 {
		return WidgetKind{}, false
	}
	return widgetKinds[i], true
}
