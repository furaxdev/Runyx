package convert

import (
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// convertXLSX renders every sheet as a Markdown table. Workbook
// relationships (sheetN.xml <-> sheet name) are approximated by file
// order, which matches Excel's own default save order in the vast
// majority of real files; exact r:id resolution via
// xl/_rels/workbook.xml.rels is a known gap if a file was hand-edited.
func convertXLSX(path, name string) (Result, error) {
	o, err := openOOXML(path)
	if err != nil {
		return Result{}, fmt.Errorf("open xlsx %s: %w", name, err)
	}
	defer o.Close()

	var warnings []string
	truncated := false
	warn := func(err error) {
		warnings = append(warnings, err.Error())
		truncated = truncated || errors.Is(err, errLimit)
	}

	var sheetNames []string
	if _, ok := o.files["xl/workbook.xml"]; ok {
		if err := o.walkXML("xl/workbook.xml", func(tok xml.Token) bool {
			if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "sheet" {
				sheetNames = append(sheetNames, attr(se, "name"))
			}
			return len(sheetNames) < maxSheets
		}); err != nil {
			warn(err)
		}
	}

	var sst []string
	if _, ok := o.files["xl/sharedStrings.xml"]; ok {
		var cur strings.Builder
		inT, skip := false, 0
		if err := o.walkXML("xl/sharedStrings.xml", func(tok xml.Token) bool {
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "si":
					cur.Reset()
				case "t":
					inT = true
				case "rPh":
					skip++
				}
			case xml.CharData:
				if inT && skip == 0 {
					cur.Write(t)
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "si":
					sst = append(sst, cur.String())
				case "t":
					inT = false
				case "rPh":
					skip--
				}
			}
			return true
		}); err != nil {
			warn(err)
		}
	}

	var sheetFiles []string
	for _, f := range o.File {
		if strings.HasPrefix(f.Name, "xl/worksheets/sheet") && strings.HasSuffix(f.Name, ".xml") {
			sheetFiles = append(sheetFiles, f.Name)
		}
	}
	if len(sheetFiles) > maxSheets {
		warnings = append(warnings, fmt.Sprintf("only the first %d of %d sheets were converted", maxSheets, len(sheetFiles)))
		sheetFiles = sheetFiles[:maxSheets]
		truncated = true
	}

	b := newTextBuilder(MaxOutputBytes)
	for i, sf := range sheetFiles {
		if b.Full() {
			break
		}
		title := sf
		if i < len(sheetNames) {
			title = sheetNames[i]
		}
		fmt.Fprintf(b, "## %s\n\n", title)
		var (
			val           strings.Builder
			cellType      string
			inV, inT      bool
			rowIdx, cells int
		)
		err := o.walkXML(sf, func(tok xml.Token) bool {
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "row":
					cells = 0
					b.WriteString("|")
				case "c":
					cellType = attr(t, "t")
					val.Reset()
				case "v":
					inV = true
				case "t":
					inT = true
				}
			case xml.CharData:
				if inV || (inT && cellType == "inlineStr") {
					val.Write(t)
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "v":
					inV = false
				case "t":
					inT = false
				case "c":
					v := val.String()
					if cellType == "s" {
						if idx, err := strconv.Atoi(v); err == nil && idx >= 0 && idx < len(sst) {
							v = sst[idx]
						}
					}
					b.WriteString(" ")
					b.WriteString(v)
					b.WriteString(" |")
					cells++
				case "row":
					b.WriteString("\n")
					if rowIdx == 0 {
						b.WriteString("|" + strings.Repeat(" --- |", cells) + "\n")
					}
					rowIdx++
				}
			}
			return !b.Full()
		})
		if err != nil {
			warn(err)
			if errors.Is(err, errLimit) {
				break
			}
		}
		b.WriteString("\n")
	}

	return Result{FileName: name, Kind: "xlsx", Text: strings.TrimSpace(b.String()), Truncated: truncated || b.Full(), Warnings: warnings}, nil
}
