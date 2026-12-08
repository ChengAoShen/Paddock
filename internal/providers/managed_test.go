package providers

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"paddock/internal/config"
)

func fakeJWT(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	return "e30." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

func codexHome(t *testing.T, dir, email, account string) {
	t.Helper()
	os.MkdirAll(dir, 0o700)
	f := map[string]any{"auth_mode": "chatgpt", "tokens": map[string]string{
		"id_token":     fakeJWT(map[string]any{"email": email, "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "plus"}}),
		"access_token": fakeJWT(map[string]any{"exp": 4102444800}), "refresh_token": "r", "account_id": account}}
	b, _ := json.Marshal(f)
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Accounts signed in later in Paddock's managed homes join a running
// provider once; the same account twice joins once.
func TestCodexAddHomes(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "default")
	codexHome(t, first, "a@example.com", "acct-a")
	p, err := NewCodexProvider(config.Provider{ID: "codex", Kind: "codex", Homes: []string{first}})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(p.Accounts()); n != 1 {
		t.Fatalf("%d accounts", n)
	}
	if got := ManagedHomes(root, "codex"); len(got) != 0 {
		t.Fatalf("managed %v", got)
	}
	second := filepath.Join(root, "accounts", "codex", "2")
	codexHome(t, second, "b@example.com", "acct-b")
	dupe := filepath.Join(root, "accounts", "codex", "3")
	codexHome(t, dupe, "a@example.com", "acct-a")
	empty := filepath.Join(root, "accounts", "codex", "4")
	os.MkdirAll(empty, 0o700)
	homes := ManagedHomes(root, "codex")
	if len(homes) != 3 {
		t.Fatalf("managed %v", homes)
	}
	// Concurrent readers while accounts are added.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 200 {
			_ = p.Accounts()
		}
	}()
	if n := p.AddHomes(homes); n != 1 {
		t.Fatalf("added %d, want 1", n)
	}
	wg.Wait()
	if n := p.AddHomes(homes); n != 0 {
		t.Fatalf("added again %d", n)
	}
	labels := []string{}
	for _, a := range p.Accounts() {
		labels = append(labels, a.Label)
	}
	if len(labels) != 2 || labels[1] != "b@example.com" {
		t.Fatalf("accounts %v", labels)
	}
}

func TestCodexRemoveManagedAccount(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "default")
	codexHome(t, first, "a@example.com", "acct-a")
	p, err := NewCodexProvider(config.Provider{ID: "codex", Kind: "codex", Homes: []string{first}})
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(root, "accounts", "codex", "2")
	codexHome(t, second, "b@example.com", "acct-b")
	p.AddHomes(ManagedHomes(root, "codex"))
	var managed string
	for _, a := range p.Accounts() {
		if IsManagedHome(root, p.AccountHome(a.ID)) {
			managed = a.ID
		}
	}
	if managed == "" || IsManagedHome(root, first) {
		t.Fatal("managed home not told apart")
	}
	if home, ok := p.RemoveAccount(managed); !ok || home != second {
		t.Fatalf("remove: %q %v", home, ok)
	}
	if n := len(p.Accounts()); n != 1 {
		t.Fatalf("%d accounts left", n)
	}
	// Signed in again, it comes back.
	if n := p.AddHomes([]string{second}); n != 1 {
		t.Fatalf("re-add %d", n)
	}
}
