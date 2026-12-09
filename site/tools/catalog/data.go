package main

// The curated lists the catalog is made from (data/curated_skills.json,
// data/curated_mcp.json): the research's records with the fields the
// generator and the refresh use. A refresh rewrites them (facts, heads,
// what waits for review); a person edits them to add, remove or correct
// an entry.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type license struct {
	SPDX *string `json:"spdx"`
	// APISPDX is what GitHub says the licence is; a refresh reports a
	// change (the class was read from the LICENSE text by a person).
	APISPDX string `json:"api_spdx,omitempty"`
	Class   string `json:"class"`
	NoteEn  string `json:"note_en"`
	NoteZh  string `json:"note_zh"`
}

// pin is what an item installs: a skill repository's commit; a server's
// commit (its README was read there) and package version or image tag.
type pin struct {
	Commit         string `json:"commit"`
	PackageVersion string `json:"package_version,omitempty"`
	DockerTag      string `json:"docker_tag,omitempty"`
}

// review is what a refresh found that a person decides on: a skill
// repository whose HEAD moved past its pin (since Since; Missing are
// listed skill folders its HEAD no longer has), a server whose package
// or image has a newer Version. Accepting it (-accept) moves the pin.
type review struct {
	Since   string   `json:"since"`
	Missing []string `json:"missing,omitempty"`
	Version string   `json:"version,omitempty"`
}

type skillRepo struct {
	Repo          string   `json:"repo"`
	URL           string   `json:"url"`
	Category      string   `json:"category"`
	Official      bool     `json:"official"`
	Stars         int      `json:"stars"`
	LastPush      string   `json:"last_push"`
	Archived      bool     `json:"archived,omitempty"`
	License       license  `json:"license"`
	DescriptionEn string   `json:"description_en"`
	DescriptionZh string   `json:"description_zh"`
	SkillsTotal   int      `json:"skills_total"`
	Needs         []string `json:"needs"`
	Flags         []string `json:"flags"`
	Pin           pin      `json:"pin"`
	// Head is the default branch's commit at the last refresh.
	Head     string  `json:"head,omitempty"`
	Review   *review `json:"review,omitempty"`
	Verified bool    `json:"verified"`
	Added    string  `json:"added"`
	Skills   []skill `json:"skills"`
}

type skill struct {
	Name      string   `json:"name"`
	Path      string   `json:"path"`
	SummaryEn string   `json:"summary_en"`
	SummaryZh string   `json:"summary_zh"`
	WhenEn    string   `json:"when_en"`
	WhenZh    string   `json:"when_zh"`
	Needs     []string `json:"needs"`
	Files     []string `json:"files"`
	Checked   string   `json:"checked"`
	RiskEn    string   `json:"risk_note_en"`
	RiskZh    string   `json:"risk_note_zh"`
}

type remoteStart struct {
	URL       string `json:"url"`
	Auth      string `json:"auth"`
	Transport string `json:"transport"`
}

type stdioStart struct {
	Command string   `json:"command"`
	Package *pkgName `json:"package,omitempty"`
	Pinned  string   `json:"pinned_command"`
}

// pkgName is a server's package on npm or PyPI.
type pkgName struct {
	Ecosystem string `json:"ecosystem"` // npm | pypi
	Name      string `json:"name"`
}

type envVar struct {
	Name     string `json:"name"`
	What     string `json:"what"`
	Required bool   `json:"required"`
}

type server struct {
	Name          string  `json:"name"`
	Repo          *string `json:"repo"`
	URL           string  `json:"url"`
	Category      string  `json:"category"`
	Official      bool    `json:"official"`
	Vendor        string  `json:"vendor"`
	DescriptionEn string  `json:"description_en"`
	DescriptionZh string  `json:"description_zh"`
	Start         struct {
		Remote *remoteStart `json:"remote"`
		Stdio  *stdioStart  `json:"stdio"`
	} `json:"start"`
	Env      []envVar `json:"env"`
	Auth     string   `json:"auth"`
	Needs    []string `json:"needs"`
	License  license  `json:"license"`
	Flags    []string `json:"flags"`
	Stars    int      `json:"stars"`
	LastPush string   `json:"last_push"`
	Archived bool     `json:"archived,omitempty"`
	Pin      *pin     `json:"pin"`
	Head     string   `json:"head,omitempty"`
	Review   *review  `json:"review,omitempty"`
	Verified bool     `json:"verified"`
	Added    string   `json:"added"`
}

// repo is a server's repository, "" for a hosted one without.
func (s *server) repo() string {
	if s.Repo == nil {
		return ""
	}
	return *s.Repo
}

// data are both lists.
type data struct {
	Skills struct {
		Generated string      `json:"generated"`
		Items     []skillRepo `json:"items"`
	}
	MCP struct {
		Generated string   `json:"generated"`
		Items     []server `json:"items"`
	}
}

const skillsFile, mcpFile = "curated_skills.json", "curated_mcp.json"

func readJSON(p string, v any) error {
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", p, err)
	}
	return nil
}

func loadData(dir string) (*data, error) {
	d := &data{}
	if err := readJSON(filepath.Join(dir, skillsFile), &d.Skills); err != nil {
		return nil, err
	}
	if err := readJSON(filepath.Join(dir, mcpFile), &d.MCP); err != nil {
		return nil, err
	}
	return d, nil
}

func saveData(dir string, d *data) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		v    any
	}{{skillsFile, d.Skills}, {mcpFile, d.MCP}} {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", " ")
		if err := enc.Encode(f.v); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, f.name), buf.Bytes(), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// importResearch brings the research's files (release/research/catalog,
// not in git) into dir as the lists, with only the fields used here. A
// repository's HEAD at the research is its pin.
func importResearch(from, dir string) error {
	d, err := loadData(from)
	if err != nil {
		return err
	}
	for i := range d.Skills.Items {
		r := &d.Skills.Items[i]
		if r.Head == "" {
			r.Head = r.Pin.Commit
		}
	}
	for i := range d.MCP.Items {
		s := &d.MCP.Items[i]
		if s.Head == "" && s.Pin != nil {
			s.Head = s.Pin.Commit
		}
	}
	return saveData(dir, d)
}

var (
	repoName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	fullSHA  = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// missingText says what an entry lacks before it can be published: a
// known category, its words in both languages, a pinned commit. A
// person adds them; the run stops until then.
func missingText(d *data) []string {
	known := map[string]bool{}
	for _, k := range categories {
		known[k.kind+":"+k.id] = true
	}
	var out []string
	both := func(who, what, en, zh string) {
		if strings.TrimSpace(en) == "" || strings.TrimSpace(zh) == "" {
			out = append(out, fmt.Sprintf("%s: %s in English and Chinese", who, what))
		}
	}
	for _, r := range d.Skills.Items {
		who := r.Repo
		if !repoName.MatchString(r.Repo) {
			out = append(out, fmt.Sprintf("%q: repo is not owner/name", r.Repo))
		}
		if !known["skill:"+r.Category] {
			out = append(out, fmt.Sprintf("%s: category %q is not one of the catalog's", who, r.Category))
		}
		if !fullSHA.MatchString(r.Pin.Commit) {
			out = append(out, who+": pin.commit (the full SHA whose SKILL.md files were read)")
		}
		switch len(r.Skills) {
		case 0:
			out = append(out, who+": no skills listed")
		case 1:
			both(who, "summary", r.Skills[0].SummaryEn, r.Skills[0].SummaryZh)
		default:
			both(who, "description", r.DescriptionEn, r.DescriptionZh)
			for _, s := range r.Skills {
				both(who+" "+s.Name, "summary", s.SummaryEn, s.SummaryZh)
			}
		}
	}
	for _, s := range d.MCP.Items {
		if !known["mcp:"+s.Category] {
			out = append(out, fmt.Sprintf("%s: category %q is not one of the catalog's", s.Name, s.Category))
		}
		if r := s.repo(); r != "" && !repoName.MatchString(r) {
			out = append(out, fmt.Sprintf("%s: repo %q is not owner/name", s.Name, r))
		}
		both(s.Name, "description", s.DescriptionEn, s.DescriptionZh)
	}
	return slices.Compact(out)
}
