// ENGMODEL-OWNER-UNIT: FU-DSO-SCOPEAPP

package scopeapp

import (
	"testing"

	"github.com/labeth/open-dso-core/hal"
	"github.com/labeth/open-dso-core/hal/halfake"
	"github.com/labeth/open-dso-core/uimodel/panel"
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

// The page gets the touch layout's drawers when the scope's screen is touch
// first, and what the application says of its board reaches the layout.
// TRLC-LINKS: REQ-DSO-418
func TestTouchDrawersOfATouchScreen(t *testing.T) {
	b := halfake.New(halfake.Config{Channels: 4})
	env, stop := run(t, b)
	defer stop()
	for _, x := range []struct {
		name  string
		board hal.Board
		want  bool
	}{
		{"touch first", touchBoard{b, nil}, true},
		{"touch and F-keys", touchBoard{b, []string{"F1"}}, false},
		{"no touch", b, false},
	} {
		for _, told := range []bool{false, true} {
			e, asked := *env, false
			e.Board = x.board
			o := Options{}
			if told {
				o.Touch = func(*Env) panel.HDOptions { asked = true; return panel.HDOptions{} }
			}
			if err := buildUI(&e, o); err != nil {
				t.Fatal(err)
			}
			sc, err := buildWeb(&e, o)
			if err != nil {
				t.Fatal(err)
			}
			src, ok := sc.(webserver.DrawersSource)
			if got := ok && src.TouchDrawers() != nil; got != x.want || asked != (told && x.want) {
				t.Errorf("%s: drawers %v, the board's facts asked for %v", x.name, got, asked)
			}
		}
	}
}
