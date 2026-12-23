package convert

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Resource limits for converting untrusted uploads. Every converter's
// output, and every input it decompresses or parses, is bounded here.
const (
	MaxOutputBytes = 16 << 20 // text produced by any converter
	MaxChunks      = 2000     // pieces returned by Chunk

	maxZipMemberBytes  = 20 << 20 // decompressed size of one OOXML part
	maxOOXMLTotalBytes = 50 << 20 // decompressed size of all parts of one document
	maxXMLElements     = 1_000_000
	maxXMLDepth        = 256
	maxSheets          = 100
	maxSlides          = 1000

	maxPDFPages     = 2000
	maxPDFTreeDepth = 64
	maxPDFTreeNodes = 10 * maxPDFPages

	maxArchiveMembers       = 200 // text members inlined from a .zip
	maxArchiveInlineBytes   = 5 << 20
	maxArchiveInlinePerFile = 50_000
	maxArchiveListed        = 2000
)

// textBuilder is a strings.Builder that silently stops growing at max
// bytes and remembers that it did.
type textBuilder struct {
	b         strings.Builder
	max       int
	truncated bool
}

func newTextBuilder(max int) *textBuilder { return &textBuilder{max: max} }

func (t *textBuilder) WriteString(s string) {
	room := t.max - t.b.Len()
	if len(s) > room {
		s = s[:max(room, 0)]
		t.truncated = true
	}
	t.b.WriteString(s)
}

func (t *textBuilder) Write(p []byte) (int, error) {
	n := len(p)
	room := t.max - t.b.Len()
	if n > room {
		p = p[:max(room, 0)]
		t.truncated = true
	}
	t.b.Write(p)
	return n, nil
}

func (t *textBuilder) Len() int   { return t.b.Len() }
func (t *textBuilder) Full() bool { return t.truncated }

func (t *textBuilder) String() string { return trimPartialRune(t.b.String()) }

func trimPartialRune(s string) string {
	for i := len(s) - 1; i >= 0 && i >= len(s)-utf8.UTFMax; i-- {
		if utf8.RuneStart(s[i]) {
			if !utf8.FullRuneInString(s[i:]) {
				return s[:i]
			}
			break
		}
	}
	return s
}

// capResult enforces MaxOutputBytes on any Result and surfaces truncation.
func capResult(res Result) Result {
	if len(res.Text) > MaxOutputBytes {
		res.Text = trimPartialRune(res.Text[:MaxOutputBytes])
		res.Truncated = true
	}
	if res.Truncated {
		res.Warnings = append(res.Warnings, fmt.Sprintf("content truncated: file exceeds conversion limits (max %d MiB of text)", MaxOutputBytes>>20))
	}
	return res
}
