package sample

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	"paddock/app/client"
)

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
var mockPlaces = []client.DirPlace{
	{Name: "Home", Path: mockHome, Kind: "home"},
	{Name: "Extend1", Path: mockDisk, Kind: "volume"},
	{Name: "Paddock", Path: mockHome + "/Projects/Paddock", Kind: "recent"},
	{Name: "research", Path: mockHome + "/Projects/research", Kind: "recent"},
}

func (m *Mock) ListDirs(ctx context.Context, device, dir string) (*client.DirList, error) {
	if device != "" {
		m.mu.Lock()
		var d *client.Device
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
	return &client.DirList{Path: p, Home: mockHome, Dirs: slices.Clone(dirs), Up: up, Places: slices.Clone(mockPlaces)}, nil
}
