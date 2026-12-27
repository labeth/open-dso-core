// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/webserver"
	"github.com/labeth/open-dso-core/webserver/webtest"
)

// freePort is a TCP port of this machine nobody listens on, and its listener's
// address; held keeps it taken until the test ends.
func freePort(t *testing.T, held bool) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if held {
		t.Cleanup(func() { _ = ln.Close() })
	} else {
		_ = ln.Close()
	}
	return ln.Addr().String()
}

// twoPorts serves the page at listen and also, and gives the address the
// screen shows and the log.
func twoPorts(t *testing.T, listen, also string) (shown func() string, logged func() []string) {
	t.Helper()
	var mu sync.Mutex
	var lines []string
	d := &display{cfg: Display{URL: func(port string) string { return "http://scope:" + port }}, listen: listen}
	srv := newWebServer(listen, webserver.New(webtest.NewFake(false)).Handler())
	t.Cleanup(func() { _ = srv.Close() })
	serveWeb(faults.Keeper{Logf: t.Logf}, srv, also, &d.also, func(f string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, fmt.Sprintf(f, a...))
	})
	return d.url, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), lines...) }
}

// askPort asks the page at addr in the name of epoch, once it is up.
func askPort(t *testing.T, method, addr, path string, epoch uint64) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, "http://"+addr+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if epoch != 0 {
		req.Header.Set(webserver.EpochHeader, strconv.FormatUint(epoch, 10))
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			if time.Now().After(end) {
				t.Fatal(err)
			}
			continue
		}
		var raw json.RawMessage
		_ = json.NewDecoder(resp.Body).Decode(&raw) // no JSON: the status tells
		_ = resp.Body.Close()
		return resp.StatusCode, raw
	}
}

// The page is one on both its ports: a browser that opens it at the one takes
// it from a browser at the other. The screen shows the second address.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-168
func TestOnePageOwnerOnBothPorts(t *testing.T) {
	a, b := freePort(t, false), freePort(t, false)
	shown, _ := twoPorts(t, a, b)
	claim := func(addr string) uint64 {
		var c struct{ Epoch uint64 }
		code, body := askPort(t, http.MethodPost, addr, "/api/claim", 0)
		if err := json.Unmarshal(body, &c); err != nil || c.Epoch == 0 {
			t.Fatalf("claim at %s: %d %s", addr, code, body)
		}
		return c.Epoch
	}
	for _, p := range [][2]string{{a, b}, {b, a}} {
		first := claim(p[0])
		if code, body := askPort(t, http.MethodGet, p[1], "/api/status", first); code != http.StatusOK {
			t.Errorf("the owner is refused at the other port: %d %s", code, body)
		}
		claim(p[1])
		for _, addr := range p {
			if code, _ := askPort(t, http.MethodGet, addr, "/api/status", first); code != http.StatusConflict {
				t.Errorf("a page that lost the scope gets %d at %s", code, addr)
			}
		}
	}
	if want := "http://scope:" + b[strings.LastIndex(b, ":")+1:]; shown() != want {
		t.Errorf("the screen shows %s, want %s", shown(), want)
	}
}

// A second port that another program has leaves the page at the first, which
// the screen shows, and is told once.
// TRLC-LINKS: REQ-DSO-161, REQ-DSO-168
func TestATakenSecondPortLeavesTheFirst(t *testing.T) {
	a, b := freePort(t, false), freePort(t, true)
	shown, logged := twoPorts(t, a, b)
	if code, _ := askPort(t, http.MethodGet, a, "/api/status", 0); code != http.StatusOK {
		t.Errorf("the page at the first port: %d", code)
	}
	if want := "http://scope:" + a[strings.LastIndex(a, ":")+1:]; shown() != want {
		t.Errorf("the screen shows %s, want %s", shown(), want)
	}
	n := 0
	for _, l := range logged() {
		if strings.Contains(l, "not at "+b) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("told %d times: %q", n, logged())
	}
}
