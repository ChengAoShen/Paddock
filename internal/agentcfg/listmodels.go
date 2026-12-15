package agentcfg

import (
	"regexp"
	"strings"
)

// ListedModel is one model a program's model listing names.
type ListedModel struct {
	ID   string
	Name string
}

var (
	listedRow  = regexp.MustCompile(`^(.*\S)\s+\(([^()\s]+)\)$`)
	listedRule = regexp.MustCompile(`^-+$`)
	ansiSeq    = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
)

// ParseModelList reads a model listing (Agent.ListModels): one model a
// line, "Display Name (model-id)" or a bare id. Headings ("MODEL", a rule
// of dashes), lines cut short ("…"), and lines with spaces but no id are
// left out (Orca's parseQoderCnModelListing). The second result is the
// default: the model "auto" when listed.
func ParseModelList(out string) ([]ListedModel, string) {
	var list []ListedModel
	def := ""
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(ansiSeq.ReplaceAllString(line, ""))
		if line == "" || line == "MODEL" || listedRule.MatchString(line) {
			continue
		}
		var m ListedModel
		if g := listedRow.FindStringSubmatch(line); g != nil {
			if strings.HasPrefix(g[2], "-") || strings.HasSuffix(g[2], "…") {
				continue
			}
			m = ListedModel{ID: g[2], Name: strings.TrimSpace(g[1])}
		} else {
			if strings.ContainsAny(line, " \t") || strings.HasPrefix(line, "-") || strings.HasSuffix(line, "…") ||
				strings.ContainsAny(line[len(line)-1:], ":.,;") {
				continue
			}
			m = ListedModel{ID: line, Name: line}
		}
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		list = append(list, m)
		if strings.EqualFold(m.ID, "auto") {
			def = m.ID
		}
	}
	return list, def
}
