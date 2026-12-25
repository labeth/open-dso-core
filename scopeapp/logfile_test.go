// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The line that says why the program ends is kept though the disk took none for
// long, and those before it were dropped.
// TRLC-LINKS: REQ-DSO-295
func TestTheLastLineIsKept(t *testing.T) {
	var out bytes.Buffer
	l := newLog(&out, 0)
	for range 2 * logRoom / 100 {
		l.Printf("%0100d", 7)
	}
	l.Printf("dropped")
	l.Must("FATAL: why")
	for l.write() {
	}
	if s := out.String(); strings.Contains(s, "\ndropped") || !strings.Contains(s, "\nFATAL: why\n") {
		t.Errorf("%d bytes, ending %q", len(s), s[max(0, len(s)-200):])
	}
}

// A log that is appended to starts anew at its limit, the one before beside it
// and none before that: whatever is logged, and however long it was, the disk
// holds two of them. A file written at an offset is left alone.
// TRLC-LINKS: REQ-DSO-295
func TestTheLogStaysShort(t *testing.T) {
	const most = 100 << 10
	path := filepath.Join(t.TempDir(), "agent.log")
	if err := os.WriteFile(path, bytes.Repeat([]byte("old\n"), most), 0o600); err != nil { // four times too long
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	l := NewLog(f, most)
	size := func(p string) int64 {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return fi.Size()
	}
	for i := range 20_000 {
		l.Printf("line %d of the log", i)
		if i%500 == 0 {
			l.Flush(20 * time.Second)
			if a, b := size(path), size(path+".1"); a > most || b > 2*most {
				t.Fatalf("after line %d: %d and %d bytes", i, a, b)
			}
		}
	}
	l.Flush(20 * time.Second)
	l.Printf("the last line") // the one before may have been the last of its file
	l.Flush(20 * time.Second)
	now, _ := os.ReadFile(path)
	if !strings.HasSuffix(string(now), "the last line\n") || bytes.IndexByte(now, 0) >= 0 {
		t.Errorf("the log ends %.60q", now[max(0, len(now)-60):])
	}
	g, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = g.Close() }()
	if p := appended(g); p != "" {
		t.Errorf("a file not appended to may be shortened: %q", p)
	}
}

// stuck is a disk that takes a write only when let.
type stuck struct {
	let chan struct{}
	got bytes.Buffer
}

func (s *stuck) Write(b []byte) (int, error) {
	<-s.let
	return s.got.Write(b)
}

// A disk that stands still holds nobody up: the lines wait in a bounded room,
// those beyond it are dropped, and how many is said.
// TRLC-LINKS: REQ-DSO-295
func TestASlowDiskHoldsNobodyUp(t *testing.T) {
	d := &stuck{let: make(chan struct{})}
	l := newLog(d, 0)
	go l.run()
	line := strings.Repeat("x", 100)
	for range 5000 { // half a megabyte
		l.Printf("%s", line)
	}
	l.mu.Lock()
	room := len(l.wait)
	l.mu.Unlock()
	if room > logRoom+len(line)+1 {
		t.Errorf("%d bytes wait", room)
	}
	close(d.let)
	l.Flush(20 * time.Second)
	if !strings.Contains(d.got.String(), "lines dropped here") {
		t.Error("the dropped lines are not told")
	}
}
