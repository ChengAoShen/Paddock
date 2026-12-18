package pairing

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"paddock/internal/changed"
)

// Perm is what a device may do. Each level includes the ones before it.
type Perm string

const (
	PermView    Perm = "view"    // read sessions, events, approvals, quotas
	PermApprove Perm = "approve" // view, and answer approvals
	PermFull    Perm = "full"    // everything: start tasks, send messages, terminals
	// PermPool is another machine's Paddock that may send model requests
	// to this Hub's pool while it shares it on the local network
	// (internal/poollend), and nothing else: no level includes it, and it
	// includes none.
	PermPool Perm = "pool"
)

func (p Perm) rank() int {
	switch p {
	case PermView:
		return 1
	case PermApprove:
		return 2
	case PermFull:
		return 3
	}
	return 0
}

// Valid reports whether p is a known level.
func (p Perm) Valid() bool { return p.rank() > 0 || p == PermPool }

// Allows reports whether p includes need.
func (p Perm) Allows(need Perm) bool {
	if p == PermPool || need == PermPool {
		return p == need
	}
	return p.rank() > 0 && p.rank() >= need.rank()
}

// ParsePerm reads a permission name.
func ParsePerm(s string) (Perm, error) {
	p := Perm(strings.ToLower(strings.TrimSpace(s)))
	if !p.Valid() {
		return "", fmt.Errorf("unknown permission %q (view | approve | full)", s)
	}
	return p, nil
}

// PushTarget is where to send a device's push notifications.
type PushTarget struct {
	PreviewKey string `json:"preview_key,omitempty"`
	Language   string `json:"language,omitempty"`
	Platform   string `json:"platform"` // apns | fcm
	Token      string `json:"token"`
	Topic      string `json:"topic,omitempty"` // APNs bundle ID, if not the relay default
	Sandbox    bool   `json:"sandbox,omitempty"`
}

// PairedDevice is a device the Hub trusts.
type PairedDevice struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Platform  string      `json:"platform,omitempty"`
	PublicKey string      `json:"public_key"`
	Perm      Perm        `json:"perm"`
	PairedAt  time.Time   `json:"paired_at"`
	LastSeen  time.Time   `json:"last_seen,omitzero"`
	LastRoute string      `json:"last_route,omitempty"`
	Revoked   bool        `json:"revoked,omitempty"`
	RevokedAt time.Time   `json:"revoked_at,omitzero"`
	Push      *PushTarget `json:"push,omitempty"`
	// PairedBy is the paired device whose offer it used (its ID), when
	// a device with full permission made the offer over its link rather
	// than the Hub's own machine.
	PairedBy string `json:"paired_by,omitempty"`
	// Online: connected to the Hub now. Never stored: the Hub sets it
	// when it lists its devices (remote.Server.DevicesNow).
	Online bool `json:"online,omitempty"`
}

type pendingOffer struct {
	ID      string    `json:"id"`
	Secret  string    `json:"secret"`
	Perm    Perm      `json:"perm"`
	Name    string    `json:"name,omitempty"` // suggested device name
	Expires time.Time `json:"expires"`
	Device  string    `json:"device,omitempty"` // set once used
	By      string    `json:"by,omitempty"`     // the paired device that made it ("" for the Hub's machine)
}

type registryFile struct {
	Devices []*PairedDevice `json:"devices"`
	Offers  []*pendingOffer `json:"offers,omitempty"`
}

// Registry is the Hub's list of paired devices and open pairing offers,
// kept in DevicesFile. Every call re-reads the file under a lock, so the
// hub process and `paddock pair` / `paddock devices` see each other's
// changes; a read of a file that did not change since the last one (the
// Hub reads every two seconds) reuses what it read, without the lock
// file's create and remove.
type Registry struct {
	path string

	mu   sync.Mutex
	seen os.FileInfo // the file last read, and what it held
	raw  []byte
}

// OpenRegistry uses dir/devices.json.
func OpenRegistry(dir string) *Registry { return &Registry{path: filepath.Join(dir, DevicesFile)} }

// Path is the registry file.
func (r *Registry) Path() string { return r.path }

func (r *Registry) update(fn func(f *registryFile) error) error {
	return withLock(r.path, func() error {
		var f registryFile
		if err := readJSON(r.path, &f); err != nil {
			return err
		}
		if err := fn(&f); err != nil {
			return err
		}
		// Drop offers that expired over a day ago.
		keep := f.Offers[:0]
		for _, o := range f.Offers {
			if time.Since(o.Expires) < 24*time.Hour {
				keep = append(keep, o)
			}
		}
		f.Offers = keep
		if err := writeJSON(r.path, &f); err != nil {
			return err
		}
		r.Changes().Notify()
		return nil
	})
}

// registryChanges are the registries' change signals, by file.
var registryChanges sync.Map // cleaned path -> *changed.Signal

// Changes is notified after every write of the registry file made in
// this process, through any Registry of it (the Hub's, the desktop's, the
// gateway's): the Hub's watch re-reads it then rather than every two
// seconds. A write by another process (`paddock pair`) is seen at the
// watch's next safety look.
func (r *Registry) Changes() *changed.Signal {
	v, _ := registryChanges.LoadOrStore(filepath.Clean(r.path), &changed.Signal{})
	return v.(*changed.Signal)
}

func (r *Registry) read() (*registryFile, error) {
	var f registryFile
	r.mu.Lock()
	defer r.mu.Unlock()
	// Every write replaces the file (a rename): the same file, time and
	// size is the same content.
	fi, err := os.Stat(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return &f, nil // none paired yet
	}
	if err == nil && r.seen != nil && os.SameFile(fi, r.seen) && fi.ModTime().Equal(r.seen.ModTime()) && fi.Size() == r.seen.Size() {
		return &f, json.Unmarshal(r.raw, &f)
	}
	err = withLock(r.path, func() error {
		fi, err := os.Stat(r.path)
		if err != nil {
			r.seen, r.raw = nil, nil
			return readJSON(r.path, &f)
		}
		b, err := os.ReadFile(r.path)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &f); err != nil {
			return fmt.Errorf("%s: %w", r.path, err)
		}
		r.seen, r.raw = fi, b
		return nil
	})
	return &f, err
}

// OfferOptions shape a new pairing offer.
type OfferOptions struct {
	TTL   time.Duration // default 10 minutes
	Perm  Perm          // default approve
	Name  string        // suggested device name
	Addrs []string      // direct addresses (host:port)
	Relay string        // relay base URL
	By    string        // the paired device asking for it ("" for the Hub's own machine)
}

// CreateOffer opens a one-time pairing offer and records its secret.
func (r *Registry) CreateOffer(h *Hub, o OfferOptions) (*Offer, error) {
	if o.TTL <= 0 {
		o.TTL = 10 * time.Minute
	}
	if o.Perm == "" {
		o.Perm = PermApprove
	}
	if !o.Perm.Valid() {
		return nil, fmt.Errorf("pairing: bad permission %q", o.Perm)
	}
	// One secret for both codes: the short one carries the seed, the long
	// one what the seed stands for (the PSK and the offer ID).
	seed := make([]byte, SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	exp := time.Now().Add(o.TTL)
	off := &Offer{
		Version: 1, HubID: h.ID(), HubName: h.Name, HubKey: EncodeKey(h.Noise.Public),
		ID: OfferID(seed), Secret: EncodeKey(PSK(seed)), Addrs: o.Addrs, Relay: o.Relay,
		Expires: exp.Unix(), seed: seed,
	}
	if o.Relay != "" {
		off.RelayToken = h.IssueToken(PairingSubject(off.ID), o.TTL)
	}
	err := r.update(func(f *registryFile) error {
		f.Offers = append(f.Offers, &pendingOffer{ID: off.ID, Secret: off.Secret, Perm: o.Perm, Name: o.Name, Expires: exp, By: o.By})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return off, nil
}

// OfferPerm is the permission open offer id gives.
func (r *Registry) OfferPerm(id string) (Perm, error) {
	f, err := r.read()
	if err != nil {
		return "", err
	}
	o, err := f.offer(id)
	if err != nil {
		return "", err
	}
	return o.Perm, nil
}

// ErrOfferUsed and ErrOfferExpired are why an offer cannot be used.
var (
	ErrOfferUsed    = errors.New("pairing: offer already used")
	ErrOfferExpired = errors.New("pairing: offer expired")
	ErrRevoked      = errors.New("pairing: device revoked")
)

func (f *registryFile) offer(id string) (*pendingOffer, error) {
	for _, o := range f.Offers {
		if subtle.ConstantTimeCompare([]byte(o.ID), []byte(id)) == 1 {
			if o.Device != "" {
				return nil, ErrOfferUsed
			}
			if time.Now().After(o.Expires) {
				return nil, ErrOfferExpired
			}
			return o, nil
		}
	}
	return nil, ErrNotFound
}

// OfferSecret returns the secret of an open offer (the handshake PSK).
func (r *Registry) OfferSecret(id string) ([]byte, error) {
	f, err := r.read()
	if err != nil {
		return nil, err
	}
	o, err := f.offer(id)
	if err != nil {
		return nil, err
	}
	return DecodeKey(o.Secret)
}

// PairRequest is what a device says when completing a pairing.
type PairRequest struct {
	OfferID   string
	PublicKey []byte
	Name      string
	Platform  string
}

// CompletePairing uses up the offer and trusts the device. Pairing a key
// that is already known (re-pairing a phone) refreshes its record and lifts
// a revocation, since the user just scanned a fresh code with it.
func (r *Registry) CompletePairing(req PairRequest) (*PairedDevice, error) {
	if len(req.PublicKey) != 32 {
		return nil, errors.New("pairing: bad device key")
	}
	var out PairedDevice
	err := r.update(func(f *registryFile) error {
		o, err := f.offer(req.OfferID)
		if err != nil {
			return err
		}
		id := DeviceID(req.PublicKey)
		o.Device = id
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = o.Name
		}
		if name == "" {
			name = "device " + id[:6]
		}
		if len(name) > 64 {
			name = name[:64]
		}
		now := time.Now().UTC()
		d := f.device(id)
		if d == nil {
			d = &PairedDevice{ID: id}
			f.Devices = append(f.Devices, d)
		}
		d.Name, d.Platform, d.PublicKey, d.Perm, d.PairedAt = name, req.Platform, EncodeKey(req.PublicKey), o.Perm, now
		d.Revoked, d.RevokedAt = false, time.Time{}
		d.PairedBy = o.By
		out = *d
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (f *registryFile) device(id string) *PairedDevice {
	for _, d := range f.Devices {
		if d.ID == id {
			return d
		}
	}
	return nil
}

// Lookup finds the device with this public key: ErrNotFound if it was never
// paired, ErrRevoked if it was revoked.
func (r *Registry) Lookup(pub []byte) (*PairedDevice, error) {
	f, err := r.read()
	if err != nil {
		return nil, err
	}
	d := f.device(DeviceID(pub))
	if d == nil || d.PublicKey != EncodeKey(pub) {
		return nil, ErrNotFound
	}
	if d.Revoked {
		return nil, ErrRevoked
	}
	c := *d
	return &c, nil
}

// Device returns a device by ID (revoked ones included).
func (r *Registry) Device(id string) (*PairedDevice, error) {
	f, err := r.read()
	if err != nil {
		return nil, err
	}
	d := f.device(id)
	if d == nil {
		return nil, ErrNotFound
	}
	c := *d
	return &c, nil
}

// Devices lists the paired devices, most recently paired first.
func (r *Registry) Devices() ([]PairedDevice, error) {
	f, err := r.read()
	if err != nil {
		return nil, err
	}
	out := make([]PairedDevice, 0, len(f.Devices))
	for _, d := range f.Devices {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PairedAt.After(out[j].PairedAt) })
	return out, nil
}

// Listed is the devices a person should see: revoked ones are left out
// (the record stays, so a revoked key stays refused), and one phone paired
// again, which has a new key and so a new ID each time, shows once: of the
// devices with the same name and platform, the newest pairing. A device
// that is online now is kept whatever its name, since it is a different
// one. The older records are not revoked: they may be another device with
// the same name, and a person can still revoke what is listed.
func Listed(ds []PairedDevice) []PairedDevice {
	newest := map[string]int{} // name+platform -> index of the newest
	for i, d := range ds {
		if d.Revoked || d.Perm == PermPool {
			continue
		}
		k := d.Name + "\x00" + d.Platform
		if j, ok := newest[k]; !ok || d.PairedAt.After(ds[j].PairedAt) {
			newest[k] = i
		}
	}
	out := make([]PairedDevice, 0, len(ds))
	for i, d := range ds {
		if d.Revoked {
			continue
		}
		if d.Perm != PermPool && newest[d.Name+"\x00"+d.Platform] != i && !d.Online {
			continue
		}
		out = append(out, d)
	}
	return out
}

// OpenOffer is an offer not used yet, as the Hub's relay link needs it.
type OpenOffer struct {
	ID      string
	Expires time.Time
}

// OpenOffers lists the offers that are neither used nor expired.
func (r *Registry) OpenOffers() ([]OpenOffer, error) {
	f, err := r.read()
	if err != nil {
		return nil, err
	}
	var out []OpenOffer
	for _, o := range f.Offers {
		if o.Device == "" && time.Now().Before(o.Expires) {
			out = append(out, OpenOffer{ID: o.ID, Expires: o.Expires})
		}
	}
	return out, nil
}

// OfferDevice reports which device used an offer ("" while it is open).
func (r *Registry) OfferDevice(id string) (string, error) {
	f, err := r.read()
	if err != nil {
		return "", err
	}
	for _, o := range f.Offers {
		if o.ID == id {
			return o.Device, nil
		}
	}
	return "", ErrNotFound
}

func (r *Registry) edit(id string, fn func(d *PairedDevice)) error {
	return r.update(func(f *registryFile) error {
		d := f.device(id)
		if d == nil {
			// Accept a unique prefix, as typed on the command line.
			for _, x := range f.Devices {
				if len(id) >= 4 && strings.HasPrefix(x.ID, id) {
					if d != nil {
						return fmt.Errorf("pairing: %q matches more than one device", id)
					}
					d = x
				}
			}
		}
		if d == nil {
			return ErrNotFound
		}
		fn(d)
		return nil
	})
}

// Revoke stops trusting a device. Its open sessions are closed by the hub.
func (r *Registry) Revoke(id string) error {
	return r.edit(id, func(d *PairedDevice) {
		if !d.Revoked {
			d.Revoked, d.RevokedAt = true, time.Now().UTC()
		}
	})
}

// Remove forgets a device entirely.
func (r *Registry) Remove(id string) error {
	return r.update(func(f *registryFile) error {
		for i, d := range f.Devices {
			if d.ID == id {
				f.Devices = append(f.Devices[:i], f.Devices[i+1:]...)
				return nil
			}
		}
		return ErrNotFound
	})
}

// Rename changes a device's display name.
func (r *Registry) Rename(id, name string) error {
	return r.edit(id, func(d *PairedDevice) { d.Name = name })
}

// SetPerm changes a device's permission.
func (r *Registry) SetPerm(id string, p Perm) error {
	if !p.Valid() {
		return fmt.Errorf("pairing: bad permission %q", p)
	}
	return r.edit(id, func(d *PairedDevice) { d.Perm = p })
}

// Touch records that a device connected, and how.
func (r *Registry) Touch(id, route string) error {
	return r.edit(id, func(d *PairedDevice) { d.LastSeen, d.LastRoute = time.Now().UTC(), route })
}

// SetPush records (or with nil, clears) where a device gets notifications.
func (r *Registry) SetPush(id string, t *PushTarget) error {
	return r.edit(id, func(d *PairedDevice) { d.Push = t })
}
