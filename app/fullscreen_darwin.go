package main

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

func configureFullScreenTitleBar(win *mygo.Window) {
	// MyGo's hidden-inset title bar uses an empty NSToolbar to position
	// the traffic lights. AppKit reveals that toolbar with the menu bar
	// in full screen, covering the top of the app with an empty band.
	setToolbarVisible := func(visible bool) {
		mygo.RunOnMain(func() {
			window := objc.ID(win.NativeHandle())
			toolbar := window.Send(objc.RegisterName("toolbar"))
			if toolbar != 0 {
				toolbar.Send(objc.RegisterName("setVisible:"), visible)
			}
		})
	}
	win.OnEnterFullScreen(func() { setToolbarVisible(false) })
	win.OnLeaveFullScreen(func() { setToolbarVisible(true) })
	if win.IsFullScreen() {
		setToolbarVisible(false)
	}
}
