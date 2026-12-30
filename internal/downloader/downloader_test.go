package downloader

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

var staticModTime = time.Unix(0, 0)

func newReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }

func testContent(n int) []byte {
	b := make([]byte, n)
	r := rand.New(rand.NewSource(42))
	r.Read(b)
	return b
}

func rangeServer(t *testing.T, content []byte) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		http.ServeContent(w, r, "model.gguf", staticModTime, newReader(content))
	}))
}

func TestDownloadSingleStream(t *testing.T) {
	content := testContent(64 * 1024)
	srv := rangeServer(t, content)
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "out.bin")
	sum := sha256.Sum256(content)
	err := Download(context.Background(), srv.Client(), srv.URL, dest, Options{
		Concurrency:    1,
		ExpectedSHA256: hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	got, _ := os.ReadFile(dest)
	if string(got) != string(content) {
		t.Error("downloaded content mismatch")
	}
}

func TestDownloadChunkedParallel(t *testing.T) {
	content := testContent(512 * 1024)
	srv := rangeServer(t, content)
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "out.bin")
	sum := sha256.Sum256(content)
	var lastProgress Progress
	err := Download(context.Background(), srv.Client(), srv.URL, dest, Options{
		Concurrency:    4,
		ExpectedSHA256: hex.EncodeToString(sum[:]),
		OnProgress:     func(p Progress) { lastProgress = p },
	})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	got, _ := os.ReadFile(dest)
	if string(got) != string(content) {
		t.Error("downloaded content mismatch")
	}
	if lastProgress.Total != int64(len(content)) {
		t.Errorf("progress total = %d, want %d", lastProgress.Total, len(content))
	}
}

func TestDownloadChecksumMismatch(t *testing.T) {
	content := testContent(1024)
	srv := rangeServer(t, content)
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "out.bin")
	err := Download(context.Background(), srv.Client(), srv.URL, dest, Options{
		Concurrency:    1,
		ExpectedSHA256: "0000000000000000000000000000000000000000000000000000000000000000",
	})
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("err = %v, want ErrChecksumMismatch", err)
	}
	for _, p := range []string{dest, partPath(dest), statePath(partPath(dest))} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s should not exist after a checksum mismatch", p)
		}
	}
}

func TestFileURLEscapesSegments(t *testing.T) {
	got := FileURL("owner/repo", "q4/x#y?.gguf")
	want := HFAPIBase + "/owner/repo/resolve/main/q4/x%23y%3F.gguf"
	if got != want {
		t.Errorf("FileURL = %q, want %q", got, want)
	}
}

func TestDownloadResumesPartialFile(t *testing.T) {
	content := testContent(128 * 1024)
	srv := rangeServer(t, content)
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "out.bin")
	part := partPath(dest)
	// Simulate a previous partial download.
	if err := os.WriteFile(part, content[:1000], 0o644); err != nil {
		t.Fatal(err)
	}

	sum := sha256.Sum256(content)
	err := Download(context.Background(), srv.Client(), srv.URL, dest, Options{
		Concurrency:    1,
		ExpectedSHA256: hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	got, _ := os.ReadFile(dest)
	if len(got) != len(content) {
		t.Fatalf("resumed file length = %d, want %d", len(got), len(content))
	}
	if string(got) != string(content) {
		t.Error("resumed content mismatch")
	}
}

// misbehavingServer advertises len(content) bytes with range support,
// then answers every GET with status and body from respond.
func misbehavingServer(content []byte, respond func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", strconv.Itoa(len(content)))
			return
		}
		respond(w, r)
	}))
}

func TestDownloadRejectsOversizedBodyOnIgnoredRange(t *testing.T) {
	content := testContent(64 * 1024)
	oversized := append(append([]byte{}, content...), testContent(1<<20)...)
	srv := misbehavingServer(content, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write(oversized)
	})
	defer srv.Close()

	for _, conc := range []int{1, 4} {
		dest := filepath.Join(t.TempDir(), "out.bin")
		err := Download(context.Background(), srv.Client(), srv.URL, dest, Options{Concurrency: conc})
		if err == nil {
			t.Fatalf("concurrency %d: expected an error for an oversized body", conc)
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Errorf("concurrency %d: dest should not exist", conc)
		}
		if _, err := os.Stat(partPath(dest)); !os.IsNotExist(err) {
			t.Errorf("concurrency %d: oversized .part should be removed", conc)
		}
	}
}

func TestDownloadFallsBackToSingleStreamWhenRangeIgnored(t *testing.T) {
	content := testContent(256 * 1024)
	srv := misbehavingServer(content, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write(content)
	})
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "out.bin")
	if err := Download(context.Background(), srv.Client(), srv.URL, dest, Options{Concurrency: 4}); err != nil {
		t.Fatalf("Download: %v", err)
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, content) {
		t.Error("content mismatch after fallback")
	}
}

func TestFetchRangeBoundsPartialContentBody(t *testing.T) {
	content := testContent(256 * 1024)
	srv := misbehavingServer(content, func(w http.ResponseWriter, r *http.Request) {
		var start, end int
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end)
		w.WriteHeader(http.StatusPartialContent)
		w.Write(content[start : end+1])
		w.Write(bytes.Repeat([]byte{0xff}, 4096))
	})
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "out.bin")
	if err := Download(context.Background(), srv.Client(), srv.URL, dest, Options{Concurrency: 4}); err != nil {
		t.Fatalf("Download: %v", err)
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, content) {
		t.Error("extra bytes past the requested range leaked into the file")
	}
}
