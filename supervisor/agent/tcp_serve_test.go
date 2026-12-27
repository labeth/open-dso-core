// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-AGENT

package agent

// serveTCP tests: the local/LAN fallback transport end-to-end over a real
// socket — accept → handleConn → one JSON response line per request — plus
// the listener's close-on-Stop contract. OTA_LISTEN=127.0.0.1:0 binds an
// ephemeral port; the bound address is observed through TCPAddr().

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// serveTCP opens the agent's control port and serves it, as Run does.
// TRLC-LINKS: REQ-DSO-107
func (a *Agent) serveTCP() error {
	ln, err := a.listen()
	if ln != nil {
		a.serve(ln)
	}
	return err
}

// startTCPAgent brings up serveTCP on an ephemeral localhost port and returns
// the agent plus the bound address.
// TRLC-LINKS: REQ-DSO-107
func startTCPAgent(t *testing.T) (*Agent, string) {
	t.Helper()
	a := testAgent(t)
	a.cfg.TCPListen = "127.0.0.1:0" // ephemeral port; never a fixed LAN address
	go func() { _ = a.serveTCP() }()

	deadline := time.Now().Add(5 * time.Second)
	for a.TCPAddr() == "" {
		if time.Now().After(deadline) {
			t.Fatal("tcp control listener never came up")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return a, a.TCPAddr()
}

// stopTCPAgent stops the agent and pokes the listener once so the accept loop
// observes the stop and closes it (the loop checks a.stopped between accepts).
// TRLC-LINKS: REQ-DSO-107
func stopTCPAgent(a *Agent, addr string) {
	a.Stop()
	if c, err := (&net.Dialer{Timeout: time.Second}).DialContext(context.Background(), "tcp", addr); err == nil {
		_ = c.Close()
	}
}

// TRLC-LINKS: REQ-DSO-107
func roundTrip(t *testing.T, conn net.Conn, r *bufio.Reader, req string) Response {
	t.Helper()
	if _, err := conn.Write([]byte(req + "\n")); err != nil {
		t.Fatalf("write %q: %v", req, err)
	}
	line, err := r.ReadString('\n')
	if err != nil {
		t.Fatalf("read response to %q: %v", req, err)
	}
	var resp Response
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		t.Fatalf("bad response line %q: %v", line, err)
	}
	return resp
}

// TRLC-LINKS: REQ-DSO-107
func TestServeTCPDispatchesOverRealSocket(t *testing.T) {
	a, addr := startTCPAgent(t)
	defer stopTCPAgent(a, addr)

	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)

	// Request 1: ping — a full accept → handleConn → Dispatch → response line.
	resp := roundTrip(t, conn, r, `{"cmd":"ping"}`)
	if !resp.OK {
		t.Fatalf("ping over tcp failed: %s", resp.Err)
	}
	data, ok := resp.Data.(map[string]any)
	if !ok || data["device"] != a.cfg.DeviceID {
		t.Errorf("ping data = %v, want device %q", resp.Data, a.cfg.DeviceID)
	}

	// Request 2 on the SAME connection: a malformed line must be answered
	// with an error response, not drop the connection (one request per line).
	resp = roundTrip(t, conn, r, `{not json`)
	if resp.OK || !strings.Contains(resp.Err, "bad request json") {
		t.Errorf("malformed line: got %+v, want bad-json error", resp)
	}

	// Request 3: the connection still serves after the bad line.
	resp = roundTrip(t, conn, r, `{"cmd":"help"}`)
	if !resp.OK {
		t.Errorf("help after bad line failed: %s", resp.Err)
	}
}

// TRLC-LINKS: REQ-DSO-107
func TestServeTCPConcurrentConnections(t *testing.T) {
	a, addr := startTCPAgent(t)
	defer stopTCPAgent(a, addr)

	// The accept loop hands each connection to its own handleConn goroutine;
	// two interleaved clients must both be served.
	c1, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c1.Close() }()
	c2, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c2.Close() }()
	r1, r2 := bufio.NewReader(c1), bufio.NewReader(c2)

	if resp := roundTrip(t, c1, r1, `{"cmd":"ping"}`); !resp.OK {
		t.Errorf("conn1 ping failed: %s", resp.Err)
	}
	if resp := roundTrip(t, c2, r2, `{"cmd":"ping"}`); !resp.OK {
		t.Errorf("conn2 ping failed: %s", resp.Err)
	}
	if resp := roundTrip(t, c1, r1, `{"cmd":"help"}`); !resp.OK {
		t.Errorf("conn1 second request failed: %s", resp.Err)
	}
}

// TRLC-LINKS: REQ-DSO-107
func TestServeTCPListenerClosesAfterStop(t *testing.T) {
	a, addr := startTCPAgent(t)

	// Sanity: reachable before Stop.
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatalf("pre-stop dial: %v", err)
	}
	_ = c.Close()

	// Contract (accept loop): Stop() flags a.stopped; the loop notices it on
	// the next accept and closes the listener. So after Stop, at most a few
	// in-flight dials get through, then the port must refuse connections.
	a.Stop()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", addr)
		if err != nil {
			return // closed — contract satisfied
		}
		_ = c.Close() // unblocked one accept; loop will see stopped and close
		if time.Now().After(deadline) {
			t.Fatal("listener still accepting 5s after Stop")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// quickListen makes serveTCP's tries short, with fallback as the address it
// falls back to.
// TRLC-LINKS: REQ-DSO-107
func quickListen(t *testing.T, fallback string) {
	t.Helper()
	oldFor, oldEvery, oldAddr := listenFor, listenEvery, fallbackListen
	listenFor, listenEvery, fallbackListen = 300*time.Millisecond, 20*time.Millisecond, fallback
	t.Cleanup(func() { listenFor, listenEvery, fallbackListen = oldFor, oldEvery, oldAddr })
}

// heldPort is a local address another listener has.
// TRLC-LINKS: REQ-DSO-107
func heldPort(t *testing.T) (net.Listener, string) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln, ln.Addr().String()
}

// A port that is taken when the agent starts is taken over when it is free.
// TRLC-LINKS: REQ-DSO-107
func TestServeTCPWaitsForItsPort(t *testing.T) {
	quickListen(t, "127.0.0.1:0")
	listenFor = 5 * time.Second
	ln, addr := heldPort(t)
	a := testAgent(t)
	a.cfg.TCPListen = addr
	go func() { _ = a.serveTCP() }()
	defer stopTCPAgent(a, addr)
	time.Sleep(100 * time.Millisecond)
	_ = ln.Close()
	for end := time.Now().Add(5 * time.Second); a.TCPAddr() != addr; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("listening on %q, want %s", a.TCPAddr(), addr)
		}
	}
}

// An address that cannot be opened gives way to the default port, so that a
// mistake in agent.env does not cost the way in. One that keeps the port to
// the scope itself does not: the network was closed on purpose.
// TRLC-LINKS: REQ-DSO-107
func TestServeTCPFallsBackToTheDefaultPort(t *testing.T) {
	quickListen(t, "127.0.0.1:0")
	a := testAgent(t)
	a.cfg.TCPListen = "192.0.2.1:5900" // no address of this machine
	go func() { _ = a.serveTCP() }()
	for end := time.Now().Add(5 * time.Second); a.TCPAddr() == ""; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no fallback")
		}
	}
	stopTCPAgent(a, a.TCPAddr())

	for _, local := range []string{"127.0.0.1", "localhost"} {
		_, addr := heldPort(t)
		_, port, _ := net.SplitHostPort(addr)
		b := testAgent(t)
		b.cfg.TCPListen = net.JoinHostPort(local, port)
		if err := b.serveTCP(); err == nil || b.TCPAddr() != "" {
			t.Errorf("%s: %v, listening on %q", local, err, b.TCPAddr())
		}
	}
}

// An agent nobody can reach ends with an error, for the boot script to go
// back to the slot before, and does it before it counts as a stable run.
// TRLC-LINKS: REQ-DSO-107, REQ-DSO-119
func TestADeafAgentEnds(t *testing.T) {
	if most := 2 * listenFor; most > 20*time.Second {
		t.Errorf("a deaf agent runs %s: the boot script takes 30 s for a good run", most)
	}
	_, addr := heldPort(t)
	quickListen(t, addr)
	a := testAgent(t)
	a.cfg.TCPListen = addr
	done := make(chan error, 1)
	go func() { done <- a.Run() }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a deaf agent ended without an error")
		}
	case <-time.After(10 * time.Second):
		a.Stop()
		t.Fatal("a deaf agent runs on")
	}
	select {
	case <-a.stopped: // the watchdog is disarmed, the app left for adoption
	default:
		t.Error("ended without its clean stop")
	}
}

// A second agent, whose port the first one has, ends with an error of its own
// and leaves what is the first one's: its unfinished uploads and its pid file.
// One that has its port clears up what a former agent left.
// TRLC-LINKS: REQ-DSO-106, REQ-DSO-107, REQ-DSO-119
func TestASecondAgentTouchesNothing(t *testing.T) {
	ln, addr := heldPort(t)
	quickListen(t, addr)
	a := testAgent(t)
	a.cfg.TCPListen = addr
	part := filepath.Join(a.store.StagingDir(), ".up-1"+partSuffix)
	if err := os.MkdirAll(filepath.Dir(part), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{part, a.pidPath(agentPidFile)} {
		if err := os.WriteFile(f, []byte("first"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Run(); !errors.Is(err, ErrPortTaken) {
		t.Errorf("a taken port: %v", err)
	}
	for _, f := range []string{part, a.pidPath(agentPidFile)} {
		if b, _ := os.ReadFile(f); string(b) != "first" {
			t.Errorf("%s holds %q", f, b)
		}
	}
	// no address of this machine: that is a fault of the agent or its settings
	b := testAgent(t)
	b.cfg.TCPListen, fallbackListen = "192.0.2.1:5900", "192.0.2.1:5900"
	if err := b.Run(); err == nil || errors.Is(err, ErrPortTaken) {
		t.Errorf("an address that is not there: %v", err)
	}
	_ = ln.Close()
	c := New(a.cfg, a.board, "test")
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(part); err != nil {
			break
		}
		if time.Now().After(end) {
			t.Error("the leftover stays once the port is open")
			break
		}
	}
	stopTCPAgent(c, addr)
	if err := <-done; err != nil {
		t.Error(err)
	}
}
