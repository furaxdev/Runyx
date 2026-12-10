package colibri

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type archiveEntry struct {
	name, body, link string
	dir              bool
}

func writeOrderedTarGz(t *testing.T, path string, entries []archiveEntry) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body))}
		switch {
		case e.link != "":
			hdr = &tar.Header{Name: e.name, Typeflag: tar.TypeSymlink, Linkname: e.link, Mode: 0o777}
		case e.dir:
			hdr = &tar.Header{Name: e.name, Typeflag: tar.TypeDir, Mode: 0o755}
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if e.link == "" && !e.dir {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeOrderedZip(t *testing.T, path string, entries []archiveEntry) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func setupExtractRoot(t *testing.T) (root, outside, dest string) {
	t.Helper()
	root = t.TempDir()
	outside = filepath.Join(root, "outside")
	dest = filepath.Join(root, "dest")
	for _, d := range []string{outside, dest} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root, outside, dest
}

func assertNothingOutside(t *testing.T, root, outside string) {
	t.Helper()
	if out, _ := os.ReadDir(outside); len(out) != 0 {
		t.Errorf("files written to outside dir: %v", out)
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		switch e.Name() {
		case "dest", "outside", "a.tar.gz", "a.zip":
		default:
			t.Errorf("unexpected file outside destDir: %s", e.Name())
		}
	}
}

func TestExtractTarGzRejectsMaliciousArchives(t *testing.T) {
	cases := map[string][]archiveEntry{
		"dotdot":                {{name: "../evil", body: "x"}},
		"nested dotdot":         {{name: "shaders/../../evil", body: "x"}},
		"absolute":              {{name: "OUTSIDE/evil", body: "x"}},
		"abs symlink dir":       {{name: "shaders", link: "OUTSIDE"}, {name: "shaders/evil", body: "x"}},
		"dotdot symlink dir":    {{name: "shaders", link: "../outside"}, {name: "shaders/evil", body: "x"}},
		"symlink chain":         {{name: "sub", dir: true}, {name: "sub/up", link: "."}, {name: "l", link: "sub/up/.."}, {name: "l/evil", body: "x"}},
		"symlink write-through": {{name: "coli", link: "OUTSIDE/victim"}, {name: "coli", body: "pwned"}},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			root, outside, dest := setupExtractRoot(t)
			for i := range entries {
				entries[i].name = strings.Replace(entries[i].name, "OUTSIDE", outside, 1)
				entries[i].link = strings.Replace(entries[i].link, "OUTSIDE", outside, 1)
			}
			archive := filepath.Join(root, "a.tar.gz")
			writeOrderedTarGz(t, archive, entries)
			if err := extractTarGz(archive, dest); err == nil {
				t.Error("expected extraction to fail")
			}
			assertNothingOutside(t, root, outside)
		})
	}
}

func TestExtractZipRejectsMaliciousArchives(t *testing.T) {
	for _, name := range []string{"../evil", "shaders/../../evil", "/tmp/evil"} {
		t.Run(name, func(t *testing.T) {
			root, outside, dest := setupExtractRoot(t)
			archive := filepath.Join(root, "a.zip")
			writeOrderedZip(t, archive, []archiveEntry{{name: name, body: "x"}})
			if err := extractZip(archive, dest); err == nil {
				t.Error("expected extraction to fail")
			}
			assertNothingOutside(t, root, outside)
		})
	}
}

func TestExtractRefusesWriteThroughPreexistingSymlink(t *testing.T) {
	root, outside, dest := setupExtractRoot(t)
	if err := os.Symlink(filepath.Join(outside, "victim"), filepath.Join(dest, "coli")); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(root, "a.zip")
	writeOrderedZip(t, archive, []archiveEntry{{name: "coli", body: "pwned"}})
	if err := extractZip(archive, dest); err == nil {
		t.Error("expected extraction to refuse writing through a symlink")
	}
	assertNothingOutside(t, root, outside)
}

func TestExtractOverlayReplacesRegularFiles(t *testing.T) {
	root, _, dest := setupExtractRoot(t)
	archive := filepath.Join(root, "a.tar.gz")
	writeOrderedTarGz(t, archive, []archiveEntry{{name: "coli", body: "v1"}, {name: "lib.so", link: "coli"}})
	if err := extractTarGz(archive, dest); err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(root, "a.zip")
	writeOrderedZip(t, overlay, []archiveEntry{{name: "coli", body: "v2"}})
	if err := extractZip(overlay, dest); err != nil {
		t.Fatalf("overlay: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dest, "lib.so")); string(got) != "v2" {
		t.Errorf("lib.so -> coli = %q, want v2", got)
	}
}
