// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

// MatchView is the serial trigger's match editor (a full-screen keyboard),
// mirrored from panel.MatchEditorView.
type MatchView struct {
	Open     bool
	Set      string
	Keys     [][]string
	Row, Col int
	Toks     []string
	Cur      int
	Typing   bool
	Proto    string
	Msg      string
}

// hexPair parses a two-digit hex byte (either case), as ParseUint(t, 16, 8)
// on a two-character token.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func hexPair(t string) (byte, bool) {
	if len(t) != 2 {
		return 0, false
	}
	hi, ok1 := hexNibble(t[0])
	lo, ok2 := hexNibble(t[1])
	return hi<<4 | lo, ok1 && ok2
}

// TRLC-LINKS: REQ-DSO-021, REQ-DSO-214
func hexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
