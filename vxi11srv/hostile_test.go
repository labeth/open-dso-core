// ENGMODEL-OWNER-UNIT: FU-DSO-VXI11SRV

package vxi11srv

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A read request for "as much as you have" (any size up to 0xFFFFFFFF) is
// answered with what is pending. On a 32-bit scope the size does not fit an
// int; run with GOARCH=386 to see that case on a PC.
// TRLC-LINKS: REQ-DSO-024
func TestReadRequestSizeAnyValue(t *testing.T) {
	_, port := startTest(t)
	tc := dial(t, port)
	_, lid := tc.createLink(t)
	for _, size := range []uint32{0x7FFFFFFF, 0x80000000, 0xFFFFFFFE, 0xFFFFFFFF} {
		tc.write(t, lid, "*IDN?\n")
		errc, reason, data := tc.read(t, lid, size)
		if errc != errOK || reason != reasonEND || string(data) != "Siglent,TEST,0,0\n" {
			t.Errorf("requestSize %#x: err=%d reason=%d data=%q", size, errc, reason, data)
		}
	}
}

// A fragment length that would overflow the total on a 32-bit scope is
// refused as too large, whatever came before it.
// TRLC-LINKS: REQ-DSO-024
func TestReadRecordRefusesHugeSecondFragment(t *testing.T) {
	for _, n := range []byte{0x7F, 0x00} {
		in := []byte{0, 0, 0, 4, 1, 2, 3, 4, n, 0xFF, 0xFF, 0xFF}
		if msg, err := readRecord(bytes.NewReader(in), maxRecord); err == nil {
			t.Errorf("fragment length %#x...: took %d bytes, want an error", n, len(msg))
		}
	}
}

// Whatever a host sends, it loses at most its own connection: after each
// malformed message a new connection gets its link and its answer.
// TRLC-LINKS: REQ-DSO-024
func TestMalformedMessagesCostOneConnection(t *testing.T) {
	_, port := startTest(t)
	words := func(v ...uint32) []byte {
		var b []byte
		for _, w := range v {
			b = putU32(b, w)
		}
		return b
	}
	const last = 0x80000000
	record := func(b []byte) []byte { return append(words(last|uint32(len(b))), b...) }
	header := func(proc uint32) []byte { return words(1, 0, 2, progCore, 1, proc, 0, 0, 0, 0) }
	hostile := []uint32{0x7FFFFFFC, 0x7FFFFFFF, last, 0xFFFFFFFC, 0xFFFFFFFF}

	cases := map[string][]byte{
		"empty record":               words(last),
		"empty fragments":            append(words(0, 0, 0, 0), record(nil)...),
		"half a header":              record(words(1, 0, 2)),
		"cut record mark":            {0x80, 0},
		"record cut short":           append(words(last|100), 1, 2, 3),
		"larger than any call":       words(last | (maxCall + 1)),
		"largest length":             words(0xFFFFFFFF),
		"fragments past the limit":   append(append(words(maxCall), make([]byte, maxCall)...), words(last|1)...),
		"overflow after a fragment":  words(4, 0, 0x7FFFFFFF),
		"a reply, not a call":        record(words(1, 1, 0, 0, 0, 0, 0, 0, 0, 0)),
		"unknown program":            record(words(1, 0, 2, 99, 1, 10, 0, 0, 0, 0)),
		"unknown procedure":          record(header(0xFFFFFFFF)),
		"read without arguments":     record(header(procDeviceRead)),
		"write without arguments":    record(header(procDeviceWrite)),
		"destroy without arguments":  record(header(procDestroyLink)),
		"not RPC at all":             []byte("GET / HTTP/1.1\r\nHost: scope\r\n\r\n"),
		"read of an unknown link":    record(append(header(procDeviceRead), words(0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF, 0, 0, 0)...)),
		"create_link, no name":       record(append(header(procCreateLink), words(1, 0, 0)...)),
		"destroy of an unknown link": record(append(header(procDestroyLink), words(0xFFFFFFFF)...)),
	}
	for _, n := range hostile {
		name := " " + string(binary.BigEndian.AppendUint32(nil, n))
		cases["credentials of length"+name] = record(words(1, 0, 2, progCore, 1, 10, 0, n))
		cases["verifier of length"+name] = record(words(1, 0, 2, progCore, 1, 10, 0, 0, 0, n))
		cases["device name of length"+name] = record(append(header(procCreateLink), words(1, 0, 0, n)...))
		cases["written data of length"+name] = record(append(header(procDeviceWrite), words(2, 0, 0, 8, n)...))
	}
	for name, msg := range cases {
		bad := dial(t, port)
		if _, err := bad.c.Write(msg); err != nil {
			t.Fatalf("%q: %v", name, err)
		}
		tcp, ok := bad.c.(*net.TCPConn)
		if !ok {
			t.Fatalf("%q: a connection of %T", name, bad.c)
		}
		if err := tcp.CloseWrite(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Logf("%q: %v", name, err) // the server may have closed it
		}
		_ = bad.c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, err := io.Copy(io.Discard, bad.c); errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("%q: the server kept the connection", name)
		}

		good := dial(t, port)
		errc, lid := good.createLink(t)
		for deadline := time.Now().Add(2 * time.Second); errc == errLocked && time.Now().Before(deadline); {
			time.Sleep(5 * time.Millisecond) // the bad connection's link is on its way out
			errc, lid = good.createLink(t)
		}
		if errc != errOK {
			t.Fatalf("%q: the next client's create_link: err=%d", name, errc)
		}
		good.write(t, lid, "*IDN?\n")
		if _, _, data := good.read(t, lid, 1024); string(data) != "Siglent,TEST,0,0\n" {
			t.Fatalf("%q: the next client read %q", name, data)
		}
		_ = good.c.Close()
	}
}

// A fault while a message runs ends that client's connection and frees its
// link; the server goes on.
// TRLC-LINKS: REQ-DSO-024
func TestAPanicCostsOneConnection(t *testing.T) {
	h := func(line []byte) []byte {
		if string(line) == "BOOM\n" {
			panic("boom")
		}
		return []byte("OK\n")
	}
	s, port, err := Start(h, false, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	bad := dial(t, port)
	_, lid := bad.createLink(t)
	args := putOpaque(putU32(putU32(putU32(putU32(nil, lid), 0), 0), flagEND), []byte("BOOM"))
	call := append(putU32(putU32(putU32(putU32(putU32(putU32(nil, 1), 0), 2), progCore), 1), procDeviceWrite), make([]byte, 16)...)
	if err := writeRecord(bad.c, append(call, args...)); err != nil {
		t.Fatal(err)
	}
	_ = bad.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := bad.c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("the failed session's connection: %v, want it closed", err)
	}
	good := dial(t, port)
	errc, lid := good.createLink(t)
	if errc != errOK {
		t.Fatalf("create_link after the fault: err=%d", errc)
	}
	good.write(t, lid, "X?")
	if _, _, data := good.read(t, lid, 100); string(data) != "OK\n" {
		t.Fatalf("after the fault: %q", data)
	}
}

// No more than the limit of connections is served; closing one makes room.
// TRLC-LINKS: REQ-DSO-024
func TestConnectionsAreCapped(t *testing.T) {
	_, port := startTest(t)
	var open []*testClient
	for range maxConns {
		tc := dial(t, port)
		tc.createLink(t) // answered, so the connection is served
		open = append(open, tc)
	}
	refused := func() bool {
		tc := dial(t, port)
		_ = tc.c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		_, err := tc.c.Read(make([]byte, 1))
		_ = tc.c.Close()
		return !errors.Is(err, os.ErrDeadlineExceeded)
	}
	if !refused() {
		t.Fatalf("connection %d was taken", maxConns+1)
	}
	_ = open[0].c.Close()
	for deadline := time.Now().Add(5 * time.Second); refused(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a closed connection left no room")
		}
	}
}

// flakyListener fails once before it is closed.
type flakyListener struct {
	net.Listener
	calls atomic.Int32
}

// TRLC-LINKS: REQ-DSO-024
func (l *flakyListener) Accept() (net.Conn, error) {
	if l.calls.Add(1) == 1 {
		return nil, errors.New("too many open files")
	}
	return l.Listener.Accept()
}

// A failed accept does not end the service.
// TRLC-LINKS: REQ-DSO-024
func TestAcceptGoesOnAfterAnError(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go ServeConns(&flakyListener{Listener: ln}, "test", 1, t.Logf, func(net.Conn) { close(served) })
	c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(); _ = ln.Close() }()
	select {
	case <-served:
	case <-time.After(10 * time.Second):
		t.Fatal("no connection was served after the failed accept")
	}
}

// deadlineConn notes the read deadlines set on it.
type deadlineConn struct {
	net.Conn
	in  io.Reader
	set []time.Time
}

func (c *deadlineConn) Read(b []byte) (int, error) { return c.in.Read(b) }
func (c *deadlineConn) SetReadDeadline(t time.Time) error {
	c.set = append(c.set, t)
	return nil
}

// A message that has begun must end in time. Between messages the client
// with the link may idle for ever, one without it may not.
// TRLC-LINKS: REQ-DSO-024
func TestReadDeadlines(t *testing.T) {
	for _, linked := range []bool{false, true} {
		dc := &deadlineConn{in: bytes.NewReader(putU32(nil, 0x80000000))}
		cn := &conn{c: dc, srv: &Server{}}
		if linked {
			cn.srv.linkOwner = cn
		}
		if _, err := cn.next(bufio.NewReader(dc)); err != nil {
			t.Fatal(err)
		}
		if len(dc.set) != 2 || dc.set[0].IsZero() != linked || dc.set[1].IsZero() {
			t.Errorf("linked %v: read deadlines %v", linked, dc.set)
		}
	}
}

// An answer nobody read is dropped when the next message comes, so the next
// read is that message's own; the lines of one message keep all theirs.
// TRLC-LINKS: REQ-DSO-024
func TestUnreadAnswersAreDropped(t *testing.T) {
	_, port := startTest(t)
	tc := dial(t, port)
	_, lid := tc.createLink(t)
	tc.write(t, lid, "BIG?\n")
	tc.write(t, lid, "*IDN?\n")
	if _, reason, data := tc.read(t, lid, 4096); string(data) != "Siglent,TEST,0,0\n" || reason != reasonEND {
		t.Errorf("after an unread answer: reason=%d data=%.40q", reason, data)
	}
	tc.write(t, lid, "*IDN?")
	tc.write(t, lid, "\n") // the line end on its own is no new message
	if _, _, data := tc.read(t, lid, 4096); string(data) != "Siglent,TEST,0,0\n" {
		t.Errorf("a line end sent apart: %q", data)
	}
	tc.write(t, lid, "*IDN?\n*IDN?\n")
	if _, _, data := tc.read(t, lid, 4096); string(data) != strings.Repeat("Siglent,TEST,0,0\n", 2) {
		t.Errorf("two lines of one message: %q", data)
	}
}

// One write full of queries does not collect answers without end.
// TRLC-LINKS: REQ-DSO-024
func TestAnswersOfOneMessageAreBounded(t *testing.T) {
	calls := 0
	s := &Server{nextLID: 1, h: func([]byte) []byte { calls++; return make([]byte, 1<<20) }}
	cn := &conn{srv: s, lid: 7}
	s.linkOwner = cn
	args := putOpaque(putU32(putU32(putU32(putU32(nil, 7), 0), 0), flagEND), bytes.Repeat([]byte("Q?\n"), 1000))
	r := cn.dispatch(procDeviceWrite, &xdr{b: args})
	if binary.BigEndian.Uint32(r) != errIO || len(cn.pending) != 0 || calls > 20 {
		t.Errorf("err=%d, %d queries run, %d bytes kept", binary.BigEndian.Uint32(r), calls, len(cn.pending))
	}
}

// Lines ended by END, one a write, are bounded as those ended by a newline are.
// TRLC-LINKS: REQ-DSO-024
func TestAnswersBeforeTheLastLineAreBounded(t *testing.T) {
	calls := 0
	s := &Server{nextLID: 1, h: func([]byte) []byte { calls++; return make([]byte, maxPending+1) }}
	cn := &conn{srv: s, lid: 7}
	s.linkOwner = cn
	args := putOpaque(putU32(putU32(putU32(putU32(nil, 7), 0), 0), flagEND), []byte("Q?\nQ?")) //nolint:dupword // queries in a row
	r := cn.dispatch(procDeviceWrite, &xdr{b: args})
	if binary.BigEndian.Uint32(r) != errIO || len(cn.pending) != 0 || calls != 1 {
		t.Errorf("err=%d, %d queries run, %d bytes kept", binary.BigEndian.Uint32(r), calls, len(cn.pending))
	}
}
