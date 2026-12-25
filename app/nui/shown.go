package nui

import "github.com/egoist/mygo/ui"

// Whether the window a drawing is in shows. A phone's tabs are windows
// of their own, each with its own display link: a tab out of sight still
// draws whenever it is asked to, so a drawing that moves by itself (a
// working dot, a countdown) in a tab the person left would go on asking
// for frames nobody sees. The phone's shell tells each tab's view how to
// know (PhoneViewTab); such drawings take ViewShown as they are made and
// ask for no more frames while it is false. The tab repaints as it is
// chosen, and they start again then.
//
// A desktop window needs none of this: MyGo holds its frames while it is
// hidden, minimised or (on macOS) covered.

// shownIn is each window's check, by its context; none: always shown.
var shownIn = map[*ui.Context]func() bool{}

// setShown gives the window being made its check, until it closes.
func setShown(shown func() bool) {
	if shown == nil {
		return
	}
	c := ui.Current()
	shownIn[c] = shown
	ui.OnCleanup(func() { delete(shownIn, c) })
}

func alwaysShown() bool { return true }

// ViewShown is, in a view, the check that its window shows, for its
// drawings to call as they paint.
func ViewShown() func() bool {
	if f := shownIn[ui.Current()]; f != nil {
		return f
	}
	return alwaysShown
}
