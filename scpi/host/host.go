// Package host serves an SCPI engine on the LAN transports every scope
// offers: VXI-11 (vxi11srv, registered with the portmapper), the raw socket
// (5025) and the telnet line interface (5024). Each session's replies go
// back to that session; the engine runs one message at a time.
package host

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/labeth/open-dso-core/faults"
	"github.com/labeth/open-dso-core/vxi11srv"
)

// Exec runs one program message and returns its reply bytes.
type Exec func(msg []byte) []byte

// Config selects the transports. An empty address leaves a transport off.
type Config struct {
	Raw    string // raw socket address, e.g. ":5025"
	Telnet string // telnet line interface address, e.g. ":5024"
	Banner string // the telnet greeting, sent on accept
	VXI11  bool   // serve VXI-11
	// Register registers VXI-11 with the system portmapper (off in tests).
	Register bool
}

// Servers are the running transports.
type Servers struct {
	VXI11       *vxi11srv.Server
	VXI11Port   int
	Raw, Telnet net.Addr
	lns         []net.Listener
}

// Close stops every transport.
// TRLC-LINKS: REQ-DSO-024
func (s *Servers) Close() {
	for _, ln := range s.lns {
		_ = ln.Close()
	}
	if s.VXI11 != nil {
		_ = s.VXI11.Close()
	}
}

// Serve starts the transports cfg names; they run until ctx ends. A
// transport that cannot start is logged and the others still run; the
// error joins every failure.
// TRLC-LINKS: REQ-DSO-024
func Serve(ctx context.Context, exec Exec, cfg Config, logf func(string, ...any)) (*Servers, error) {
	s := &Servers{}
	var errs []error
	if cfg.VXI11 {
		srv, port, err := vxi11srv.Start(vxi11srv.Handler(exec), cfg.Register, logf)
		if err != nil {
			errs = append(errs, err)
			logf("scpi: VXI-11: %v", err)
		} else {
			s.VXI11, s.VXI11Port = srv, port
			logf("scpi: VXI-11 on tcp/%d", port)
		}
	}
	keep := faults.Keeper{Logf: logf}
	listen := func(addr, name string, serve func(net.Listener)) net.Addr {
		if addr == "" {
			return nil
		}
		var lc net.ListenConfig
		ln, err := lc.Listen(ctx, "tcp", addr)
		if err != nil {
			errs = append(errs, err)
			logf("scpi: %s: %v", name, err)
			return nil
		}
		s.lns = append(s.lns, ln)
		logf("scpi: %s on %s", name, ln.Addr())
		keep.Go("scpi: "+name, func() { serve(ln) })
		return ln.Addr()
	}
	s.Raw = listen(cfg.Raw, "raw socket", func(ln net.Listener) {
		vxi11srv.ServeConns(ln, "raw socket", maxSessions, logf, func(c net.Conn) { serveLines(c, exec) })
	})
	tel := &telnet{exec: exec, banner: cfg.Banner}
	s.Telnet = listen(cfg.Telnet, "telnet", func(ln net.Listener) {
		vxi11srv.ServeConns(ln, "telnet", maxSessions, logf, tel.serve)
	})
	keep.Go("scpi: the wait for the end", func() {
		<-ctx.Done()
		s.Close()
	})
	return s, errors.Join(errs...)
}

const (
	// maxSessions is a line transport's connections at once.
	maxSessions = 32
	// maxLine is the longest program message a line transport takes: far
	// beyond any command, and little enough for every session to hold one.
	maxLine = 1 << 20
)

// errLongLine is a message longer than maxLine.
var errLongLine = errors.New("scpi: line too long")

// serveLines runs one session: every LF ends a program message, whose
// reply is sent as the engine wrote it (no extra framing, binary blocks
// raw). It returns when the peer closes, sends a line longer than maxLine,
// does not end one it began within vxi11srv.MessageTime, or stops reading.
// TRLC-LINKS: REQ-DSO-024
func serveLines(conn net.Conn, exec Exec) {
	r := bufio.NewReaderSize(conn, 64<<10)
	for {
		line, err := nextLine(conn, r)
		if err != nil && !errors.Is(err, io.EOF) {
			return // what came of the line is not all of it
		}
		if len(line) > 0 {
			if out := exec(bytes.TrimSuffix(line, []byte("\n"))); len(out) > 0 {
				if werr := vxi11srv.Send(conn, out); werr != nil {
					return
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// nextLine is the session's next line, its LF with it; the last one before
// the peer closed may lack it, and comes with io.EOF. Nothing bounds the
// wait for a line to begin.
// TRLC-LINKS: REQ-DSO-024
func nextLine(conn net.Conn, r *bufio.Reader) ([]byte, error) {
	if err := conn.SetReadDeadline(time.Time{}); err != nil {
		return nil, err
	}
	if _, err := r.Peek(1); err != nil {
		return nil, err
	}
	if err := conn.SetReadDeadline(time.Now().Add(vxi11srv.MessageTime)); err != nil {
		return nil, err
	}
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(part) > maxLine-len(line) {
			return nil, errLongLine
		}
		line = append(line, part...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, err
		}
	}
}

// telnet is the line interface: one session at a time (a new connection
// closes the previous one), a greeting on accept, then lines as on the raw
// socket. It does not echo, sends no NULs and no prompt after a line: a
// client sending whole lines reads each reply as on the raw socket.
type telnet struct {
	exec   Exec
	banner string
	mu     sync.Mutex
	cur    net.Conn
}

// TRLC-LINKS: REQ-DSO-024
func (t *telnet) serve(conn net.Conn) {
	t.mu.Lock()
	if t.cur != nil {
		_ = t.cur.Close()
	}
	t.cur = conn
	t.mu.Unlock()
	if t.banner != "" {
		if err := vxi11srv.Send(conn, []byte(t.banner+"\r\n>>")); err != nil {
			return
		}
	}
	serveLines(conn, t.exec)
}
