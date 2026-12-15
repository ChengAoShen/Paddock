package client

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

func (l *Live) StopBackground(ctx context.Context, id, tid string) error {
	err := l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/tasks/"+url.PathEscape(tid)+"/stop", struct{}{}, nil)
	return oldHub(err)
}

func (l *Live) ControlGoal(ctx context.Context, id, action, objective string, check ...string) error {
	body := map[string]string{"action": action, "objective": objective}
	if c := strings.TrimSpace(strings.Join(check, "")); c != "" && action == GoalSet {
		body["check"] = c
	}
	err := l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/goal", body, nil)
	return oldHub(err)
}

func (l *Live) SetGoalWithImages(ctx context.Context, id, objective, check string, images []ImageInput) error {
	type img struct {
		Data string `json:"data"`
		Mime string `json:"mime_type"`
	}
	body := struct {
		Action    string `json:"action"`
		Objective string `json:"objective"`
		Check     string `json:"check,omitempty"`
		Images    []img  `json:"images,omitempty"`
	}{Action: GoalSet, Objective: objective, Check: strings.TrimSpace(check)}
	for _, im := range images {
		body.Images = append(body.Images, img{im.Data, im.Mime})
	}
	return oldHub(l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/goal", body, nil))
}
