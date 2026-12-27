// ENGMODEL-OWNER-UNIT: FU-DSO-VXI11SRV

package vxi11srv

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

// testClient speaks the same framing as ota/internal/vxi11 (the first
// compatibility target).
// TRLC-LINKS: REQ-DSO-024
type testClient struct {
	c   net.Conn
	xid uint32
}

// TRLC-LINKS: REQ-DSO-024
func dial(t *testing.T, port int) *testClient {
	t.Helper()
	d := net.Dialer{Timeout: time.Second}
	c, err := d.DialContext(t.Context(), "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return &testClient{c: c, xid: 100}
}

// TRLC-LINKS: REQ-DSO-024
func (tc *testClient) call(t *testing.T, proc uint32, args []byte) []byte {
	t.Helper()
	tc.xid++
	msg := putU32(nil, tc.xid)
	msg = putU32(msg, 0)
	msg = putU32(msg, 2)
	msg = putU32(msg, progCore)
	msg = putU32(msg, 1)
	msg = putU32(msg, proc)
	msg = putU32(msg, 0)
	msg = putU32(msg, 0)
	msg = putU32(msg, 0)
	msg = putU32(msg, 0)
	msg = append(msg, args...)
	if err := writeRecord(tc.c, msg); err != nil {
		t.Fatal(err)
	}
	if err := tc.c.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	rep, err := readRecord(tc.c, maxRecord)
	if err != nil {
		t.Fatal(err)
	}
	// xid, REPLY, MSG_ACCEPTED, verf(2), accept_stat
	if binary.BigEndian.Uint32(rep[0:]) != tc.xid {
		t.Fatal("xid mismatch")
	}
	if binary.BigEndian.Uint32(rep[20:]) != 0 {
		t.Fatalf("accept_stat = %d", binary.BigEndian.Uint32(rep[20:]))
	}
	return rep[24:]
}

// TRLC-LINKS: REQ-DSO-024
func (tc *testClient) createLink(t *testing.T) (uint32, uint32) {
	t.Helper()
	args := putU32(nil, 1)
	args = putU32(args, 0)
	args = putU32(args, 0)
	args = putOpaque(args, []byte("inst0"))
	r := tc.call(t, procCreateLink, args)
	return binary.BigEndian.Uint32(r[0:]), binary.BigEndian.Uint32(r[4:])
}

// TRLC-LINKS: REQ-DSO-024
func (tc *testClient) write(t *testing.T, lid uint32, s string) {
	t.Helper()
	args := putU32(nil, lid)
	args = putU32(args, 5000)
	args = putU32(args, 0)
	args = putU32(args, 8)
	args = putOpaque(args, []byte(s))
	r := tc.call(t, procDeviceWrite, args)
	if binary.BigEndian.Uint32(r[0:]) != 0 {
		t.Fatalf("write error %d", binary.BigEndian.Uint32(r[0:]))
	}
}

// TRLC-LINKS: REQ-DSO-024
func (tc *testClient) read(t *testing.T, lid, reqSize uint32) (uint32, uint32, []byte) {
	t.Helper()
	args := putU32(nil, lid)
	args = putU32(args, reqSize)
	args = putU32(args, 2000)
	args = putU32(args, 0)
	args = putU32(args, 0)
	args = putU32(args, 0)
	r := tc.call(t, procDeviceRead, args)
	errc := binary.BigEndian.Uint32(r[0:])
	reason := binary.BigEndian.Uint32(r[4:])
	n := binary.BigEndian.Uint32(r[8:])
	return errc, reason, r[12 : 12+n]
}

// TRLC-LINKS: REQ-DSO-024
func startTest(t *testing.T) (*Server, int) {
	t.Helper()
	h := func(line []byte) []byte {
		if string(line) == "*IDN?\n" {
			return []byte("Siglent,TEST,0,0\n")
		}
		if string(line) == "BIG?\n" {
			out := make([]byte, 1000)
			for i := range out {
				out[i] = byte(i)
			}
			return out
		}
		return nil
	}
	s, port, err := Start(h, false, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.ln.Close() })
	return s, port
}

// TRLC-LINKS: REQ-DSO-024
func TestLinkWriteRead(t *testing.T) {
	_, port := startTest(t)
	tc := dial(t, port)

	errc, lid := tc.createLink(t)
	if errc != 0 || lid == 0 {
		t.Fatalf("create_link: err=%d lid=%d", errc, lid)
	}
	tc.write(t, lid, "*IDN?\n")
	errc, reason, data := tc.read(t, lid, 0x400000)
	if errc != 0 || reason != reasonEND || string(data) != "Siglent,TEST,0,0\n" {
		t.Fatalf("read: err=%d reason=%d data=%q", errc, reason, data)
	}
}

// TRLC-LINKS: REQ-DSO-024
func TestChunkedRead(t *testing.T) {
	_, port := startTest(t)
	tc := dial(t, port)
	_, lid := tc.createLink(t)
	tc.write(t, lid, "BIG?\n")

	var got []byte
	for range 64 {
		errc, reason, data := tc.read(t, lid, 256)
		if errc != 0 {
			t.Fatalf("chunk err %d", errc)
		}
		got = append(got, data...)
		if reason&0x7 != 0 {
			if reason != reasonEND {
				t.Fatalf("final reason = %d", reason)
			}
			break
		}
	}
	if len(got) != 1000 {
		t.Fatalf("reassembled %d bytes, want 1000", len(got))
	}
}

// TRLC-LINKS: REQ-DSO-024
func TestSingleLinkAndRelease(t *testing.T) {
	_, port := startTest(t)
	tc1 := dial(t, port)
	_, lid1 := tc1.createLink(t)
	if lid1 == 0 {
		t.Fatal("first link failed")
	}

	// Second connection: create_link must fail with error 11.
	tc2 := dial(t, port)
	errc, _ := tc2.createLink(t)
	if errc != errLocked {
		t.Fatalf("second link err = %d, want %d", errc, errLocked)
	}

	// Dropping the first TCP connection must free the link (a dead client
	// must never wedge the interface).
	if err := tc1.c.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		errc, lid2 := tc2.createLink(t)
		if errc == 0 && lid2 != 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("link not released after TCP close")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TRLC-LINKS: REQ-DSO-024
func TestReadTimeout(t *testing.T) {
	_, port := startTest(t)
	tc := dial(t, port)
	_, lid := tc.createLink(t)
	// Nothing pending (setter line produced no reply) → error 15 after
	// io_timeout.
	tc.write(t, lid, "SET SOMETHING\n")
	errc, _, _ := tc.read(t, lid, 1024)
	if errc != errTimeout {
		t.Fatalf("empty read err = %d, want %d", errc, errTimeout)
	}
}

// A line that never ends is refused once it passes maxRecvSize, and the
// link goes on with the next line.
// TRLC-LINKS: REQ-DSO-024
func TestEndlessLineIsBounded(t *testing.T) {
	_, port := startTest(t)
	tc := dial(t, port)
	_, lid := tc.createLink(t)
	chunk := make([]byte, 1<<20)
	for i := range chunk {
		chunk[i] = 'x'
	}
	refused := false
	for range maxRecvSize/len(chunk) + 2 {
		args := putU32(nil, lid)
		args = putU32(args, 5000)
		args = putU32(args, 0)
		args = putU32(args, 0) // no END: the line goes on
		args = putOpaque(args, chunk)
		if r := tc.call(t, procDeviceWrite, args); binary.BigEndian.Uint32(r) == errIO {
			refused = true
			break
		}
	}
	if !refused {
		t.Fatalf("a line of more than %d bytes was taken", maxRecvSize)
	}
	tc.write(t, lid, "*IDN?\n")
	if errc, _, data := tc.read(t, lid, 1024); errc != 0 || string(data) != "Siglent,TEST,0,0\n" {
		t.Fatalf("after the refused line: err=%d data=%q", errc, data)
	}
}

// END ends a message without a newline (python-vxi11 sends "*IDN?" bare);
// without END a partial line waits for the rest.
// TRLC-LINKS: REQ-DSO-024
func TestEndFlagTerminatesMessage(t *testing.T) {
	_, port := startTest(t)
	tc := dial(t, port)
	_, lid := tc.createLink(t)
	tc.write(t, lid, "*IDN?")
	if errc, _, data := tc.read(t, lid, 0x400000); errc != 0 || string(data) != "Siglent,TEST,0,0\n" {
		t.Fatalf("bare *IDN? with END: err=%d data=%q", errc, data)
	}
	args := putU32(nil, lid)
	args = putU32(args, 5000)
	args = putU32(args, 0)
	args = putU32(args, 0) // no END
	args = putOpaque(args, []byte("*ID"))
	tc.call(t, procDeviceWrite, args)
	tc.write(t, lid, "N?")
	if errc, _, data := tc.read(t, lid, 0x400000); errc != 0 || string(data) != "Siglent,TEST,0,0\n" {
		t.Fatalf("split *IDN?: err=%d data=%q", errc, data)
	}
}

// portmapper answers every call with accept status stat and the bool ok, on a port of
// its own.
// TRLC-LINKS: REQ-DSO-024
func portmapper(t *testing.T, stat, ok uint32) func(int) (net.Conn, error) {
	t.Helper()
	return func(int) (net.Conn, error) {
		c, s := net.Pipe()
		go func() {
			defer func() { _ = s.Close() }()
			msg, err := readRecord(s, maxCall)
			if err != nil {
				return
			}
			r := append([]byte(nil), msg[:4]...) // the xid
			for _, v := range []uint32{1, 0, 0, 0, stat, ok} {
				r = putU32(r, v)
			}
			_ = writeRecord(s, r)
		}()
		return c, nil
	}
}

// The instrument's port is registered when the portmapper says so, not when it answers
// anything; and one that does not answer the dial is asked once, not from 424 ports.
// TRLC-LINKS: REQ-DSO-024
func TestThePortmappersAnswerIsRead(t *testing.T) {
	if err := registerPortmapFrom(portmapper(t, 0, 1), 5555, t.Logf); err != nil {
		t.Errorf("a registration taken: %v", err)
	}
	for _, c := range [][2]uint32{{0, 0}, {1, 1}} {
		if registerPortmapFrom(portmapper(t, c[0], c[1]), 5555, t.Logf) == nil {
			t.Errorf("a registration refused with %v is told as done", c)
		}
	}
	for _, c := range []struct {
		err  error
		most int
	}{{os.ErrDeadlineExceeded, 2}, {syscall.EADDRINUSE, 2 * 424}} {
		n := 0
		if err := registerPortmapFrom(func(int) (net.Conn, error) { n++; return nil, c.err }, 5555, t.Logf); err == nil || n > c.most || c.most > 2 && n < c.most {
			t.Errorf("%v: %d dials, %v", c.err, n, err)
		}
	}
}
