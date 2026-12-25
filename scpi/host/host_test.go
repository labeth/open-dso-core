package host

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func echo(msg []byte) []byte {
	if m := strings.TrimRight(string(msg), "\r"); strings.HasSuffix(m, "?") {
		return []byte("R:" + m + "\n")
	}
	return nil
}

// Raw sessions get their own replies; telnet greets and keeps one session.
// TRLC-LINKS: REQ-DSO-024
func TestTransports(t *testing.T) {
	s, err := Serve(t.Context(), echo, Config{Raw: "127.0.0.1:0", Telnet: "127.0.0.1:0", Banner: "Welcome to the SCPI instrument 'M X'"}, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	dial := func(a net.Addr) (net.Conn, *bufio.Reader) {
		c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", a.String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		return c, bufio.NewReader(c)
	}
	a, ar := dial(s.Raw)
	b, br := dial(s.Raw)
	_, _ = a.Write([]byte("SET\nA?\n"))
	_, _ = b.Write([]byte("B?\r\n"))
	if l, _ := ar.ReadString('\n'); l != "R:A?\n" {
		t.Fatalf("a: %q", l)
	}
	if l, _ := br.ReadString('\n'); l != "R:B?\n" {
		t.Fatalf("b: %q", l)
	}
	tc, tr := dial(s.Telnet)
	banner := make([]byte, len("Welcome to the SCPI instrument 'M X'\r\n>>"))
	if _, err := readFull(tr, banner); err != nil || string(banner) != "Welcome to the SCPI instrument 'M X'\r\n>>" {
		t.Fatalf("banner %q %v", banner, err)
	}
	_, _ = tc.Write([]byte("T?\n"))
	if l, _ := tr.ReadString('\n'); l != "R:T?\n" {
		t.Fatalf("telnet: %q", l)
	}
	_, tr2 := dial(s.Telnet)
	if _, err := tr2.ReadByte(); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.ReadByte(); err == nil {
		t.Fatal("the first telnet session stayed open")
	}
	s.Close()
}

func readFull(r *bufio.Reader, b []byte) (int, error) {
	n := 0
	for n < len(b) {
		m, err := r.Read(b[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// A raw session that sends an endless line, or whose message makes the
// engine fail, loses its own connection; another session goes on.
// TRLC-LINKS: REQ-DSO-024
func TestABadSessionCostsItself(t *testing.T) {
	exec := func(msg []byte) []byte {
		if string(msg) == "BOOM" {
			panic("boom")
		}
		return echo(msg)
	}
	s, err := Serve(t.Context(), exec, Config{Raw: "127.0.0.1:0"}, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dial := func() net.Conn {
		c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", s.Raw.String())
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(20 * time.Second))
		return c
	}
	good := dial()
	defer func() { _ = good.Close() }()
	gr := bufio.NewReader(good)
	for name, msg := range map[string][]byte{
		"a failing message": []byte("BOOM\n"),
		"an endless line":   bytes.Repeat([]byte("x"), 2*maxLine),
	} {
		bad := dial()
		_, _ = bad.Write(msg) // the server may close before it has taken it all
		var ne net.Error
		if n, err := io.Copy(io.Discard, bad); n != 0 || errors.As(err, &ne) && ne.Timeout() {
			t.Errorf("%s: %d bytes and %v, want the connection closed", name, n, err)
		}
		_ = bad.Close()
		_, _ = good.Write([]byte("A?\n"))
		if l, _ := gr.ReadString('\n'); l != "R:A?\n" {
			t.Errorf("after %s the other session reads %q", name, l)
		}
	}
	// a line longer than the reader's buffer is one message
	long := strings.Repeat("y", 200<<10) + "?"
	_, _ = good.Write([]byte(long + "\n"))
	if l, _ := gr.ReadString('\n'); l != "R:"+long+"\n" {
		t.Errorf("a long line: %d bytes back", len(l))
	}
}
