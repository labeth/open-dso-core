// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

// The end of a long log is served as it is, without the log in memory; a log
// that is no file is refused.
// TRLC-LINKS: REQ-DSO-161
func TestTheLogsEndIsServed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	var log []byte
	for i := 0; len(log) < 6<<20; i++ {
		log = append(strconv.AppendInt(log, int64(i), 10), " a line of the log\n"...)
	}
	if err := os.WriteFile(path, log, 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveLog(w, r, path) }))
	defer srv.Close()
	get := func(q string) []byte {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+q, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for q, n := range map[string]int{"": logTail, "?tail=100": 100, "?tail=200000": 200000, "?tail=99999999": len(log), "?tail=x": logTail} {
		if b := get(q); !bytes.Equal(b, log[len(log)-n:]) {
			t.Errorf("%q: %d bytes, want the last %d", q, len(b), n)
		}
	}
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/?tail=99999999", nil)
	serveLog(discard{}, r, path)
	runtime.ReadMemStats(&b)
	if got := b.TotalAlloc - a.TotalAlloc; got > 1<<20 {
		t.Errorf("a log of %d bytes takes %d", len(log), got)
	}
	rec := httptest.NewRecorder()
	serveLog(rec, r, os.DevNull)
	if rec.Code != http.StatusNotFound {
		t.Errorf("no file: %d", rec.Code)
	}
}

// discard is a reply nobody reads.
type discard struct{}

func (discard) Header() http.Header         { return http.Header{} }
func (discard) Write(b []byte) (int, error) { return len(b), nil }
func (discard) WriteHeader(int)             {}
