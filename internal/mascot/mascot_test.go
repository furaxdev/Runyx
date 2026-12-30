package mascot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func load(t *testing.T) Sprite {
	t.Helper()
	sp, err := Load(filepath.Join("..", "..", "mascot"))
	if err != nil {
		t.Fatal(err)
	}
	return sp
}

func TestEveryStateParses(t *testing.T) {
	sp := load(t)
	if sp.Width != 16 || sp.Height != 20 {
		t.Fatalf("size = %dx%d", sp.Width, sp.Height)
	}
	want := map[string]struct{ frames, cycleMs int }{
		"idle": {2, 3000}, "thinking": {2, 1000}, "working": {2, 400},
		"done": {9, 3000}, "error": {6, 1500}, "sleep": {2, 2000},
	}
	for state, w := range want {
		frames := sp.States[state]
		total := 0
		for _, f := range frames {
			total += f.Ms
			if len(f.Rows) != sp.Height {
				t.Fatalf("%s: %d rows", state, len(f.Rows))
			}
			opaque := 0
			for _, r := range f.Rows {
				if len([]rune(r)) != sp.Width {
					t.Fatalf("%s: row %q", state, r)
				}
				opaque += len(r) - strings.Count(r, ".")
			}
			if opaque < 40 {
				t.Fatalf("%s: frame has only %d pixels", state, opaque)
			}
		}
		if len(frames) != w.frames || total < w.cycleMs-5 || total > w.cycleMs+5 {
			t.Errorf("%s: %d frames over %d ms, want %d over %d", state, len(frames), total, w.frames, w.cycleMs)
		}
	}
}

// TestGeneratedFilesAreFresh fails when mascot/*.svg changed without
// re-running `go generate ./internal/mascot`.
func TestGeneratedFilesAreFresh(t *testing.T) {
	for rel, want := range load(t).Outputs() {
		got, err := os.ReadFile(filepath.Join("..", "..", rel))
		if err != nil || string(got) != want {
			t.Errorf("%s is stale: run `go generate ./internal/mascot`", rel)
		}
	}
}
