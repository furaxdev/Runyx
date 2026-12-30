package convert

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeZipBytes(t *testing.T, path string, files []string, contents [][]byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for i, name := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(contents[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func measure(t *testing.T, fn func()) {
	t.Helper()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	fn()
	runtime.ReadMemStats(&after)
	t.Logf("elapsed=%v TotalAlloc=%dMB HeapSys=%dMB", time.Since(start), (after.TotalAlloc-before.TotalAlloc)>>20, after.HeapSys>>20)
}

func TestXLSXSharedStringAmplificationIsCapped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bomb.xlsx")
	sst := fmt.Appendf(nil, "<sst><si><t>%s</t></si></sst>", strings.Repeat("A", 1<<20))
	sheet := []byte("<worksheet><sheetData><row>" + strings.Repeat(`<c t="s"><v>0</v></c>`, 300) + "</row></sheetData></worksheet>")
	writeZipBytes(t, path, []string{"xl/sharedStrings.xml", "xl/worksheets/sheet1.xml"}, [][]byte{sst, sheet})

	var res Result
	var err error
	measure(t, func() { res, err = File(path) })
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Text) > MaxOutputBytes {
		t.Errorf("text = %d bytes, want <= %d", len(res.Text), MaxOutputBytes)
	}
	if !res.Truncated {
		t.Error("Truncated not set")
	}
}

func TestOOXMLElementFloodIsBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cells.xlsx")
	var b bytes.Buffer
	b.WriteString("<worksheet><sheetData><row>")
	b.Write(bytes.Repeat([]byte("<c/>"), 4*maxXMLElements))
	b.WriteString("</row></sheetData></worksheet>")
	writeZipBytes(t, path, []string{"xl/worksheets/sheet1.xml"}, [][]byte{b.Bytes()})

	var res Result
	var err error
	measure(t, func() { res, err = File(path) })
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) == 0 {
		t.Error("expected a warning about the element cap")
	}
}

func TestOOXMLMemberCapAndTotalBudget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.pptx")
	slide := []byte("<sld><t>" + strings.Repeat("x", maxZipMemberBytes/2) + "</t></sld>")
	var names []string
	var contents [][]byte
	for i := 1; i <= 4; i++ {
		names = append(names, fmt.Sprintf("ppt/slides/slide%d.xml", i))
		contents = append(contents, slide)
	}
	names = append(names, "ppt/slides/slide9.xml")
	contents = append(contents, []byte("<sld>"+strings.Repeat("y", maxZipMemberBytes+1)+"</sld>"))
	writeZipBytes(t, path, names, contents)

	o, err := openOOXML(path)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	if _, err := o.readAll("ppt/slides/slide9.xml"); err == nil {
		t.Error("member over the per-member cap was read")
	}
	var total int
	var budgetErr error
	for i := 1; i <= 4; i++ {
		data, err := o.readAll(fmt.Sprintf("ppt/slides/slide%d.xml", i))
		if err != nil {
			budgetErr = err
			break
		}
		total += len(data)
	}
	if budgetErr == nil || total > maxOOXMLTotalBytes {
		t.Errorf("cumulative budget not enforced: read %d bytes, err=%v", total, budgetErr)
	}
}

func TestPPTXSlideCountIsCapped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "many.pptx")
	var names []string
	var contents [][]byte
	for i := 1; i <= maxSlides+5; i++ {
		names = append(names, fmt.Sprintf("ppt/slides/slide%d.xml", i))
		contents = append(contents, []byte("<sld><txBody><p><r><t>s</t></r></p></txBody></sld>"))
	}
	writeZipBytes(t, path, names, contents)
	res, err := File(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Text, fmt.Sprintf("## Slide %d\n", maxSlides+1)) || !res.Truncated {
		t.Errorf("slide cap not enforced (truncated=%v)", res.Truncated)
	}
}

func cyclicPDF() []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [2 0 R] /Count 1 >>",
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	var offs []int
	for i, o := range objs {
		offs = append(offs, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return out.Bytes()
}

func TestCyclicPDFPageTreeTerminates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cycle.pdf")
	if err := os.WriteFile(path, cyclicPDF(), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := File(path)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("expected an error for a cyclic page tree")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("PDF conversion did not terminate")
	}
}

func TestPDFTimeoutBackstop(t *testing.T) {
	old := pdfTimeout
	pdfTimeout = time.Nanosecond
	defer func() { pdfTimeout = old }()
	if _, err := File("testdata/sample.pdf"); err == nil || !strings.Contains(err.Error(), "exceeded") {
		t.Errorf("expected timeout error, got %v", err)
	}
}

func TestArchiveInliningIsCapped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "many.zip")
	data := bytes.Repeat([]byte("B"), 50_000)
	var names []string
	var contents [][]byte
	for i := 0; i < 2*maxArchiveMembers; i++ {
		names = append(names, fmt.Sprintf("%d.txt", i))
		contents = append(contents, data)
	}
	writeZipBytes(t, path, names, contents)
	var res Result
	var err error
	measure(t, func() { res, err = File(path) })
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(res.Text, "\n### "); n > maxArchiveMembers {
		t.Errorf("inlined %d members, want <= %d", n, maxArchiveMembers)
	}
	if len(res.Text) > maxArchiveInlineBytes+1<<20 || !res.Truncated {
		t.Errorf("text=%d truncated=%v", len(res.Text), res.Truncated)
	}
}

func TestChunkCountIsCapped(t *testing.T) {
	text := strings.Repeat(strings.Repeat("z", 90)+"\n\n", 3*MaxChunks)
	if n := len(Chunk(text, 100, 10)); n > MaxChunks {
		t.Errorf("got %d chunks, want <= %d", n, MaxChunks)
	}
	if n := len(Chunk(strings.Repeat("z", 300*MaxChunks), 100, 10)); n > MaxChunks {
		t.Errorf("hard split: got %d chunks, want <= %d", n, MaxChunks)
	}
}

func TestTextBuilderTruncatesOnRuneBoundary(t *testing.T) {
	b := newTextBuilder(5)
	b.WriteString("abcd")
	b.WriteString("é!")
	if b.String() != "abcd" || !b.truncated {
		t.Errorf("got %q truncated=%v", b.String(), b.truncated)
	}
}
