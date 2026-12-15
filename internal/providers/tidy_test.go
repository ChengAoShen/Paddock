package providers

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A home made before sharing (0.0.21) has its own copies of the history
// folders: they are merged into the own home once, duplicates dropped, a
// transcript that went on kept whole, and only what differs set aside.
func TestShareHistoryMergesAnOlderHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("junctions")
	}
	root := t.TempDir()
	own, home := filepath.Join(root, "own"), filepath.Join(root, "acct")
	write(t, filepath.Join(own, "projects", "p", "a.jsonl"), "1\n")
	write(t, filepath.Join(own, "projects", "p", "same.jsonl"), "s\n")
	write(t, filepath.Join(own, "projects", "q", "x.jsonl"), "own\n")
	write(t, filepath.Join(own, "paste-cache", "h1.txt"), "pasted")

	write(t, filepath.Join(home, "projects", "p", "a.jsonl"), "1\n2\n") // went on here
	write(t, filepath.Join(home, "projects", "p", "same.jsonl"), "s\n")
	write(t, filepath.Join(home, "projects", "q", "x.jsonl"), "other\n") // differs
	write(t, filepath.Join(home, "projects", "r", "new.jsonl"), "n\n")
	write(t, filepath.Join(home, "paste-cache", "h1.txt"), "pasted")
	write(t, filepath.Join(home, "paste-cache", "h2.txt"), "more")
	// a folder an earlier share set aside
	write(t, filepath.Join(home, "todos"+asideSuffix, "t.json"), "[]")

	if err := ShareHistory("claude", home, own); err != nil {
		t.Fatal(err)
	}
	if !HistoryShared("claude", home, own) {
		t.Fatal("not shared")
	}
	if got := read(t, filepath.Join(own, "projects", "p", "a.jsonl")); got != "1\n2\n" {
		t.Fatalf("the longer transcript should win: %q", got)
	}
	if got := read(t, filepath.Join(own, "projects", "r", "new.jsonl")); got != "n\n" {
		t.Fatalf("new: %q", got)
	}
	if got := read(t, filepath.Join(own, "projects", "q", "x.jsonl")); got != "own\n" {
		t.Fatalf("own copy changed: %q", got)
	}
	if got := read(t, filepath.Join(home, "projects"+asideSuffix, "q", "x.jsonl")); got != "other\n" {
		t.Fatalf("the differing copy should stay aside: %q", got)
	}
	// only the differing file stays aside
	var aside []string
	filepath.WalkDir(filepath.Join(home, "projects"+asideSuffix), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			aside = append(aside, p)
		}
		return nil
	})
	if len(aside) != 1 {
		t.Fatalf("aside: %v", aside)
	}
	if got := read(t, filepath.Join(own, "paste-cache", "h2.txt")); got != "more" {
		t.Fatalf("paste-cache: %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, "paste-cache"+asideSuffix)); err == nil {
		t.Fatal("paste-cache: nothing differed, yet set aside")
	}
	if got := read(t, filepath.Join(own, "todos", "t.json")); got != "[]" {
		t.Fatalf("the earlier aside was not merged: %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, "todos"+asideSuffix)); err == nil {
		t.Fatal("the emptied aside should go")
	}
}

// Across volumes a move copies, checks, then removes.
func TestMergeAcrossVolumes(t *testing.T) {
	old := rename
	rename = func(a, b string) error { return &os.LinkError{Op: "rename", Old: a, New: b, Err: syscall.EXDEV} }
	defer func() { rename = old }()
	if runtime.GOOS == "windows" {
		rename = func(a, b string) error { return &os.LinkError{Op: "rename", Old: a, New: b, Err: syscall.Errno(17)} }
	}
	root := t.TempDir()
	src, dst := filepath.Join(root, "src"), filepath.Join(root, "dst")
	write(t, filepath.Join(src, "f.jsonl"), "a\n")
	write(t, filepath.Join(src, "d", "g.jsonl"), "b\n")
	if _, err := mergeDir(src, dst); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(dst, "f.jsonl")) != "a\n" || read(t, filepath.Join(dst, "d", "g.jsonl")) != "b\n" {
		t.Fatal("not copied")
	}
	if !empty(src) {
		t.Fatal("originals should go once copied")
	}
}

// Codex's prompt history is merged line by line into the own one, then
// shared; no line is lost, none kept twice.
func TestShareHistoryMergesCodexPromptHistory(t *testing.T) {
	root := t.TempDir()
	own, home := filepath.Join(root, "own"), filepath.Join(root, "acct")
	write(t, filepath.Join(own, "history.jsonl"), "A\nB\n")
	write(t, filepath.Join(home, "history.jsonl"), "B\nC") // no last newline
	write(t, filepath.Join(home, "history.jsonl"+asideSuffix), "D\n")
	if runtime.GOOS == "windows" {
		t.Skip("junctions")
	}
	if err := ShareHistory("codex", home, own); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(own, "history.jsonl")); got != "A\nB\nD\nC\n" {
		t.Fatalf("merged: %q", got)
	}
	st, err := os.Lstat(filepath.Join(home, "history.jsonl"))
	if err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("not linked: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "history.jsonl"+asideSuffix)); err == nil {
		t.Fatal("the merged aside should go")
	}
}

// Claude Code's prompt history: a link an earlier share made becomes the
// home's own file again; a history it set aside goes to the archive.
func TestClaudePromptHistoryStaysTheHomes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("junctions")
	}
	root := t.TempDir()
	own, home := filepath.Join(root, "own"), filepath.Join(root, "acct")
	write(t, filepath.Join(own, "history.jsonl"), "mine\n")
	write(t, filepath.Join(home, "history.jsonl"+asideSuffix), "old1\nold2\n")
	if err := os.Symlink(filepath.Join(own, "history.jsonl"), filepath.Join(home, "history.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := ShareHistory("claude", home, own); err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(filepath.Join(home, "history.jsonl"))
	if err != nil || !st.Mode().IsRegular() || st.Size() != 0 {
		t.Fatalf("should be an empty file of the home's: %v %v", st, err)
	}
	if read(t, filepath.Join(own, "history.jsonl")) != "mine\n" {
		t.Fatal("the user's own history changed")
	}
	var got []string
	if err := ReadHistoryArchive(home, func(l []byte) { got = append(got, string(l)) }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "old1,old2" {
		t.Fatalf("archive: %v", got)
	}
	if _, err := os.Stat(filepath.Join(home, "history.jsonl"+asideSuffix)); err == nil {
		t.Fatal("the archived aside should go")
	}
}

func historyLines(n, size int) []string {
	out := make([]string, n)
	pad := strings.Repeat("x", size)
	for i := range out {
		out[i] = fmt.Sprintf(`{"display":"%d %s","timestamp":%d}`, i, pad, i)
	}
	return out
}

func allHistory(t *testing.T, home string) []string {
	t.Helper()
	var got []string
	if err := ReadHistoryArchive(home, func(l []byte) { got = append(got, string(l)) }); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := eachLine(filepath.Join(home, "history.jsonl"), func(l []byte) { got = append(got, string(l)) }); err != nil {
		t.Fatal(err)
	}
	return got
}

// A long prompt history keeps its newest part, the rest compressed; every
// line is still there, in order, after two compactions.
func TestCompactHistoryLosesNoLine(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "history.jsonl")
	lines := historyLines(3000, 3000) // ~9 MB
	write(t, path, strings.Join(lines, "\n")+"\n")
	done, err := compactHistory(path)
	if err != nil || !done {
		t.Fatalf("compact: %v %v", done, err)
	}
	st, _ := os.Stat(path)
	if st.Size() > historyKeep || st.Size() < historyKeep/2 {
		t.Fatalf("live part %d bytes", st.Size())
	}
	if b := read(t, path); !strings.HasPrefix(b, `{"display":`) {
		t.Fatalf("live part does not start at a line: %q", b[:40])
	}
	if got := allHistory(t, home); strings.Join(got, "\n") != strings.Join(lines, "\n") {
		t.Fatalf("lines differ: %d vs %d", len(got), len(lines))
	}
	ast, _ := os.Stat(filepath.Join(home, HistoryArchive))
	if ast.Size() > 1<<20 {
		t.Fatalf("archive %d bytes", ast.Size())
	}
	// more lines, compacted again: two frames, all lines in order
	more := historyLines(6000, 3000)[3000:]
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(strings.Join(more, "\n") + "\n")
	f.Close()
	if done, err := compactHistory(path); err != nil || !done {
		t.Fatalf("again: %v %v", done, err)
	}
	all := append(append([]string{}, lines...), more...)
	if got := allHistory(t, home); strings.Join(got, "\n") != strings.Join(all, "\n") {
		t.Fatalf("after two: %d lines vs %d", len(got), len(all))
	}
	// small: left alone
	if done, _ := compactHistory(path); done {
		t.Fatal("a short history was compacted")
	}
}

// TidyHomes shares every home under accounts/, drops a plugins folder of
// downloads only, compacts the prompt history, and leaves a home a
// program runs in.
func TestTidyHomes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("junctions")
	}
	root := t.TempDir()
	own := filepath.Join(root, "own-claude")
	t.Setenv("CLAUDE_CONFIG_DIR", own)
	t.Setenv("CODEX_HOME", filepath.Join(root, "own-codex"))
	pad := filepath.Join(root, "paddock")
	t.Setenv("PADDOCK_HOME", pad)
	write(t, filepath.Join(own, "plugins", "installed_plugins.json"), "{}")
	a := filepath.Join(pad, "accounts", "claude", "a")
	b := filepath.Join(pad, "accounts", "claude", "b")
	c := filepath.Join(pad, "accounts", "claude", "c")
	write(t, filepath.Join(a, "plugins", "known_marketplaces.json"), "{}")
	write(t, filepath.Join(a, "plugins", "marketplaces", "official", "README.md"), strings.Repeat("m", 10000))
	write(t, filepath.Join(a, "paste-cache", "p.txt"), "p")
	lines := historyLines(3000, 3000)
	write(t, filepath.Join(a, "history.jsonl"), strings.Join(lines, "\n")+"\n")
	// b installed a plugin of its own: kept
	write(t, filepath.Join(b, "plugins", "installed_plugins.json"), `{"x":1}`)
	// c runs a Claude Code now (this test's own pid stands for it)
	write(t, filepath.Join(c, "sessions", strconv.Itoa(os.Getpid())+".json"), "{}")
	write(t, filepath.Join(c, "paste-cache", "q.txt"), "q")
	write(t, filepath.Join(pad, "accounts", "codex", "x", "auth.json"), "{}")

	res, err := TidyHomes(pad)
	if err != nil {
		t.Fatal(err)
	}
	if res.Homes != 4 || res.Busy != 1 || res.Compacted != 1 || res.Freed <= 0 {
		t.Fatalf("result: %+v", res)
	}
	if !linksTo(filepath.Join(a, "plugins"), filepath.Join(own, "plugins")) {
		t.Fatal("a's plugins downloads should give way to a link")
	}
	if st, err := os.Lstat(filepath.Join(b, "plugins")); err != nil || st.Mode()&os.ModeSymlink != 0 {
		t.Fatal("b's own plugins should stay")
	}
	if read(t, filepath.Join(own, "paste-cache", "p.txt")) != "p" {
		t.Fatal("a's paste-cache not merged")
	}
	if got := allHistory(t, a); strings.Join(got, "\n") != strings.Join(lines, "\n") {
		t.Fatal("a's history lost lines")
	}
	if st, err := os.Lstat(filepath.Join(c, "paste-cache")); err != nil || st.Mode()&os.ModeSymlink != 0 {
		t.Fatal("a busy home should be left alone")
	}
	if !HistoryShared("codex", filepath.Join(pad, "accounts", "codex", "x"), filepath.Join(root, "own-codex")) {
		t.Fatal("codex home not shared")
	}
	// again: nothing more to do
	res, err = TidyHomes(pad)
	if err != nil || res.Compacted != 0 {
		t.Fatalf("again: %+v %v", res, err)
	}
	if !bytes.Equal([]byte(read(t, filepath.Join(own, "paste-cache", "p.txt"))), []byte("p")) {
		t.Fatal("changed")
	}
}
