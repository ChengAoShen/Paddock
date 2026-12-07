package session

import "github.com/egoist/mygo"

// systemPick opens the system's file dialog for files to attach; images
// asks for photos only, which a phone opens in its photo library (its
// file browser for any other kind).
func systemPick(images bool) ([]string, error) {
	o := mygo.OpenDialogOptions{Multiple: true}
	if images {
		o.Filters = []mygo.FileFilter{{Name: "Images", MIMETypes: []string{"image/*"}}}
	}
	return mygo.Dialog.Open(o)
}
