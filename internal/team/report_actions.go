package team

// What the person did with a report. 0.0.22's report page could accept
// the work or send it back with a comment; 0.0.23 has no acceptance (a
// person not happy with a result replies in the conversation), and the
// desktop no longer offers either. A 0.0.22 phone App still sends both:
// accept answers and changes nothing; send-back still gives the person's
// words to the agent as the same task again. Kept per task
// (kv "report/<t12>"; an "accepted" mark 0.0.22 left is not read).
//
//	POST /v1/reports/{id}/accept       (0.0.22 Apps) does nothing
//	POST /v1/reports/{id}/send-back    {comment}: back to the agent on the same task

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"paddock/internal/store"
)

// What the person did with a report (Report.State).
const ReportSentBack = "sent_back"

const reportStateKey = "report/" // + task id ("t12"): reportMark

// reportMark is what the person did with a report.
type reportMark struct {
	State   string    `json:"state"`
	At      time.Time `json:"at"`
	Comment string    `json:"comment,omitempty"`
	// Reported is the report's time it was about: a newer report on the
	// same task (after a send-back) is a new one to read.
	Reported time.Time `json:"reported"`
}

// reportState fills a report's Latest and State. newest caches each
// agent's newest task.
func (h *Hub) reportState(r *Report, d store.Delegation, newest map[string]int64) {
	n, ok := newest[d.Session]
	if !ok {
		if ds, err := h.db.Delegations(store.DelegationQuery{Session: d.Session, Limit: 1}); err == nil && len(ds) > 0 {
			n = ds[0].ID
		}
		newest[d.Session] = n
	}
	r.Latest = n == d.ID
	v, err := h.db.GetKV(reportStateKey + r.ID)
	if err != nil {
		return
	}
	var m reportMark
	if json.Unmarshal([]byte(v), &m) != nil || m.State != ReportSentBack {
		return // none, or 0.0.22's "accepted": not read
	}
	if d.Reported.After(m.Reported) {
		return // reported again since it was sent back: to read anew
	}
	r.State, r.StateAt, r.Comment = m.State, m.At, m.Comment
}

func (h *Hub) ReportTask(id string) (store.Delegation, store.Session, error) {
	n, ok := ParseTaskRef(id)
	if !ok {
		return store.Delegation{}, store.Session{}, NotFound(errors.New("no report " + id))
	}
	d, err := h.db.Delegation(n)
	if err != nil {
		return d, store.Session{}, NotFound(errors.New("no report " + id))
	}
	x, err := h.db.Session(d.Session)
	if err != nil {
		return d, x, NotFound(errors.New("the agent of " + id + " is gone"))
	}
	return d, x, nil
}

// SendBackReport gives a report back to its agent as the same task, with
// the person's comment (a done one's "what to change", a blocked or
// failed one's answer).
func (h *Hub) SendBackReport(id, comment string) error {
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return BadRequest(errors.New("say what is to change"))
	}
	d, x, err := h.ReportTask(id)
	if err != nil {
		return err
	}
	ref := TaskRef(d.ID)
	head := "The person sent your report back. What to change:"
	if d.Status == "blocked" || d.Status == "failed" {
		head = "The person answered your " + d.Status + " report:"
	}
	text := head + "\n" + comment + "\n\nYour report was: " + Clip(d.Summary, 600) + "\n" + ReportNote(ref)
	if _, err := h.Send(store.BusMessage{Team: x.Team, From: store.ToHuman, To: x.ID, Kind: "task", Text: text}, []string{x.ID}); err != nil {
		return err
	}
	if _, err := h.db.UpdateDelegation(d.ID, func(d *store.Delegation) {
		if d.Status == "done" || d.Status == "failed" {
			d.Status = "working" // open again: its next report closes it
		}
	}); err != nil {
		return err
	}
	if err := h.putReportMark(ref, reportMark{State: ReportSentBack, At: time.Now().UTC(), Comment: Clip(comment, 2000), Reported: d.Reported}); err != nil {
		return err
	}
	h.TeamEvent(x.Team, "report_state", map[string]string{"task_id": ref, "state": ReportSentBack})
	return nil
}

func (h *Hub) putReportMark(ref string, m reportMark) error {
	b, _ := json.Marshal(m)
	return h.db.PutKV(reportStateKey+ref, string(b))
}

func (h *Hub) reportActionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/reports/{id}/accept", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, struct{}{}, nil) // a 0.0.22 App's accept: nothing to do
	})
	mux.HandleFunc("POST /v1/reports/{id}/send-back", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Comment string `json:"comment"`
		}
		if Decode(w, r, &req) {
			Reply(w, struct{}{}, h.SendBackReport(r.PathValue("id"), req.Comment))
		}
	})
}
