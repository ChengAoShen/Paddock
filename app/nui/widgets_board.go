package nui

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// What the board's views share (pages/board, its graph, timeline and
// columns, the approvals) and other pages may use: the board's filters,
// short paths, a few formats of lib.ts, the multi-choice dropdown and an
// agent's state pill. The sort and the graph's layout are package
// board/graph's Prefs.

// ── The board's filters, in the route query ───────────────────
//   /board?view=graph|timeline|columns&project=<id>[,<id>]&status=running,waiting,error,done&agent=<program>[,…]&device=<name>[,…]

// BoardFilters are the board's filters (canvas.tsx BoardFilters).
type BoardFilters struct {
	Project, Status, Agent, Device []string
}

// BoardFilterKeys are the query's names of the filters, in the bar's order.
var BoardFilterKeys = []string{"project", "status", "agent", "device"}

// BoardFiltersOf reads the filters from a page's query.
func BoardFiltersOf(p *Page) BoardFilters {
	return BoardFilters{
		Project: projectFilter(p.Query("project")), Status: projectFilter(p.Query("status")),
		Agent: projectFilter(p.Query("agent")), Device: projectFilter(p.Query("device")),
	}
}

// Get is one filter's values by its query name.
func (f *BoardFilters) Get(key string) *[]string {
	switch key {
	case "project":
		return &f.Project
	case "status":
		return &f.Status
	case "agent":
		return &f.Agent
	}
	return &f.Device
}

// Any tells whether any filter is set.
func (f BoardFilters) Any() bool {
	return len(f.Project)+len(f.Status)+len(f.Agent)+len(f.Device) > 0
}

// BoardQuery is the board's path with some query parameters changed
// (canvas.tsx setBoardQuery): "" or nil removes one; the task goes.
//
//	p.Go(nui.BoardQuery(p, map[string]string{"view": "timeline"}))
func BoardQuery(p *Page, patch map[string]string) string {
	keys := []string{"view", "project", "status", "agent", "device"}
	vals := map[string]string{}
	for _, k := range keys {
		vals[k] = p.Query(k)
	}
	for k, v := range patch {
		vals[k] = v
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	var q []string
	for _, k := range keys {
		if v := vals[k]; v != "" {
			q = append(q, k+"="+v)
		}
	}
	if len(q) == 0 {
		return "/board"
	}
	return "/board?" + strings.Join(q, "&")
}

// Keep is what the filters keep, nil when there are none (filterKeep).
func (f BoardFilters) Keep(w *client.Workspace) func(client.Agent) bool {
	if !f.Any() {
		return nil
	}
	proj := map[string]string{}
	for _, t := range w.Tasks {
		proj[t.ID] = t.ProjectID
	}
	pending := ApprovalsOf(w)
	return func(a client.Agent) bool {
		if len(f.Project) > 0 && !slices.Contains(f.Project, proj[a.TaskID]) {
			return false
		}
		if len(f.Agent) > 0 && !slices.Contains(f.Agent, a.Program) {
			return false
		}
		dev := a.Device
		if dev == "" {
			dev = w.Hub.Name
		}
		if len(f.Device) > 0 && !slices.Contains(f.Device, dev) {
			return false
		}
		if len(f.Status) > 0 {
			ok := false
			for _, st := range f.Status {
				switch st {
				case "running":
					ok = ok || a.Status == client.StatusRunning || a.Status == client.StatusStarting
				case "waiting":
					ok = ok || a.Status == client.StatusWaiting || pending[a.ID] > 0
				case "done":
					ok = ok || a.Status == client.StatusDone
				default:
					ok = ok || string(a.Status) == st
				}
			}
			if !ok {
				return false
			}
		}
		return true
	}
}

// ApprovalsOf counts the approvals waiting for each session.
func ApprovalsOf(w *client.Workspace) map[string]int {
	m := map[string]int{}
	for _, p := range w.Approvals {
		m[p.SessionID]++
	}
	return m
}

// StatusOrder ranks statuses for sorting tasks (lib.ts statusOrder).
var StatusOrder = map[client.Status]int{
	client.StatusWaiting: 0, client.StatusError: 1, client.StatusRunning: 2, client.StatusStarting: 2,
	client.StatusQueued: 3, client.StatusIdle: 4, client.StatusDone: 5, client.StatusStopped: 6,
}

// SortTasks orders tasks by status, then the latest first (board.tsx).
func SortTasks(w *client.Workspace) []client.Task {
	out := append([]client.Task(nil), w.Tasks...)
	ord := func(s client.Status) int {
		if o, ok := StatusOrder[s]; ok {
			return o
		}
		return 9
	}
	sort.SliceStable(out, func(i, j int) bool {
		if d := ord(out[i].Status) - ord(out[j].Status); d != 0 {
			return d < 0
		}
		return out[i].Updated.After(out[j].Updated)
	})
	return out
}

// ── Text ────────────────────────────────────────────────────

var pathRe = regexp.MustCompile(`\b(?:https?://)?[\w@.~+-]+(?:/[\w@.~%+=-]*){2,}`)

// ShortPaths cuts the paths and links of a one-line status to what tells
// them apart (lib.ts shortPaths): internal/auth/passkey.go → passkey.go,
// https://stripe.com/docs/api → stripe.com/…/api. Give the full text in a
// tooltip.
func ShortPaths(s string) string {
	return pathRe.ReplaceAllStringFunc(s, func(m string) string {
		url := ""
		if strings.HasPrefix(m, "http://") || strings.HasPrefix(m, "https://") {
			url = m[strings.Index(m, "//")+2:]
		}
		src := m
		if url != "" {
			src = url
		}
		var parts []string
		for _, p := range strings.Split(src, "/") {
			if p != "" {
				parts = append(parts, p)
			}
		}
		if len(parts) == 0 {
			return m
		}
		if url != "" {
			if len(parts) > 2 {
				return parts[0] + "/…/" + parts[len(parts)-1]
			}
			return strings.Join(parts, "/")
		}
		return parts[len(parts)-1]
	})
}

// SubAgents says how many sub-agents: "1 sub-agent", "3 sub-agents".
func SubAgents(n int) string {
	if n == 1 {
		return T("1 sub-agent")
	}
	return T("{0} sub-agents", n)
}

// Clock is a time of day as the pages write it (lib.ts clock): "02:30 PM",
// "14:30" in Chinese.
func Clock(t time.Time) string {
	if Lang() == "zh" {
		return t.Local().Format("15:04")
	}
	return t.Local().Format("03:04 PM")
}

// ResetText says when a quota window resets (lib.ts resetText): the time
// of day within a day, else the date.
func ResetText(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	l := at.Local()
	soon := time.Until(at) < 24*time.Hour
	if Lang() == "zh" {
		if soon {
			return l.Format("15:04") + " 重置"
		}
		return fmt.Sprintf("%d 月 %d 日重置", int(l.Month()), l.Day())
	}
	if soon {
		return "resets " + l.Format("15:04")
	}
	return "resets " + l.Format("Jan 2")
}

// WindowNames are quota windows' names (lib.ts windowName), English.
var WindowNames = map[string]string{
	"5h": "5h", "weekly": "Week", "week": "Week", "daily": "Day", "day": "Day", "monthly": "Month", "month": "Month",
	"balance": "Balance", "requests": "Requests", "": "Usage",
}

// QuotaWindowName gives the localized label, including any model scope.
func QuotaWindowName(w client.QuotaWindow) string {
	name, ok := WindowNames[w.Kind]
	if !ok {
		name = w.Kind
	}
	name = T(name)
	if w.Scope != "" {
		name += " · " + T(w.Scope)
	}
	return name
}

// CreditsText is what an account holds besides its windows (a ChatGPT
// account's credits), for its card and Routing: "Credits · 350 left",
// "Credits · unlimited", "Credits · none left"; "" when nothing is told.
func CreditsText(cr *client.Credits) string {
	switch {
	case cr == nil:
		return ""
	case cr.Unlimited:
		return T("Credits · unlimited")
	case cr.Told && cr.Balance > 0:
		return T("Credits · {0} left", strconv.FormatFloat(math.Round(cr.Balance*100)/100, 'f', -1, 64))
	case cr.On:
		return T("Credits · some left")
	}
	return T("Credits · none left")
}

// Money is a cost (lib.ts money): "$5.21", "$120".
func Money(usd float64) string {
	if usd >= 100 {
		return fmt.Sprintf("$%.0f", usd)
	}
	return fmt.Sprintf("$%.2f", usd)
}

// Tightest is an account's most used quota window (ui.tsx tightest).
func Tightest(ws []client.QuotaWindow) (client.QuotaWindow, bool) {
	best, ok := client.QuotaWindow{}, false
	now := time.Now()
	for _, w := range ws {
		w = w.Current(now)
		if w.Kind != "balance" && (!ok || w.UsedPercent > best.UsedPercent) {
			best, ok = w, true
		}
	}
	if !ok && len(ws) > 0 {
		return ws[0], true
	}
	return best, ok
}

var vendorColors = map[string]string{
	"claude": "#d97757", "claudecode": "#d97757", "anthropic": "#d97757", "openai": "#10a37f", "codex": "#10a37f", "chatgpt": "#10a37f",
	"gemini": "#4c7cf3", "geminicli": "#4c7cf3", "antigravity": "#4c7cf3", "google": "#4c7cf3", "githubcopilot": "#24292f", "copilot": "#24292f",
	"zhipu": "#3859ff", "zai": "#3859ff", "glm": "#3859ff", "minimax": "#e8336e", "hunyuan": "#0052d9", "kimi": "#111111", "moonshot": "#111111",
	"volcengine": "#3c6df0", "doubao": "#3c6df0", "deepseek": "#4d6bfe", "qwen": "#615ced", "bailian": "#615ced", "opencode": "#6e6e73",
	"xai": "#111111", "grok": "#111111", "mistral": "#fa520f", "openrouter": "#6467f2", "ollama": "#111111", "stepfun": "#005aff",
}

// VendorColor is a vendor's color for bars (ui.tsx vendorColor), or def.
func VendorColor(icon string, def ui.Color) ui.Color {
	if h, ok := vendorColors[strings.ToLower(icon)]; ok {
		return ui.Hex(h)
	}
	return def
}

// ClipName shortens a name to about twelve Latin letters or as many
// CJK characters as fit (canvas_nodes.tsx clipName).
func ClipName(s string) string {
	w := 0.0
	rs := []rune(s)
	for i, r := range rs {
		if r >= 0x2e80 && r <= 0x9fff || r >= 0xac00 && r <= 0xd7af || r >= 0xf900 && r <= 0xfaff || r >= 0xff00 && r <= 0xffef {
			w++
		} else {
			w += .6
		}
		if w > 12.01 {
			return strings.TrimRight(string(rs[:i]), " ") + "…"
		}
	}
	return s
}

// Can tells whether this device may do what needs a permission on the Hub
// (lib.ts can): "view", "approve" or "full".
func Can(w *client.Workspace, need string) bool {
	rank := map[string]int{"view": 1, "approve": 2, "full": 3}
	p := "full"
	if w != nil && w.Hub.Perm != "" {
		p = w.Hub.Perm
	}
	return rank[p] >= rank[need]
}

// ── An agent's state ────────────────────────────────────────

// StatePill is an agent's state in the mockup's words (board.tsx
// StatePill): offline, waiting for approval, coordinating, or its status.
func StatePill(c *ui.Context, a client.Agent, w *client.Workspace) ui.Element {
	waiting := 0
	for _, p := range w.Approvals {
		if p.SessionID == a.ID {
			waiting++
		}
	}
	if a.Offline {
		return Pill(c, T("Offline"), ToneWarn)
	}
	if IsHistory(a) {
		return Pill(c, T("Handed off"), ToneGray) // history: not stopped work to resume
	}
	if waiting > 0 || a.Status == client.StatusWaiting {
		return Pill(c, T("Waiting for approval"), ToneWarn)
	}
	if a.Role == client.RoleLead && a.Status == client.StatusRunning {
		for _, x := range w.Agents {
			if x.TaskID == a.TaskID && x.Role != client.RoleLead && x.Role != client.RoleSubagent && x.Status == client.StatusRunning {
				return Pill(c, T("Coordinating"), ToneAccent)
			}
		}
	}
	if a.Asleep {
		return Pill(c, AsleepText(a), ToneGray).Tooltip(T(asleepTip))
	}
	if a.Background {
		return Pill(c, T("Running in the background"), ToneOK)
	}
	tone := ToneGray
	switch a.Status {
	case client.StatusRunning, client.StatusStarting:
		tone = ToneOK
	case client.StatusError:
		tone = ToneError
	}
	return Pill(c, StatusText(a.Status), tone)
}

// ── Choosing several ────────────────────────────────────────

// MultiDropdown is a Dropdown choosing several (dropdown.tsx multi): the
// button says the placeholder while none is chosen, the one chosen, or
// "3 selected", in the accent once any is; the menu has a box at each
// option and a Clear at its foot. Changed reports a change of *values.
func MultiDropdown(c *ui.Context, values *[]string, options []Option, placeholder string, o DropdownOpts) ui.Element {
	k := Tok(c)
	var names []string
	for _, v := range *values {
		name := v
		for _, opt := range options {
			if opt.Value == v {
				name = opt.Label
			}
		}
		names = append(names, name)
	}
	text := placeholder
	switch len(names) {
	case 0:
	case 1:
		text = names[0]
	default:
		text = T("{0} selected", len(names))
	}
	h, fs := float32(32), float32(FS)
	if o.Small {
		h, fs = 28, FSSm
	}
	b := Frost(c, ui.ButtonBase(c).Height(h).Padding(0, 8, 0, 12).Gap(6).Radius(RBtn).Shrink(0).MaxWidth(240))
	if o.Width > 0 {
		b.Width(o.Width)
	}
	if o.Field {
		b.Background(k.FieldBG).BorderColor(k.FieldBorder).MaxWidth(1e5).Shrink(1).MinWidth(0).Justify(ui.Start)
	}
	open := ui.Local(b, "open", func() bool { return false })
	set := len(names) > 0
	if *open || set {
		b.BorderColor(k.AccentLine)
	}
	if b.Hovered() {
		b.Shadow(0, 0, 0, 3, k.AccentGlow)
	}
	tip := placeholder
	if len(names) > 1 {
		tip = strings.Join(names, ", ")
	}
	b.Label(placeholder).Tooltip(tip).Children(func() {
		if o.Icon != "" {
			Icon(c, o.Icon, 13).TextColor(k.Text3)
		}
		if o.Label != "" {
			ui.Text(c, o.Label).FontSize(fs).TextColor(k.Text3).SingleLine()
		}
		t := ui.Text(c, text).FontSize(fs).SingleLine().Shrink(1)
		if o.Field {
			t.Grow(1).MinWidth(0)
		}
		if set {
			t.TextColor(k.AccentInk).FontWeight(600)
		} else {
			t.TextColor(k.Text)
		}
		Icon(c, "chevron.down", 12).TextColor(k.Text3)
	})
	if b.Clicked() {
		*open = !*open
	}
	changed := false
	ui.PopoverBase(c, b, open, func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Padding(6).Gap(1).MinWidth(200).MaxWidth(360).MaxHeight(420)
		MenuGlass(c, panel)
		Scroll(c).Shrink(1).Gap(1).Children(func() {
			for _, opt := range options {
				on := slices.Contains(*values, opt.Value)
				it := ui.ButtonBase(c.Key(opt.Value)).MinHeight(32).Padding(0, 10, 0, 6).Gap(8).Radius(RBtn).Justify(ui.Start).Label(opt.Label)
				if it.Hovered() {
					it.Background(k.Hover)
				}
				it.Children(func() {
					box := ui.Box(c).Size(16, 16).Radius(4).Center().Shrink(0)
					if on {
						box.Background(k.Accent).TextColor(k.AccentFG).Children(func() { Icon(c, "check", 11) })
					} else {
						box.Border(1.5, k.Text3)
					}
					if opt.Logo != "" {
						Logo(c, opt.Logo, opt.Label, 16)
					}
					if opt.Icon != "" {
						Icon(c, opt.Icon, 13)
					}
					t := ui.Text(c, opt.Label).FontSize(FS).TextColor(k.Text).SingleLine()
					if on {
						t.FontWeight(600)
					}
				})
				if it.Clicked() {
					v := opt.Value
					if on {
						var next []string
						for _, x := range *values {
							if x != v {
								next = append(next, x)
							}
						}
						*values = next
					} else {
						*values = append(append([]string(nil), *values...), v)
					}
					changed = true
				}
			}
		})
		if len(*values) > 0 {
			ui.Row(c).Padding(6, 2, 0, 2).Margin(6, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).Children(func() {
				if Btn(c, T("Clear"), "", BtnDefault, BtnXs).Clicked() {
					*values = nil
					changed = true
				}
			})
		}
	})
	if changed {
		b.SetChanged()
	}
	return b
}

// AgentsText counts agents: "1 agent", "3 agents".
func AgentsText(n int) string {
	if n == 1 {
		return T("{0} agent", n)
	}
	return T("{0} agents", n)
}
