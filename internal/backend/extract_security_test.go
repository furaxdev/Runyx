package backend

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

type archiveEntry struct {
	name, body, link string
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
		hdr := &tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.body))}
		if e.link != "" {
			hdr = &tar.Header{Name: e.name, Typeflag: tar.TypeSymlink, Linkname: e.link, Mode: 0o777}
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if e.link == "" {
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
		fh := &zip.FileHeader{Name: e.name}
		body := e.body
		if e.link != "" {
			fh.SetMode(os.ModeSymlink | 0o777)
			body = e.link
		}
		w, err := zw.CreateHeader(fh)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func assertNothingOutside(t *testing.T, root string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "dest" && e.Name() != "outside" && filepath.Ext(e.Name()) != ".gz" && filepath.Ext(e.Name()) != ".zip" {
			t.Errorf("unexpected file outside destDir: %s", e.Name())
		}
	}
	if out, _ := os.ReadDir(filepath.Join(root, "outside")); len(out) != 0 {
		t.Errorf("files written to outside dir: %v", out)
	}
}

func TestExtractServerBinaryRejectsMaliciousArchives(t *testing.T) {
	srv := serverBinaryName()
	cases := map[string][]archiveEntry{
		"dotdot":         {{name: "../" + srv, body: "x"}, {name: "../libevil.so", body: "x"}},
		"absolute":       {{name: "/tmp/libevil.so", body: "x"}, {name: srv, body: "x"}},
		"abs symlink":    {{name: "libevil.so", link: "OUTSIDE/libevil.so"}, {name: srv, body: "x"}},
		"dotdot symlink": {{name: "libevil.so", link: "../outside/libevil.so"}, {name: srv, body: "x"}},
		"write through":  {{name: srv, link: "OUTSIDE/victim"}, {name: srv, body: "pwned"}},
	}
	for name, entries := range cases {
		for _, ext := range []string{".tar.gz", ".zip"} {
			t.Run(name+ext, func(t *testing.T) {
				root := t.TempDir()
				outside := filepath.Join(root, "outside")
				if err := os.Mkdir(outside, 0o755); err != nil {
					t.Fatal(err)
				}
				resolved := make([]archiveEntry, len(entries))
				for i, e := range entries {
					if len(e.link) > 7 && e.link[:7] == "OUTSIDE" {
						e.link = outside + e.link[7:]
					}
					resolved[i] = e
				}
				archive := filepath.Join(root, "a"+ext)
				if ext == ".zip" {
					writeOrderedZip(t, archive, resolved)
				} else {
					writeOrderedTarGz(t, archive, resolved)
				}
				if err := extractServerBinary(archive, filepath.Join(root, "dest")); err == nil {
					t.Error("expected extraction to fail")
				}
				assertNothingOutside(t, root)
			})
		}
	}
}

func TestExtractServerBinaryRefusesPreexistingSymlink(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(root, "outside")
	dest := filepath.Join(root, "dest")
	for _, d := range []string{outside, dest} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	victim := filepath.Join(outside, "victim")
	if err := os.Symlink(victim, filepath.Join(dest, serverBinaryName())); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(root, "a.tar.gz")
	writeOrderedTarGz(t, archive, []archiveEntry{{name: serverBinaryName(), body: "pwned"}})
	if err := extractServerBinary(archive, dest); err == nil {
		t.Error("expected extraction to refuse writing through a symlink")
	}
	if _, err := os.Lstat(victim); !os.IsNotExist(err) {
		t.Error("victim file outside destDir was created")
	}
}

func TestValidateLlamaTag(t *testing.T) {
	for _, tag := range []string{"b1", "b11836"} {
		if err := validateLlamaTag(tag); err != nil {
			t.Errorf("validateLlamaTag(%q): %v", tag, err)
		}
	}
	for _, tag := range []string{"", "v1.0", "b1/../../x", "../b1", "b1?x", "b1#x", "b 1", "b12a"} {
		if err := validateLlamaTag(tag); err == nil {
			t.Errorf("validateLlamaTag(%q) = nil, want error", tag)
		}
	}
}

func TestLatestReleaseRejectsBadPinnedTag(t *testing.T) {
	t.Setenv(PinnedReleaseTagEnv, "../../evil")
	if _, err := NewFetcher(t.TempDir()).latestRelease(t.Context()); err == nil {
		t.Error("expected an invalid pinned tag to be rejected")
	}
}
