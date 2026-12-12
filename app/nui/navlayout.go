package nui

import (
	"encoding/json"
	"slices"
)

// The sidebar's page entries are the person's to arrange (PLAN-整修 2.2):
// the pinned group in any order, the rest tucked into "⋯ More", which
// opens in place. Settings.NavLayout keeps it, a computer's and a phone's
// apart; a side never arranged is nil there and follows the default.
// Ids are route heads ("home", "board", …). Ids this build does not know
// are kept (a newer build's) and not shown; ids it knows that the stored
// layout lacks (pages added since) join their default group at its end.

// NavSet is one device kind's arrangement.
type NavSet struct {
	Pinned   []string `json:"pinned"`
	More     []string `json:"more"`
	MoreOpen bool     `json:"more_open,omitempty"`
}

// NavLayout is Settings.NavLayout.
type NavLayout struct {
	V       int     `json:"v"`
	Desktop *NavSet `json:"desktop,omitempty"`
	Phone   *NavSet `json:"phone,omitempty"`
}

const navLayoutVersion = 1

// DefaultNav is the arrangement before the person changed it.
func DefaultNav() NavSet {
	return NavSet{
		Pinned: []string{"home", "board", "sessions", "schedule", "deliverables", "routing", "library"},
		More:   []string{"rules", "devices", "agents", "browser"},
	}
}

// navKnown says whether this build has a sidebar entry for id.
func navKnown(id string) bool {
	d := DefaultNav()
	return slices.Contains(d.Pinned, id) || slices.Contains(d.More, id)
}

// ParseNavLayout reads Settings.NavLayout; "" or what does not read (or a
// newer version) is the default everywhere.
func ParseNavLayout(stored string) NavLayout {
	var l NavLayout
	if stored != "" && json.Unmarshal([]byte(stored), &l) != nil || l.V > navLayoutVersion {
		l = NavLayout{}
	}
	l.V = navLayoutVersion
	return l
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
// default), repeats dropped, known ids it lacks added to their default
// group. Unknown ids stay in it (Shown filters them).
func (s *NavSet) Effective() NavSet {
	if s == nil {
		return DefaultNav()
	}
	out := NavSet{MoreOpen: s.MoreOpen}
	seen := map[string]bool{}
	for _, id := range s.Pinned {
		if !seen[id] {
			seen[id] = true
			out.Pinned = append(out.Pinned, id)
		}
	}
	for _, id := range s.More {
		if !seen[id] {
			seen[id] = true
			out.More = append(out.More, id)
		}
	}
	d := DefaultNav()
	for _, id := range d.Pinned {
		if !seen[id] {
			out.Pinned = append(out.Pinned, id)
		}
	}
	for _, id := range d.More {
		if !seen[id] {
			out.More = append(out.More, id)
		}
	}
	return out
}

// Shown are the ids this build can show, in order.
func Shown(ids []string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !navKnown(id) })
}

// MoveNav moves id into the pinned group (toMore false) or into More,
// before the entry before ("" or absent: at the end).
func (s NavSet) MoveNav(id string, toMore bool, before string) NavSet {
	out := NavSet{MoreOpen: s.MoreOpen,
		Pinned: slices.DeleteFunc(slices.Clone(s.Pinned), func(x string) bool { return x == id }),
		More:   slices.DeleteFunc(slices.Clone(s.More), func(x string) bool { return x == id })}
	dst := &out.Pinned
	if toMore {
		dst = &out.More
	}
	i := slices.Index(*dst, before)
	if i < 0 || before == id {
		i = len(*dst)
	}
	*dst = slices.Insert(*dst, i, id)
	if out.Pinned == nil {
		out.Pinned = []string{}
	}
	if out.More == nil {
		out.More = []string{}
	}
	return out
}

// InMore says whether id is tucked into More.
func (s NavSet) InMore(id string) bool { return slices.Contains(s.More, id) }
