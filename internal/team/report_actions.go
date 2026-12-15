package team

// What the person does with a report on the report page (汇报页,
// docs/PLAN-0.0.22.md 二.8): accept the work, or send it back with a
// comment. Kept per task (kv "report/<t12>"); a report sent back goes to
// its agent as the same task again, with the person's words.
//
//	POST /v1/reports/{id}/accept       the person takes the work (a done report)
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
const (
	ReportAccepted = "accepted"
	ReportSentBack = "sent_back"
)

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
	if json.Unmarshal([]byte(v), &m) != nil || m.State == "" {
		return
	}
	if m.State == ReportSentBack && d.Reported.After(m.Reported) {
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

// AcceptReport: the person takes a done report's work. A team lead's
// accepts the team's task too (accept.go), as the board's Accept does.
func (h *Hub) AcceptReport(id string) error {
	d, x, err := h.ReportTask(id)
	if err != nil {
		return err
	}
	if d.Status != "done" {
		return Conflict(errors.New("only a done report is accepted; send it back instead"))
	}
	if err := h.putReportMark(TaskRef(d.ID), reportMark{State: ReportAccepted, At: time.Now().UTC(), Reported: d.Reported}); err != nil {
		return err
	}
	if x.Team != "" {
		if t, err := h.db.Team(x.Team); err == nil && t.Lead == x.ID {
			return h.Accept(t.ID, true)
		}
	}
	h.TeamEvent(x.Team, "report_state", map[string]string{"task_id": TaskRef(d.ID), "state": ReportAccepted})
	return nil
}

// SendBackReport gives a report back to its agent as the same task, with
// the person's comment (a done one's "what to change", a blocked or
// failed one's answer); an accepted team task opens again.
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
	if x.Team != "" {
		h.reopen(x.Team)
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
		Reply(w, struct{}{}, h.AcceptReport(r.PathValue("id")))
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
