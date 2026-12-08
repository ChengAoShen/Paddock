package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The Hub's browser through the source: the routes asked, what comes
// back, and a Hub that has none of them.
func TestLiveHubBrowser(t *testing.T) {
	var calls []string
	mux := http.NewServeMux()
	rec := func(r *http.Request) string {
		b, _ := io.ReadAll(r.Body)
		s := r.Method + " " + r.URL.RequestURI()
		if len(b) > 0 {
			s += " " + string(b)
		}
		calls = append(calls, s)
		return string(b)
	}
	mux.HandleFunc("GET /v1/browser", func(w http.ResponseWriter, r *http.Request) {
		rec(r)
		fmt.Fprint(w, `{"machine":"studio","browser":"Google Chrome","no_display":true,"running":true,"version":"Chrome/140","agents":true,
			"profile":"/home/hub/.paddock/browser/profile","tabs":[{"id":"T 1","title":"Sign in","url":"https://example.com/login"}]}`)
	})
	mux.HandleFunc("POST /v1/browser/open", func(w http.ResponseWriter, r *http.Request) { rec(r); fmt.Fprint(w, `{}`) })
	mux.HandleFunc("PUT /v1/browser/settings", func(w http.ResponseWriter, r *http.Request) { rec(r); fmt.Fprint(w, `{}`) })
	mux.HandleFunc("GET /v1/browser/tabs/{id}/shot", func(w http.ResponseWriter, r *http.Request) {
		rec(r)
		if r.PathValue("id") != "T 1" {
			http.Error(w, `{"error":"no tab `+r.PathValue("id")+`: it was closed"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("\xff\xd8shot"))
	})
	mux.HandleFunc("GET /v1/browser/tabs/{id}/frame", func(w http.ResponseWriter, r *http.Request) {
		rec(r)
		w.Header().Set("X-Paddock-Frame", "abc")
		w.Header().Set("X-Paddock-Width", "1280")
		w.Header().Set("X-Paddock-Height", "800.5")
		if r.URL.Query().Get("have") == "abc" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Write([]byte("\xff\xd8frame"))
	})
	mux.HandleFunc("POST /v1/browser/tabs/{id}/input", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Events []BrowserInput `json:"events"`
		}
		if err := json.Unmarshal([]byte(rec(r)), &req); err != nil || len(req.Events) == 0 {
			http.Error(w, `{"error":"input: nothing"}`, http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"ok":true}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewHub(HubOptions{Name: "Studio", Transport: http.DefaultTransport, Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	var hb HubBrowser = l

	st, err := hb.BrowserStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Machine != "studio" || st.Browser != "Google Chrome" || !st.NoDisplay || !st.Running || !st.Agents || st.Missing ||
		len(st.Tabs) != 1 || st.Tabs[0] != (BrowserTab{ID: "T 1", Title: "Sign in", URL: "https://example.com/login"}) {
		t.Fatalf("status %+v", st)
	}
	if err := hb.OpenBrowser(ctx); err != nil {
		t.Fatal(err)
	}
	if err := hb.SetBrowserAgents(ctx, false); err != nil {
		t.Fatal(err)
	}
	if b, err := hb.BrowserShot(ctx, "T 1"); err != nil || string(b) != "\xff\xd8shot" {
		t.Fatalf("shot %q %v", b, err)
	}
	if _, err := hb.BrowserShot(ctx, "gone"); err == nil || !strings.Contains(err.Error(), "no tab gone") || errors.Is(err, ErrOldHub) {
		t.Fatalf("a closed tab's shot: %v", err)
	}
	f, err := hb.BrowserFrame(ctx, "T 1", "")
	if err != nil || string(f.JPEG) != "\xff\xd8frame" || f.Width != 1280 || f.Height != 800.5 || f.Tag != "abc" {
		t.Fatalf("frame %+v %v", f, err)
	}
	if f, err = hb.BrowserFrame(ctx, "T 1", f.Tag); err != nil || f.JPEG != nil || f.Tag != "abc" || f.Width != 1280 {
		t.Fatalf("unchanged frame %+v %v", f, err)
	}
	if err := hb.BrowserInput(ctx, "T 1", []BrowserInput{{Type: "click", X: 10, Y: 20.5}, {Type: "text", Text: "hi"}, {Type: "key", Key: "Enter", Shift: true}}); err != nil {
		t.Fatal(err)
	}
	if err := hb.BrowserInput(ctx, "T 1", nil); err == nil || !strings.Contains(err.Error(), "input: nothing") {
		t.Fatalf("refused input: %v", err)
	}
	want := []string{
		"GET /v1/browser",
		"POST /v1/browser/open {}",
		`PUT /v1/browser/settings {"agents":false}`,
		"GET /v1/browser/tabs/T%201/shot?width=480",
		"GET /v1/browser/tabs/gone/shot?width=480",
		"GET /v1/browser/tabs/T%201/frame?have=",
		"GET /v1/browser/tabs/T%201/frame?have=abc",
		`POST /v1/browser/tabs/T%201/input {"events":[{"type":"click","x":10,"y":20.5},{"type":"text","text":"hi"},{"type":"key","key":"Enter","shift":true}]}`,
		`POST /v1/browser/tabs/T%201/input {"events":null}`,
	}
	if got := strings.Join(calls, "\n"); got != strings.Join(want, "\n") {
		t.Fatalf("calls\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}

	// An older Hub: every one of them says so.
	old := httptest.NewServer(http.NewServeMux())
	defer old.Close()
	o := NewHub(HubOptions{Name: "Old", Transport: http.DefaultTransport, Gateway: old.URL, Agentd: old.URL})
	defer o.Close()
	if _, err := o.BrowserStatus(ctx); !errors.Is(err, ErrOldHub) {
		t.Errorf("status of an older hub: %v", err)
	}
	if err := o.OpenBrowser(ctx); !errors.Is(err, ErrOldHub) {
		t.Errorf("open on an older hub: %v", err)
	}
	if err := o.SetBrowserAgents(ctx, true); !errors.Is(err, ErrOldHub) {
		t.Errorf("settings of an older hub: %v", err)
	}
	if _, err := o.BrowserShot(ctx, "T1"); !errors.Is(err, ErrOldHub) {
		t.Errorf("shot of an older hub: %v", err)
	}
	if _, err := o.BrowserFrame(ctx, "T1", ""); !errors.Is(err, ErrOldHub) {
		t.Errorf("frame of an older hub: %v", err)
	}
	if err := o.BrowserInput(ctx, "T1", []BrowserInput{{Type: "text", Text: "x"}}); !errors.Is(err, ErrOldHub) {
		t.Errorf("input to an older hub: %v", err)
	}
}
