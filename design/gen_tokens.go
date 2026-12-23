//go:build ignore

// Generates the shared palette from tokens.json into three files, so a scope's
// web UI and its display share one source of truth:
//   - tokens.css      : the web :root custom properties, and what each skin
//     changes under :root[data-skin="<name>"]
//   - palette_gen.go  : Tokens and Skins, the same colours for displays
//   - touch_gen.go    : what the touch layout lays over the skins (TouchColour);
//     the other two do not have it
//
// Run: go generate ./design   (or: cd design && go run gen_tokens.go)
// TestPaletteParity and TestGeneratedFilesAreCurrent assert the files match
// tokens.json.
package main

import (
	"encoding/json"
	"fmt"
	"go/format"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
)

type spec struct {
	Tokens  map[string]string `json:"tokens"`
	Modes   []choice          `json:"modes"`
	Schemes []struct {
		choice
		Typeface string `json:"typeface"`
		Modes    map[string]struct {
			Tokens map[string]string `json:"tokens"`
			CVD    map[string]string `json:"cvd"`
		} `json:"modes"`
	} `json:"schemes"`
	Touch touch `json:"touch"`
}

// touch is tokens.json's part for the touch layout: values for all skins, for
// a scheme, for a skin. New explains the tokens that a skin does not have.
type touch struct {
	New     map[string]string            `json:"new"`
	Tokens  map[string]string            `json:"tokens"`
	Schemes map[string]map[string]string `json:"schemes"`
	Skins   map[string]map[string]string `json:"skins"`
}

// skin is a skin's colours by token, and the touch layout's over them.
type skin struct {
	name                  string
	scheme, mode          int
	cvd                   bool
	tokens, changes, over map[string]string
}

type choice struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// sorted are m's names in order, for a deterministic output.
// TRLC-LINKS: REQ-DSO-021
func sorted(m map[string]string) []string { return slices.Sorted(maps.Keys(m)) }

// cssVars writes the custom properties of m.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func cssVars(css *strings.Builder, m map[string]string) {
	for _, n := range sorted(m) {
		fmt.Fprintf(css, "  --%s: %s;\n", n, strings.ToLower(m[n]))
	}
}

// packed is the colours of names in m, else in base, as a string literal of
// three bytes a colour.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func packed(names []string, base, m map[string]string) string {
	if len(names) == 0 {
		return `""`
	}
	var b strings.Builder
	for i, n := range names {
		c, ok := m[n]
		if !ok {
			c = base[n]
		}
		if i%16 == 0 {
			if i > 0 {
				b.WriteString("\" +\n\t\t")
			}
			b.WriteString("\"")
		}
		r, g, bl := hexRGB(c)
		fmt.Fprintf(&b, "\\x%02x\\x%02x\\x%02x", r, g, bl)
	}
	return b.String() + "\""
}

// list writes a slice of the choices' labels or names.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func list(g *strings.Builder, doc, name string, labels []string) {
	fmt.Fprintf(g, "\n// %s\nvar %s = []string{", doc, name)
	for _, l := range labels {
		fmt.Fprintf(g, "%q, ", l)
	}
	g.WriteString("}\n")
}

// TRLC-LINKS: REQ-DSO-021
func hexRGB(h string) (r, g, b uint8) {
	h = strings.TrimPrefix(h, "#")
	var v uint64
	fmt.Sscanf(h, "%06x", &v)
	return uint8(v >> 16), uint8(v >> 8), uint8(v)
}

// TRLC-LINKS: REQ-DSO-021
func main() {
	raw, err := os.ReadFile("tokens.json")
	must(err)
	var s spec
	must(json.Unmarshal(raw, &s))

	// each scheme in each mode, then all of them with colour-blind traces
	var skins []skin
	for _, cvd := range []bool{false, true} {
		for i, sc := range s.Schemes {
			for k, m := range s.Modes {
				c, ok := sc.Modes[m.Name]
				if !ok {
					must(fmt.Errorf("scheme %s: no mode %q", sc.Name, m.Name))
				}
				for _, over := range []map[string]string{c.Tokens, c.CVD} { // an override of nothing is a misspelt token
					for n := range over {
						if _, ok := s.Tokens[n]; !ok {
							must(fmt.Errorf("%s %s: no token %q", sc.Name, m.Name, n))
						}
					}
				}
				sk := skin{name: m.Name, scheme: i, mode: k, cvd: cvd, tokens: maps.Clone(s.Tokens), changes: map[string]string{}, over: c.CVD}
				if i > 0 {
					sk.name = sc.Name + "-" + m.Name
				}
				maps.Copy(sk.tokens, c.Tokens)
				for n, v := range sk.tokens {
					if v != s.Tokens[n] {
						sk.changes[n] = v
					}
				}
				if cvd {
					sk.name += "-cvd"
					maps.Copy(sk.tokens, c.CVD)
				}
				skins = append(skins, sk)
			}
		}
	}

	// tokens.css — :root vars, then what each skin changes. A skin with
	// colour-blind traces wears its scheme's and mode's first.
	var css strings.Builder
	css.WriteString("/* Code generated from tokens.json by gen_tokens.go. DO NOT EDIT. */\n:root {\n")
	cssVars(&css, s.Tokens)
	css.WriteString("}\n")
	for _, sk := range skins {
		sel, m := fmt.Sprintf(":root[data-skin=%q]", sk.name), sk.over
		if !sk.cvd {
			sel, m = sel+fmt.Sprintf(", :root[data-skin=%q]", sk.name+"-cvd"), sk.changes
		}
		if len(m) == 0 {
			continue
		}
		css.WriteString(sel + " {\n")
		cssVars(&css, m)
		css.WriteString("}\n")
	}
	must(os.WriteFile("tokens.css", []byte(css.String()), 0o644))

	// palette_gen.go — Tokens by name, and the skins.
	names := sorted(s.Tokens)
	var g strings.Builder
	g.WriteString("// Code generated from tokens.json by gen_tokens.go. DO NOT EDIT.\n\n")
	g.WriteString("package design\n\n// Tokens are the palette's colours by token name (tokens.css's --name).\nvar Tokens = map[string]RGB{\n")
	for _, n := range names {
		r, gg, b := hexRGB(s.Tokens[n])
		fmt.Fprintf(&g, "\t%q: {%d, %d, %d}, // %s\n", n, r, gg, b, strings.ToLower(s.Tokens[n]))
	}
	g.WriteString("}\n")
	list(&g, "TokenNames are the names of Tokens in order.", "TokenNames", names)
	var schemes, modes, faces []string
	for _, c := range s.Schemes {
		schemes = append(schemes, c.Label)
		faces = append(faces, c.Typeface)
	}
	for _, c := range s.Modes {
		modes = append(modes, c.Label)
	}
	list(&g, "Schemes are the colour schemes' names for people, in the order offered; the first is the default.", "Schemes", schemes)
	list(&g, "SchemeTypefaces are the typefaces (Typeface.Name) suggested with each of Schemes.", "SchemeTypefaces", faces)
	list(&g, "Modes are each scheme's modes, likewise.", "Modes", modes)
	g.WriteString("\n// Skins are every scheme in every mode (SkinOf), then the same with\n// colour-blind traces; the first is the page's without a data-skin.\nvar Skins = []Skin{\n")
	for _, sk := range skins {
		fmt.Fprintf(&g, "\t{Name: %q, Scheme: %d, Mode: %d, CVD: %v, colours: %s},\n", sk.name, sk.scheme, sk.mode, sk.cvd, packed(names, s.Tokens, sk.tokens))
	}
	g.WriteString("}\n")
	formatted, err := format.Source([]byte(g.String()))
	must(err)
	must(os.WriteFile("palette_gen.go", formatted, 0o644))

	touchNames, err := writeTouch(&s, skins)
	must(err)

	fmt.Printf("generated tokens.css + palette_gen.go + touch_gen.go (%d tokens, %d skins, %d touch tokens)\n", len(s.Tokens), len(skins), touchNames)
}

// writeTouch writes touch_gen.go: the touch layout's tokens by name, and their
// colours in each of skins. It reports how many tokens there are.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-409
func writeTouch(s *spec, skins []skin) (int, error) {
	if err := checkTouch(s, skins); err != nil {
		return 0, err
	}
	all := map[string]string{}
	maps.Copy(all, s.Touch.Tokens)
	for _, m := range s.Touch.Skins {
		maps.Copy(all, m)
	}
	names := sorted(all)

	var g strings.Builder
	g.WriteString("// Code generated from tokens.json by gen_tokens.go. DO NOT EDIT.\n\npackage design\n")
	list(&g, "TouchTokenNames are the names, in order, of the tokens that the touch layout\n// lays over a skin (TouchColour).", "TouchTokenNames", names)
	g.WriteString("\n// touchColours are their colours in each of Skins, three bytes a token.\nvar touchColours = [...]string{\n")
	for i := range skins {
		over, err := touchOver(s, &skins[i])
		if err != nil {
			return 0, err
		}
		fmt.Fprintf(&g, "\t%s, // %s\n", packed(names, skins[i].tokens, over), skins[i].name)
	}
	g.WriteString("}\n")
	formatted, err := format.Source([]byte(g.String()))
	if err != nil {
		return 0, err
	}
	return len(names), os.WriteFile("touch_gen.go", formatted, 0o644)
}

// checkTouch finds what is misspelt in the touch part: a scheme or a skin that
// is none, a token that is neither a skin's nor new, a new one without a value
// for all skins.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-409
func checkTouch(s *spec, skins []skin) error {
	for n := range s.Touch.New {
		if _, ok := s.Tokens[n]; ok {
			return fmt.Errorf("touch: the skins have a token %q, it is not new", n)
		}
		if _, ok := s.Touch.Tokens[n]; !ok {
			return fmt.Errorf("touch: the new token %q has no value in \"tokens\"", n)
		}
	}
	known := func(where string, m map[string]string) error {
		for _, n := range sorted(m) {
			_, old := s.Tokens[n]
			if _, isNew := s.Touch.New[n]; !old && !isNew {
				return fmt.Errorf("touch %s: no token %q", where, n)
			}
		}
		return nil
	}
	if err := known("tokens", s.Touch.Tokens); err != nil {
		return err
	}
	for name, m := range s.Touch.Schemes {
		if !slices.ContainsFunc(skins, func(k skin) bool { return s.Schemes[k.scheme].Name == name }) {
			return fmt.Errorf("touch: no scheme %q", name)
		}
		if err := known("scheme "+name, m); err != nil {
			return err
		}
	}
	for name, m := range s.Touch.Skins {
		if !slices.ContainsFunc(skins, func(k skin) bool { return k.name == name }) {
			return fmt.Errorf("touch: no skin %q", name)
		}
		if err := known("skin "+name, m); err != nil {
			return err
		}
	}
	return nil
}

// touchOver is what the touch layout lays over sk: the values for all skins,
// for its scheme, for the skin it wears its colour-blind traces on, and for
// itself, the later over the earlier. A value that names a token is that
// token's colour in the touch layout.
// TRLC-LINKS: REQ-DSO-322, REQ-DSO-409
func touchOver(s *spec, sk *skin) (map[string]string, error) {
	over := maps.Clone(s.Touch.Tokens)
	maps.Copy(over, s.Touch.Schemes[s.Schemes[sk.scheme].Name])
	maps.Copy(over, s.Touch.Skins[strings.TrimSuffix(sk.name, "-cvd")])
	maps.Copy(over, s.Touch.Skins[sk.name])
	out := map[string]string{}
	for n := range over {
		v := n
		for range len(over) + 1 { // more steps than tokens go round in a circle
			next, ok := over[v]
			if !ok {
				next, ok = sk.tokens[v]
			}
			if !ok {
				return nil, fmt.Errorf("touch, skin %s, token %s: %q is neither a colour nor a token", sk.name, n, v)
			}
			if v = next; strings.HasPrefix(v, "#") {
				break
			}
		}
		if !hexColour.MatchString(v) {
			return nil, fmt.Errorf("touch, skin %s, token %s: %q is no colour", sk.name, n, v)
		}
		out[n] = v
	}
	return out, nil
}

// hexColour is a colour as tokens.json writes it.
var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// TRLC-LINKS: REQ-DSO-021
func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
