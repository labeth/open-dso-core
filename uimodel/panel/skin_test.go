// ENGMODEL-OWNER-UNIT: FU-DSO-PANEL

package panel

import (
	"testing"

	"github.com/labeth/open-dso-core/design"
	"github.com/labeth/open-dso-core/settings"
)

// The Colours row, reached and set with the keys: F1–F5 are the skins, the
// next picture and the status name it.
// TRLC-LINKS: REQ-DSO-322
func TestSkinRowWithTheKeys(t *testing.T) {
	c, _, _ := newC(t)
	if v := c.View(); v.Layout.Skin != 0 || rowText(c, "sys.skin") != "Night" {
		t.Fatalf("power-on: skin %d, the row %q", v.Layout.Skin, rowText(c, "sys.skin"))
	}
	press(t, c, "help") // the SYS tab
	for range 20 {
		if curRow(&c.ui).id == "sys.skin" {
			break
		}
		turn(c, "adjust", 1)
	}
	if id := curRow(&c.ui).id; id != "sys.skin" {
		t.Fatalf("Adjust does not reach the Colours row: on %s", id)
	}
	for i, k := range []string{"F1", "F2", "F3", "F4", "F5"} {
		press(t, c, k)
		if v := c.View(); v.Layout.Skin != i || v.Sheet == nil {
			t.Fatalf("%s: skin %d, want %d", k, v.Layout.Skin, i)
		}
		if d, _ := c.Snapshot(); d.Skin != skinName(i) {
			t.Fatalf("%s: the status names %q", k, d.Skin)
		}
	}
	press(t, c, "menu")
	if v := c.View(); v.Layout.Skin != 4 || v.Sheet != nil {
		t.Fatalf("the sheet closed: skin %d", v.Layout.Skin)
	}
	press(t, c, "display")
	if v := c.View(); !v.Layout.Focus || v.Layout.Skin != 4 {
		t.Fatalf("the focus view: %+v", v.Layout)
	}
}

// The skin is the instrument's: set by a page as any row, kept over a
// restart, left alone by Default Setup and by a recalled setup, and Night
// for a file that has none or a name no skin has.
// TRLC-LINKS: REQ-DSO-322
func TestSkinIsKept(t *testing.T) {
	a, _, _ := newC(t)
	for _, s := range design.Skins {
		if res := a.SheetSet("sys.skin", nil, s.Label); !res.OK || rowText(a, "sys.skin") != s.Label {
			t.Fatalf("%s: %+v, the row %q", s.Label, res, rowText(a, "sys.skin"))
		}
	}
	if res := a.SheetSet("sys.skin", nil, "Plaid"); res.OK {
		t.Fatal("a skin there is not was taken")
	}
	a.SheetSet("sys.skin", nil, "Day")
	if res := a.SheetAction("sys.default", ""); !res.OK || rowText(a, "sys.skin") != "Day" {
		t.Fatalf("Default setup: %+v, the row %q", res, rowText(a, "sys.skin"))
	}
	saved := a.SettingsView()
	if saved.Screen.Skin != "day" {
		t.Fatalf("saved %+v", saved.Screen)
	}
	b, _, _ := newC(t)
	b.ApplySettingsView(saved)
	if v := b.View(); v.Layout.Skin != 1 {
		t.Fatalf("after a restart: skin %d", v.Layout.Skin)
	}
	setup := saved
	setup.Screen = settings.Screen{} // what a setup memory holds
	b.ApplySettingsView(setup)
	if v := b.View(); v.Layout.Skin != 1 {
		t.Fatalf("a recalled setup changed the skin to %d", v.Layout.Skin)
	}
	saved.Screen.Skin = "plaid"
	b.ApplySettingsView(saved)
	if v := b.View(); v.Layout.Skin != 0 || b.SettingsView().Screen.Skin != "" {
		t.Fatalf("an unknown name: skin %d", v.Layout.Skin)
	}
	if err := rowByID["sys.skin"].def(a); err != nil || rowText(a, "sys.skin") != "Night" {
		t.Fatalf("the row's default: %v, %q", err, rowText(a, "sys.skin"))
	}
}
