// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"encoding/json"
	"os"
	"testing"
)

// The frame writes a value with a space before its unit, micro as µ and a
// channel as CH1, whatever the shared texts say, and leaves the rest.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-311
func TestShellText(t *testing.T) {
	for _, c := range shellTexts(t) {
		if got := shText(c[0]); got != c[1] {
			t.Errorf("shText(%q) = %q, want %q", c[0], got, c[1])
		}
	}
	if n := testing.AllocsPerRun(50, func() { _ = shText("C1 500us") }); n != 0 {
		t.Errorf("a kept text allocates %v times", n)
	}
	if got := shHeading("NO BUS FOUND"); got != "No bus found" {
		t.Errorf("shHeading = %q", got)
	}
	if got := shHeading("SCOPE: X-Y"); got != "Scope: X-Y" {
		t.Errorf("shHeading = %q", got)
	}
	if got := shHeading("UART AND LINE BUSES"); got != "UART and line buses" {
		t.Errorf("shHeading = %q", got)
	}
}

// shellTexts are the texts and what the screen writes for them. The phone's
// rewriting (webclient/remote_core.js pretty) is held to the same ones.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-220, REQ-DSO-311
func shellTexts(t *testing.T) (texts [][2]string) {
	t.Helper()
	b, err := os.ReadFile("testdata/shell_texts.json")
	if err == nil {
		err = json.Unmarshal(b, &texts)
	}
	if err != nil || len(texts) == 0 {
		t.Fatalf("%d texts: %v", len(texts), err)
	}
	return texts
}
