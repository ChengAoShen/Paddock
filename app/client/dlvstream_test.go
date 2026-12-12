package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeliverableStreamOutlastsRPCTimeout(t *testing.T) {
	const rpcTimeout = 30 * time.Millisecond
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPartialContent)
		w.(http.Flusher).Flush()
		select {
		case <-time.After(3 * rpcTimeout):
			fmt.Fprint(w, "payload")
			w.(http.Flusher).Flush()
		case <-r.Context().Done():
			return
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	rpc := server.Client()
	rpc.Timeout = rpcTimeout
	a := &Agentd{Base: server.URL, HTTP: rpc}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	res, err := a.DeliverableStream(ctx, "test", 0, "bytes=0-")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	payload := make([]byte, len("payload"))
	if _, err := io.ReadFull(res.Body, payload); err != nil || string(payload) != "payload" {
		t.Fatalf("reading past RPC timeout: %q, %v", payload, err)
	}
	cancel()
	if _, err := res.Body.Read(make([]byte, 1)); !errors.Is(err, context.Canceled) {
		t.Fatalf("read after caller cancellation: %v", err)
	}
}
