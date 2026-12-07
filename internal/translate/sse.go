package translate

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// SSEEvent is one server-sent event.
type SSEEvent struct {
	Event string
	Data  []byte
}

// SSEReader reads events from a text/event-stream body.
type SSEReader struct {
	sc *bufio.Scanner
}

// NewSSEReader wraps r.
func NewSSEReader(r io.Reader) *SSEReader {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 32*1024*1024)
	return &SSEReader{sc: sc}
}

// Next returns the next event, or io.EOF.
func (r *SSEReader) Next() (SSEEvent, error) {
	var ev SSEEvent
	var data bytes.Buffer
	have := false
	for r.sc.Scan() {
		line := r.sc.Text()
		if line == "" {
			if have {
				ev.Data = data.Bytes()
				return ev, nil
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			ev.Event = value
			have = true
		case "data":
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(value)
			have = true
		}
	}
	if err := r.sc.Err(); err != nil {
		return ev, err
	}
	if have {
		ev.Data = data.Bytes()
		return ev, nil
	}
	return ev, io.EOF
}

// SSEWriter writes events and flushes after each one.
type SSEWriter struct {
	w http.ResponseWriter
	f http.Flusher
}

// NewSSEWriter sets the stream headers on w.
func NewSSEWriter(w http.ResponseWriter) *SSEWriter {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	f, _ := w.(http.Flusher)
	return &SSEWriter{w: w, f: f}
}

// Write sends one event; an empty name sends a data-only event.
func (s *SSEWriter) Write(name string, data []byte) error {
	var err error
	if name != "" {
		_, err = fmt.Fprintf(s.w, "event: %s\n", name)
	}
	if err == nil {
		_, err = fmt.Fprintf(s.w, "data: %s\n\n", data)
	}
	if s.f != nil {
		s.f.Flush()
	}
	return err
}
