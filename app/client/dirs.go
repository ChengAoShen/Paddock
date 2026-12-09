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

// FolderLister are sources that list the folders of a machine that runs
// agents: its home, mounted disks and recent projects. device is a
// Device.Name (a member's Device; "" or the Hub's own name is the Hub),
// path is absolute or relative to home ("" for home). Files are never
// listed. A Hub older than the route says ErrOldHub; devices need full
// permission.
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

// mockDisk is the sample's external disk.
const mockDisk = "/Volumes/Extend1"

// mockDirs are the sample machines' folders, by path.
var mockDirs = map[string][]string{
	mockHome:                             {"Desktop", "Documents", "Downloads", "Projects"},
	mockHome + "/Projects":               {"Paddock", "platform", "research", "sandbox"},
	mockHome + "/Projects/Paddock":       {"app", "cmd", "docs", "internal"},
	mockHome + "/Projects/research":      {"data", "notebooks"},
	mockHome + "/Projects/platform":      {"deploy", "services"},
	mockHome + "/Documents":              {"notes"},
	mockHome + "/Projects/Paddock/app":   {"client", "nui"},
	mockDisk:                             {"Archive", "Projects"},
	mockDisk + "/Projects":               {"datasets", "render-farm"},
	mockHome + "/Projects/sandbox":       {},
	mockHome + "/Desktop":                {},
	mockHome + "/Documents/notes":        {},
	mockDisk + "/Archive":                {},
	mockHome + "/Projects/research/data": {},
}

// mockPlaces are the sample's places.
var mockPlaces = []DirPlace{
	{Name: "Home", Path: mockHome, Kind: "home"},
	{Name: "Extend1", Path: mockDisk, Kind: "volume"},
	{Name: "Paddock", Path: mockHome + "/Projects/Paddock", Kind: "recent"},
	{Name: "research", Path: mockHome + "/Projects/research", Kind: "recent"},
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
	if p == mockHome+"/Downloads" {
		// As macOS answers for a folder it holds while it asks at that
		// machine (agentd.CheckDirSoon).
		return nil, errors.New("agentd: this machine has not allowed Paddock to read " + p + ": answer the question on its screen, or allow it in System Settings › Privacy & Security › Files and Folders")
	}
	under := func(root string) bool { return p == root || strings.HasPrefix(p, root+"/") }
	if !under(mockHome) && !under(mockDisk) {
		return nil, errors.New("agentd: " + p + " is not offered: the picker shows your home, mounted disks and recent projects (type a path to use another folder)")
	}
	dirs, ok := mockDirs[p]
	if !ok {
		return nil, errors.New("agentd: no folder " + p)
	}
	up := path.Dir(p)
	if p == mockHome || p == mockDisk {
		up = ""
	}
	return &DirList{Path: p, Home: mockHome, Dirs: slices.Clone(dirs), Up: up, Places: slices.Clone(mockPlaces)}, nil
}
