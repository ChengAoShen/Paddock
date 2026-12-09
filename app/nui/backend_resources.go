package nui

import "time"

// Optional abilities of the shell for the Devices and Library pages
// (resources.tsx, libimport.tsx): pairing other devices with this Hub,
// the Hubs this device pairs with, and the system's file pickers. Package
// main implements them over its Shell service (nativeui_resources.go);
// the browser build has none, and the pages hide what is missing.

// DevicePairing pairs phones and computers with this machine's Hub
// (Devices › Paired phones and computers). Desktop only.
type DevicePairing interface {
	// CreatePairingOffer opens a one-time pairing code giving perm (view,
	// approve or full).
	CreatePairingOffer(perm string) (*PairingOffer, error)
	SetDevicePerm(id, perm string) error
	RevokeDevice(id string) error
}

// PairingOffer is a one-time code for a device to pair with this Hub
// (package main's PairingOffer).
type PairingOffer struct {
	URL string // the code to scan (pairphone draws it): the long one
	// Short is the short code, shown first; URL stays for phones before
	// 0.0.8 (the compatibility code). "" from a Hub before 0.0.8.
	Short   string
	Expires time.Time
	Perm    string
	Relay   string
}

// HubLinks are the Hubs this device has paired with (Devices › Hubs this
// device can reach). Joining another is PairWith, of the pairing the
// phone's Me tab uses too.
type HubLinks interface {
	Hubs() ([]HubSummary, error)
	UseHub(id string) error
	ForgetHub(id string) error
}

// HubJoiner pairs this computer with a Hub without switching to it
// (Devices › Set as Hub…): the Hub's ID and name come back, and
// SwitchToHub switches to it once the user says so; with runAgents this
// computer also runs agents for it (ThisNode on), as a computer of that
// network.
type HubJoiner interface {
	JoinHub(offer string) (id, name string, err error)
	SwitchToHub(id string, runAgents bool) error
}

// RelaySetting is whether this computer's Hub uses the Paddock relay for
// phones not on its network (desktop Settings › Phones & remote).
type RelaySetting interface {
	RelayEnabled() bool
	SetRelayEnabled(on bool) error
}

// HubSummary is a paired Hub (package main's HubSummary).
type HubSummary struct {
	ID       string
	Name     string
	Perm     string
	PairedAt time.Time
	Route    string
	Current  bool
}

// FilePicker shows the system's pickers (desktop): "" when canceled.
type FilePicker interface {
	ChooseFile(title string, exts []string) (string, error)
	ChooseFolder(title string) (string, error)
}

// PortForwards forwards ports of the Hub's machines to this computer
// (desktop): a listener on this computer's loopback whose connections go,
// through the Hub, to a port of the loopback of the Hub's machine or of
// one of its nodes. The Hub allows it to devices with full permission,
// for loopback addresses, and for ports below 1024 only when it lists
// them. Forwards end when closed or when the app quits.
type PortForwards interface {
	// ForwardPort makes the forward to port of host (localhost,
	// 127.0.0.1 or ::1) on node ("" is the Hub's own machine), or finds
	// the one that goes there already.
	ForwardPort(node, host string, port int) (PortForward, error)
	PortForwards() []PortForward
	ClosePortForward(local int) error
}

// PortForward is one forwarded port.
type PortForward struct {
	Node  string // "" is the Hub's own machine
	Host  string
	Port  int
	Local int    // the port on this computer's 127.0.0.1
	Conns int    // connections open now
	Error string // why its last connection failed
}

// ThisNode is a desktop paired with another computer's Hub that can also
// run agents for it, as one of its nodes (the Devices page's switch for
// this computer). The app joins the Hub over its device link with an
// invite the Hub makes for it, runs the node in its own process with a
// home of its own, starts it again at launch while the source is that
// Hub, and stops it when the app quits or the source changes. Turning it
// off removes this computer from the Hub, which stops its sessions.
type ThisNode interface {
	ThisNodeState() NodeState
	// SetThisNode turns it on or off; it returns when the node started (or
	// failed to) or stopped.
	SetThisNode(on bool) error
}

// NodeState is ThisNode's state.
type NodeState struct {
	// Offered: the switch shows (a desktop, full permission, a Hub that
	// takes machines by invite and is new enough to say so).
	Offered bool
	On      bool
	// Status is "starting", "online" or "error" while On.
	Status string
	// Name is the name the Hub knows this computer by, once joined.
	Name  string
	Error string
}

// HubUpdates updates the Hub this machine joined (Devices › Machines, the
// Hub's card), with full permission there. The Hub updates itself from
// its own update feed; nothing is sent to it but the request.
type HubUpdates interface {
	// HubUpdateInfo asks the Hub about updating itself.
	HubUpdateInfo() (HubUpdateInfo, error)
	// UpdateHub asks the Hub to update and follows it, telling step each
	// step, until it is back on the version it went to (returned). A
	// *HubStayed error says why it stayed on its version.
	UpdateHub(step func(HubUpdateStep)) (string, error)
}

// HubUpdateInfo is what the Hub says about updating itself.
type HubUpdateInfo struct {
	Current, Latest string
	// Available: Latest is newer than Current. CanUpdate: the Hub can
	// update itself from here; when not, Manual says what someone at the
	// Hub does.
	Available, CanUpdate bool
	Manual               string
	// Running is how many agents run on the Hub: the update stops them.
	Running int
	// Error: the Hub could not read its update feed.
	Error string
}

// HubUpdateStep is how far the Hub's update is: checking, downloading
// (Percent), verifying, installing, restarting, reconnecting.
type HubUpdateStep struct {
	Step    string
	Percent int
}

// HubStayed is an update that did not happen: the Hub stays on From.
type HubStayed struct{ From, Reason string }

func (e *HubStayed) Error() string { return "the Hub stayed on " + e.From + ": " + e.Reason }
