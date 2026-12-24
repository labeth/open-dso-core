// ENGMODEL-OWNER-UNIT: FU-DSO-RENDER

package render

import (
	"image"
	"testing"
)

// The badge of a trigger level off the screen waits at the plot's edge on
// that side, on its source's side.
// TRLC-LINKS: REQ-DSO-321, REQ-DSO-021
func TestTheLevelBadgeStaysAtTheEdge(t *testing.T) {
	p := plotArea{w: 700, h: 360}
	g := shellGeo{gx: 40, gy: 30, gw: 700, gh: 360}
	hud := HUD{NumChans: 2}
	for _, x := range []struct{ row, top int }{{-90, g.gy}, {-1, g.gy}, {p.last() + 1, g.gy + p.last() - 13}, {4000, g.gy + p.last() - 13}, {180, g.gy + 173}} {
		if got, want := trigMarks(p, hud, g, -1, x.row)[1], image.Rect(g.gx, x.top, g.gx+13, x.top+14); got != want {
			t.Errorf("level at row %d: badge %v, want %v", x.row, got, want)
		}
	}
}
