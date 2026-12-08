package nodes

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// An uplink that closes before answering is replaced, and the request is
// sent again on the new one.
func TestForwardRetriesUnansweredUplink(t *testing.T) {
	dials := 0
	dial := func(ctx context.Context) (net.Conn, error) {
		dials++
		a, b := net.Pipe()
		if dials == 1 {
			go func() { buf := make([]byte, 64); b.Read(buf); b.Close() }() // takes the request, then dies
			return a, nil
		}
		go func() { // the Hub: reads the request, answers with it
			buf := make([]byte, 64)
			n, _ := b.Read(buf)
			b.Write([]byte("ok:" + string(buf[:n])))
			b.Close()
		}()
		return a, nil
	}
	agent, local := net.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- forward(ctx, local, dial) }()
	agent.Write([]byte("GET /v1/x"))
	got, _ := io.ReadAll(agent)
	if !strings.HasPrefix(string(got), "ok:GET /v1/x") || dials != 2 {
		t.Fatalf("got %q after %d dials", got, dials)
	}
	<-done
}
