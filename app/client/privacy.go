package client

import (
	"context"
	"encoding/json"
)

// SetMask turns masking on or off on the Hub's gateway.
func (l *Live) SetMask(ctx context.Context, on bool) error {
	b, _ := json.Marshal(map[string]bool{"mask": on})
	return l.putSettings(ctx, string(b))
}
