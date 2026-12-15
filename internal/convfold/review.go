package convfold

import (
	"encoding/json"
	"time"
)

// agentReview folds a notice that carries a review card in (put, or
// updated by its id); false when the notice has none.
func (c *Conv) agentReview(t time.Time, raw json.RawMessage) bool {
	var n struct {
		Message string `json:"message"`
		Review  *struct {
			ID      string `json:"id"`
			By      string `json:"by"`
			Session string `json:"session"`
			Agent   string `json:"agent"`
			Model   string `json:"model"`
			Target  string `json:"target"`
			Status  string `json:"status"`
			Text    string `json:"text"`
			Verdict string `json:"verdict"`
			Error   string `json:"error"`
			Sent    bool   `json:"sent"`
			Auto    bool   `json:"auto"`
			Round   int    `json:"round"`
			Rounds  int    `json:"rounds"`
		} `json:"review"`
	}
	if json.Unmarshal(raw, &n) != nil || n.Review == nil || n.Review.ID == "" {
		return false
	}
	v := n.Review
	r := &Review{ID: v.ID, Target: v.Target, Running: v.Status == "running", Text: v.Text, By: v.By, Program: v.Agent, Model: v.Model,
		Reviewer: v.Session, Verdict: v.Verdict, Error: v.Error, Sent: v.Sent, Auto: v.Auto, Round: v.Round, Rounds: v.Rounds}
	id := "review-" + v.ID
	for i := len(c.items) - 1; i >= 0; i-- {
		if c.items[i].ID == id {
			c.items[i].Review, c.items[i].Text = r, ReviewText(r)
			return true
		}
	}
	c.add(Item{ID: id, Kind: "review", Time: t, Review: r, Text: ReviewText(r)})
	return true
}
