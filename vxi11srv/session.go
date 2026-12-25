// ENGMODEL-OWNER-UNIT: FU-DSO-VXI11SRV

package vxi11srv

import (
	"errors"
	"net"
	"runtime/debug"
	"sync/atomic"
	"time"
)

const (
	// MessageTime bounds how long a message that has begun may take to
	// arrive. Between messages a session may stay idle: a script holds its
	// connection for hours, and a dead peer is found by TCP keepalive.
	MessageTime = 5 * time.Minute
	// stallTime bounds how long a peer may take to accept one writeStep of
	// a reply; a slow one that goes on reading is never cut off.
	stallTime = 2 * time.Minute
	writeStep = 64 << 10
	// linkTime is how long a VXI-11 connection may idle without the link.
	linkTime = 5 * time.Minute
	// maxConns is the VXI-11 connections at once; only one holds the link.
	maxConns = 16
)

// ServeConns accepts ln's connections until it is closed, at most limit at
// once (one more is closed at once), and runs serve for each on its own
// goroutine. serve's connection is closed when it returns; a panic in it is
// logged and costs that connection only.
// TRLC-LINKS: REQ-DSO-024
func ServeConns(ln net.Listener, name string, limit int32, logf func(string, ...any), serve func(net.Conn)) {
	var open atomic.Int32
	full := false // logged once a time, not once a refused connection
	for {
		c, err := ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil { // out of file descriptors, say: it passes
			logf("scpi: %s: %v", name, err)
			time.Sleep(time.Second)
			continue
		}
		if open.Load() >= limit {
			if !full {
				logf("scpi: %s: %d connections are open, more are refused", name, limit)
			}
			full = true
			_ = c.Close()
			continue
		}
		full = false
		open.Add(1)
		go func() {
			defer open.Add(-1)
			defer func() { _ = c.Close() }()
			defer func() {
				if r := recover(); r != nil {
					logf("scpi: %s: a session failed: %v\n%s", name, r, debug.Stack())
				}
			}()
			serve(c)
		}()
	}
}

// Send writes b to c and gives up on a peer that has stopped reading.
// TRLC-LINKS: REQ-DSO-024
func Send(c net.Conn, b []byte) error {
	for len(b) > 0 {
		n := min(len(b), writeStep)
		if err := c.SetWriteDeadline(time.Now().Add(stallTime)); err != nil {
			return err
		}
		if _, err := c.Write(b[:n]); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

// sender is a connection written with Send.
type sender struct{ c net.Conn }

// Write sends all of b.
// TRLC-LINKS: REQ-DSO-024
func (s sender) Write(b []byte) (int, error) {
	if err := Send(s.c, b); err != nil {
		return 0, err
	}
	return len(b), nil
}
