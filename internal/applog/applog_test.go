package applog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Secrets of every kind the log must not keep, as they come: alone, in
// headers, URLs, JSON, slog's key=value, an error's text. Among them the
// fake tokens of the repository's own test fixtures.
var secrets = []struct{ in, secret string }{
	{"Authorization: Bearer abcDEF123456ghiJKL", "abcDEF123456ghiJKL"},
	{`headers="map[Authorization:[Bearer xyzTOKEN98765]]"`, "xyzTOKEN98765"},
	{"proxy-authorization: Basic dXNlcjpwYXNzd29yZA==", "dXNlcjpwYXNzd29yZA"},
	{"x-api-key: sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789", "abcdefghijklmnopqrstuvwxyz0123456789"},
	{`x-goog-api-key="AIzaSyD-1234567890abcdefghijklmnopqrs"`, "1234567890abcdefghijklmnopqrs"},
	{"Cookie: sessionKey=sk-ant-sid01-QWERTYuiop1234; other=1", "QWERTYuiop1234"},
	{"set-cookie: __Secure-next-auth.session-token=abcdefghij0123456789", "abcdefghij0123456789"},
	{`{"access_token":"ya29.a0AfH6SMBxyzxyzxyz123","refresh_token":"1//0gLmnopqrstuvwxyz0123456789"}`, "a0AfH6SMBxyzxyzxyz123"},
	{`{"access_token":"ya29.a0AfH6SMBxyzxyzxyz123","refresh_token":"1//0gLmnopqrstuvwxyz0123456789"}`, "gLmnopqrstuvwxyz0123456789"},
	{"refresh_token=rt_live_abcdef123456 next", "rt_live_abcdef123456"},
	{"err=\"oauth: id_token=eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U\"", "dozjgNryP4J3jVmNHl0w5N"},
	{"GET https://api.example.com/v1/models?key=AIzaSyA-secretsecretsecret00&alt=json", "secretsecretsecret00"},
	{"https://login.example.com/cb?code=4/0AY0e-g7_abcdefgh&state=xyz12345", "0AY0e-g7_abcdefgh"},
	{"proxy http://me:s3cretPass@127.0.0.1:7890 refused", "s3cretPass"},
	{"socks5://user:hunter2@proxy.corp:1080", "hunter2"},
	{"paddock://pair?o=eyJ2IjoxLCJodWIiOiJhYmMiLCJzZWNyZXQiOiJ4eXoifQ", "eyJ2IjoxLCJodWIiOiJhYmMi"},
	{"relay token eyJodWIiOiJhYmNkZWYiLCJzdWIiOiJwYWlyIn0.c2lnbmF0dXJlc2lnbmF0dXJl", "c2lnbmF0dXJlc2lnbmF0dXJl"},
	{"secret=Zm9vYmFyYmF6cXV4MTIzNDU2Nzg5MEFCQ0RFRkdISUo", "Zm9vYmFyYmF6cXV4MTIzNDU2Nzg5MEFCQ0RFRkdISUo"},
	{"pairing secret 3q2-7wR9xKpL0mZ4vB8nT1yU6iO5aS2dF7gH0jK3lQ", "3q2-7wR9xKpL0mZ4vB8nT1yU6iO5aS2dF7gH0jK3lQ"},
	{"password: hunter2hunter2", "hunter2hunter2"},
	{`"client_secret": "GOCSPX-abcdefghijklmnop"`, "GOCSPX-abcdefghijklmnop"},
	{"ghp_abcdefghijklmnopqrstuvwxyz0123456789AB", "abcdefghijklmnopqrstuvwxyz0123456789AB"},
	{"github_pat_11ABCDEFG0123456789_abcdefghij", "11ABCDEFG0123456789"},
	{"token gho_SECRET1 and gho_SECRET2", "SECRET1"},
	{"xoxb-123456789012-abcdefghijkl", "123456789012-abcdefghijkl"},
	{"AKIAIOSFODNN7EXAMPLE", "IOSFODNN7EXAMPLE"},
	{"glpat-abcdefghij1234567890", "abcdefghij1234567890"},
	{"hf_abcdefghijklmnopqrstuvwxyz", "abcdefghijklmnopqrstuvwxyz"},
	{"sk-proj-abcdefghijklmnop1234567890", "abcdefghijklmnop1234567890"},
	{"sk-or-v1-0123456789abcdef0123456789abcdef", "0123456789abcdef0123456789abcdef"},
	{"key sk-test-SECRETSECRET-1234 was refused", "SECRETSECRET"},
	{"key sk-test-OTHERSECRET-9876", "OTHERSECRET"},
	{"sk-very-secret-1", "very-secret"},
	{"sk-live-123 and sk-x-123456789", "123456789"},
	{"-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE KEY-----", "b3BlbnNzaC1rZXktdjEAAAAA"},
	{"account chengao.shen@example.com limited", "chengao.shen"},
	{"label=someone+work@gmail.com", "someone+work"},
}

func TestRedact(t *testing.T) {
	for _, c := range secrets {
		got := Redact(c.in)
		if strings.Contains(got, c.secret) {
			t.Errorf("%q kept %q: %q", c.in, c.secret, got)
		}
	}
	// what is kept: the kind of a key, an email's first letter and
	// domain, counts, hashes, ids, the home as ~
	h := homeDir // the home Redact took when the package loaded
	for in, want := range map[string]string{
		"Authorization: Bearer abcDEF123456ghiJKL":                             "Authorization: …",
		"account chengao.shen@example.com limited":                             "account c…@example.com limited",
		"key sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789":                "key sk-ant-api03-…",
		"input_tokens=1234 output_tokens=56 max_tokens=8192":                   "input_tokens=1234 output_tokens=56 max_tokens=8192",
		"session=4f2a9c1b7d3e commit 3f786850e387550fdab836ed7e6dc881de23001b": "session=4f2a9c1b7d3e commit 3f786850e387550fdab836ed7e6dc881de23001b",
		"model=claude-sonnet-4-5-20250929 status=429":                          "model=claude-sonnet-4-5-20250929 status=429",
		"dir=" + filepath.Join(h, "Projects", "x"):                             "dir=" + filepath.Join("~", "Projects", "x"),
		"dir=/Users/someone/Projects/x":                                        "dir=~/Projects/x",
		`dir=C:\Users\someone\x`:                                               `dir=~\x`,
		"proxy http://me:s3cretPass@127.0.0.1:7890":                            "proxy http://me:****@127.0.0.1:7890",
	} {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
	}
	// twice is once
	for _, c := range secrets {
		if a := Redact(c.in); Redact(a) != a {
			t.Errorf("not stable: %q -> %q", a, Redact(a))
		}
	}
}

func startIn(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	Start(home)
	t.Cleanup(Stop)
	return home
}

func logText(t *testing.T, home string) string {
	t.Helper()
	Flush()
	var b strings.Builder
	for _, f := range files(Dir(home)) {
		x, _ := os.ReadFile(f.path)
		b.Write(x)
	}
	return b.String()
}

// What a person wrote and what a program produced are never written,
// whatever logs them, and a secret in an error is masked.
func TestNoContent(t *testing.T) {
	home := startIn(t)
	if err := SaveSetting(home, Setting{Level: LevelVerbose}); err != nil {
		t.Fatal(err)
	}
	log := slog.New(Handler())
	const marker = "MARKER-the-person-wrote-this"
	log.Debug("turn", "prompt", marker, "text", marker, "content", marker, "reply", marker, "diff", marker, "patch", marker)
	log.Info("request failed", "err", fmt.Errorf("upstream: %w", errors.New("Authorization: Bearer abcDEF123456ghiJKL refused")))
	got := logText(t, home)
	if strings.Contains(got, marker) || strings.Contains(got, "abcDEF123456ghiJKL") {
		t.Fatalf("content or secret logged:\n%s", got)
	}
	if !strings.Contains(got, "prompt=[omitted]") || !strings.Contains(got, `err="upstream: Authorization: …`) {
		t.Fatalf("records missing:\n%s", got)
	}
}

// The setting applies at once in this process, and when another changed
// its file, at the next look.
func TestSettingAtRunTime(t *testing.T) {
	home := startIn(t)
	log := slog.New(Tee(slog.DiscardHandler))
	log.Info("one")
	log.Debug("hidden at normal")
	if err := SaveSetting(home, Setting{Off: true}); err != nil {
		t.Fatal(err)
	}
	log.Warn("two while off")
	if err := SaveSetting(home, Setting{Level: LevelVerbose}); err != nil {
		t.Fatal(err)
	}
	log.Debug("three verbose")
	// another process turns it back to normal
	if err := os.WriteFile(SettingFile(home), []byte(`{"level":"normal"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Minute)
	os.Chtimes(SettingFile(home), future, future)
	std.mu.Lock()
	std.checked = time.Time{}
	std.mu.Unlock()
	log.Debug("four hidden again")
	log.Info("five")
	got := logText(t, home)
	for _, want := range []string{"msg=one", "msg=\"three verbose\"", "msg=five"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s:\n%s", want, got)
		}
	}
	for _, not := range []string{"hidden at normal", "two while off", "four hidden"} {
		if strings.Contains(got, not) {
			t.Errorf("%q written:\n%s", not, got)
		}
	}
	if s := Current(); s.Off || s.Level != LevelNormal {
		t.Errorf("current %+v", s)
	}
}

// A day past PartSize goes on in a new file; files past KeepDays go, and
// the oldest while all pass MaxTotal.
func TestRotationAndCaps(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)
	w := &file{dir: dir}
	line := []byte(strings.Repeat("x", 4000) + "\n")
	for i := 0; i < PartSize/len(line)+10; i++ {
		if err := w.write(line, now); err != nil {
			t.Fatal(err)
		}
	}
	w.close()
	fs := files(dir)
	if len(fs) != 2 || fs[0].size > PartSize || fs[1].size > PartSize {
		t.Fatalf("parts: %+v", fs)
	}
	// a long record is cut
	w = &file{dir: t.TempDir()}
	w.write([]byte(strings.Repeat("y", 3*LineMost)+"\n"), now)
	w.close()
	if fs := files(w.dir); fs[0].size > LineMost+20 {
		t.Fatalf("record not cut: %d", fs[0].size)
	}

	dir = t.TempDir()
	mk := func(name string, size int, age time.Duration) {
		p := filepath.Join(dir, name)
		os.WriteFile(p, make([]byte, size), 0o600)
		os.Chtimes(p, now.Add(-age), now.Add(-age))
	}
	mk("paddock-2026-11-30.log", 10, 9*24*time.Hour) // too old
	mk("paddock-2026-12-05.log", 8<<20, 4*24*time.Hour)
	mk("paddock-2026-12-06.log", 8<<20, 3*24*time.Hour)
	mk("paddock-2026-12-07.log", 8<<20, 2*24*time.Hour)
	mk("paddock-2026-12-09.log", 1<<20, 0)
	mk("other.txt", 10, 30*24*time.Hour) // not the log's
	prune(dir, now, filepath.Join(dir, "paddock-2026-12-09.log"))
	var names []string
	var total int64
	for _, f := range files(dir) {
		names = append(names, filepath.Base(f.path))
		total += f.size
	}
	if strings.Join(names, " ") != "paddock-2026-12-06.log paddock-2026-12-07.log paddock-2026-12-09.log" || total > MaxTotal {
		t.Fatalf("kept %v (%d bytes)", names, total)
	}
	if _, err := os.Stat(filepath.Join(dir, "other.txt")); err != nil {
		t.Fatal("pruned a file not the log's")
	}
}

// A bundle has the facts, the log's errors first and its last minutes,
// the routes, nothing secret, and no more than BundleMost characters.
func TestBundle(t *testing.T) {
	home := startIn(t)
	log := slog.New(Handler())
	log.Error("gateway stopped", "err", "listen: address in use")
	for i := 0; i < 2000; i++ {
		log.Info("busy", "i", i, "pad", strings.Repeat("z", 200))
	}
	os.MkdirAll(filepath.Join(home, "routes"), 0o700)
	var rows strings.Builder
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&rows, `{"time":"%s","model":"claude-sonnet-4-5","provider":"anthropic","account":"someone@example.com","status":200,"latency_ms":%d,"reason":"sticky"}`+"\n",
			time.Now().Add(time.Duration(i-80)*time.Second).Format(time.RFC3339Nano), i)
	}
	os.WriteFile(filepath.Join(home, "routes", time.Now().Format(time.DateOnly)+".jsonl"), []byte(rows.String()), 0o600)
	b := Bundle(home, Facts{Head: []string{"Paddock 0.0.8 (abc123)", "Role: Hub"},
		Sections: []Section{{Title: "Pool", Lines: []string{"anthropic: 1 account (1 ok) · someone@example.com ok", "key sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"}}}}, time.Now())
	if len(b) > BundleMost+100 {
		t.Fatalf("bundle %d characters", len(b))
	}
	for _, want := range []string{"Paddock diagnostics", "Paddock 0.0.8 (abc123)", "Role: Hub", "Log: on, normal", "Proxy: system", "== Pool ==",
		"== Warnings and errors, the last 24 hours ==", "gateway stopped", "== Log, the last 15 minutes ==", "== Routes, the last 50 requests ==",
		"claude-sonnet-4-5 → anthropic", "account=s…@example.com"} {
		if !strings.Contains(b, want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(b, "someone@") || strings.Contains(b, "abcdefghijklmnopqrstuvwxyz0123456789") {
		t.Error("a secret or email in the bundle")
	}
	errs := strings.Index(b, "gateway stopped")
	recent := strings.Index(b, "== Log, the last")
	if errs < 0 || errs > recent {
		t.Error("the errors are not first")
	}
	routes := b[strings.Index(b, "== Routes"):]
	if n := strings.Count(routes, "→ anthropic"); n != 50 {
		t.Errorf("%d routes", n)
	}
	if n := strings.Count(b[recent:strings.Index(b, "== Routes")], "msg=busy"); n != recentLines {
		t.Errorf("%d recent lines", n)
	}
}

func TestReadLevels(t *testing.T) {
	home := startIn(t)
	SaveSetting(home, Setting{Level: LevelVerbose})
	log := slog.New(Handler())
	log.Debug("d")
	log.Info("i")
	log.Error("e")
	if ls := Read(home, time.Now().Add(-time.Minute), slog.LevelWarn); len(ls) != 1 || !strings.Contains(ls[0].Text, "msg=e") {
		t.Fatalf("warn and up: %+v", ls)
	}
	if ls := Read(home, time.Now().Add(-time.Minute), slog.LevelDebug); len(ls) < 3 {
		t.Fatalf("all: %+v", ls)
	}
}

// Records wait in memory: nothing is on disk until the timer, an error or
// Flush; then all of them go in one write.
func TestBuffered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		home := startIn(t)
		log := slog.New(Handler())
		read := func() string {
			var b strings.Builder
			for _, f := range files(Dir(home)) {
				x, _ := os.ReadFile(f.path)
				b.Write(x)
			}
			return b.String()
		}
		log.Info("one")
		log.Warn("two")
		if got := read(); strings.Contains(got, "msg=one") || strings.Contains(got, "msg=two") {
			t.Fatalf("written at once:\n%s", got)
		}
		log.Error("three")
		if got := read(); !strings.Contains(got, "msg=one") || !strings.Contains(got, "msg=three") {
			t.Fatalf("an error did not write what waited:\n%s", got)
		}
		log.Info("four")
		deadline := time.Now().Add(FlushEvery + 2*time.Second)
		for !strings.Contains(read(), "msg=four") {
			if time.Now().After(deadline) {
				t.Fatal("the timer did not write")
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
}

// A record that repeats is written once, then counted; its count is said
// when the next one comes after the window.
func TestRepeatedCounted(t *testing.T) {
	home := startIn(t)
	h := Handler()
	t0 := time.Now()
	rec := func(at time.Time, msg string, args ...any) {
		r := slog.NewRecord(at, slog.LevelWarn, msg, 0)
		r.Add(args...)
		_ = h.Handle(context.Background(), r)
	}
	for i := 0; i < 42; i++ {
		rec(t0.Add(time.Duration(i)*time.Second), "relay unreachable", "err", fmt.Sprintf("dial: attempt %d", i), "addr", "relay.example")
	}
	rec(t0, "another", "addr", "x")
	rec(t0.Add(RepeatWindow+time.Second), "relay unreachable", "err", "dial", "addr", "relay.example")
	got := logText(t, home)
	if n := strings.Count(got, `msg="relay unreachable"`); n != 3 {
		t.Fatalf("%d lines (want the first, the count and the next window's first):\n%s", n, got)
	}
	if !strings.Contains(got, "repeated=41 in=10m0s") || !strings.Contains(got, "msg=another") {
		t.Fatalf("no count:\n%s", got)
	}
}

// The rate cap drops what comes faster than it and says how much.
func TestRateCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		home := startIn(t)
		log := slog.New(Handler())
		n := int(burstNormal) + 300
		for i := 0; i < n; i++ {
			log.Info("busy", "i", i)
		}
		time.Sleep(time.Second) // tokens for one more
		log.Info("after")
		got := logText(t, home)
		if c := strings.Count(got, "msg=busy"); c > int(burstNormal)+5 || c < int(burstNormal)-5 {
			t.Fatalf("%d of %d written", c, n)
		}
		if !strings.Contains(got, `msg="log records dropped"`) || !strings.Contains(got, "msg=after") {
			t.Fatalf("no drop marker:\n%s", got[len(got)-500:])
		}
	})
}

// Verbose turns itself back to normal after VerboseFor.
func TestVerboseExpires(t *testing.T) {
	home := startIn(t)
	if err := SaveSetting(home, Setting{Level: LevelVerbose}); err != nil {
		t.Fatal(err)
	}
	if s := LoadSetting(home); s.Level != LevelVerbose || time.Until(s.Until) < VerboseFor-time.Minute {
		t.Fatalf("saved %+v", s)
	}
	os.WriteFile(SettingFile(home), []byte(`{"level":"verbose","until":"2020-01-01T00:00:00Z"}`), 0o600)
	if s := LoadSetting(home); s.Level != LevelNormal {
		t.Fatalf("expired verbose loads as %+v", s)
	}
	// one saved before Until was kept: VerboseFor after the file was saved
	os.WriteFile(SettingFile(home), []byte(`{"level":"verbose"}`), 0o600)
	old := time.Now().Add(-VerboseFor - time.Hour)
	os.Chtimes(SettingFile(home), old, old)
	if s := LoadSetting(home); s.Level != LevelNormal {
		t.Fatalf("old verbose loads as %+v", s)
	}
	// a running process follows the end at its next look
	std.mu.Lock()
	std.apply(Setting{Level: LevelVerbose, Until: time.Now().Add(-time.Second)})
	std.checked = time.Time{}
	std.mu.Unlock()
	if s := Current(); s.Level != LevelNormal {
		t.Fatalf("current %+v", s)
	}
}

func TestRotateFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "agentd.log")
	RotateFile(p, 10) // missing: nothing
	os.WriteFile(p, []byte("small"), 0o600)
	RotateFile(p, 10)
	if _, err := os.Stat(p + ".1"); err == nil {
		t.Fatal("a small log was rotated")
	}
	os.WriteFile(p+".1", []byte("older"), 0o600)
	os.WriteFile(p, []byte("a log past the limit"), 0o600)
	RotateFile(p, 10)
	if _, err := os.Stat(p); err == nil {
		t.Fatal("the big log stayed")
	}
	if b, _ := os.ReadFile(p + ".1"); string(b) != "a log past the limit" {
		t.Fatalf(".1 = %q", b)
	}
}
