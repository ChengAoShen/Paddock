package remote

import (
	"context"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/mux"
	"paddock/internal/pairing"
)

// TermService serves session terminals as the raw stream service "term"
// (register it with HandleStream(ServiceTerm, pairing.PermView, …)): the
// device's first frame says which terminal to attach ({"t":"open", …},
// see agentd's termproto.go), and the stream is relayed to agentd's
// terminal WebSocket at agentdAddr, which reaches the terminals of node
// sessions too. Devices with less than full permission watch read-only
// and cannot start terminals or switch a session to terminal mode.
func TermService(agentdAddr string) func(st *mux.Stream, dev *pairing.PairedDevice) {
	api := agentd.NewRemote(agentdAddr)
	return func(st *mux.Stream, dev *pairing.PairedDevice) {
		mc := agentd.FramedMsgConn(st)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		kind, b, err := mc.ReadMsg(ctx)
		cancel()
		if err != nil || kind != agentd.TermControl {
			st.Reset("want an open message")
			return
		}
		o, err := agentd.ParseTermOpen(b)
		if err != nil || o.Session == "" {
			st.Reset("bad open message")
			return
		}
		if !dev.Perm.Allows(pairing.PermFull) {
			o.Readonly, o.NoCreate = true, true
		}
		up, err := agentd.DialTermWS(context.Background(), api, o)
		if err != nil {
			_ = mc.WriteMsg(context.Background(), agentd.TermControl, errorMsg(err.Error()))
			mc.Close()
			return
		}
		agentd.BridgeTerm(context.Background(), mc, up, nil)
	}
}

func errorMsg(msg string) []byte {
	return mustJSON(map[string]string{"t": "error", "message": msg})
}

// Terminal attaches to a session's terminal (o.Session; o.Name "agent"
// for the agent's own interface — the session switches to terminal mode
// — or "shell"). On the Hub machine it goes to agentd's WebSocket; from a
// paired device, through the "term" stream service. The result is an
// io.ReadWriteCloser with Resize(cols, rows): give it to MyGo's terminal
// as terminal.Options{Conn: tc}.
func (c *Client) Terminal(ctx context.Context, o agentd.TermOpen) (*agentd.TermConn, error) {
	if c.local {
		return agentd.DialTerminal(ctx, c.Agentd(), o)
	}
	st, err := c.dial(ctx, ServiceTerm)
	if err != nil {
		return nil, err
	}
	return agentd.OpenTermStream(ctx, st, o)
}
