package gateway

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/lanshare"
)

// The sharing status is the Hub's own listener's, not whatever holds the
// port: another program on it is not "listening"; the Hub's record of
// why it could not listen is reported; its live listener is.
func TestShareStatusIsTheHubs(t *testing.T) {
	g, gw := newGateway(t, &config.Config{})
	home := t.TempDir()
	g.ShareHome = home
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	port := other.Addr().(*net.TCPAddr).Port
	addr := "127.0.0.1:" + strconv.Itoa(port)
	if err := os.WriteFile(filepath.Join(home, lanshare.SettingsFile), []byte(`{"share":true,"share_listen":"`+addr+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	get := func() ShareStatus {
		t.Helper()
		res, err := http.Get(gw.URL + "/paddock/share")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var st ShareStatus
		if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	if st := get(); st.Listening || st.Problem != nil {
		t.Errorf("another program's port: %+v", st)
	}
	if err := lanshare.SaveListen(home, lanshare.Listen{Port: port, InUse: true, Error: "listen tcp " + addr + ": bind: address already in use"}); err != nil {
		t.Fatal(err)
	}
	if st := get(); st.Listening || st.Problem == nil || !st.Problem.InUse || st.Problem.Port != port {
		t.Errorf("the Hub could not listen: %+v", st)
	}
	// turning it on again clears the last reason
	defer func(w time.Duration) { ShareWait = w }(ShareWait)
	ShareWait = 0
	req, _ := http.NewRequest("PUT", gw.URL+"/paddock/share", strings.NewReader(`{"on":true}`))
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 200 {
		t.Fatalf("put: %v %v", res, err)
	}
	if st := get(); st.Problem != nil {
		t.Errorf("after on again: %+v", st)
	}
	if err := lanshare.SaveListen(home, lanshare.Listen{Addr: addr, Port: port}); err != nil {
		t.Fatal(err)
	}
	if st := get(); !st.Listening || len(st.Addrs) == 0 {
		t.Errorf("the Hub listening: %+v", st)
	}
}
