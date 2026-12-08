package main

import (
	"encoding/base64"
	"strings"
	"time"

	"paddock/app/nui"
)

// The shell's abilities the native Devices and Library pages ask for
// (nui/backend_resources.go): pairing devices with this Hub, the Hubs this
// device paired with, the system's file pickers.

var (
	_ nui.DevicePairing = nuiBackend{}
	_ nui.HubLinks      = nuiBackend{}
	_ nui.FilePicker    = nuiBackend{}
)

func (nuiBackend) CreatePairingOffer(perm string) (*nui.PairingOffer, error) {
	o, err := shell.CreatePairingOffer(perm)
	if err != nil || o == nil {
		return nil, err
	}
	png, _ := base64.StdEncoding.DecodeString(o.QR[strings.IndexByte(o.QR, ',')+1:])
	return &nui.PairingOffer{URL: o.URL, QR: png, Expires: time.Unix(o.Expires, 0), Perm: o.Perm, Relay: o.Relay}, nil
}

func (nuiBackend) SetDevicePerm(id, perm string) error { return shell.SetDevicePerm(id, perm) }
func (nuiBackend) RevokeDevice(id string) error        { return shell.RevokeDevice(id) }

func (nuiBackend) Hubs() ([]nui.HubSummary, error) {
	hs, err := shell.Hubs()
	out := make([]nui.HubSummary, 0, len(hs))
	for _, h := range hs {
		out = append(out, nui.HubSummary{ID: h.ID, Name: h.Name, Perm: h.Perm, PairedAt: h.PairedAt, Route: h.Route, Current: h.Current})
	}
	return out, err
}

func (nuiBackend) RelayEnabled() bool            { return shell.RelayEnabled() }
func (nuiBackend) SetRelayEnabled(on bool) error { return shell.SetRelayEnabled(on) }
func (nuiBackend) UseHub(id string) error        { return shell.UseHub(id) }
func (nuiBackend) ForgetHub(id string) error     { return shell.ForgetHub(id) }

func (nuiBackend) ChooseFile(title string, exts []string) (string, error) {
	return shell.ChooseFile(title, exts)
}
func (nuiBackend) ChooseFolder(title string) (string, error) { return shell.ChooseFolder(title) }

var _ nui.HubUpdates = nuiBackend{}

func (nuiBackend) HubUpdateInfo() (nui.HubUpdateInfo, error) { return shell.HubUpdateInfo() }
func (nuiBackend) UpdateHub(step func(nui.HubUpdateStep)) (string, error) {
	return shell.UpdateHub(step)
}
