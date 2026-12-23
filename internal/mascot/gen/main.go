// Command gen writes the Swift and TypeScript mascot sprites generated
// from mascot/*.svg. Run with `go generate ./internal/mascot`.
package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/furaxdev/runyx/internal/mascot"
)

func main() {
	root := filepath.Join("..", "..") // go generate runs in internal/mascot
	sp, err := mascot.Load(filepath.Join(root, "mascot"))
	if err != nil {
		log.Fatal(err)
	}
	for rel, content := range sp.Outputs() {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
