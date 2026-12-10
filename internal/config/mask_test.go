package config

import (
	"encoding/json"
	"testing"
)

func TestMaskAcceptsBoolAndObject(t *testing.T) {
	for _, c := range []struct {
		in      string
		on      bool
		emails  bool
		wantErr bool
	}{
		{`{"mask": true}`, true, false, false},
		{`{"mask": false}`, false, false, false},
		{`{"mask": {"enabled": true}}`, true, false, false},
		{`{"mask": {"enabled": true, "emails": true}}`, true, true, false},
		{`{"mask": {"enabled": false}}`, false, false, false},
		{`{}`, false, false, false},
		{`{"mask": "yes"}`, false, false, true},
	} {
		var cfg Config
		err := json.Unmarshal([]byte(c.in), &cfg)
		if (err != nil) != c.wantErr {
			t.Fatalf("%s: err = %v", c.in, err)
		}
		if err == nil && (cfg.MaskOn() != c.on || (cfg.Mask != nil && cfg.Mask.Emails != c.emails)) {
			t.Errorf("%s: MaskOn = %v, mask = %+v", c.in, cfg.MaskOn(), cfg.Mask)
		}
	}
}

func TestMaskRoundTripsAsObject(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(`{"mask": true}`), &cfg); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(cfg)
	var back Config
	if err := json.Unmarshal(b, &back); err != nil || !back.MaskOn() {
		t.Errorf("%s: %v", b, err)
	}
}
