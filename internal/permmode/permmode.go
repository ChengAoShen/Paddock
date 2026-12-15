// Package permmode is the one table of Paddock's permission mode names:
// the Hub (agentd.NormalizeMode) and the app (client.PermMode) read a
// mode through it, in Paddock's ids, the programs' own ids and the words
// the app shows, English and Chinese.
//
// There are four modes (ask, edit, auto, bypass) and plan, a switch on
// top of any of them (docs/权限与通讯.md).
package permmode

import "strings"

// The modes.
const (
	Ask    = "ask"    // 每步询问
	Edit   = "edit"   // 自动允许编辑
	Plan   = "plan"   // 只读规划 (a switch: see the package doc)
	Auto   = "auto"   // 自动
	Bypass = "bypass" // 免审批
)

// Order ranks the modes from the least to the most an agent may do
// without asking; plan, which changes nothing, is the least.
var Order = []string{Plan, Ask, Edit, Auto, Bypass}

// names maps every name a mode goes by to the mode.
var names = map[string]string{}

func init() {
	for mode, list := range map[string][]string{
		Ask: {"ask", "default", "manual", "read-only", "readonly",
			"ask before changes", "ask every step", "每步询问", "询问", "改动前询问"},
		Edit: {"edit", "edits", "acceptedits", "accept_edits", "auto-edit", "auto_edit", "autoedit", "workspace-write",
			"auto-allow edits", "自动允许编辑", "自动编辑"},
		Plan: {"plan", "planning", "read-only-plan", "read-only plan", "只读规划", "规划"},
		Auto: {"auto", "auto-mode", "自动"},
		Bypass: {"bypass", "bypasspermissions", "yolo", "full-access", "full_access", "agent-full-access", "full-auto",
			"免审批", "全部自动允许", "全自动"},
	} {
		for _, n := range list {
			names[n] = mode
		}
	}
}

// Normalize maps a mode's name or alias to the mode, "" when it is none
// of them (then it may be a program's own mode id).
func Normalize(s string) string {
	return names[strings.ToLower(strings.TrimSpace(s))]
}

// Rank is the mode's place in Order (-1 when it is none).
func Rank(mode string) int {
	mode = Normalize(mode)
	for i, m := range Order {
		if m == mode {
			return i
		}
	}
	return -1
}

// Within: mode gives no more than ceiling does (ceiling "" is ask).
func Within(mode, ceiling string) bool {
	if Normalize(ceiling) == "" {
		ceiling = Ask
	}
	r := Rank(mode)
	return r >= 0 && r <= Rank(ceiling)
}
