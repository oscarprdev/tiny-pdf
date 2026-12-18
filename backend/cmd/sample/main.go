// Command sample writes a small fillable PDF for trying tiny-pdf.
package main

import (
	"log"
	"os"

	"tinypdf/internal/pdf"
)

func main() {
	out := "sample-form.pdf"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	if err := os.WriteFile(out, pdf.Sample(false), 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %s", out)
}
