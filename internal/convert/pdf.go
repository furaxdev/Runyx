package convert

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

// pdfTimeout is a backstop for inputs that make the PDF library spin.
// On timeout the extraction goroutine (and its open file) is leaked: the
// library takes no context, so it cannot be cancelled.
var pdfTimeout = 30 * time.Second

var errPDFTree = errors.New("malformed PDF page tree (cyclic or too deep)")

// convertPDF extracts text page by page, keeping page boundaries as
// Markdown headings so citations (item 16) can point at a page number.
func convertPDF(path, name string) (Result, error) {
	type outcome struct {
		res Result
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- outcome{err: fmt.Errorf("parse pdf %s: %v", name, p)}
			}
		}()
		res, err := extractPDF(path, name)
		done <- outcome{res, err}
	}()
	timer := time.NewTimer(pdfTimeout)
	defer timer.Stop()
	select {
	case o := <-done:
		return o.res, o.err
	case <-timer.C:
		return Result{}, fmt.Errorf("pdf %s: text extraction exceeded %v, giving up", name, pdfTimeout)
	}
}

func extractPDF(path, name string) (Result, error) {
	f, r, err := pdf.Open(path)
	if err != nil {
		return Result{}, fmt.Errorf("open pdf %s: %w", name, err)
	}
	defer f.Close()

	pages, truncated, err := pdfPages(r)
	if err != nil {
		return Result{}, fmt.Errorf("pdf %s: %w", name, err)
	}

	b := newTextBuilder(MaxOutputBytes)
	var warnings []string
	if truncated {
		warnings = append(warnings, fmt.Sprintf("only the first %d pages were converted", maxPDFPages))
	}
	for i, page := range pages {
		if b.Full() {
			break
		}
		text, err := pageText(page)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("page %d: %v", i+1, err))
			continue
		}
		fmt.Fprintf(b, "## Page %d\n\n", i+1)
		b.WriteString(strings.TrimSpace(text))
		b.WriteString("\n\n")
	}

	if b.Len() == 0 {
		warnings = append(warnings, "no extractable text found (the PDF may be scanned images — OCR is not yet wired into this path, see docs/BLOCKED.md)")
	}

	return Result{FileName: name, Kind: "pdf", Text: b.String(), Truncated: truncated || b.Full(), Warnings: warnings}, nil
}

// pdfPages walks the page tree itself (instead of the library's
// Reader.Page, which loops forever on a cyclic /Kids) with depth and
// node budgets.
func pdfPages(r *pdf.Reader) (pages []pdf.Page, truncated bool, err error) {
	visits := 0
	var walk func(v pdf.Value, depth int) error
	walk = func(v pdf.Value, depth int) error {
		visits++
		if depth > maxPDFTreeDepth || visits > maxPDFTreeNodes {
			return errPDFTree
		}
		switch v.Key("Type").Name() {
		case "Page":
			if len(pages) >= maxPDFPages {
				truncated = true
				return nil
			}
			pages = append(pages, pdf.Page{V: v})
		case "Pages":
			kids := v.Key("Kids")
			for i := 0; i < kids.Len() && !truncated; i++ {
				if err := walk(kids.Index(i), depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	err = walk(r.Trailer().Key("Root").Key("Pages"), 0)
	return pages, truncated, err
}

func pageText(page pdf.Page) (text string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%v", p)
		}
	}()
	// The library resolves inherited attributes by following /Parent
	// with no cycle check; refuse pages whose chain doesn't terminate.
	v := page.V
	for depth := 0; !v.IsNull(); depth++ {
		if depth > maxPDFTreeDepth {
			return "", errPDFTree
		}
		v = v.Key("Parent")
	}
	return page.GetPlainText(nil)
}
