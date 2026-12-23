// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package uimodel

import "testing"

// A match is named alike wherever it is: without the frame's start, and
// "any byte" where every one will do.
// TRLC-LINKS: REQ-DSO-214
func TestAppendMatch(t *testing.T) {
	for m, want := range map[string]string{
		"": AnyByte, "??": AnyByte, "SOF ??": AnyByte, "SOF": AnyByte, "SOF 55 AA": "55 AA", "A? ERR": "A? error", "CMD": "command",
	} {
		if got := string(AppendMatch([]byte("x "), m)); got != "x "+want {
			t.Errorf("%q: %q, want %q", m, got, want)
		}
	}
}
