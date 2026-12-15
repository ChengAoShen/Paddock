package settings

import "testing"

// Every ?section= a link used before the categories still names one
// (the relay's and the local network's go to Devices: devicesLink).
func TestSectionOf(t *testing.T) {
	for q, want := range map[string]section{
		"":            "",
		"nonsense":    "",
		"general":     secGeneral,
		"messages":    secGeneral,
		"rules":       secAgents,
		"teams":       secAgents,
		"secretary":   secBot,
		"bot":         secBot,
		"privacy":     secNetwork,
		"network":     secNetwork,
		"proxy":       secNetwork,
		"storage":     secStorage,
		"diagnostics": secStorage,
		"app":         secAbout,
		"data":        secAbout,
		"about":       secAbout,
	} {
		if got := sectionOf(q); got != want {
			t.Errorf("sectionOf(%q) = %q, want %q", q, got, want)
		}
	}
}

func TestDevicesLink(t *testing.T) {
	for q, want := range map[string]string{"relay": "/devices?area=phones", "remote": "/devices?area=phones", "phones": "/devices?area=phones",
		"lan": "/devices?area=machines", "share": "/devices?area=machines", "network": "", "privacy": ""} {
		if got := devicesLink(q); got != want {
			t.Errorf("devicesLink(%q) = %q, want %q", q, got, want)
		}
	}
}
