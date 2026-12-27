// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-AGENT

package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"
)

// The control port is tried for listenFor, every listenEvery, then as long
// at fallbackListen. Both waits together stay well under the 30 s after which
// the boot script takes a run for a good one.
var (
	listenFor      = 8 * time.Second
	listenEvery    = 500 * time.Millisecond
	fallbackListen = ":5900"
)

// ErrPortTaken is Run when another program holds the control port.
var ErrPortTaken = errors.New("the control port is another program's, as a rule another agent's")

// ExitPortTaken is the agent program's exit status for ErrPortTaken. The boot
// script knows it: such a run says nothing against the program in its slot.
const ExitPortTaken = 75

// listen opens the control port. A port still held by the agent before is
// waited for. An address that cannot be opened gives way to the default one,
// as nobody could reach the agent to correct it; one on the loopback
// interface does not, as it closes the port to the network on purpose. The
// listener is nil without an error when the agent stops meanwhile.
// TRLC-LINKS: REQ-DSO-107
func (a *Agent) listen() (net.Listener, error) {
	addrs := []string{a.cfg.TCPListen}
	if !loopback(a.cfg.TCPListen) {
		addrs = append(addrs, fallbackListen)
	}
	var last error
	for _, addr := range addrs {
		for end := time.Now().Add(listenFor); ; {
			ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
			if err == nil {
				return ln, nil
			}
			if last == nil || last.Error() != err.Error() {
				a.log.Printf("tcp listen %s: %v", addr, err)
			}
			last = err
			if time.Now().After(end) {
				break
			}
			select {
			case <-a.stopped:
				return nil, nil
			case <-time.After(listenEvery):
			}
		}
	}
	if errors.Is(last, syscall.EADDRINUSE) {
		return nil, fmt.Errorf("%w: %w", ErrPortTaken, last)
	}
	return nil, fmt.Errorf("no control port: %w", last)
}

// loopback reports whether addr is reached from the scope itself alone.
// TRLC-LINKS: REQ-DSO-107
func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// serve is the local/LAN fallback transport: one JSON request per line,
// one JSON response line back. It exists so the device is fully controllable
// even when NATS is unreachable (e.g. no outbound path from the lab), reached
// directly at OTA_LISTEN. Like every other worker it only calls Dispatch —
// never the GPMC bus. It returns once the agent stops.
// TRLC-LINKS: REQ-DSO-107
func (a *Agent) serve(ln net.Listener) {
	a.tcpMu.Lock()
	a.tcpAddr = ln.Addr().String()
	a.tcpMu.Unlock()
	a.log.Printf("tcp control listening on %s", ln.Addr())
	for {
		select {
		case <-a.stopped:
			_ = ln.Close()
			return
		default:
		}
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-a.stopped:
				return
			default:
				time.Sleep(100 * time.Millisecond)
				continue
			}
		}
		go a.handleConn(conn)
	}
}

// TCPAddr reports the TCP control listener's bound address ("" until it is
// listening). With OTA_LISTEN=127.0.0.1:0 this is how a harness learns the
// ephemeral port; it records state only and changes no listener behavior.
// TRLC-LINKS: REQ-DSO-107
func (a *Agent) TCPAddr() string {
	a.tcpMu.Lock()
	defer a.tcpMu.Unlock()
	return a.tcpAddr
}

// maxRequestLine bounds one request line. otactl's largest request is a
// 128 KiB file chunk (about 175 KiB as base64); a line is otherwise buffered
// whole, so a peer that never sends a newline would grow it without limit.
const maxRequestLine = 8 << 20

// TRLC-LINKS: REQ-DSO-107
func (a *Agent) handleConn(conn net.Conn) {
	defer func() { _ = conn.Close() }() // the reply was written or the peer is gone
	// Large deadline: file-transfer chunks and long exec can take a while.
	// otactl dials once per call, so the reader is sized for a request line
	// in a few fills rather than a whole chunk: ReadBytes grows past it, and a
	// 1 MiB buffer zeroed per connection cost more than the call itself.
	r := bufio.NewReaderSize(conn, 64<<10)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(120 * time.Second))
		line, err := readLine(r, maxRequestLine)
		if errors.Is(err, errLineTooLong) {
			resp, _ := json.Marshal(Response{OK: false, Err: err.Error()}) // a fixed struct encodes
			_ = conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
			_, _ = conn.Write(append(resp, '\n'))
			return
		}
		if len(line) > 0 {
			resp := a.DispatchJSON(line)
			_ = conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
			if _, werr := conn.Write(append(resp, '\n')); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// errLineTooLong is a request line over maxRequestLine.
var errLineTooLong = errors.New("request line over 8 MiB")

// readLine is ReadBytes('\n') that stops at max bytes.
// TRLC-LINKS: REQ-DSO-107
func readLine(r *bufio.Reader, maxLen int) ([]byte, error) {
	var line []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(line)+len(frag) > maxLen {
			return nil, errLineTooLong
		}
		line = append(line, frag...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, err
		}
	}
}
