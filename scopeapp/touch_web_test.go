// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/webserver"
)

// touchBoard is a fake board with a touch screen, and F-keys when keys names
// them.
type touchBoard struct {
	*halfake.Board
	keys []string
}

// TRLC-LINKS: REQ-DSO-418
func (b touchBoard) Profile() hal.Profile {
	p := b.Board.Profile()
	p.Display.Touch, p.Inputs.Keys = true, b.keys
	return p
}

// The page gets the touch layout's drawers only when the scope's application
// asks for them and its screen is touch first.
// TRLC-LINKS: REQ-DSO-418
func TestTouchDrawersAreAskedFor(t *testing.T) {
	b := halfake.New(halfake.Config{Channels: 4})
	env, stop := run(t, b)
	defer stop()
	for _, x := range []struct {
		name  string
		board hal.Board
		on    bool
		want  bool
	}{
		{"touch first, asked for", touchBoard{b, nil}, true, true},
		{"touch first, not asked for", touchBoard{b, nil}, false, false},
		{"touch and F-keys", touchBoard{b, []string{"F1"}}, true, false},
		{"no touch", b, true, false},
	} {
		e := *env
		e.Board = x.board
		sc, err := buildWeb(&e, Options{TouchDrawers: x.on})
		if err != nil {
			t.Fatal(err)
		}
		src, ok := sc.(webserver.DrawersSource)
		if got := ok && src.TouchDrawers() != nil; got != x.want {
			t.Errorf("%s: drawers %v", x.name, got)
		}
	}
}
