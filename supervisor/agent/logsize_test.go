// ENGMODEL-OWNER-UNIT: FU-DSO-SUPERVISOR-AGENT

package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A log of many megabytes read through a command or the logs RPC is answered
// with its end, and costs the agent less memory than the log is long, all copies together.
// TRLC-LINKS: REQ-DSO-115
func TestALongLogIsAnsweredShort(t *testing.T) {
	a := testAgent(t)
	path := filepath.Join(t.TempDir(), "long.log")
	const size = 10 << 20
	line := []byte("0123456789 a line of the log\n")
	long := append(bytes.Repeat(line, size/len(line)), "the last line\n"...)
	if err := os.WriteFile(path, long, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, req, field string }{
		{"sh", fmt.Sprintf(`{"cmd":"sh","args":{"script":"cat %s"}}`, path), "output"},
		{"exec", fmt.Sprintf(`{"cmd":"exec","args":{"argv":["cat","%s"]}}`, path), "output"},
		{"logs", fmt.Sprintf(`{"cmd":"logs","args":{"file":"%s","tail":%d}}`, path, size), "text"},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		raw := a.DispatchJSON([]byte(c.req))
		runtime.ReadMemStats(&after)
		if got := after.TotalAlloc - before.TotalAlloc; got > size {
			t.Errorf("%s: %d bytes allocated for a log of %d", c.name, got, len(long))
		}
		var resp struct {
			OK   bool
			Data map[string]any
		}
		if err := json.Unmarshal(raw, &resp); err != nil || !resp.OK {
			t.Fatalf("%s: %v %.200s", c.name, err, raw)
		}
		text, _ := resp.Data[c.field].(string)
		if len(text) > maxOutput+200 || !strings.HasSuffix(text, "the last line\n") {
			t.Errorf("%s: %d bytes, ending %q", c.name, len(text), text[max(len(text)-20, 0):])
		}
		if c.name != "logs" && !strings.HasPrefix(text, "[the first ") {
			t.Errorf("%s does not say that it is cut: %.60q", c.name, text)
		}
	}
}

// Output that comes in writes of every size is kept to its last bytes.
// TRLC-LINKS: REQ-DSO-115
func TestTheTailOfOutputIsKept(t *testing.T) {
	var all []byte
	var b tailBuffer
	for i := range 3000 {
		p := bytes.Repeat([]byte{byte('a' + i%26)}, 1+i*7%1000)
		all = append(all, p...)
		if n, err := b.Write(p); n != len(p) || err != nil {
			t.Fatal(n, err)
		}
		if cap(b.buf) > 4*maxOutput {
			t.Fatalf("%d bytes kept", cap(b.buf))
		}
	}
	if got := b.Bytes(); !bytes.HasSuffix(got, all[len(all)-maxOutput:]) || b.cut != int64(len(all)-maxOutput) {
		t.Errorf("%d bytes, %d cut of %d", len(got), b.cut, len(all))
	}
	var short tailBuffer
	_, _ = short.Write([]byte("ok\n"))
	if string(short.Bytes()) != "ok\n" {
		t.Errorf("%q", short.Bytes())
	}
}

// The log is shortened under the app that has it open, which appends on.
// TRLC-LINKS: REQ-DSO-115
func TestTheLogStaysShortWhileTheAppWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.log")
	app, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Close() }()
	old := bytes.Repeat([]byte("old\n"), logMost/4)
	_, _ = app.Write(old)
	size := func() int64 { fi, _ := os.Stat(path); return fi.Size() }
	if err := shortenLog(app, path); err != nil || size() != logMost {
		t.Fatalf("at its most: %v, %d bytes", err, size())
	}
	_, _ = app.WriteString("over\n")
	if err := shortenLog(os.Stderr, path); err != nil || size() == 0 {
		t.Fatalf("somebody else's log: %v, %d bytes", err, size())
	}
	if err := shortenLog(app, path); err != nil {
		t.Fatal(err)
	}
	_, _ = app.WriteString("new\n")
	now, _ := os.ReadFile(path)
	kept, _ := os.ReadFile(path + ".1")
	if string(now) != "new\n" || !bytes.Equal(kept, append(old, "over\n"...)) {
		t.Errorf("log %q, %d bytes kept beside it", now, len(kept))
	}
}

// A log whose copy cannot be written, as on a full stick, is emptied all the
// same: that is what makes room.
// TRLC-LINKS: REQ-DSO-115
func TestALogThatCannotBeKeptIsEmptied(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.log")
	if err := os.Mkdir(path+".1", 0o750); err != nil {
		t.Fatal(err)
	}
	log, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = log.Close() }()
	_, _ = log.Write(make([]byte, logMost+1))
	if err := shortenLog(log, path); err == nil {
		t.Error("the lost copy is not reported")
	}
	if fi, err := os.Stat(path); err != nil || fi.Size() != 0 {
		t.Errorf("%v, %v", fi, err)
	}
}
