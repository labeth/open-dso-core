// ENGMODEL-OWNER-UNIT: FU-DSO-DESIGN

package design

import "slices"

// TouchColour is token's colour in the touch layout, in the skin with that
// index in Skins: the touch layer's own where it has the token
// (TouchTokenNames), else the skin's. ok is false when there is no such skin
// or neither has the token. It allocates nothing.
//
// Three tokens come once for each channel, because no single value reads in
// every skin: text-c1 to text-c4 are a channel's colour as text on dock and
// drawer, ink-c1 to ink-c4 the text on a fill in its colour, off-c1 to off-c4
// its digit when it is off.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-409
func TouchColour(skin int, token string) (c RGB, ok bool) {
	if skin < 0 || skin >= len(Skins) {
		return RGB{}, false
	}
	i, ok := slices.BinarySearch(TouchTokenNames, token)
	if !ok {
		return Skins[skin].Colour(token)
	}
	s := touchColours[skin][3*i:]
	return RGB{s[0], s[1], s[2]}, true
}
