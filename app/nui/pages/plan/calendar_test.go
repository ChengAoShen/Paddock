package plan

import (
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// The quota resets of a day are one line that says how many, and opens to
// each; one alone says whose it is.
func TestResetsADayALine(t *testing.T) {
	nuitest.SetLang(t, "en")
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local)
	at := func(d, h int) client.QuotaWindow {
		return client.QuotaWindow{Kind: "5h", ResetAt: time.Date(2026, 12, 14+d, h, 0, 0, 0, time.Local)}
	}
	w := &client.Workspace{Accounts: []client.Account{
		{ID: "a", Label: "Claude Max", Windows: []client.QuotaWindow{at(0, 15), at(1, 3)}},
		{ID: "b", Label: "ChatGPT Pro", Windows: []client.QuotaWindow{at(0, 11)}},
		{ID: "c", Label: "Kimi", Windows: []client.QuotaWindow{at(0, 11)}},
	}}
	items, _ := Items(w, nil, now, Days)
	if len(items) != 2 || items[0].Title != "2 quota resets" || items[0].At.Hour() != 11 || len(items[0].Resets) != 2 || items[0].Source != "ChatGPT Pro, Kimi, Claude Max" {
		t.Fatalf("%+v", items)
	}
	if items[1].Title != "Claude Max: quota resets (5 hours)" {
		t.Errorf("one alone: %q", items[1].Title)
	}
}

func TestResetsOpen(t *testing.T) {
	m := sample.New(false)
	_, tt := open(t, m, "/plan")
	w, _ := m.Workspace(t.Context())
	items, _ := Items(w, nil, time.Now(), Days)
	for _, it := range items {
		if len(it.Resets) > 1 {
			nuitest.Click(t, tt, it.Title)
			nuitest.Want(t, tt, it.Resets[0].Title, it.Resets[1].Title, "Open quotas")
			return
		}
	}
	t.Fatal("the sample has no day of several resets")
}

// The widget's big time is the viewer's, as the small one under it.
func TestWidgetTimeLocal(t *testing.T) {
	was := time.Local
	time.Local = time.FixedZone("here", 9*3600)
	t.Cleanup(func() { time.Local = was })
	nuitest.SetLang(t, "en")
	at := time.Date(2026, 12, 14, 5, 20, 0, 0, time.UTC)
	if big, _ := itemTime(Item{At: at}); big != "14:20" {
		t.Errorf("the big time is %s", big)
	}
	if small := ovWhen(Item{At: at}, at.Add(-time.Hour).Local()); small != "Today 14:20" {
		t.Errorf("the small one %s", small)
	}
}

// An event opened by a link opens its drawer; closed, the page is itself.
func TestEventLink(t *testing.T) {
	m := sample.New(false)
	w, _ := m.Workspace(t.Context())
	e := w.Events[0]
	a, tt := open(t, m, "/plan?event="+e.ID)
	nuitest.Want(t, tt, e.Title, "Deadline", "Delete…")
	nuitest.Click(t, tt, "Cancel")
	if p := a.Router.Path(); p != "/plan" {
		t.Errorf("the page stays at %s", p)
	}
}
