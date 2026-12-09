package client

import (
	"context"
	"errors"
	"slices"
	"time"
)

// The sample shares its pool with a laptop and borrows an office
// machine's.
func (m *Mock) lanLocked() *LANShare {
	if m.lan == nil {
		now := time.Now()
		m.lan = &LANShare{On: true, Listening: true, Addrs: []string{"192.168.1.20:3539"},
			Peers: []LANPeer{
				{ID: "dev:laptop", Name: "MacBook Air", Platform: "macos", PairedAt: now.Add(-72 * time.Hour),
					Limits: LANLimits{RequestsDay: 500}, Today: LANUse{Requests: 42, TokensIn: 1_240_000, TokensOut: 86_000},
					Total: LANUse{Requests: 318, TokensIn: 9_800_000, TokensOut: 610_000}, LastUsed: now.Add(-6 * time.Minute)},
				{ID: "dev:studio", Name: "Studio PC", Platform: "windows", PairedAt: now.Add(-20 * time.Hour),
					Total: LANUse{Requests: 7, TokensIn: 120_000, TokensOut: 9_000}, LastUsed: now.Add(-19 * time.Hour)},
			},
			Sources: []LANSource{{ID: "lan-k3v9x2", Name: "Office Mac mini", Models: 14, PairedAt: now.Add(-240 * time.Hour)}},
		}
	}
	return m.lan
}

func (m *Mock) LANShare(ctx context.Context) (*LANShare, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return clone(m.lanLocked()), nil
}

func (m *Mock) SetLANShare(ctx context.Context, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.lanLocked()
	s.On, s.Listening, s.Problem = on, on, nil
	return nil
}

// LANCannotListen makes the sample's Hub fail to share, as when another
// program holds its port: sharing goes off with pr.
func (m *Mock) LANCannotListen(pr *LANProblem) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.lanLocked()
	s.On, s.Listening, s.Addrs, s.Problem = false, false, nil, pr
}

func (m *Mock) LANOffer(ctx context.Context) (*LANOffer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.lanLocked().On {
		return nil, errors.New("turn on sharing first")
	}
	return &LANOffer{Code: "paddock://p/1K4ZQ7M2X9C8VB3N6T5R0P1L2J7H4G6F8D2S9A3W5E1Y7U4I0O2?r=off",
		Expires: time.Now().Add(10 * time.Minute)}, nil
}

func (m *Mock) SetPeerLimits(ctx context.Context, id string, l LANLimits) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.lanLocked()
	for i := range s.Peers {
		if s.Peers[i].ID == id {
			s.Peers[i].Limits = l
		}
	}
	return nil
}

func (m *Mock) RemovePeer(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.lanLocked()
	s.Peers = slices.DeleteFunc(s.Peers, func(p LANPeer) bool { return p.ID == id })
	return nil
}

func (m *Mock) JoinPool(ctx context.Context, code string) error {
	return errors.New("the sample cannot join another machine")
}

func (m *Mock) SetSourceFirst(ctx context.Context, id string, first bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.lanLocked()
	for i := range s.Sources {
		if s.Sources[i].ID == id {
			s.Sources[i].First = first
		}
	}
	return nil
}

func (m *Mock) LeavePool(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.lanLocked()
	s.Sources = slices.DeleteFunc(s.Sources, func(x LANSource) bool { return x.ID == id })
	return nil
}
