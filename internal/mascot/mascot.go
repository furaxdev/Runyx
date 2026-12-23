// Package mascot turns the animated pixel-art mascot SVGs in /mascot
// (one file per state, each frame a <g> of 1x1-grid <rect>s shown in turn
// by CSS step animations) into plain sprite data: a shared palette and,
// per state, a list of frames with their duration and a 16x20 grid.
//
// The web UI shows the SVGs as they are. iOS (SwiftUI Canvas) and the TUI
// (unicode half blocks) can't run CSS animations, so `go generate` writes
// this same data as Swift and TypeScript source, and a test fails if
// those generated files drift from the SVGs.
package mascot

//go:generate go run ./gen

import (
	"encoding/base64"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// States in display order; each has mascot/<state>-dark.svg.
var States = []string{"idle", "thinking", "working", "done", "error", "sleep"}

// Frame is one image of an animation.
type Frame struct {
	Ms int
	// Rows has Height strings of Width runes: '.' is transparent, any
	// other rune is an index into the palette (0-9, then a-z).
	Rows []string
}

// Sprite is every state's animation over one shared palette.
type Sprite struct {
	Width, Height int
	Palette       []string // "#RRGGBB"
	States        map[string][]Frame
	// SVG holds each state's original animated SVG, for the web UI.
	SVG map[string]string
}

var (
	viewBoxRe   = regexp.MustCompile(`viewBox="(-?\d+) (-?\d+) (\d+) (\d+)"`)
	animRe      = regexp.MustCompile(`\.f(\d+)\{animation:k(\d+) (\d+)ms`)
	keyframesRe = regexp.MustCompile(`@keyframes k(\d+)\{(.*?)\}\.`)
	stopRe      = regexp.MustCompile(`([\d.]+)%\{opacity:([01])\}`)
	groupRe     = regexp.MustCompile(`(?s)<g class="f(\d+)" transform="translate\((-?\d+) (-?\d+)\)">(.*?)</g>`)
	rectRe      = regexp.MustCompile(`<rect x="(-?\d+)" y="(-?\d+)" width="(\d+)" height="(\d+)" fill="(#[0-9A-Fa-f]{6})"/>`)
)

const indexRunes = "0123456789abcdefghijklmnopqrstuvwxyz"

// Load parses mascot/<state>-dark.svg for every state under dir.
func Load(dir string) (Sprite, error) {
	sp := Sprite{States: map[string][]Frame{}, SVG: map[string]string{}}
	colors := map[string]int{}
	for _, state := range States {
		data, err := os.ReadFile(filepath.Join(dir, state+"-dark.svg"))
		if err != nil {
			return Sprite{}, err
		}
		frames, w, h, err := parse(string(data), func(c string) (rune, error) {
			c = strings.ToUpper(c)
			i, ok := colors[c]
			if !ok {
				i = len(sp.Palette)
				if i >= len(indexRunes) {
					return 0, fmt.Errorf("more than %d colors", len(indexRunes))
				}
				colors[c] = i
				sp.Palette = append(sp.Palette, c)
			}
			return rune(indexRunes[i]), nil
		})
		if err != nil {
			return Sprite{}, fmt.Errorf("%s: %w", state, err)
		}
		if sp.Width == 0 {
			sp.Width, sp.Height = w, h
		} else if w != sp.Width || h != sp.Height {
			return Sprite{}, fmt.Errorf("%s: size %dx%d differs from %dx%d", state, w, h, sp.Width, sp.Height)
		}
		sp.States[state] = frames
		sp.SVG[state] = strings.TrimSpace(string(data))
	}
	return sp, nil
}

func parse(svg string, index func(string) (rune, error)) ([]Frame, int, int, error) {
	vb := viewBoxRe.FindStringSubmatch(svg)
	if vb == nil {
		return nil, 0, 0, fmt.Errorf("no viewBox")
	}
	minX, _ := strconv.Atoi(vb[1])
	minY, _ := strconv.Atoi(vb[2])
	w, _ := strconv.Atoi(vb[3])
	h, _ := strconv.Atoi(vb[4])

	// Frame timing: class fN uses keyframes kM over a total duration; the
	// frame shows from its opacity:1 stop to the next opacity:0 stop (or
	// the end of the cycle).
	durations := map[int]int{}
	keyframes := map[string]string{}
	for _, m := range keyframesRe.FindAllStringSubmatch(svg, -1) {
		keyframes[m[1]] = m[2]
	}
	for _, m := range animRe.FindAllStringSubmatch(svg, -1) {
		frame, _ := strconv.Atoi(m[1])
		total, _ := strconv.Atoi(m[3])
		start, end := -1.0, 100.0
		for _, stop := range stopRe.FindAllStringSubmatch(keyframes[m[2]], -1) {
			p, _ := strconv.ParseFloat(stop[1], 64)
			if stop[2] == "1" {
				start = p
			} else if start >= 0 && p > start {
				end = p
				break
			}
		}
		if start < 0 {
			return nil, 0, 0, fmt.Errorf("frame %d never shows", frame)
		}
		durations[frame] = int(math.Round(float64(total) * (end - start) / 100))
	}

	type indexed struct {
		n int
		f Frame
	}
	var out []indexed
	for _, g := range groupRe.FindAllStringSubmatch(svg, -1) {
		n, _ := strconv.Atoi(g[1])
		tx, _ := strconv.Atoi(g[2])
		ty, _ := strconv.Atoi(g[3])
		grid := make([][]rune, h)
		for i := range grid {
			grid[i] = []rune(strings.Repeat(".", w))
		}
		for _, r := range rectRe.FindAllStringSubmatch(g[4], -1) {
			x, _ := strconv.Atoi(r[1])
			y, _ := strconv.Atoi(r[2])
			rw, _ := strconv.Atoi(r[3])
			rh, _ := strconv.Atoi(r[4])
			c, err := index(r[5])
			if err != nil {
				return nil, 0, 0, err
			}
			for yy := y; yy < y+rh; yy++ {
				for xx := x; xx < x+rw; xx++ {
					col, row := xx+tx-minX, yy+ty-minY
					if row >= 0 && row < h && col >= 0 && col < w {
						grid[row][col] = c
					}
				}
			}
		}
		ms, ok := durations[n]
		if !ok || ms <= 0 {
			return nil, 0, 0, fmt.Errorf("frame %d has no duration", n)
		}
		rows := make([]string, h)
		for i := range grid {
			rows[i] = string(grid[i])
		}
		out = append(out, indexed{n, Frame{Ms: ms, Rows: rows}})
	}
	if len(out) == 0 {
		return nil, 0, 0, fmt.Errorf("no frames")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].n < out[j].n })
	frames := make([]Frame, len(out))
	for i, f := range out {
		frames[i] = f.f
	}
	return frames, w, h, nil
}

const header = "Generated by `go generate ./internal/mascot` from mascot/*.svg. Do not edit."

// Swift renders the sprite as a Swift source file for the iOS app.
func (sp Sprite) Swift() string {
	var b strings.Builder
	fmt.Fprintf(&b, "// %s\n\n", header)
	b.WriteString("enum MascotSprites {\n")
	fmt.Fprintf(&b, "    static let width = %d\n    static let height = %d\n", sp.Width, sp.Height)
	b.WriteString("    /// 0xRRGGBB; a frame row's character N (0-9, a-z) is palette[N], '.' is transparent.\n")
	b.WriteString("    static let palette: [UInt32] = [")
	for i, c := range sp.Palette {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "0x%s", c[1:])
	}
	b.WriteString("]\n    static let frames: [MascotState: [MascotFrame]] = [\n")
	for _, st := range States {
		fmt.Fprintf(&b, "        .%s: [\n", st)
		for _, f := range sp.States[st] {
			fmt.Fprintf(&b, "            MascotFrame(ms: %d, rows: [\n", f.Ms)
			for _, r := range f.Rows {
				fmt.Fprintf(&b, "                %q,\n", r)
			}
			b.WriteString("            ]),\n")
		}
		b.WriteString("        ],\n")
	}
	b.WriteString("    ]\n}\n")
	return b.String()
}

// TS renders the sprite as a TypeScript module for the TUI.
func (sp Sprite) TS() string {
	var b strings.Builder
	fmt.Fprintf(&b, "// %s\n\n", header)
	b.WriteString("export type MascotState = " + quoteJoin(States, " | ") + ";\n\n")
	b.WriteString("export interface MascotFrame {\n  ms: number;\n  /** '.' is transparent, any other character indexes MASCOT_PALETTE (0-9, a-z). */\n  rows: readonly string[];\n}\n\n")
	fmt.Fprintf(&b, "export const MASCOT_WIDTH = %d;\nexport const MASCOT_HEIGHT = %d;\n\n", sp.Width, sp.Height)
	b.WriteString("export const MASCOT_PALETTE: readonly (readonly [number, number, number])[] = [\n")
	for _, c := range sp.Palette {
		r, _ := strconv.ParseUint(c[1:3], 16, 8)
		g, _ := strconv.ParseUint(c[3:5], 16, 8)
		bl, _ := strconv.ParseUint(c[5:7], 16, 8)
		fmt.Fprintf(&b, "  [%d, %d, %d],\n", r, g, bl)
	}
	b.WriteString("];\n\nexport const MASCOT_FRAMES: Readonly<Record<MascotState, readonly MascotFrame[]>> = {\n")
	for _, st := range States {
		fmt.Fprintf(&b, "  %s: [\n", st)
		for _, f := range sp.States[st] {
			fmt.Fprintf(&b, "    {\n      ms: %d,\n      rows: [\n", f.Ms)
			for _, r := range f.Rows {
				fmt.Fprintf(&b, "        %q,\n", r)
			}
			b.WriteString("      ],\n    },\n")
		}
		b.WriteString("  ],\n")
	}
	b.WriteString("};\n")
	return b.String()
}

func quoteJoin(xs []string, sep string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = strconv.Quote(x)
	}
	return strings.Join(q, sep)
}

// WebTS renders the original SVGs as a TypeScript module for the web UI,
// which shows them as images (their CSS animations run as they are).
func (sp Sprite) WebTS() string {
	var b strings.Builder
	fmt.Fprintf(&b, "// %s\n\n", header)
	b.WriteString("export type MascotState = " + quoteJoin(States, " | ") + ";\n\n")
	b.WriteString("/** Each state's animated SVG as a data: URL (the CSP allows data: images). */\n")
	b.WriteString("export const MASCOT_SVG_URL: Readonly<Record<MascotState, string>> = {\n")
	for _, st := range States {
		fmt.Fprintf(&b, "  %s: %q,\n", st, "data:image/svg+xml;base64,"+base64.StdEncoding.EncodeToString([]byte(sp.SVG[st])))
	}
	b.WriteString("};\n")
	return b.String()
}

// Outputs maps each generated file (relative to the repo root) to its content.
func (sp Sprite) Outputs() map[string]string {
	return map[string]string{
		"ios/Runyx/Mascot/MascotSprites.swift": sp.Swift(),
		"tui/src/mascot/sprites.ts":            sp.TS(),
		"web/src/lib/mascot.ts":                sp.WebTS(),
	}
}
