package convert

import (
	"encoding/xml"
	"fmt"
	"strings"
)

// convertDOCX streams word/document.xml and renders paragraphs (heading
// styles as Markdown headings) and tables (as Markdown tables) in
// document order. Elements are matched by local name regardless of
// namespace prefix.
func convertDOCX(path, name string) (Result, error) {
	o, err := openOOXML(path)
	if err != nil {
		return Result{}, fmt.Errorf("open docx %s: %w", name, err)
	}
	defer o.Close()

	b := newTextBuilder(MaxOutputBytes)
	var (
		para, cell     strings.Builder
		style          string
		inT            bool
		tblDepth       int
		rowIdx, nCells int
	)
	err = o.walkXML("word/document.xml", func(tok xml.Token) bool {
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				para.Reset()
				style = ""
			case "pStyle":
				style = attr(t, "val")
			case "t":
				inT = true
			case "tbl":
				tblDepth++
				if tblDepth == 1 {
					rowIdx = 0
					b.WriteString("\n")
				}
			case "tr":
				if tblDepth == 1 {
					nCells = 0
					b.WriteString("|")
				}
			case "tc":
				if tblDepth == 1 {
					cell.Reset()
				}
			}
		case xml.CharData:
			if inT {
				para.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "p":
				text := strings.TrimSpace(para.String())
				switch {
				case text == "":
				case tblDepth > 0:
					if cell.Len() > 0 {
						cell.WriteString(" ")
					}
					cell.WriteString(text)
				case strings.HasPrefix(style, "Heading"):
					level := 2
					if n := style[len("Heading"):]; len(n) > 0 && n[0] >= '1' && n[0] <= '6' {
						level = 1 + int(n[0]-'0')
					}
					fmt.Fprintf(b, "\n%s %s\n\n", strings.Repeat("#", level), text)
				default:
					b.WriteString(text)
					b.WriteString("\n\n")
				}
			case "tc":
				if tblDepth == 1 {
					b.WriteString(" ")
					b.WriteString(cell.String())
					b.WriteString(" |")
					nCells++
				}
			case "tr":
				if tblDepth == 1 {
					b.WriteString("\n")
					if rowIdx == 0 {
						b.WriteString("|" + strings.Repeat(" --- |", nCells) + "\n")
					}
					rowIdx++
				}
			case "tbl":
				tblDepth--
				if tblDepth == 0 {
					b.WriteString("\n")
				}
			}
		}
		return !b.Full()
	})
	res := Result{FileName: name, Kind: "docx", Text: strings.TrimSpace(b.String()), Truncated: b.Full()}
	if err != nil {
		if b.Len() == 0 {
			return Result{}, fmt.Errorf("docx %s: %w", name, err)
		}
		res.Warnings = append(res.Warnings, err.Error())
		res.Truncated = true
	}
	return res, nil
}
