package client

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// NameLeads names the leads the person gave no name, the same in every
// list: 负责人 (Lead), and in a project with several 负责人 2, 负责人 3, …,
// the oldest first. A name given stays as it is. The task's title (often
// the first message) is what the lead does, never its name.
func NameLeads(w *Workspace) {
	if w == nil {
		return
	}
	of := make(map[string]*Task, len(w.Tasks))
	for i := range w.Tasks {
		of[w.Tasks[i].ID] = &w.Tasks[i]
	}
	project := func(a *Agent) string {
		if t := of[a.TaskID]; t != nil {
			return t.ProjectID
		}
		return ""
	}
	taken := map[[2]string]bool{}
	var unnamed []*Agent
	for i := range w.Agents {
		a := &w.Agents[i]
		if a.Role != RoleLead || a.ParentID != "" {
			continue
		}
		if UnnamedLead(*a) {
			unnamed = append(unnamed, a)
		} else {
			taken[[2]string{project(a), strings.ToLower(a.Name)}] = true
		}
	}
	slices.SortStableFunc(unnamed, func(x, y *Agent) int {
		return cmp.Or(x.Started.Compare(y.Started), strings.Compare(x.ID, y.ID))
	})
	for _, a := range unnamed {
		p, name := project(a), Zh("Lead")
		for n := 2; taken[[2]string{p, strings.ToLower(name)}]; n++ {
			name = Zh("Lead") + " " + strconv.Itoa(n)
		}
		taken[[2]string{p, strings.ToLower(name)}] = true
		a.Name = name
	}
}

// UnnamedLead tells whether a is a lead with only the name the Hub gives:
// lead, 负责人, or 主控 (before 0.0.23).
func UnnamedLead(a Agent) bool {
	if a.Role != RoleLead || a.NameSource == "user" {
		return false
	}
	return a.Name == "" || strings.EqualFold(a.Name, "lead") || a.Name == "负责人" || a.Name == "主控"
}
