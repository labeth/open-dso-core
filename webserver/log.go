// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package webserver

import (
	"io"
	"net/http"
	"os"
	"strconv"
)

// logOut is the file this process logs to, opened anew for each reader.
const logOut = "/proc/self/fd/2"

const (
	logTail = 64 << 10 // of a log asked for without a size
	logMost = 16 << 20
)

// hLog is /debug/log: the last ?tail= bytes of the log the scope's program
// writes, a piece at a time. The agent that starts it reads such a file whole
// to answer, which a scope short of memory has no room for.
// TRLC-LINKS: REQ-DSO-161
func hLog(w http.ResponseWriter, r *http.Request) { serveLog(w, r, logOut) }

// serveLog is hLog of the file at path.
// TRLC-LINKS: REQ-DSO-161
func serveLog(w http.ResponseWriter, r *http.Request, path string) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() { // a terminal or a pipe: opening one may wait
		http.Error(w, "the scope's program does not log to a file", http.StatusNotFound)
		return
	}
	f, err := os.Open(path) //nolint:gosec // G304: this process's own log
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer func() { _ = f.Close() }()
	n := int64(logTail)
	if v, err := strconv.ParseInt(r.URL.Query().Get("tail"), 10, 64); err == nil && v > 0 {
		n = min(v, logMost)
	}
	from := max(0, st.Size()-n)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Log-Size", strconv.FormatInt(st.Size(), 10))
	bp, _ := longPieces.Get().(*[]byte)
	defer longPieces.Put(bp)
	for b := (*bp)[:longPiece]; from < st.Size(); {
		k, err := f.ReadAt(b[:min(longPiece, st.Size()-from)], from)
		if k > 0 && !writeWithin(w, b[:k], longPieceTime) {
			return
		}
		if from += int64(k); err != nil && err != io.EOF || k == 0 { // shortened meanwhile
			return
		}
	}
}
