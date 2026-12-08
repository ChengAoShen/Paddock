package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
)

// DirList is a folder of a machine and the folders in it, by name
// (agentd.DirList): what the new-task page's folder picker shows.
type DirList struct {
	Path string   `json:"path"` // absolute, on that machine
	Home string   `json:"home"` // the picker's top: nothing above it is listed
	Dirs []string `json:"dirs"`
}

// FolderLister are sources that list the folders of a machine that runs
// agents, under its user's home: device is a Device.Name (a member's
// Device; "" or the Hub's own name is the Hub), path is absolute or
// relative to home ("" for home). Files are never listed. A Hub older
// than the route says ErrOldHub; devices need full permission.
type FolderLister interface {
	ListDirs(ctx context.Context, device, path string) (*DirList, error)
}

var (
	_ FolderLister = (*Live)(nil)
	_ FolderLister = (*Mock)(nil)
)

func (l *Live) ListDirs(ctx context.Context, device, dir string) (*DirList, error) {
	p := "/v1/dirs"
	if n := l.nodeName(device); n != "" && n != "local" {
		p = "/v1/nodes/" + url.PathEscape(n) + "/dirs"
	}
	var d DirList
	err := l.agentd.doNew(ctx, http.MethodGet, p+"?path="+url.QueryEscape(dir), nil, &d)
	return &d, err
}

// mockHome is the sample's home folder on every machine.
const mockHome = "/Users/demo"

// mockDirs are the sample machines' folders under mockHome.
var mockDirs = map[string][]string{
	"":                     {"Desktop", "Documents", "Downloads", "Projects"},
	"Projects":             {"Paddock", "platform", "research", "sandbox"},
	"Projects/Paddock":     {"app", "cmd", "docs", "internal"},
	"Projects/research":    {"data", "notebooks"},
	"Projects/platform":    {"deploy", "services"},
	"Documents":            {"notes"},
	"Projects/Paddock/app": {"client", "nui"},
}

func (m *Mock) ListDirs(ctx context.Context, device, dir string) (*DirList, error) {
	if device != "" {
		m.mu.Lock()
		var d *Device
		for i := range m.st.ws.Devices {
			if x := &m.st.ws.Devices[i]; x.Name == device || x.ID == device {
				d = x
			}
		}
		m.mu.Unlock()
		switch {
		case d == nil:
			return nil, errors.New("no node " + device)
		case !d.Online:
			return nil, errors.New("node " + d.Name + " is offline")
		}
	}
	p := strings.TrimSpace(dir)
	switch {
	case p == "" || p == "~":
		p = mockHome
	case strings.HasPrefix(p, "~/"):
		p = path.Join(mockHome, p[2:])
	case !path.IsAbs(p):
		p = path.Join(mockHome, p)
	}
	p = path.Clean(p)
	if p != mockHome && !strings.HasPrefix(p, mockHome+"/") {
		return nil, errors.New("agentd: only folders under the home folder can be listed")
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(p, mockHome), "/")
	dirs, ok := mockDirs[rel]
	if !ok {
		dirs = []string{}
		parent, name := path.Split(rel)
		if !slices.Contains(mockDirs[strings.TrimSuffix(parent, "/")], name) {
			return nil, errors.New("agentd: no folder " + p)
		}
	}
	return &DirList{Path: p, Home: mockHome, Dirs: slices.Clone(dirs)}, nil
}
