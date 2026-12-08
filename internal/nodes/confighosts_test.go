package nodes

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigHosts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".ssh")
	os.MkdirAll(filepath.Join(dir, "conf.d"), 0o700)
	os.WriteFile(filepath.Join(dir, "config"), []byte(`Include conf.d/*
Host gpu lab
  HostName 10.0.0.7
  User me
Host *.corp !bad *
  User other
`), 0o600)
	os.WriteFile(filepath.Join(dir, "conf.d", "work"), []byte("Host work-mac\n  HostName mac.local\n"), 0o600)
	got := ConfigHosts(dir)
	if len(got) != 3 || got[0].Alias != "work-mac" || got[0].HostName != "mac.local" ||
		got[1].Alias != "gpu" || got[1].HostName != "10.0.0.7" || got[1].User != "me" || got[2].Alias != "lab" {
		t.Fatalf("%+v", got)
	}
	if ConfigHosts(t.TempDir()) != nil {
		t.Fatal("no config: no hosts")
	}
}
