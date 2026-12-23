// Package design is the look every scope shares: the colour tokens, the web
// stylesheets and the display font. A scope's web UI serves CSS from it and
// its display draws with Tokens and Glyphs, so the families look the same.
package design

import (
	"embed"
	"slices"
)

//go:generate go run gen_tokens.go

// CSS holds the shared stylesheets, served by each scope's web UI at their
// own names: tokens.css (generated from tokens.json), base.css (the
// task-workspace layout), remote.css (the phone remote) and sound.css.
//
//go:embed *.css
var CSS embed.FS

// RGB is a token's colour, 8 bits per channel. A display converts it to its
// own pixel format.
type RGB struct{ R, G, B uint8 }

// Skin is a set of colours for the palette's tokens: one colour scheme in one
// mode, with or without traces a colour-blind user tells apart. It changes
// colours, never the layout.
type Skin struct {
	Name         string // as the settings, the status and the page's data-skin have it
	Scheme, Mode int    // indices of Schemes and Modes
	CVD          bool   // colour-blind traces
	colours      string // three bytes a token, in TokenNames' order
}

// Colour is token name's colour in the skin, ok false when the palette has
// no such token.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func (s *Skin) Colour(name string) (c RGB, ok bool) {
	i, ok := slices.BinarySearch(TokenNames, name)
	if !ok {
		return RGB{}, false
	}
	return RGB{s.colours[3*i], s.colours[3*i+1], s.colours[3*i+2]}, true
}

// OwnTraces reports a skin whose traces need colours of their own on a scope
// whose hardware draws them in fixed ones, bright on black: Day's ground is
// light, a Dark room is dim, colour-blind traces are other colours. Software
// draws them then, at the same place (touchui.State.OwnColours).
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-323, REQ-DSO-402
func (s *Skin) OwnTraces() bool {
	m := Modes[s.Mode]
	return s.CVD || m == "Day" || m == "Dark room"
}

// SkinIndex is the skin of that name in Skins, the default (0) for a name
// that is none's.
// TRLC-LINKS: REQ-DSO-322
func SkinIndex(name string) int {
	return max(0, slices.IndexFunc(Skins, func(s Skin) bool { return s.Name == name }))
}

// SkinOf is the index in Skins of a scheme in a mode, with or without
// colour-blind traces.
// TRLC-LINKS: REQ-DSO-322
func SkinOf(scheme, mode int, cvd bool) int {
	return max(0, slices.IndexFunc(Skins, func(s Skin) bool { return s.Scheme == scheme && s.Mode == mode && s.CVD == cvd }))
}
