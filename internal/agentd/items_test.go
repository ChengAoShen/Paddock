package agentd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"paddock/internal/convfold"
)

// The folded stream of a real session reads as the fold of its log, and
// the items a window let go are served folded too.
func TestServeItems(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: gitRepo(t), Worktree: true, Prompt: &PromptRequest{Text: "work now"}})
	until(t, m, ch, "always", isKind(EventTurnEnd))
	_ = m.Prompt(ctx, meta.ID, PromptRequest{Text: "hello"})
	until(t, m, ch, "", isKind(EventTurnEnd))
	evs, _ := m.store.ReadEvents(meta.ID, 0)
	want := convfold.New(convfold.Translator("zh"))
	for _, e := range evs {
		want.Apply(convfold.AgentdEvent(e), func(string) string { return "" })
	}

	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, "GET", srv.URL+"/v1/sessions/"+meta.ID+"/items?lang=zh", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("%v %v", res, err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	mir := convfold.NewMirror("zh", nil)
	for sc.Scan() {
		if b, ok := bytes.CutPrefix(sc.Bytes(), []byte("data: ")); ok {
			var p convfold.Patch
			if err := json.Unmarshal(b, &p); err != nil {
				t.Fatal(err)
			}
			mir.Apply(p)
			if p.Seq >= evs[len(evs)-1].Seq {
				break
			}
		}
	}
	g, _ := json.Marshal(mir.View())
	w, _ := json.Marshal(want.View())
	if string(g) != string(w) {
		t.Fatalf("the folded stream differs from the fold:\n got %.500s\nwant %.500s", g, w)
	}
	if n := len(mir.Items()); n < 4 {
		t.Fatalf("%d items", n)
	}

	var older struct {
		Items []convfold.Item `json:"items"`
	}
	r2, err := http.Get(srv.URL + "/v1/sessions/" + meta.ID + "/items/older?before=i3")
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Body.Close()
	_ = json.NewDecoder(r2.Body).Decode(&older)
	if len(older.Items) != 2 || older.Items[0].ID != "i1" || older.Items[1].ID != "i2" {
		t.Fatalf("older %+v", older.Items)
	}

	// Stopped, and the app's mirror at the log's end: the stream ends at
	// once with nothing in it (nothing folded); a mirror behind it is
	// sent what it lacks.
	if err := m.Stop(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	last, _ := m.store.TailSeq(meta.ID)
	body := func(since int64) (string, string) {
		t.Helper()
		r, err := http.Get(srv.URL + "/v1/sessions/" + meta.ID + "/items?lang=zh&since=" + strconv.FormatInt(since, 10))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return string(b), r.Header.Get(BacklogHeader)
	}
	if b, h := body(last); b != "" || h != strconv.FormatInt(last, 10) {
		t.Fatalf("caught up: body %q, backlog %q (want empty, %d)", b, h, last)
	}
	if b, _ := body(last - 1); !strings.Contains(b, "data: ") {
		t.Fatalf("a mirror one behind got nothing: %q", b)
	}
}
