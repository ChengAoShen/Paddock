package main

import (
	"errors"

	"github.com/egoist/mygo"
)

// ChooseFolder shows the system's folder picker and returns the folder
// chosen, or "" when canceled. Desktop only.
func (s *Shell) ChooseFolder(title string) (string, error) {
	if isPhone() {
		return "", errors.New("choosing a folder needs the desktop app")
	}
	opts := mygo.OpenDialogOptions{Title: title, ButtonLabel: tr("Choose", "选择"), Directory: true}
	if desktop != nil {
		opts.Parent = desktop.win
	}
	paths, err := mygo.Dialog.Open(opts)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// ChooseFile shows the system's file picker for one file with one of exts
// (none: any file) and returns it, or "" when canceled. Desktop only.
func (s *Shell) ChooseFile(title string, exts []string) (string, error) {
	if isPhone() {
		return "", errors.New("choosing a file needs the desktop app")
	}
	opts := mygo.OpenDialogOptions{Title: title, ButtonLabel: tr("Choose", "选择"), ShowHiddenFiles: true}
	if len(exts) > 0 {
		opts.Filters = []mygo.FileFilter{{Name: title, Extensions: exts}}
	}
	if desktop != nil {
		opts.Parent = desktop.win
	}
	paths, err := mygo.Dialog.Open(opts)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}
