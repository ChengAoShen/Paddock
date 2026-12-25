//go:build !ios && !android

package main

import (
	"fmt"
	"log"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"paddock/app/nui"
)

// An update installed in the background (the updater's "download and
// install automatically") starts with the next launch, and this app seldom
// quits: the sidebar says that it is there and offers to restart
// (nui.ShellRestart). Phones update from their stores.

// installer is the updater as this notice uses it; a test gives another.
type installer interface {
	// OnInstalled calls fn once a version is installed.
	OnInstalled(fn func())
	// Version is the version found last: once installed, that one.
	Version() string
	// Relaunch quits and starts the version installed.
	Relaunch()
}

type mygoInstaller struct{}

func (mygoInstaller) OnInstalled(fn func()) { updater.OnInstalled(fn) }
func (mygoInstaller) Version() string       { return updater.AvailableVersion() }
func (mygoInstaller) Relaunch()             { mygo.App.Relaunch() }

var (
	updates          installer    = mygoInstaller{}
	installedVersion atomic.Value // string: the version a restart starts
	// restartStops is what a restart stops (a test gives another).
	restartStops = quitStops
)

// watchInstalls follows the updater, once it runs.
func watchInstalls() {
	updates.OnInstalled(func() {
		v := updates.Version()
		log.Printf("update: %s is installed; it starts with the next launch", v)
		installedVersion.Store(v)
		go nativeNotify(nui.Event{Kind: nui.EventSettings})
	})
}

func (nuiBackend) InstalledShellVersion() string {
	v, _ := installedVersion.Load().(string)
	return v
}

func (nuiBackend) RestartStops() string {
	agents, devices := restartStops()
	return restartText(agents, devices)
}

// RestartShell restarts into the version installed. The page has said what
// stops, so quitting does not ask again (quitask.go).
func (nuiBackend) RestartShell() {
	quitAsked.Store(true)
	updates.Relaunch()
}

var _ nui.ShellRestart = nuiBackend{}

// restartText says what a restart stops for now, "" for nothing.
func restartText(agents, devices int) string {
	kept := tr(" Conversations are kept.", "对话都会保留。")
	switch {
	case agents > 0 && devices > 0:
		return fmt.Sprintf(tr("%s on this machine will stop for now, and %s will lose the Hub until Paddock is back.", "本机的 %s会先停下，已连接的 %s在重启好之前连不上 Hub。"), nAgents(agents), nDevices(devices)) + kept
	case agents > 0:
		return fmt.Sprintf(tr("%s on this machine will stop for now.", "本机的 %s会先停下。"), nAgents(agents)) + kept
	case devices > 0:
		return fmt.Sprintf(tr("%s will lose the Hub until Paddock is back.", "已连接的 %s在重启好之前连不上 Hub。"), nDevices(devices))
	}
	return ""
}
