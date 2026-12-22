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

// Skin is a named set of colours: Tokens override the palette's, so a skin
// changes colours and nothing else. Label is its name for people.
type Skin struct {
	Name, Label string
	Tokens      map[string]RGB
}

// Colour is token name's colour in the skin, ok false when the palette has
// no such token.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func (s *Skin) Colour(name string) (c RGB, ok bool) {
	if c, ok = s.Tokens[name]; ok {
		return c, true
	}
	c, ok = Tokens[name]
	return c, ok
}

// SkinIndex is the skin of that name in Skins, the default (0) for a name
// that is none's.
// TRLC-LINKS: REQ-DSO-322
func SkinIndex(name string) int {
	return max(0, slices.IndexFunc(Skins, func(s Skin) bool { return s.Name == name }))
}
