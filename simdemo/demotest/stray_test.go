package demotest

import "testing"

// TRLC-LINKS: REQ-DSO-298, REQ-DSO-018
func TestStrayPackets(t *testing.T) {
	if s := strayPackets([]any{"f805 (cut)", "48692055aa0ff00a (cut)"}); len(s) != 1 {
		t.Errorf("bytes never sent pass: %v", s)
	}
	if s := strayPackets([]any{"f00a (cut)", "48692055aa0ff00a"}); len(s) != 0 {
		t.Errorf("the message's end is stray: %v", s)
	}
}
