package convert

import (
	"encoding/xml"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// convertPPTX renders each slide's text frames as a Markdown section,
// one heading per slide, in slide order.
func convertPPTX(path, name string) (Result, error) {
	o, err := openOOXML(path)
	if err != nil {
		return Result{}, fmt.Errorf("open pptx %s: %w", name, err)
	}
	defer o.Close()

	type slideFile struct {
		num  int
		name string
	}
	var slides []slideFile
	for _, f := range o.File {
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			numStr := strings.TrimSuffix(strings.TrimPrefix(f.Name, "ppt/slides/slide"), ".xml")
			n, _ := strconv.Atoi(numStr)
			slides = append(slides, slideFile{num: n, name: f.Name})
		}
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].num < slides[j].num })

	var warnings []string
	truncated := false
	if len(slides) > maxSlides {
		warnings = append(warnings, fmt.Sprintf("only the first %d of %d slides were converted", maxSlides, len(slides)))
		slides = slides[:maxSlides]
		truncated = true
	}

	b := newTextBuilder(MaxOutputBytes)
	for _, sf := range slides {
		if b.Full() {
			break
		}
		fmt.Fprintf(b, "## Slide %d\n\n", sf.num)
		var line strings.Builder
		inBody, inT := 0, false
		err := o.walkXML(sf.name, func(tok xml.Token) bool {
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "txBody":
					inBody++
				case "p":
					line.Reset()
				case "t":
					inT = true
				}
			case xml.CharData:
				if inBody > 0 && inT {
					line.Write(t)
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "txBody":
					inBody--
				case "t":
					inT = false
				case "p":
					if inBody > 0 && strings.TrimSpace(line.String()) != "" {
						b.WriteString(line.String())
						b.WriteString("\n")
					}
				}
			}
			return !b.Full()
		})
		if err != nil {
			warnings = append(warnings, err.Error())
			if errors.Is(err, errLimit) {
				truncated = true
				break
			}
		}
		b.WriteString("\n")
	}

	return Result{FileName: name, Kind: "pptx", Text: strings.TrimSpace(b.String()), Truncated: truncated || b.Full(), Warnings: warnings}, nil
}
