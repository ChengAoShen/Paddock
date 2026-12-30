package browser

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// The service worker registers each of its Chrome listeners once: a
// pasted second copy connected twice on install and on startup.
func TestExtensionListenersOnce(t *testing.T) {
	raw, err := extFiles.ReadFile("ext/background.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	for _, l := range []string{
		"chrome.alarms.onAlarm.addListener(",
		"chrome.runtime.onInstalled.addListener(",
		"chrome.runtime.onStartup.addListener(",
		"function ensureCheckinAlarm(",
		"function checkin(",
	} {
		if n := strings.Count(src, l); n != 1 {
			t.Errorf("%s appears %d times, want 1", l, n)
		}
	}
}

// The service worker lets itself sleep (extwake.go): no ping of its own,
// no timer that repeats, and exactly one alarm, the check-in every
// CHECKIN_MINUTES (one minute), which asks the Hub before it connects.
func TestExtensionWorkerSleeps(t *testing.T) {
	raw, err := extFiles.ReadFile("ext/background.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	if strings.Contains(src, "setInterval(") {
		t.Error("background.js repeats a timer: the worker never sleeps")
	}
	if strings.Contains(src, "type: 'ping'") {
		t.Error("background.js pings the bridge itself")
	}
	if n := strings.Count(src, "chrome.alarms.create("); n != 1 {
		t.Errorf("chrome.alarms.create appears %d times, want 1 (the check-in)", n)
	}
	if !strings.Contains(src, "chrome.alarms.create(CHECKIN_ALARM, { periodInMinutes: CHECKIN_MINUTES })") {
		t.Error("the check-in alarm is not the one every CHECKIN_MINUTES")
	}
	if m := regexp.MustCompile(`const CHECKIN_MINUTES = (\d+);`).FindStringSubmatch(src); m == nil || m[1] != "1" {
		t.Errorf("CHECKIN_MINUTES = %v, want 1 (extCheckinPeriod)", m)
	}
	if extCheckinPeriod != time.Minute {
		t.Errorf("extCheckinPeriod = %v, want the alarm's minute", extCheckinPeriod)
	}
	if extWakeWait <= extCheckinPeriod {
		t.Errorf("an agent waits %v, less than one check-in period", extWakeWait)
	}
	if regexp.MustCompile(`periodInMinutes:\s*0\.`).MatchString(src) {
		t.Error("an alarm under a minute")
	}
	// Cleared only when not paired (no token), never when the Hub is down.
	if strings.Count(src, "chrome.alarms.clear(CHECKIN_ALARM)") != 1 || !strings.Contains(src, "if (!bridgeConfig.token) {\n      await chrome.alarms.clear(CHECKIN_ALARM);") {
		t.Error("the check-in alarm is cleared while paired")
	}
	// The alarm and a tab event ask the Hub; they never open the socket
	// themselves.
	if !strings.Contains(src, "if (alarm && alarm.name === CHECKIN_ALARM) checkin();") {
		t.Error("the alarm does not check in")
	}
	if !strings.Contains(src, "if (ans && ans.work) connectBridge(true);") {
		t.Error("the check-in does not connect on work")
	}
	for _, l := range []string{"chrome.runtime.onStartup.addListener(() => {\n  ensureCheckinAlarm();", "chrome.runtime.onInstalled.addListener(() => {\n  try { chrome.alarms.clear(OLD_KEEPALIVE_ALARM); } catch (_) {}\n  ensureCheckinAlarm();"} {
		if !strings.Contains(src, l) {
			t.Errorf("the alarm is not made again in %q", l[:40])
		}
	}
	if !strings.Contains(src, "RETRY_MAX = 5 * 60 * 1000") {
		t.Error("the back-off does not grow to minutes")
	}
}

// Cancel in Chrome's debugging bar stops the agent for good; the page itself
// has nothing on it that takes a click.
func TestExtensionStopIsChromes(t *testing.T) {
	bg, _ := extFiles.ReadFile("ext/background.js")
	if !strings.Contains(string(bg), "reason === 'canceled_by_user' && !stopped) stopControl(true)") {
		t.Error("Cancel in Chrome's bar does not stop the agent")
	}
	page, _ := extFiles.ReadFile("ext/content.js")
	for _, s := range []string{"pointer-events:auto", "createElement('button')", "pd-pill"} {
		if strings.Contains(string(page), s) {
			t.Errorf("content.js has %q", s)
		}
	}
}
