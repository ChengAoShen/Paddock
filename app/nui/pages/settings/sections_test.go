package settings_test

import (
	"testing"
)

// Old deep links open the category that now holds what they pointed at.
func TestSettingsDeepLinks(t *testing.T) {
	for _, c := range []struct{ path, want, not string }{
		{"/settings?section=secretary", "Agent program", "Network proxy"},
		{"/settings?section=rules", "Remembered approvals", "Network proxy"},
		{"/settings?section=privacy", "Mask secrets", "Remembered approvals"},
		{"/settings?section=privacy", "Network proxy", "Share subscriptions on the local network"},
		{"/settings?report=1", "Feedback", "Theme"},
		{"/settings", "Theme", "Mask secrets"},
	} {
		a, tt := settingsAt(t, c.path, "en", 1440, 3000)
		if c.path == "/settings?section=secretary" {
			// The sample's Secretary Bot is off: only its switch shows.
			if !tt.HasText("Turn Secretary Bot on") && !tt.HasText("Agent program") {
				t.Errorf("%s: no Secretary Bot: %q", c.path, tt.Texts())
			}
		} else if !tt.HasText(c.want) {
			t.Errorf("%s: no %q: %q", c.path, c.want, tt.Texts())
		}
		if tt.HasText(c.not) {
			t.Errorf("%s: shows %q from another category", c.path, c.not)
		}
		_ = a
	}
}

// The category chosen is remembered: clicking one in the directory shows
// it, and Settings opens there next time.
func TestSettingsRemembersCategory(t *testing.T) {
	a, tt := settingsAt(t, "/settings", "en", 1440, 2000)
	if err := tt.Click("Network & privacy"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Mask secrets") || tt.HasText("Theme") {
		t.Fatalf("the click did not show Network & privacy: %q", tt.Texts())
	}
	var s string
	if !a.LoadPref("settings:section", &s) || s != "network" {
		t.Fatalf("not remembered: %q", s)
	}
}

// The renames: no "Approval rules" (nor the short-lived "General Bot") is shown, in either
// language; in Chinese the remembered answers are 「总是允许」 (one word per
// idea: 规则 is only 自动规则).
func TestSettingsRenames(t *testing.T) {
	for _, path := range []string{"/settings?section=agents", "/settings?section=bot", "/settings"} {
		_, tt := settingsAt(t, path, "en", 1440, 3000)
		if tt.HasText("Approval rules") || tt.HasText("General Bot") {
			t.Errorf("%s: an old name: %q", path, tt.Texts())
		}
		if !tt.HasText("Remembered approvals") && path == "/settings?section=agents" {
			t.Errorf("%s: no Remembered approvals", path)
		}
		_, zt := settingsAt(t, path, "zh", 1440, 3000)
		if zt.HasText("审批规则") || zt.HasText("记住的审批") || zt.HasText("综合 Bot") {
			t.Errorf("%s zh: an old name: %q", path, zt.Texts())
		}
		if !zt.HasText("秘书 Bot") || (!zt.HasText("总是允许") && path == "/settings?section=agents") {
			t.Errorf("%s zh: no 秘书 Bot or 总是允许 in the directory: %q", path, zt.Texts())
		}
	}
}

// The board's "Remembered approvals ›" works a second time: after the
// directory switched to another category, the same link opens Agents &
// teams again; ?report=1 opens its sheet from another remembered category.
func TestSettingsSameLinkTwice(t *testing.T) {
	a, tt := settingsAt(t, "/settings?section=rules", "en", 1440, 3000)
	if err := tt.Click("Network & privacy"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if tt.HasText("Remembered approvals") {
		t.Fatal("the directory click did not switch")
	}
	a.Go("/settings?section=rules")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Remembered approvals") {
		t.Fatalf("the second visit stayed: %q", tt.Texts())
	}
	a.Go("/settings?report=1")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Open on GitHub") {
		t.Fatalf("no report sheet: %q", tt.Texts())
	}
}

// The relay and the pool on the local network are on Devices now: their
// old links go there.
func TestSettingsLinksToDevices(t *testing.T) {
	for path, want := range map[string]string{
		"/settings?section=relay": "/devices?area=phones",
		"/settings?section=lan":   "/devices?area=machines",
	} {
		a, _ := settingsAt(t, path, "en", 1440, 1200)
		if got := a.Router.Location(); got != want {
			t.Errorf("%s went to %s, want %s", path, got, want)
		}
	}
}
