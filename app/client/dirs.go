package client

import (
	"context"
	"net/http"
	"net/url"
)

// DirList is a folder of a machine and the folders in it, by name
// (agentd.DirList): what the folder picker (nui.FolderPicker) shows.
type DirList struct {
	Path string   `json:"path"` // absolute, on that machine
	Home string   `json:"home"`
	Dirs []string `json:"dirs"`
	// Up is the folder above Path when it can be listed; "" at the top of
	// a place. A Hub from before places leaves it out (CanGoUp).
	Up string `json:"up,omitempty"`
	// Places are where the picker can start: home, the mounted disks, the
	// recent projects. Empty from an older Hub (home only).
	Places []DirPlace `json:"places,omitempty"`
}

// DirPlace is one of the picker's starting folders.
type DirPlace struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Kind string `json:"kind"` // "home", "volume" or "recent"
}

// UpPath is the folder above the listing that can be listed, or "" at
// the top (an older Hub lists home and below only).
func (d *DirList) UpPath() string {
	if len(d.Places) > 0 {
		return d.Up
	}
	if d.Path == d.Home {
		return ""
	}
	return d.Path + "/.."
}

func (l *Live) ListDirs(ctx context.Context, device, dir string) (*DirList, error) {
	p := "/v1/dirs"
	if n := l.nodeName(device); n != "" && n != "local" {
		p = "/v1/nodes/" + url.PathEscape(n) + "/dirs"
	}
	var d DirList
	err := l.agentd.doNew(ctx, http.MethodGet, p+"?path="+url.QueryEscape(dir), nil, &d)
	return &d, err
}
