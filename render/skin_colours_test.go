// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/sample"
	"github.com/labeth/open-dso-core/uimodel/wsview"
)

// Every colour of the package follows the skin: tok is called only by the
// functions setSkin calls, which set every package-level Color, and no
// package-level value is made from a palette colour once, at start.
// TRLC-LINKS: REQ-DSO-322
func TestEveryColourFollowsTheSkin(t *testing.T) {
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	funcs := map[string]*ast.FuncDecl{}
	var vars []*ast.ValueSpec
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					funcs[d.Name.Name] = d
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if v, ok := s.(*ast.ValueSpec); ok && d.Tok == token.VAR {
						vars = append(vars, v)
					}
				}
			}
		}
	}
	calls := func(n ast.Node) map[string]bool {
		out := map[string]bool{}
		ast.Inspect(n, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok {
					out[id.Name] = true
				}
			}
			return true
		})
		return out
	}
	// what setSkin reaches, but for the canvas helpers those share
	reached := map[string]bool{"setSkin": true}
	for todo := []string{"setSkin"}; len(todo) > 0; {
		fn := funcs[todo[0]]
		todo = todo[1:]
		if fn == nil {
			continue
		}
		for c := range calls(fn) {
			if !reached[c] {
				reached[c] = true
				todo = append(todo, c)
			}
		}
	}
	set := map[string]bool{} // the variables those functions assign
	for name := range reached {
		if funcs[name] == nil {
			continue
		}
		ast.Inspect(funcs[name], func(n ast.Node) bool {
			a, ok := n.(*ast.AssignStmt)
			if !ok || a.Tok != token.ASSIGN {
				return true
			}
			for _, l := range a.Lhs {
				if ix, ok := l.(*ast.IndexExpr); ok {
					l = ix.X
				}
				if id, ok := l.(*ast.Ident); ok {
					set[id.Name] = true
				}
			}
			return true
		})
	}
	for name, fn := range funcs {
		if name != "tok" && calls(fn)["tok"] && !reached[name] {
			t.Errorf("%s calls tok, but setSkin does not call it: its colour stays when the skin changes", name)
		}
	}
	isColor := func(e ast.Expr) bool {
		if a, ok := e.(*ast.ArrayType); ok {
			e = a.Elt
		}
		id, ok := e.(*ast.Ident)
		return ok && id.Name == "Color"
	}
	n := 0
	for _, v := range vars {
		if v.Type != nil && isColor(v.Type) {
			for _, id := range v.Names {
				if n++; !set[id.Name] {
					t.Errorf("%s is a colour no function of setSkin sets", id.Name)
				}
			}
		}
		for _, val := range v.Values {
			ast.Inspect(val, func(x ast.Node) bool {
				if id, ok := x.(*ast.Ident); ok && (id.Name == "tok" || id.Name == "chanColor" || set[id.Name]) {
					t.Errorf("%s is made from %s once, at start: set it in a function of setSkin", v.Names[0].Name, id.Name)
				}
				return true
			})
		}
	}
	if n < 70 {
		t.Fatalf("found only %d colours", n)
	}
}

// inSkin runs do in skin n, then puts Night back.
// TRLC-LINKS: REQ-DSO-322
func inSkin(n int, do func()) {
	useSkin(&wsview.Layout{Skin: n})
	defer func() {
		skin.RUnlock()
		useSkin(&wsview.Layout{})
		skin.RUnlock()
	}()
	do()
}

// A trace fades toward the plot's ground in a light skin too, is drawn as it
// is while fresh and leaves nothing behind.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func TestPersistenceFadesToTheGround(t *testing.T) {
	for i, sk := range design.Skins {
		inSkin(i, func() {
			for _, mk := range []func() Layer{
				func() Layer { return NewImage565(m800) },
				func() Layer { return NewImage32(m800, 0) },
			} {
				sf, layer := mk(), mk()
				f := &sample.Frame{WinPoints: 100, SampleS: 1e-6, Traces: []sample.Trace{{Codes8: slices.Repeat([]uint8{128}, 200), Valid: 200}}}
				hud := HUD{Persist: true, TdivS: 1e-5}
				hud.Ch[0].Show, hud.Ch[0].VdivV = true, 1
				sf.Fill(cPlot)
				ground := sf.At(0, 0)       // the plot's colour at the canvas's precision
				dist := func(c Color) int { // from the ground, over the channels
					r, g, b := c.channels()
					r0, g0, b0 := ground.channels()
					d := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
					return d(r, r0) + d(g, g0) + d(b, b0)
				}
				at := func() Color { // the pixel of the trace's column furthest from the ground
					best := ground
					for y := range m800.H {
						if c := sf.At(333, y); dist(c) > dist(best) {
							best = c
						}
					}
					return best
				}
				p := plotOf(m800, hud.UI.Layout)
				drawTraces(sf, p, f, hud, layer)
				fresh := at()
				if dist(fresh) < dist(chanColor(0))*9/10 {
					t.Fatalf("%s: a fresh trace is %08x, its channel %08x on %08x", sk.Name, fresh, chanColor(0), cPlot)
				}
				hud.Ch[0].Show, hud.ChanExplicit = false, true // only what fades
				for k, last := 0, dist(fresh); k < 24; k++ {
					sf.Fill(cPlot)
					drawTraces(sf, p, f, hud, layer)
					if d := dist(at()); k < 2 && (d >= last || d == 0) || k == 23 && d > 0 {
						t.Fatalf("%s: picture %d of the fade is %d from the ground, %d before", sk.Name, k, d, last)
					} else {
						last = d
					}
				}
			}
		})
	}
}

// The screen saver's texts read on its black ground in every skin.
// TRLC-LINKS: REQ-DSO-221, REQ-DSO-322
func TestSaverIsBlackInEverySkin(t *testing.T) {
	for i, sk := range design.Skins {
		sf := NewImage565(m800)
		hud := HUD{Running: true, TdivS: 1e-3}
		hud.UI.Layout.Shell, hud.UI.Layout.Skin = true, i
		DrawSaver(sf, nil, hud, 0)
		seen := map[Color]int{}
		for y := range m800.H {
			for x := range m800.W {
				seen[sf.At(x, y)]++
			}
		}
		if n := m800.W * m800.H; seen[RGB(0, 0, 0)] < n*3/4 {
			t.Errorf("%s: the saver is not black: %d of %d pixels", sk.Name, seen[RGB(0, 0, 0)], n)
		}
		bright := slices.MaxFunc(slices.Collect(maps.Keys(seen)), func(a, b Color) int {
			_, ga, _ := a.channels()
			_, gb, _ := b.channels()
			return int(ga) - int(gb)
		})
		if _, g, _ := bright.channels(); g < 0x70 {
			t.Errorf("%s: the saver's brightest colour is %08x", sk.Name, bright)
		}
	}
	useSkin(&wsview.Layout{})
	skin.RUnlock()
}
