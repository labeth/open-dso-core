// ENGMODEL-OWNER-UNIT: FU-DSO-WEBCLIENT

package webclient

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/labeth/open-dso-core/testenv"
)

// TestNodeJS runs every *.test.cjs of the page: one added is run without a
// wrapper of its own.
// TRLC-LINKS: REQ-DSO-179, REQ-DSO-204
func TestNodeJS(t *testing.T) {
	testenv.NeedNode(t)
	files, err := filepath.Glob("*.test.cjs")
	if err != nil || len(files) < 40 {
		t.Fatalf("%d node tests found: %v", len(files), err)
	}
	for _, f := range files {
		t.Run(f, func(t *testing.T) {
			t.Parallel()
			if out, err := exec.CommandContext(t.Context(), "node", f).CombinedOutput(); err != nil {
				t.Fatalf("%s: %v\n%s", f, err, out)
			}
		})
	}
}
