// ENGMODEL-OWNER-UNIT: FU-DSO-UIMODEL

package touchui

import "image"

// Where the buttons of a drawer's rows stand. The renderer draws a button in its
// box and a finger finds it in its touch area, which is the box and what is free
// about it: never more than ButtonFree beyond the box, and never a part of the
// name above it or of the next button. What stands above or below a button
// cannot be hit by a finger that means the button.

// The parts of a row, from its edges.
const (
	DrawerIn   = 10 // the margins left and right
	ButtonGap  = 4  // between two buttons
	ButtonFree = 6  // the most that a touch area goes beyond its box

	buttonUp    = 17 // a button under a name: its upper edge
	buttonDown  = 58 // and its lower one
	buttonTouch = 13 // where its touch area begins, below the name
	rowFree     = 3  // above and below a button that has its row to itself
	keyFree     = 5  // the same of a wide key
)

// Buttons is how many buttons control ct has: 0 where its row is one, or none.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func (c *Control) Buttons() int {
	switch c.Kind {
	case Choice, Action, Remove:
		return min(len(c.Options), MostPicks)
	case Stepper, Switch, Link, Gauge, Text, More, Heading:
	}
	return 0
}

// ButtonAt is the box of button k, from 0, of control ct with the place b, and
// the area where a finger finds it.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func ButtonAt(b image.Rectangle, ct *Control, k int) (box, touch image.Rectangle) {
	n := max(ct.Buttons(), 1)
	cols, rows := n, 1
	if ct.Height() > 1 {
		cols, rows = 2, ct.Height()
	}
	col, row := k%cols, k/cols
	x0, all := b.Min.X+DrawerIn, b.Dx()-2*DrawerIn
	pitch := (all + ButtonGap) / cols
	box.Min.X = x0 + col*pitch
	box.Max.X = box.Min.X + pitch - ButtonGap
	wide := cols*pitch - ButtonGap + 2*ButtonFree
	touch.Min.X = x0 - ButtonFree + col*wide/cols
	touch.Max.X = x0 - ButtonFree + (col+1)*wide/cols

	h := b.Dy() / rows
	top := b.Min.Y + row*h
	switch {
	case ct.Label == "":
		box.Min.Y, box.Max.Y = top+rowFree, top+h-rowFree
		touch.Min.Y, touch.Max.Y = top, top+h
	case rows == 1:
		box.Min.Y, box.Max.Y = top+buttonUp, top+buttonDown
		touch.Min.Y, touch.Max.Y = top+buttonTouch, top+h
	default: // the name stands above the first; all are of one height
		from := b.Min.Y + buttonUp
		high := (b.Max.Y - rowFree - from + ButtonGap) / rows
		box.Min.Y = from + row*high
		box.Max.Y = box.Min.Y + high - ButtonGap
		touch.Min.Y, touch.Max.Y = box.Min.Y-ButtonGap/2, box.Max.Y+ButtonGap/2
	}
	return box, touch
}

// KeyAt is the box and the touch area of a control whose whole row is one
// button, or of a tile.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func KeyAt(b image.Rectangle, ct *Control) (box, touch image.Rectangle) {
	box, touch = b, b
	free := keyFree
	if ct.Half {
		free = rowFree
	}
	box.Min.Y, box.Max.Y = b.Min.Y+free, b.Max.Y-free-b2i(!ct.Half)
	touch.Min.Y, touch.Max.Y = max(box.Min.Y-ButtonGap, b.Min.Y), min(box.Max.Y+ButtonGap, b.Max.Y)
	box.Min.X, box.Max.X = b.Min.X+DrawerIn, b.Max.X-DrawerIn
	touch.Min.X, touch.Max.X = box.Min.X-ButtonFree, box.Max.X+ButtonFree
	if ct.Half { // two stand as far apart as two buttons
		if b.Min.X < (drawerX+screenW)/2 {
			box.Max.X, touch.Max.X = b.Max.X-ButtonGap/2, b.Max.X
		} else {
			box.Min.X, touch.Min.X = b.Min.X+ButtonGap/2, b.Min.X
		}
	}
	return box, touch
}

// PageKeys are the parts of a drawer's page row: back, there from the third page
// on (Drawer.Pages), and the rest, which goes on.
// TRLC-LINKS: REQ-DSO-401, REQ-DSO-405
func PageKeys(b image.Rectangle, pages int) (back, on image.Rectangle) {
	if pages < leastBack {
		return image.Rectangle{}, b
	}
	back, on = b, b
	back.Max.X = b.Min.X + DrawerRowH
	on.Min.X = back.Max.X
	return back, on
}

// leastBack is how many pages a drawer has whose page row leads back as well: of
// two the other one is both the next and the one before.
const leastBack = 3

// b2i is 1 for true.
// TRLC-LINKS: REQ-DSO-401
func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
