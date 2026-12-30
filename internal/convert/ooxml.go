package convert

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
)

// errLimit is wrapped by every error caused by a resource limit.
var errLimit = errors.New("conversion limit exceeded")

// ooxmlDoc reads parts of one OOXML package (docx/xlsx/pptx) under a
// per-part and a cumulative decompression budget, and a cumulative XML
// element budget, so a small crafted file can't exhaust memory or CPU.
type ooxmlDoc struct {
	*zip.ReadCloser
	files     map[string]*zip.File
	remaining int64
	elems     int
}

func openOOXML(path string) (*ooxmlDoc, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	o := &ooxmlDoc{ReadCloser: r, files: make(map[string]*zip.File, len(r.File)), remaining: maxOOXMLTotalBytes}
	for _, f := range r.File {
		o.files[f.Name] = f
	}
	return o, nil
}

type cappedReader struct {
	r    io.Reader
	n    int64
	doc  *ooxmlDoc
	name string
}

func (c *cappedReader) Read(p []byte) (int, error) {
	lim := min(c.n, c.doc.remaining)
	if int64(len(p)) > lim+1 {
		p = p[:lim+1]
	}
	k, err := c.r.Read(p)
	if int64(k) > lim {
		if c.n <= c.doc.remaining {
			return 0, fmt.Errorf("member %q exceeds %d bytes decompressed (possible zip bomb): %w", c.name, maxZipMemberBytes, errLimit)
		}
		return 0, fmt.Errorf("document exceeds %d bytes decompressed in total (possible zip bomb): %w", maxOOXMLTotalBytes, errLimit)
	}
	c.n -= int64(k)
	c.doc.remaining -= int64(k)
	return k, err
}

func (o *ooxmlDoc) open(name string) (io.ReadCloser, error) {
	f, ok := o.files[name]
	if !ok {
		return nil, fmt.Errorf("member %q not found in archive", name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{&cappedReader{r: rc, n: maxZipMemberBytes, doc: o, name: name}, rc}, nil
}

func (o *ooxmlDoc) readAll(name string) ([]byte, error) {
	rc, err := o.open(name)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// walkXML streams the tokens of one part to fn, enforcing the element
// and depth caps. fn returns false to stop early.
func (o *ooxmlDoc) walkXML(name string, fn func(tok xml.Token) bool) error {
	rc, err := o.open(name)
	if err != nil {
		return err
	}
	defer rc.Close()
	d := xml.NewDecoder(rc)
	depth := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		switch tok.(type) {
		case xml.StartElement:
			o.elems++
			depth++
			if o.elems > maxXMLElements || depth > maxXMLDepth {
				return fmt.Errorf("%s: more than %d XML elements or %d levels of nesting: %w", name, maxXMLElements, maxXMLDepth, errLimit)
			}
		case xml.EndElement:
			depth--
		}
		if !fn(tok) {
			return nil
		}
	}
}

func attr(se xml.StartElement, local string) string {
	for _, a := range se.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}
