package providers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"paddock/internal/config"
)

// The hourly look again at an account's Code Assist project failing (Google
// busy a moment) leaves the project known serving.
func TestGoogleProjectKeptWhenItsRecheckFails(t *testing.T) {
	fakeGoogle(t)
	p, err := NewAntigravityProvider(config.Provider{ID: "agy", Homes: []string{agyTokenFile(t, "me@gmail.com")}})
	if err != nil {
		t.Fatal(err)
	}
	a := p.Accounts()[0]
	if proj, err := p.ensureProject(context.Background(), a); err != nil || proj != "proj-1" {
		t.Fatalf("%q %v", proj, err)
	}
	ga, _ := gauth(a)
	ga.mu.Lock()
	ga.projectAt = time.Now().Add(-2 * time.Hour)
	ga.mu.Unlock()
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"code":503,"message":"The service is currently unavailable.","status":"UNAVAILABLE"}}`, 503)
	}))
	defer busy.Close()
	GoogleBaseOverride = busy.URL // restored by fakeGoogle's cleanup
	if proj, err := p.ensureProject(context.Background(), a); err != nil || proj != "proj-1" {
		t.Fatalf("after a failed look again: %q %v", proj, err)
	}
}
