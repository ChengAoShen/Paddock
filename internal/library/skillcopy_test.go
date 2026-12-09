package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On Windows a skill's copy is swapped whole: when a program holds a file
// of the old copy open, updating or removing it leaves it as it was (still
// Paddock's, still whole) and says so; nothing half-made is left in the
// skills folder.
func TestSkillCopySwap(t *testing.T) {
	e := sandbox(t)
	e.GOOS = "windows"
	lib := filepath.Join(e.Paddock, "library")
	skill := filepath.Join(lib, "skills", "review", "SKILL.md")
	write(t, skill, "---\nname: review\n---\nv1\n")
	skills := filepath.Join(e.Home, ".claude", "skills")
	dst := filepath.Join(skills, "review")
	sync := func() *Report {
		t.Helper()
		l, err := Load(lib)
		if err != nil {
			t.Fatal(err)
		}
		r, err := Sync(e, l, agents("claude"), false)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	only := func(want ...string) {
		t.Helper()
		ents, _ := os.ReadDir(skills)
		var got []string
		for _, d := range ents {
			got = append(got, d.Name())
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("skills folder: %v, want %v", got, want)
		}
	}
	if r := sync(); len(r.Problems) != 0 {
		t.Fatal(r.Problems)
	}
	if !strings.Contains(read(t, filepath.Join(dst, "SKILL.md")), "v1") || !ours(dst, filepath.Dir(skill)) {
		t.Fatal("no copy")
	}
	only("review")

	held := func(from, to string) error {
		if from == dst {
			return errors.New("The process cannot access the file because it is being used by another process.")
		}
		return os.Rename(from, to)
	}
	rename = held
	defer func() { rename = os.Rename }()
	write(t, skill, "---\nname: review\n---\nv2\n")
	r := sync()
	if len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "a program has a file of it open") {
		t.Errorf("problems: %v", r.Problems)
	}
	if !strings.Contains(read(t, filepath.Join(dst, "SKILL.md")), "v1") || !ours(dst, filepath.Dir(skill)) {
		t.Errorf("the held copy was not left as it was: %q", read(t, filepath.Join(dst, "SKILL.md")))
	}
	only("review")
	rename = os.Rename
	if r := sync(); len(r.Problems) != 0 || !strings.Contains(read(t, filepath.Join(dst, "SKILL.md")), "v2") {
		t.Errorf("updated: %v %q", r.Problems, read(t, filepath.Join(dst, "SKILL.md")))
	}

	// taken out of the library while held: left whole; then gone
	if err := os.RemoveAll(filepath.Dir(skill)); err != nil {
		t.Fatal(err)
	}
	rename = held
	if r := sync(); len(r.Problems) != 1 || !ours(dst, filepath.Dir(skill)) {
		t.Errorf("removal while held: %v", r.Problems)
	}
	rename = os.Rename
	if r := sync(); len(r.Problems) != 0 {
		t.Errorf("removal: %v", r.Problems)
	}
	only()
}
