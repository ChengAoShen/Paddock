package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
)

// A vendor refusing where the request comes from rests no account: the
// agent's next request is asked again, not told every account rests.
func TestRegionRefusalRestsNobody(t *testing.T) {
	var hits atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(403)
		fmt.Fprint(w, `{"error":{"code":"unsupported_country_region_territory","message":"Country, region, or territory not supported","type":"request_forbidden"}}`)
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "oa", Kind: "openai-responses", BaseURL: up.URL, Keys: []string{"k1", "k2"}, Models: []string{"g"}}}})
	for i := 0; i < 2; i++ {
		if code, body := post(t, gw.URL+"/v1/responses", `{"model":"oa/g","stream":true,"input":"hi"}`); code != 403 {
			t.Fatalf("try %d: status %d: %s", i, code, body)
		}
	}
	if hits.Load() != 4 {
		t.Fatalf("%d upstream hits: an account rested", hits.Load())
	}
}
