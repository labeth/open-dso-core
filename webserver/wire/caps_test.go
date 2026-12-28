// ENGMODEL-OWNER-UNIT: FU-DSO-WEBSERVER

package wire

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// TestCapsVerticalChainJSON checks the wire shape of Vertical.Chain and
// Vertical.ChainF3Hz: omitted when empty/zero, exact JSON field names when set.
// TRLC-LINKS: REQ-DSO-164
func TestCapsVerticalChainJSON(t *testing.T) {
	empty := CapsVertical{Vdivs: []float64{1}, Probes: []float64{1}, Couplings: []string{"DC"}}
	rawEmpty, err := json.Marshal(empty)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(rawEmpty); strings.Contains(s, "chain") {
		t.Fatalf("empty vertical unexpectedly contains chain fields: %s", s)
	}

	want := CapsVertical{
		Vdivs:     []float64{1},
		Probes:    []float64{1, 10},
		Couplings: []string{"DC"},
		ChainF3Hz: 72.8e6,
		Chain: []ChainResponse{
			{Ch: 1, Probe: 10, DfHz: 4e6, H: []float64{1, 0.98, 0.71}, F3Hz: 72.8e6},
			{Ch: 2, Probe: 10, DfHz: 4e6, H: []float64{1, 0.99, 0.80}, F3Hz: 85e6},
		},
	}
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m["chain_f3_hz"] != 72.8e6 {
		t.Fatalf("chain_f3_hz = %v, want 72.8e6", m["chain_f3_hz"])
	}
	chainRaw, ok := m["chain"].([]any)
	if !ok || len(chainRaw) != 2 {
		t.Fatalf("chain = %v, want 2 entries", m["chain"])
	}
	first, ok := chainRaw[0].(map[string]any)
	if !ok {
		t.Fatalf("chain[0] = %T", chainRaw[0])
	}
	for _, key := range []string{"ch", "probe", "df_hz", "h", "f3_hz"} {
		if _, exists := first[key]; !exists {
			t.Errorf("chain[0] missing key %q: %v", key, first)
		}
	}

	var got CapsVertical
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.ChainF3Hz != want.ChainF3Hz || len(got.Chain) != len(want.Chain) {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", got, want)
	}
	for i := range want.Chain {
		a, b := got.Chain[i], want.Chain[i]
		if a.Ch != b.Ch || a.Probe != b.Probe || a.DfHz != b.DfHz || a.F3Hz != b.F3Hz || !slices.Equal(a.H, b.H) {
			t.Errorf("chain[%d] = %+v, want %+v", i, a, b)
		}
	}
}
