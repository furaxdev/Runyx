package websearch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestSearchRealDuckDuckGo hits the real network. It's a genuine
// end-to-end test per this project's "real tests, no fake servers for
// the thing being verified" rule, but it's inherently flaky if DNS/the
// network/DDG's markup changes, so it's skippable via -short. It's
// also skipped (not failed) if DuckDuckGo serves its bot-challenge
// page instead of results -- see TestSearchDetectsBotChallenge and
// ErrBotChallenge's doc comment: that's DuckDuckGo blocking this
// network's IP as automated traffic, not a bug this package could fix
// by changing its parsing.
func TestSearchRealDuckDuckGo(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping network test in -short mode")
	}
	c := &Client{}
	var results []Result
	var err error
	// This sandbox's egress proxy to lite.duckduckgo.com is flaky
	// (intermittent resets/handshake timeouts/empty pages unrelated to
	// this package's own logic); retry a few times before failing.
	for attempt := 0; attempt < 4; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		results, err = c.Search(ctx, "golang programming", 5)
		cancel()
		if err == nil && len(results) > 0 {
			break
		}
		if errors.Is(err, ErrBotChallenge) {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if errors.Is(err, ErrBotChallenge) {
		t.Skipf("DuckDuckGo is serving its bot-challenge page from this network, not a code bug: %v", err)
	}
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected at least one real search result")
	}
	for _, r := range results {
		if r.Title == "" || r.URL == "" {
			t.Errorf("incomplete result: %+v", r)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("result URL not unwrapped to a direct link: %q", r.URL)
		}
	}
	block := AsContextBlock(results)
	if !strings.Contains(block, "untrusted external content") {
		t.Error("context block must self-label as untrusted per §7")
	}
}

// TestSearchDetectsBotChallenge proves the detection itself with a
// fake server serving a shortened real excerpt of DuckDuckGo's actual
// bot-challenge page (observed live: HTTP 202, body asking the visitor
// to pick squares containing a duck) -- unlike TestSearchRealDuckDuckGo
// above, this doesn't depend on the real network or on whether
// DuckDuckGo happens to be challenging this run.
func TestSearchDetectsBotChallenge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`<!DOCTYPE html><html><body>
			<h1>Unfortunately, bots use DuckDuckGo too</h1>
			<p>Please complete the following challenge to confirm this search
			was made by a human.</p>
		</body></html>`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL + "/"}
	_, err := c.Search(context.Background(), "golang programming", 5)
	if !errors.Is(err, ErrBotChallenge) {
		t.Fatalf("Search() error = %v, want ErrBotChallenge", err)
	}
}

func TestCleanDDGLinkUnwrapsRedirect(t *testing.T) {
	wrapped := "//duckduckgo.com/l/?uddg=https%3A%2F%2Fgolang.org%2F&rut=abc"
	got := cleanDDGLink(wrapped)
	if got != "https://golang.org/" {
		t.Errorf("cleanDDGLink(%q) = %q, want https://golang.org/", wrapped, got)
	}
}

func TestCleanDDGLinkPassesThroughDirect(t *testing.T) {
	direct := "https://example.com/page"
	if got := cleanDDGLink(direct); got != direct {
		t.Errorf("cleanDDGLink(direct) = %q, want unchanged", got)
	}
}

func TestCleanTextStripsTagsAndEntities(t *testing.T) {
	got := cleanText("<b>Go</b> &amp; friends")
	if got != "Go & friends" {
		t.Errorf("cleanText = %q", got)
	}
}

func TestAsContextBlockEmptyForNoResults(t *testing.T) {
	if got := AsContextBlock(nil); got != "" {
		t.Errorf("expected empty block for no results, got %q", got)
	}
}

func TestSearchSendsGenericUserAgent(t *testing.T) {
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}
	_, _ = c.Search(context.Background(), "q", 1)
	if ua == "" || strings.Contains(strings.ToLower(ua), "runyx") || strings.Contains(ua, "github.com") {
		t.Errorf("User-Agent %q identifies Runyx", ua)
	}
}
