// Package modelinfo is what Paddock knows of a model beyond its name: its
// context window, the longest reply it writes, the reasoning efforts it
// takes, whether it sees images, and how strong it is (strength.go). It is
// the one place these facts live. The gateway lists them for every model
// and group of the pool (/v1/models), and each agent program's adapter
// reads them from there and tells the program in its own words (Codex's
// model catalog, Claude Code's environment, Goose's context_limit, …).
//
// The facts come, best first, from the model's own provider (what its
// model listing reports: Codex's catalog, Copilot's limits, a vendor's
// context_length), then from the tables below by the model's name. A zero
// field is not known.
//
// The package knows no program and no gateway: it imports neither.
package modelinfo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"paddock/internal/netproxy"
)

// Info is what is known of one model (or group); a zero field is unknown.
type Info struct {
	Window    int
	MaxOutput int
	Efforts   []string
	Images    bool
}

// Unknown is the window a program is told for a model whose window is not
// known: small enough for any model the pool serves, so the program
// compacts before the vendor refuses a conversation as too long.
const Unknown = 128000

// WindowOr is i's window, else Unknown.
func (i Info) WindowOr() int {
	if i.Window > 0 {
		return i.Window
	}
	return Unknown
}

// Over is i with what it does not know taken from j.
func (i Info) Over(j Info) Info {
	if i.Window <= 0 {
		i.Window = j.Window
	}
	if i.MaxOutput <= 0 {
		i.MaxOutput = j.MaxOutput
	}
	if len(i.Efforts) == 0 {
		i.Efforts = j.Efforts
	}
	i.Images = i.Images || j.Images
	return i
}

// Group is the facts of a group whose requests may go to any of members:
// the smallest window (a member whose window is not known counts as
// Unknown), the smallest reply limit when every member's is known, the
// efforts every member takes (none when one takes none), and images only
// when every member sees them. A group of none knows nothing.
func Group(members []Info) Info {
	if len(members) == 0 {
		return Info{}
	}
	g := Info{Images: true}
	known := true
	for i, m := range members {
		if w := m.WindowOr(); g.Window == 0 || w < g.Window {
			g.Window = w
		}
		if m.MaxOutput <= 0 {
			known = false
		} else if g.MaxOutput == 0 || m.MaxOutput < g.MaxOutput {
			g.MaxOutput = m.MaxOutput
		}
		if i == 0 {
			g.Efforts = slices.Clone(m.Efforts) // DeleteFunc below writes in place
		} else {
			g.Efforts = slices.DeleteFunc(g.Efforts, func(e string) bool { return !slices.Contains(m.Efforts, e) })
		}
		g.Images = g.Images && m.Images
	}
	if !known {
		g.MaxOutput = 0
	}
	if len(g.Efforts) == 0 {
		g.Efforts = nil
	}
	return g
}

// ClaudeEfforts are the efforts Claude Code's --effort takes.
var ClaudeEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// Of is what the tables say of model as a provider of kind serves it
// ("claude", "codex", "copilot", "google", "key"...). Only what is
// documented goes in a table; anything else is left unknown.
func Of(kind, model string) Info {
	low := strings.ToLower(model)
	if i := strings.LastIndex(low, "/"); i >= 0 {
		low = low[i+1:]
	}
	switch {
	case kind == "claude" || strings.HasPrefix(low, "claude-"):
		// Claude Code's documentation (code.claude.com/docs/en/model-config):
		// every Claude model has 200K at least
		in := Info{Window: 200000, Efforts: ClaudeEfforts, Images: true, MaxOutput: claudeOutput(model)}
		if strings.HasSuffix(low, "[1m]") || ClaudeNative1M(model) {
			in.Window = 1000000
		}
		if kind != "claude" {
			in.Efforts = nil // another vendor's names for them
		}
		return in
	case strings.HasPrefix(low, "gemini-"):
		// ai.google.dev/gemini-api/docs/models: 1,048,576 tokens in; 2.5
		// and later write 65,536, 2.0 and earlier 8,192
		in := Info{Window: 1048576, Images: true, MaxOutput: 8192}
		if v := geminiVersion.FindStringSubmatch(low); v != nil {
			if f, _ := strconv.ParseFloat(v[1], 64); f >= 2.5 {
				in.MaxOutput = 65536
			}
		}
		return in
	case strings.HasPrefix(low, "gpt-oss-"):
		// openai.com/index/introducing-gpt-oss: a 128K (131,072) window
		return Info{Window: 131072, Efforts: []string{"low", "medium", "high"}}
	}
	return Info{}
}

var geminiVersion = regexp.MustCompile(`^gemini-(\d+(?:\.\d+)?)`)

// claudeOutput is the longest reply a Claude model writes, as Anthropic's
// models overview lists it for the models up to 4.6: Opus 4 and 4.1 32K,
// Opus 4.6 128K, the other 4.x 64K, 3.x 8K. 0 (not known) for any later
// one and for an alias.
func claudeOutput(model string) int {
	fam, major, minor := ClaudeFamily(model)
	switch {
	case fam == "" || major > 4 || major == 4 && minor > 6:
		return 0
	case major < 4:
		return 8192
	case fam == "opus" && minor < 5:
		return 32000
	case fam == "opus" && minor == 6:
		return 128000
	}
	return 64000
}

var claudeVersion = regexp.MustCompile(`(opus|sonnet|haiku|fable|mythos)-(\d+)(?:-(\d+))?`)

// ClaudeFamily reads a Claude model id or alias as its family and version
// (major, minor); an alias is the family's newest model (major 99).
func ClaudeFamily(model string) (family string, major, minor int) {
	m := strings.ToLower(strings.TrimSuffix(model, "[1m]"))
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	switch m {
	case "opus", "best", "opusplan":
		return "opus", 99, 0
	case "sonnet":
		return "sonnet", 99, 0
	case "haiku":
		return "haiku", 99, 0
	case "fable":
		return "fable", 99, 0
	}
	sm := claudeVersion.FindStringSubmatch(m)
	if sm == nil {
		return "", 0, 0
	}
	major, _ = strconv.Atoi(sm[2])
	if sm[3] != "" && len(sm[3]) <= 2 { // not a date
		minor, _ = strconv.Atoi(sm[3])
	}
	return sm[1], major, minor
}

// AtLeast says whether version major.minor is want or later.
func AtLeast(major, minor, wantMajor, wantMinor int) bool {
	return major > wantMajor || (major == wantMajor && minor >= wantMinor)
}

// ClaudeNative1M says whether a Claude model has the 1M window without
// [1m]: Fable, Sonnet 5 and later, Haiku 5.5 and later, Opus 4.7 and
// later (code.claude.com/docs/en/model-config, "Extended context").
func ClaudeNative1M(model string) bool {
	fam, major, minor := ClaudeFamily(model)
	switch {
	case fam == "fable" || fam == "mythos":
		return true
	case fam == "sonnet" && major >= 5, fam == "haiku" && AtLeast(major, minor, 5, 5), fam == "opus" && AtLeast(major, minor, 4, 7):
		return true
	}
	return false
}

// ClaudeNamed says whether id names one of Anthropic's Claude models
// (claude/claude-opus-5-5, claude-sonnet-5, opus): Claude Code knows those
// by themselves and runs them at their own window.
func ClaudeNamed(id string) bool {
	fam, _, _ := ClaudeFamily(id)
	return fam != ""
}

// Listed is one model or group as the gateway lists it (/v1/models), with
// its facts.
type Listed struct {
	ID        string   `json:"id"`
	Object    string   `json:"object,omitempty"`
	OwnedBy   string   `json:"owned_by,omitempty"`
	Window    int      `json:"context_window,omitempty"`
	MaxOutput int      `json:"max_output_tokens,omitempty"`
	Efforts   []string `json:"reasoning_efforts,omitempty"`
	Images    bool     `json:"images,omitempty"`
	// Members are, for a group, the models it can route to now.
	Members []string `json:"members,omitempty"`
}

// Info is l's facts.
func (l Listed) Info() Info {
	return Info{Window: l.Window, MaxOutput: l.MaxOutput, Efforts: l.Efforts, Images: l.Images}
}

// With is l carrying in's facts.
func (l Listed) With(in Info) Listed {
	l.Window, l.MaxOutput, l.Efforts, l.Images = in.Window, in.MaxOutput, in.Efforts, in.Images
	return l
}

// IsGroup says whether id is one of Paddock's model groups.
func IsGroup(id string) bool { return strings.HasPrefix(id, "group/") }

// Fetch is what the gateway at base lists now (GET base/v1/models).
func Fetch(ctx context.Context, base string) ([]Listed, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := netproxy.Local.Do(req) // the gateway: never through a proxy
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", req.URL, resp.Status)
	}
	var list struct {
		Data []Listed `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, err
	}
	return list.Data, nil
}

// Find is the facts list gives model (a [1m] variant listed by itself, else
// its model's), ok false when it does not list it.
func Find(list []Listed, model string) (Info, bool) {
	for _, try := range []string{model, strings.TrimSuffix(model, "[1m]")} {
		for _, l := range list {
			if l.ID == try {
				return l.Info(), true
			}
		}
	}
	return Info{}, false
}
