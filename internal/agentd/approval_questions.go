package agentd

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"paddock/internal/acp"
)

// questionFromElicitation reads an elicitation's form.
func questionFromElicitation(req acp.ElicitationRequest) *Question {
	q := &Question{Message: req.Message, Source: "elicitation", URL: req.URL, ElicitationID: req.ElicitationID}
	sc := req.RequestedSchema
	if sc == nil {
		return q
	}
	keys := sc.Order
	if len(keys) == 0 {
		for k := range sc.Properties {
			keys = append(keys, k)
		}
		sort.Strings(keys)
	}
	fields := map[string]int{}
	for _, k := range keys {
		p, ok := sc.Properties[k]
		if !ok {
			continue
		}
		f := QuestionField{Key: k, Title: p.Title, Question: p.Description, Required: slices.Contains(sc.Required, k)}
		opts := func(list []acp.ElicitOption, enum, names []string) []QuestionOption {
			var out []QuestionOption
			for _, o := range list {
				l := o.Title
				if l == "" {
					l = o.Const
				}
				out = append(out, QuestionOption{Value: o.Const, Label: l, Description: o.Description})
			}
			for i, e := range enum {
				l := e
				if i < len(names) {
					l = names[i]
				}
				out = append(out, QuestionOption{Value: e, Label: l})
			}
			return out
		}
		switch p.Type {
		case "array":
			f.Type = "multi"
			if p.Items != nil {
				f.Options = opts(append(p.Items.AnyOf, p.Items.OneOf...), p.Items.Enum, p.Items.EnumNames)
			}
		case "boolean":
			f.Type = "boolean"
		case "number", "integer":
			f.Type = "number"
		default:
			f.Options = opts(p.OneOf, p.Enum, p.EnumNames)
			f.Type = "text"
			if len(f.Options) > 0 {
				f.Type = "single"
			}
		}
		// Claude Code's AskUserQuestion: question_<n>_custom is the "Other"
		// box of question_<n>.
		if base, ok := strings.CutSuffix(k, "_custom"); ok && f.Type == "text" {
			if i, ok := fields[base]; ok {
				q.Fields[i].Other = k
				continue
			}
		}
		fields[k] = len(q.Fields)
		q.Fields = append(q.Fields, f)
	}
	if len(q.Fields) == 1 && q.Fields[0].Question == "" {
		q.Fields[0].Question = req.Message
	}
	return q
}

// choicesQuestion: a permission request whose options are answers rather
// than allow / reject (options of other kinds, or a question tool).
func choicesQuestion(f Facts, tc acp.ToolCall, opts []acp.PermissionOption) *Question {
	odd := false
	for _, o := range opts {
		switch o.Kind {
		case acp.AllowOnce, acp.AllowAlways, acp.RejectOnce, acp.RejectAlways:
		default:
			odd = true
		}
	}
	ask := strings.EqualFold(f.Tool, "AskUserQuestion") || strings.EqualFold(f.Tool, "ask_user") || strings.EqualFold(f.Tool, "ask_followup_question")
	if !odd && !ask {
		return nil
	}
	q := &Question{Message: tc.Title, Choices: true, Source: "permission"}
	var in struct {
		Question  string `json:"question"`
		Questions []struct {
			Question string `json:"question"`
		} `json:"questions"`
	}
	_ = json.Unmarshal(tc.RawInput, &in)
	if in.Question != "" {
		q.Message = in.Question
	} else if len(in.Questions) > 0 {
		var parts []string
		for _, x := range in.Questions {
			parts = append(parts, x.Question)
		}
		q.Message = strings.Join(parts, "\n")
	}
	f0 := QuestionField{Key: "choice", Type: "single", Question: q.Message}
	for _, o := range opts {
		f0.Options = append(f0.Options, QuestionOption{Value: o.OptionID, Label: o.Name})
	}
	q.Fields = []QuestionField{f0}
	return q
}

func questionVerdict(a *Approval, req AnswerRequest, v verdict) (verdict, error) {
	q := a.Question
	if q == nil {
		return v, errors.New("not a question")
	}
	d := strings.ToLower(strings.TrimSpace(req.Decision))
	if q.Choices {
		choice := req.Choice
		if choice == "" {
			choice = req.Decision
		}
		if isReject(d) {
			if o, ok := acp.PickOption(a.Options, acp.RejectOnce); ok {
				choice = o.OptionID
			}
		}
		for _, o := range a.Options {
			if o.OptionID == choice || strings.EqualFold(o.Name, choice) {
				v.outcome = acp.Selected(o.OptionID)
				v.res.Outcome, v.res.OptionID, v.res.Kind = "selected", o.OptionID, o.Kind
				v.res.Answers = map[string]any{"choice": o.OptionID}
				return v, nil
			}
		}
		return v, fmt.Errorf("no option %q", choice)
	}
	switch {
	case d == "cancel":
		v.elicit = &acp.ElicitationResponse{Action: "cancel"}
		v.res.Outcome = "cancel"
		return v, nil
	case d == "decline" || isReject(d):
		v.elicit = &acp.ElicitationResponse{Action: "decline"}
		v.res.Outcome = "decline"
		return v, nil
	}
	ans := map[string]any{}
	for k, x := range req.Answers {
		ans[k] = x
	}
	if len(q.Fields) > 0 && (req.Choice != "" || len(req.Choices) > 0 || req.Text != "") {
		f := q.Fields[0]
		switch f.Type {
		case "single":
			if req.Choice != "" {
				ans[f.Key] = req.Choice
			}
		case "multi":
			if len(req.Choices) > 0 {
				ans[f.Key] = req.Choices
			} else if req.Choice != "" {
				ans[f.Key] = []string{req.Choice}
			}
		}
		if req.Text != "" {
			switch {
			case f.Type == "text":
				ans[f.Key] = req.Text
			case f.Other != "":
				ans[f.Other] = req.Text
			}
		}
	}
	// Check the answers against the form.
	known := map[string]QuestionField{}
	for _, f := range q.Fields {
		known[f.Key] = f
		if f.Other != "" {
			known[f.Other] = QuestionField{Key: f.Other, Type: "text"}
		}
	}
	label := func(f QuestionField, s string) (string, bool) {
		for _, o := range f.Options {
			if o.Value == s || strings.EqualFold(o.Label, s) {
				return o.Value, true
			}
		}
		return "", false
	}
	for k, x := range ans {
		f, ok := known[k]
		if !ok {
			return v, fmt.Errorf("the question has no field %q", k)
		}
		switch f.Type {
		case "single":
			s, _ := x.(string)
			val, ok := label(f, s)
			if !ok {
				return v, fmt.Errorf("%q is not a choice of %s", s, k)
			}
			ans[k] = val
		case "multi":
			var list []string
			switch y := x.(type) {
			case []string:
				list = y
			case []any:
				for _, e := range y {
					s, _ := e.(string)
					list = append(list, s)
				}
			case string:
				list = []string{y}
			}
			out := []string{}
			for _, s := range list {
				val, ok := label(f, s)
				if !ok {
					return v, fmt.Errorf("%q is not a choice of %s", s, k)
				}
				out = append(out, val)
			}
			ans[k] = out
		case "boolean":
			switch y := x.(type) {
			case bool:
			case string:
				b, err := strconv.ParseBool(y)
				if err != nil {
					return v, fmt.Errorf("%s wants true or false", k)
				}
				ans[k] = b
			default:
				return v, fmt.Errorf("%s wants true or false", k)
			}
		case "number":
			switch y := x.(type) {
			case float64, int:
			case string:
				n, err := strconv.ParseFloat(y, 64)
				if err != nil {
					return v, fmt.Errorf("%s wants a number", k)
				}
				ans[k] = n
			default:
				return v, fmt.Errorf("%s wants a number", k)
			}
		default:
			if _, ok := x.(string); !ok {
				return v, fmt.Errorf("%s wants text", k)
			}
		}
	}
	for _, f := range q.Fields {
		if _, ok := ans[f.Key]; f.Required && !ok {
			return v, fmt.Errorf("%s needs an answer", f.Key)
		}
	}
	if len(ans) == 0 && q.URL == "" && d != "accept" {
		return v, errors.New("give answers (answers, choice, choices or text), or decline")
	}
	v.elicit = &acp.ElicitationResponse{Action: "accept", Content: ans}
	v.res.Outcome, v.res.Answers = "accept", ans
	return v, nil
}
