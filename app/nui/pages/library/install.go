package library

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// form is what the person filled in for an item: the values it asks for,
// and the skills of a collection taken out of its install.
type form struct {
	values   map[string]*ui.Signal[string] // by name, secrets and others alike
	unpicked *ui.Signal[map[string]bool]
}

func (p *page) form(it client.CatalogItem) *form {
	f := p.forms[it.ID]
	if f == nil {
		f = &form{values: map[string]*ui.Signal[string]{}, unpicked: ui.NewSignalFunc(map[string]bool{}, nil)}
		for _, x := range append(append([]client.CatalogSecret(nil), it.Secrets...), it.Params...) {
			f.values[x.Name] = ui.NewSignal("")
		}
		p.forms[it.ID] = f
	}
	return f
}

// missing says a value it needs is not filled in.
func (f *form) missing(it client.CatalogItem) bool {
	empty := func(x client.CatalogSecret) bool { return strings.TrimSpace(f.values[x.Name].Get()) == "" }
	for _, x := range it.Secrets {
		if !x.Optional && empty(x) {
			return true
		}
	}
	for _, x := range it.Params {
		if empty(x) {
			return true
		}
	}
	return false
}

func (f *form) read(fields []client.CatalogSecret) map[string]string {
	out := map[string]string{}
	for _, x := range fields {
		out[x.Name] = f.values[x.Name].Peek()
	}
	return out
}

// picked are the skills of a collection picked in its detail, nil for all
// (or a single skill).
func (f *form) picked(it client.CatalogItem) []string {
	off := f.unpicked.Get()
	if len(it.Skills) == 0 || len(off) == 0 {
		return nil
	}
	var out []string
	for _, x := range it.Skills {
		if !off[x.Name] {
			out = append(out, x.Name)
		}
	}
	return out
}

// planKey names the plan of it with the skills picked.
func planKey(it client.CatalogItem, skills []string) string {
	return "catalog-plan:" + it.ID + "|" + strings.Join(skills, ",")
}

// install installs (or updates) an item in the background, of a
// collection the skills picked in its detail; the card and the detail
// show it busy meanwhile. undo offers, once it is in, a toast to take it
// out again (the one-click install from a card).
func (p *page) install(it client.CatalogItem, undo bool) {
	f := p.form(it)
	o := client.CatalogInstallOptions{Secrets: f.read(it.Secrets), Params: f.read(it.Params), Skills: f.picked(it)}
	p.change(it, installing, func(ctx context.Context, li client.LibraryAPI) error { return li.InstallCatalog(ctx, it.ID, o) }, func(ok bool) {
		switch {
		case undo && ok:
			p.App.ToastAction(nui.T("Installed {0}", it.Name), nui.T("Undo"), func() { p.remove(it) })
		case undo:
			p.openDetail(it.ID) // the card has no room: the detail says why
		}
	})
}

// remove takes an installed item out of the library and the programs.
func (p *page) remove(it client.CatalogItem) {
	p.change(it, removing, func(ctx context.Context, li client.LibraryAPI) error { return li.RemoveCatalog(ctx, it.ID) }, nil)
}

// change does one thing with an item at a time.
func (p *page) change(it client.CatalogItem, what work, do func(context.Context, client.LibraryAPI) error, done func(ok bool)) {
	li := p.api()
	if li == nil || p.work.Peek()[it.ID] != 0 {
		return
	}
	put(p.work, it.ID, what)
	put(p.errs, it.ID, "")
	plan := planKey(it, p.form(it).picked(it))
	p.App.Background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		err := do(ctx, li)
		cancel()
		p.App.Update(func() {
			put(p.work, it.ID, 0)
			if err != nil {
				put(p.errs, it.ID, errWords(err, it))
			}
			if done != nil {
				done(err == nil)
			}
			p.App.Reload("catalog")
			p.App.Reload(plan)
			p.App.Refresh()
		})
	})
}

// oneClick says a card's pill installs at once: a skill with no risk
// note, of a collection only one of up to five skills. Others (every MCP
// server: it runs a program and may need keys) open the detail first.
func oneClick(it client.CatalogItem) bool {
	return it.Kind == "skill" && it.Risk.En == "" && len(it.Skills) <= 5 && !it.Update()
}

// errWords says why an install or removal failed, in plain words.
func errWords(err error, it client.CatalogItem) string {
	var ce *client.CatalogError
	if !errors.As(err, &ce) {
		if errors.Is(err, client.ErrOldHub) {
			return nui.T("This Hub needs updating to install from the catalog.")
		}
		return nui.ErrText(err)
	}
	switch ce.Code {
	case "offline":
		return nui.T("Could not reach GitHub to download it. Check the network (or the proxy in Settings) and try again.")
	case "repo-gone":
		return nui.T("Its repository is gone or private now.")
	case "commit-gone":
		return nui.T("Its repository no longer has the version the catalog pins.")
	case "too-large":
		return nui.T("It is too large to install (over the size or file limit).")
	case "unsafe":
		return nui.T("Its files hold a link or a path outside its folder: refused.")
	case "name-mismatch":
		return nui.T("Its SKILL.md names another skill than the catalog does: not installed.")
	case "no-program":
		if it.Kind == "mcp" {
			return nui.T("No agent program on the Hub takes MCP servers.")
		}
		return nui.T("No agent program on the Hub takes skills.")
	case "conflict":
		return nui.T("The library already has one by this name from elsewhere. Remove it first.")
	case "edited":
		return nui.T("It was changed in the library since it was installed. Remove it and install it again.")
	case "missing":
		return nui.T("Fill in the values it needs first.")
	case "manual":
		return nui.T("It is set up by hand from its repository.")
	case "no-catalog":
		return nui.T("The catalog cannot be reached")
	case "hub":
		return nui.T("The Hub does not answer.")
	}
	return ce.Msg
}
