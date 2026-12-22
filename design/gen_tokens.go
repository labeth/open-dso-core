//go:build ignore

// Generates the shared palette from tokens.json into two files, so a scope's
// web UI and its display share one source of truth:
//   - tokens.css      : the web :root custom properties, and each skin's
//     overrides under :root[data-skin="<name>"]
//   - palette_gen.go  : Tokens and Skins, the same colours for displays
//
// Run: go generate ./design   (or: cd design && go run gen_tokens.go)
// TestPaletteParity asserts both files match tokens.json.
package main

import (
	"encoding/json"
	"fmt"
	"go/format"
	"maps"
	"os"
	"slices"
	"strings"
)

type spec struct {
	Tokens map[string]string `json:"tokens"`
	Skins  []struct {
		Name   string            `json:"name"`
		Label  string            `json:"label"`
		Tokens map[string]string `json:"tokens"`
	} `json:"skins"`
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

// goColours writes the map entries of m.
// TRLC-LINKS: REQ-DSO-021, REQ-DSO-322
func goColours(g *strings.Builder, m map[string]string) {
	for _, n := range sorted(m) {
		r, gg, b := hexRGB(m[n])
		fmt.Fprintf(g, "\t%q: {%d, %d, %d}, // %s\n", n, r, gg, b, strings.ToLower(m[n]))
	}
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

	for _, sk := range s.Skins { // an override of nothing is a misspelt token
		for n := range sk.Tokens {
			if _, ok := s.Tokens[n]; !ok {
				must(fmt.Errorf("skin %s: no token %q", sk.Name, n))
			}
		}
	}

	// tokens.css — :root vars, then each skin's.
	var css strings.Builder
	css.WriteString("/* Code generated from tokens.json by gen_tokens.go. DO NOT EDIT. */\n:root {\n")
	cssVars(&css, s.Tokens)
	css.WriteString("}\n")
	for _, sk := range s.Skins {
		if len(sk.Tokens) == 0 {
			continue
		}
		fmt.Fprintf(&css, ":root[data-skin=%q] {\n", sk.Name)
		cssVars(&css, sk.Tokens)
		css.WriteString("}\n")
	}
	must(os.WriteFile("tokens.css", []byte(css.String()), 0o644))

	// palette_gen.go — Tokens by name, and the skins over them.
	var g strings.Builder
	g.WriteString("// Code generated from tokens.json by gen_tokens.go. DO NOT EDIT.\n\n")
	g.WriteString("package design\n\n// Tokens are the palette's colours by token name (tokens.css's --name).\nvar Tokens = map[string]RGB{\n")
	goColours(&g, s.Tokens)
	g.WriteString("}\n\n// Skins are the colour skins in the order offered; the first is the default.\nvar Skins = []Skin{\n")
	for _, sk := range s.Skins {
		fmt.Fprintf(&g, "{Name: %q, Label: %q, Tokens: map[string]RGB{\n", sk.Name, sk.Label)
		goColours(&g, sk.Tokens)
		g.WriteString("}},\n")
	}
	g.WriteString("}\n")
	formatted, err := format.Source([]byte(g.String()))
	must(err)
	must(os.WriteFile("palette_gen.go", formatted, 0o644))

	fmt.Printf("generated tokens.css + palette_gen.go (%d tokens, %d skins)\n", len(s.Tokens), len(s.Skins))
}

// TRLC-LINKS: REQ-DSO-021
func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
