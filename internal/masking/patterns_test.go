package masking

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// Each well-known shape is masked as its kind, and comes back whole.
func TestPatterns(t *testing.T) {
	cases := []struct{ kind, text, secret string }{
		{"API_KEY", "key sk-ant-api03-Zx9Yw8Vu7Ts6Rq5Po4Nm3Lk2Ji1Hg0Fe here", "sk-ant-api03-Zx9Yw8Vu7Ts6Rq5Po4Nm3Lk2Ji1Hg0Fe"},
		{"API_KEY", "OPENAI sk-proj-Ab12Cd34Ef56Gh78Ij90Kl12Mn34", "sk-proj-Ab12Cd34Ef56Gh78Ij90Kl12Mn34"},
		{"GITHUB_TOKEN", "ghp_0123456789abcdefghijABCDEFGHIJ012345", "ghp_0123456789abcdefghijABCDEFGHIJ012345"},
		{"GITHUB_TOKEN", "github_pat_11ABCDEFG0123456789_abcdefghij", "github_pat_11ABCDEFG0123456789_abcdefghij"},
		{"AWS_KEY", "aws AKIAIOSFODNN7EXAMPLE x", "AKIAIOSFODNN7EXAMPLE"},
		{"SECRET", "aws_secret_access_key = wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"},
		{"API_KEY", "google AIzaSyA1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7 ok", "AIzaSyA1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7"},
		{"GOOGLE_TOKEN", "ya29.a0AfH6SMBc1d2e3f4g5h6i7j8k9", "ya29.a0AfH6SMBc1d2e3f4g5h6i7j8k9"},
		{"SLACK_TOKEN", "xoxb-123456789012-1234567890123-AbCdEf", "xoxb-123456789012-1234567890123-AbCdEf"},
		{"JWT", "jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"},
		{"PRIVATE_KEY", "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjE=\n-----END OPENSSH PRIVATE KEY-----", "b3BlbnNzaC1rZXktdjE="},
		{"SECRET", "DATABASE_PASSWORD=Tr0ub4dor3xyz\nPORT=8080", "Tr0ub4dor3xyz"},
		{"SECRET", "export STRIPE_SECRET=\"whsec_9f8e7d6c5b4a3\"", "whsec_9f8e7d6c5b4a3"},
		{"SECRET", "İstanbul 配置 ÅPI_TOKEN=Ab12Cd34Ef56Gh78 end", "Ab12Cd34Ef56Gh78"},
		{"SECRET", "client_secret: GOCSPX-K58FWR486LdLJ1mLB8sXC4z6", "GOCSPX-K58FWR486LdLJ1mLB8sXC4z6"},
		{"TOKEN", "Authorization: Bearer abc123DEF456ghi789JKL012mno345", "abc123DEF456ghi789JKL012mno345"},
		{"PASSWORD", "DSN postgres://app:S3cretPw9@db.internal:5432/app", "S3cretPw9"},
		{"PASSWORD", "mongodb+srv://u:pa55word@cluster0.example.net/db", "pa55word"},
		{"GITLAB_TOKEN", "glpat-ABCDEFGHIJ1234567890", "glpat-ABCDEFGHIJ1234567890"},
		{"STRIPE_KEY", "sk_" + "live_51H8abcdefghijklmnopqrstu", "sk_" + "live_51H8abcdefghijklmnopqrstu"},
		{"HF_TOKEN", "hf_abcdefghijklmnopqrstuvwxyz0123456789", "hf_abcdefghijklmnopqrstuvwxyz0123456789"},
	}
	m := New([]byte(strings.Repeat("p", 32)), Options{})
	for _, c := range cases {
		out, kinds := m.MaskText(c.text)
		if strings.Contains(out, c.secret) {
			t.Errorf("%s: %q not masked: %q", c.kind, c.secret, out)
			continue
		}
		if kinds[c.kind] == 0 {
			t.Errorf("%s: masked as %v: %q", c.kind, kinds, out)
		}
		if !strings.Contains(out, "{{"+c.kind+"_") {
			t.Errorf("%s: no placeholder of its kind in %q", c.kind, out)
		}
		if back := m.Restore(out, false); back != c.text {
			t.Errorf("%s: round trip %q, want %q", c.kind, back, c.text)
		}
	}
}

// A value found by its context is masked later wherever it is, as the same
// placeholder; a word-like one is not (it would mask the word everywhere).
func TestKnownValues(t *testing.T) {
	m := New([]byte(strings.Repeat("n", 32)), Options{})
	first, _ := m.MaskText("DB_PASSWORD=Tr0ub4dor3xyz\nURL=postgres://u:password@db/x")
	later, kinds := m.MaskText("the model said: connect with Tr0ub4dor3xyz; the password field")
	if strings.Contains(later, "Tr0ub4dor3xyz") || kinds["SECRET"] != 1 {
		t.Fatalf("a known value not masked later: %q %v", later, kinds)
	}
	ph := strings.TrimPrefix(strings.SplitN(first, "\n", 2)[0], "DB_PASSWORD=")
	if !strings.Contains(later, ph) || !strings.Contains(later, "the password field") {
		t.Fatalf("later %q, placeholder %q", later, ph)
	}
}

// Code that names a secret without holding one, and blobs, stay as they are.
func TestNotSecrets(t *testing.T) {
	texts := []string{
		`token := getToken(ctx)`,
		`apiKey = os.Getenv("OPENAI_API_KEY")`,
		`const tokenDomain = "paddock-relay-v1."`,
		`password: ${{ secrets.DB_PASSWORD }}`,
		`API_KEY=your-api-key-here`,
		`TOKEN_URL=https://oauth2.googleapis.com/token`,
		`passwordMinLength = 12`,
		`secret_key: changeme`,
		`const secret = "sk-ant-api03-" + suffix`,
		`func (c *Client) Token() string { return c.token }`,
		`.sk-loading-spinner { color: red }`,
		`git checkout 3f2a9c1d8e7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f`,
		`sha256: e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`,
		`https://user@example.com/path`,
		`{"https://auth.x.ai":{"key":"k","email":"x@x.com"}}`,
		`uuid 123e4567-e89b-12d3-a456-426614174000`,
	}
	m := New(nil, Options{})
	for _, s := range texts {
		if out, kinds := m.MaskText(s); out != s {
			t.Errorf("masked %v in %q: %q", kinds, s, out)
		}
	}
}

// A base64 blob (an image, a file) is never touched, even when a key's
// shape is in it, and binary-ish fields keep their bytes.
func TestBlobsUntouched(t *testing.T) {
	raw := []byte("PNG....ghp_0123456789abcdefghijABCDEFGHIJ012345....sk-ant-api03-Zx9Yw8Vu7Ts6Rq5Po4Nm3Lk2Ji1Hg0Fe")
	for len(raw) < 2048 {
		raw = append(raw, raw...)
	}
	blob := base64.StdEncoding.EncodeToString(raw)
	body, _ := json.Marshal(map[string]any{
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": blob}},
			map[string]any{"type": "document", "source": map[string]any{"type": "text", "data": "data:text/plain;base64," + blob}},
			map[string]any{"type": "text", "text": "inline " + strings.Repeat("QUJD", 300)},
		}}},
	})
	m := New(nil, Options{})
	out, kinds, err := m.MaskJSON(body)
	if err != nil || len(kinds) != 0 || string(out) != string(body) {
		t.Fatalf("blob changed: kinds %v err %v", kinds, err)
	}
}

// Every protocol's request shape: the texts the vendor reads are masked
// (prompts, tool results, file contents, a system prompt, instructions),
// ids and signatures are not.
func TestProtocolsRequests(t *testing.T) {
	key := "ghp_0123456789abcdefghijABCDEFGHIJ012345"
	bodies := map[string]any{
		"anthropic": map[string]any{"model": "claude-x", "system": "env GITHUB=" + key, "messages": []any{
			map[string]any{"role": "user", "content": "use " + key},
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "toolu_1", "name": "bash", "input": map[string]any{"command": "echo " + key}}}},
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "content": ".env:\nGH=" + key}}},
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "thinking", "thinking": "the key " + key, "signature": "sig" + key}}},
		}},
		"chat": map[string]any{"model": "gpt-x", "messages": []any{
			map[string]any{"role": "system", "content": "k " + key},
			map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": "sh", "arguments": `{"cmd":"curl -H 'x: ` + key + `'"}`}}}},
			map[string]any{"role": "tool", "tool_call_id": "call_1", "content": "out " + key},
		}},
		"responses": map[string]any{"model": "gpt-x", "instructions": "k " + key, "input": []any{
			map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": key}}},
			map[string]any{"type": "function_call", "call_id": "c1", "name": "sh", "arguments": `{"cmd":"` + key + `"}`},
			map[string]any{"type": "function_call_output", "call_id": "c1", "output": key},
			map[string]any{"type": "reasoning", "encrypted_content": "enc" + key},
		}},
		"gemini": map[string]any{"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": key}, map[string]any{"thoughtSignature": "ts" + key}}}}},
	}
	m := New([]byte(strings.Repeat("q", 32)), Options{})
	for name, b := range bodies {
		raw, _ := json.Marshal(b)
		out, kinds, phs, err := m.Mask(raw)
		if err != nil {
			t.Fatal(name, err)
		}
		s := string(out)
		left := strings.Count(s, key)
		want := strings.Count(s, "sig"+key) + strings.Count(s, "enc"+key) + strings.Count(s, "ts"+key)
		if left != want {
			t.Errorf("%s: %d copies left, want %d (only in signatures): %s", name, left, want, s)
		}
		if kinds["GITHUB_TOKEN"] == 0 || len(phs) != 1 {
			t.Errorf("%s: kinds %v placeholders %v (one value: one placeholder)", name, kinds, phs)
		}
	}
}

// The same value is the same placeholder in every request and after a
// restart with the same key: a prompt the vendor cached stays cached.
func TestStablePlaceholders(t *testing.T) {
	key := []byte(strings.Repeat("s", 32))
	a, _ := New(key, Options{}).MaskText("x sk-proj-Ab12Cd34Ef56Gh78Ij90Kl12Mn34 y")
	b, _ := New(key, Options{}).MaskText("x sk-proj-Ab12Cd34Ef56Gh78Ij90Kl12Mn34 y")
	if a != b {
		t.Fatalf("%q != %q", a, b)
	}
	c, _ := New(nil, Options{}).MaskText("x sk-proj-Ab12Cd34Ef56Gh78Ij90Kl12Mn34 y")
	if c == a {
		t.Fatal("another key made the same placeholder")
	}
}

// A placeholder the vendor streams in pieces, in a tool call's JSON
// arguments, comes back as the value escaped for JSON.
func TestStreamToolArgsRoundTrip(t *testing.T) {
	m := New([]byte(strings.Repeat("r", 32)), Options{})
	pemKey := "-----BEGIN EC PRIVATE KEY-----\nMHcCAQEEIA==\n-----END EC PRIVATE KEY-----"
	masked, _ := m.MaskText("write " + pemKey)
	ph := strings.TrimPrefix(masked, "write ")
	args := `{"path":"k.pem","content":"` + ph + `"}`
	st := m.NewStream()
	var got strings.Builder
	for i := 0; i < len(args); i += 3 {
		got.WriteString(st.Delta(1, args[i:min(i+3, len(args))], true))
	}
	got.WriteString(st.Flush(1, true))
	var v map[string]string
	if err := json.Unmarshal([]byte(got.String()), &v); err != nil {
		t.Fatalf("%v: %s", err, got.String())
	}
	if v["content"] != pemKey {
		t.Fatalf("content %q", v["content"])
	}
}

// BenchmarkMask200KB is a 200 KB request (a long conversation with file
// contents and a few secrets), as an agent sends late in a task.
func BenchmarkMask200KB(b *testing.B) {
	body := bigRequest(200 << 10)
	m := New([]byte(strings.Repeat("b", 32)), Options{})
	b.SetBytes(int64(len(body)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, _, err := m.Mask(body); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkMask200KBClean is the same size with nothing to mask.
func BenchmarkMask200KBClean(b *testing.B) {
	body := bigRequest(200 << 10)
	body = []byte(strings.NewReplacer("ghp_", "gxp_", "sk-proj-", "sx-proj-", "AKIA", "AXIA").Replace(string(body)))
	m := New(nil, Options{})
	b.SetBytes(int64(len(body)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _, _ = m.Mask(body)
	}
}

func bigRequest(size int) []byte {
	src := `func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	token := r.Header.Get("Authorization") // checked below
	if err := s.check(token); err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	for i, item := range s.items { fmt.Fprintf(w, "%d %s\n", i, item.Name) }
}
`
	var msgs []any
	n := 0
	for i := 0; n < size; i++ {
		text := strings.Repeat(src, 8)
		if i%10 == 0 {
			text += fmt.Sprintf("\nGITHUB_TOKEN=ghp_%036d\nOPENAI=sk-proj-Ab12Cd34Ef56Gh78Ij90Kl%d\nAKIAIOSFODNN7EXAMPL%d\n", i, i, i%10)
		}
		msgs = append(msgs, map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": fmt.Sprint("t", i), "content": text}}})
		n += len(text)
	}
	b, _ := json.Marshal(map[string]any{"model": "m", "max_tokens": 1000, "messages": msgs})
	return b
}
