package codesession

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/furaxdev/runyx/internal/secretscan"
	"github.com/furaxdev/runyx/internal/tools"
)

// within reports whether path is root or inside it.
func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}

// resolveIn turns a model-supplied path into an absolute path that is
// guaranteed (symlinks resolved) to stay inside dir and outside .git.
func resolveIn(dir, rel string) (string, error) {
	if strings.ContainsRune(rel, 0) {
		return "", errors.New("invalid path")
	}
	if rel == "" {
		rel = "."
	}
	p := rel
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	p = filepath.Clean(p)
	for _, part := range strings.Split(p, string(filepath.Separator)) {
		if part == ".git" {
			return "", errors.New("the .git folder is off limits")
		}
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	real, err := evalExisting(p)
	if err != nil {
		return "", err
	}
	if !within(realDir, real) {
		return "", fmt.Errorf("%q is outside the project folder", rel)
	}
	return real, nil
}

// evalExisting resolves symlinks in the longest existing prefix of p and
// appends the rest, so a path to a file not created yet is still checked.
func evalExisting(p string) (string, error) {
	var rest []string
	cur := p
	for {
		if _, err := os.Lstat(cur); err == nil {
			real, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", err
			}
			return filepath.Join(append([]string{real}, rest...)...), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p, nil
		}
		rest = append([]string{filepath.Base(cur)}, rest...)
		cur = parent
	}
}

// readRedacted reads up to limit bytes of a text file, with secrets redacted.
func readRedacted(p string, limit int64) (string, error) {
	info, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errors.New("that is a folder; use list_dir")
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", errors.New("binary file, not shown")
	}
	out, _ := secretscan.Redact(string(data))
	if info.Size() > limit {
		out += fmt.Sprintf("\n… (truncated, %d bytes total)", info.Size())
	}
	return out, nil
}

// HTTPChat returns a ChatFunc that calls /v1/chat/completions (non
// streaming, with tools) on the llama-server instance resolve returns
// for the model.
func HTTPChat(client *http.Client, resolve func(ctx context.Context, model string) (string, error)) ChatFunc {
	if client == nil {
		client = http.DefaultClient
	}
	return func(ctx context.Context, model string, msgs []Message, defs []tools.Def) (Message, error) {
		baseURL, err := resolve(ctx, model)
		if err != nil {
			return Message{}, err
		}
		payload := map[string]any{"model": model, "messages": msgs, "stream": false}
		if len(defs) > 0 {
			payload["tools"] = defs
		}
		if n := maxTokensFrom(ctx); n > 0 {
			payload["max_tokens"] = n
		}
		body, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/chat/completions", bytes.NewReader(body))
		if err != nil {
			return Message{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return Message{}, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if err != nil {
			return Message{}, err
		}
		if resp.StatusCode != http.StatusOK {
			return Message{}, fmt.Errorf("model error %d: %s", resp.StatusCode, truncate(string(raw), 300))
		}
		var parsed struct {
			Choices []struct {
				Message Message `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return Message{}, err
		}
		if len(parsed.Choices) == 0 {
			return Message{}, errors.New("the model returned no answer")
		}
		return parsed.Choices[0].Message, nil
	}
}
