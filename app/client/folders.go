package client

import (
	"context"
	"errors"
	"net/http"
)

func (l *Live) MakeFolder(ctx context.Context, device, path string, git bool) (string, error) {
	return l.makeFolder(ctx, device, map[string]any{"path": path, "git": git})
}

func (l *Live) CloneRepo(ctx context.Context, device, url, path string) (string, error) {
	return l.makeFolder(ctx, device, map[string]any{"path": path, "clone": url})
}

func (l *Live) makeFolder(ctx context.Context, device string, body map[string]any) (string, error) {
	if n := l.nodeName(device); n != "" && n != "local" {
		return "", errors.New("a new folder is made on the Hub's machine only")
	}
	var out struct {
		Path string `json:"path"`
	}
	err := l.agentd.doNew(ctx, http.MethodPost, "/v1/dirs", body, &out)
	return out.Path, err
}
