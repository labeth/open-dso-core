// ENGMODEL-OWNER-UNIT: FU-DSO-DECODE

package decode

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/testenv"
)

// jsVecs collects records decoded here for the browser's decoders to decode
// too (webclient/decparity_check.mjs): the same record must read the same.
type jsVecs struct{ vecs []map[string]any }

// add notes a record (c2 nil: a one-line bus), the settings under the
// browser's names, and what the decoder here made of it, which it returns.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func (j *jsVecs) add(c1, c2 []uint8, colT float64, cfg map[string]any, r Result) Result {
	ints := func(c []uint8) []int {
		out := make([]int, len(c))
		for i, v := range c {
			out[i] = int(v)
		}
		return out
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	b := append([]int{}, r.Bytes...)
	v := map[string]any{"proto": r.Proto, "codes": ints(c1), "colT": colT, "cfg": cfg, "ok": r.OK, "bytes": b, "text": r.Text}
	if c2 != nil {
		v["codes2"] = ints(c2)
	}
	j.vecs = append(j.vecs, v)
	return r
}

// check decodes the records with the browser's decoders and fails t where
// one reads otherwise. Without node it checks nothing.
// TRLC-LINKS: REQ-DSO-018, REQ-DSO-073
func (j *jsVecs) check(t *testing.T) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		testenv.NeedNode(t)
		return
	}
	blob, err := json.Marshal(j.vecs)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "vecs.json")
	if err := os.WriteFile(f, blob, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), node, filepath.Join(testenv.WebDir(t), "decparity_check.mjs"), f).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ALL PARITY OK") {
		t.Errorf("the browser's decoder reads a record otherwise: %v\n%s", err, out)
	}
}
