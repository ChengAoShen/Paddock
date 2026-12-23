package nui

import (
	"encoding/json"
	"slices"
)

// The sidebar's page entries are the person's to arrange (SPEC-界面 §1):
// two groups, Work and Resources, each in any order, any entry hidden one
// by one. Devices is no entry of a group: it has a row of its own, always
// shown (it carries the Hub's offline dot); a stored layout that still
// names it leaves it out. There is no "More". Settings.NavLayout keeps it, a computer's
// and a phone's apart; a side never arranged is nil there and follows the
// default. Ids are route heads ("home", "board", …). Ids this build does
// not know are kept (a newer build's) and not shown; ids it knows that
// the stored layout lacks (pages added since) join their group at its end.
//
// Version 1 had a pinned group and "More"; it is converted once, when read
// (navFromV1).

// NavSet is one device kind's arrangement.
type NavSet struct {
	Work   []string `json:"work"`
	Res    []string `json:"res"`
	Hidden []string `json:"hidden,omitempty"`
}

// NavLayout is Settings.NavLayout.
type NavLayout struct {
	V       int     `json:"v"`
	Desktop *NavSet `json:"desktop,omitempty"`
	Phone   *NavSet `json:"phone,omitempty"`
}

const navLayoutVersion = 2

// DefaultNav is the arrangement before the person changed it: everything
// shown.
func DefaultNav() NavSet {
	return NavSet{
		// No "sessions": the Projects tree is the conversations; its head
		// opens the page of them all (0.0.26).
		Work: []string{"home", "reports", "board", "schedule", "deliverables"},
		// Quotas and Routing are two pages again (0.0.23).
		// Devices has a row of its own (nav.go).
		Res: []string{"quotas", "routing", "agents", "library"},
	}
}

// navKnown says whether this build has a sidebar entry for id.
func navKnown(id string) bool {
	d := DefaultNav()
	return slices.Contains(d.Work, id) || slices.Contains(d.Res, id)
}

// navInRes says whether id's default group is Resources.
func navInRes(id string) bool { return slices.Contains(DefaultNav().Res, id) }

// ParseNavLayout reads Settings.NavLayout; "" or what does not read (or a
// newer version) is the default everywhere. A version 1 layout is
// converted.
func ParseNavLayout(stored string) NavLayout {
	var raw struct {
		V       int             `json:"v"`
		Desktop json.RawMessage `json:"desktop"`
		Phone   json.RawMessage `json:"phone"`
	}
	l := NavLayout{V: navLayoutVersion}
	if stored == "" || json.Unmarshal([]byte(stored), &raw) != nil || raw.V > navLayoutVersion {
		return l
	}
	side := func(b json.RawMessage) *NavSet {
		if len(b) == 0 || string(b) == "null" {
			return nil
		}
		if raw.V < 2 {
			var v1 struct {
				Pinned []string `json:"pinned"`
				More   []string `json:"more"`
			}
			if json.Unmarshal(b, &v1) != nil {
				return nil
			}
			s := navFromV1(v1.Pinned, v1.More)
			return &s
		}
		var s NavSet
		if json.Unmarshal(b, &s) != nil {
			return nil
		}
		return &s
	}
	l.Desktop, l.Phone = side(raw.Desktop), side(raw.Phone)
	return l
}

// navFromV1 converts a version 1 set: every entry is shown again, in its
// group, in the order it had (the pinned ones first, then More's). Rules
// and the browser are no entries now; "routing" was Quotas & Routing and
// is both Quotas and Routing now. Ids not known stay (in Work, unshown).
func navFromV1(pinned, more []string) NavSet {
	s := NavSet{Work: []string{}, Res: []string{}}
	for _, id := range append(slices.Clone(pinned), more...) {
		ids := []string{id}
		switch id {
		case "rules", "browser", "devices":
			continue
		case "routing":
			ids = []string{"quotas", "routing"}
		}
		for _, id := range ids {
			if navInRes(id) {
				s.Res = append(s.Res, id)
			} else {
				s.Work = append(s.Work, id)
			}
		}
	}
	return s
}

// String is the layout as stored; "" when neither side was arranged.
func (l NavLayout) String() string {
	if l.Desktop == nil && l.Phone == nil {
		return ""
	}
	l.V = navLayoutVersion
	b, _ := json.Marshal(l)
	return string(b)
}

// Side is the phone's or the computer's stored set (nil: never arranged).
func (l *NavLayout) Side(phone bool) **NavSet {
	if phone {
		return &l.Phone
	}
	return &l.Desktop
}

// Effective is the set as the sidebar shows it: the stored one (or the
// default), repeats dropped, a known id in its own group only, known ids
// it lacks added to their group. Unknown ids stay (Visible filters them).
func (s *NavSet) Effective() NavSet {
	if s == nil {
		return DefaultNav()
	}
	out := NavSet{Work: []string{}, Res: []string{}}
	seen := map[string]bool{}
	add := func(id string, res bool) {
		if seen[id] || id == "devices" { // a row of its own
			return
		}
		seen[id] = true
		if navKnown(id) {
			res = navInRes(id)
		}
		if res {
			out.Res = append(out.Res, id)
		} else {
			out.Work = append(out.Work, id)
		}
	}
	for _, id := range s.Work {
		add(id, false)
	}
	for _, id := range s.Res {
		add(id, true)
	}
	d := DefaultNav()
	for _, id := range append(d.Work, d.Res...) {
		add(id, navInRes(id))
	}
	for _, id := range s.Hidden {
		if id != "devices" && !slices.Contains(out.Hidden, id) {
			out.Hidden = append(out.Hidden, id)
		}
	}
	return out
}

// Shown are the ids this build can show, in order.
func Shown(ids []string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !navKnown(id) })
}

// Visible are a group's entries as the sidebar shows them: known, not
// hidden.
func (s NavSet) Visible(group []string) []string {
	return slices.DeleteFunc(Shown(group), s.IsHidden)
}

// IsHidden says whether id is hidden.
func (s NavSet) IsHidden(id string) bool { return slices.Contains(s.Hidden, id) }

// HiddenShown are the hidden entries this build knows, in sidebar order.
func (s NavSet) HiddenShown() []string {
	var out []string
	for _, id := range append(Shown(s.Work), Shown(s.Res)...) {
		if s.IsHidden(id) {
			out = append(out, id)
		}
	}
	return out
}

// InRes says whether id sits in the Resources group.
func (s NavSet) InRes(id string) bool { return slices.Contains(s.Res, id) }

func (s NavSet) clone() NavSet {
	return NavSet{Work: slices.Clone(s.Work), Res: slices.Clone(s.Res), Hidden: slices.Clone(s.Hidden)}
}

// MoveNav moves id within its group (Resources when res) before the entry
// before ("" or itself: at the end). An entry stays in its group: when id
// or before is in the other group, nothing moves and ok is false.
func (s NavSet) MoveNav(id string, res bool, before string) (out NavSet, ok bool) {
	out = s.clone()
	dst := &out.Work
	if res {
		dst = &out.Res
	}
	if !slices.Contains(*dst, id) || before != "" && !slices.Contains(*dst, before) {
		return s, false
	}
	*dst = slices.DeleteFunc(*dst, func(x string) bool { return x == id })
	i := slices.Index(*dst, before)
	if i < 0 {
		i = len(*dst)
	}
	*dst = slices.Insert(*dst, i, id)
	return out, true
}

// Hide hides id (an entry of a group: Devices does not hide).
func (s NavSet) Hide(id string) NavSet {
	out := s.clone()
	if navKnown(id) && !out.IsHidden(id) {
		out.Hidden = append(out.Hidden, id)
	}
	return out
}

// Unhide shows id again; "" shows every hidden one.
func (s NavSet) Unhide(id string) NavSet {
	out := s.clone()
	out.Hidden = slices.DeleteFunc(out.Hidden, func(x string) bool { return id == "" || x == id })
	if len(out.Hidden) == 0 {
		out.Hidden = nil
	}
	return out
}
