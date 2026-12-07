package gateway

import (
	"paddock/internal/masking"
	"paddock/internal/translate"
)

// restoreSink puts masked values back into the vendor's answer as it
// streams. It sits between the upstream decoder and the hold sink, so the
// agent's stream and the accumulated whole response both see the real
// values. A placeholder split across deltas is held until whole; what is
// held when a block closes goes out just before its stop.
type restoreSink struct {
	next  translate.Sink
	st    *masking.Stream
	kinds map[int]string // block index -> delta type
}

func (s *restoreSink) Event(e translate.StreamEvent) error {
	switch e.Type {
	case "content_block_delta":
		if e.Delta == nil {
			break
		}
		d := *e.Delta
		switch d.Type {
		case "text_delta", "thinking_delta", "input_json_delta":
			s.kinds[e.Index] = d.Type
		}
		switch d.Type {
		case "text_delta":
			d.Text = s.st.Delta(e.Index, d.Text, false)
			if d.Text == "" {
				return nil
			}
		case "thinking_delta":
			d.Thinking = s.st.Delta(e.Index, d.Thinking, false)
			if d.Thinking == "" {
				return nil
			}
		case "input_json_delta":
			d.PartialJSON = s.st.Delta(e.Index, d.PartialJSON, true)
			if d.PartialJSON == "" {
				return nil
			}
		}
		e.Delta = &d
	case "content_block_stop":
		if typ, ok := s.kinds[e.Index]; ok {
			delete(s.kinds, e.Index)
			if rest := s.st.Flush(e.Index, typ == "input_json_delta"); rest != "" {
				d := translate.Delta{Type: typ}
				switch typ {
				case "text_delta":
					d.Text = rest
				case "thinking_delta":
					d.Thinking = rest
				case "input_json_delta":
					d.PartialJSON = rest
				}
				if err := s.next.Event(translate.StreamEvent{Type: "content_block_delta", Index: e.Index, Delta: &d}); err != nil {
					return err
				}
			}
		}
	}
	return s.next.Event(e)
}
