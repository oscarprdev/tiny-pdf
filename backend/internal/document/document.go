// Package document is the editable text of a PDF that was converted: a list
// of blocks (paragraphs, headings, images) made of styled runs. It is what
// the app stores and lets the user edit, and what each file format (Word
// today) is written from, so a format never needs to read another format.
package document

import (
	"errors"
	"fmt"
	"math"
	"regexp"
)

// The kinds of block.
const (
	Paragraph = "p"
	Heading1  = "h1"
	Heading2  = "h2"
	Heading3  = "h3"
	Image     = "img"
)

// MaxBlocks keeps a document small enough to edit and to send in one request.
const MaxBlocks = 50000

// imageName is how a stored image is named: the object number it had in the
// PDF, and the format it is stored in.
var imageName = regexp.MustCompile(`^[0-9]+\.(png|jpg)$`)

// Document is what a PDF becomes: text that flows, with no page layout.
type Document struct {
	Source string  `json:"source"` // name of the PDF it came from
	Blocks []Block `json:"blocks"`
}

// Block is a paragraph, a heading or an image.
type Block struct {
	Kind   string  `json:"kind"`
	Runs   []Run   `json:"runs,omitempty"`   // the text, for every kind but Image
	Image  string  `json:"image,omitempty"`  // the file name of the image (Image)
	Width  float64 `json:"width,omitempty"`  // its size in points (Image)
	Height float64 `json:"height,omitempty"` // (Image)
}

// Run is a piece of text with one style. A tab or a line break inside Text is
// written as such.
type Run struct {
	Text      string `json:"text"`
	Bold      bool   `json:"bold,omitempty"`
	Italic    bool   `json:"italic,omitempty"`
	Underline bool   `json:"underline,omitempty"`
}

// Validate refuses what a format could not write. The document comes from
// the browser, so it is checked before it is stored.
func (d *Document) Validate() error {
	if len(d.Blocks) > MaxBlocks {
		return fmt.Errorf("document: too many blocks (max %d)", MaxBlocks)
	}
	for i, b := range d.Blocks {
		switch b.Kind {
		case Paragraph, Heading1, Heading2, Heading3:
			if b.Image != "" {
				return fmt.Errorf("document: block %d is text but names an image", i)
			}
		case Image:
			if !imageName.MatchString(b.Image) {
				return fmt.Errorf("document: block %d has an invalid image name", i)
			}
			if !finite(b.Width) || !finite(b.Height) || b.Width <= 0 || b.Height <= 0 {
				return fmt.Errorf("document: block %d has an invalid image size", i)
			}
		default:
			return fmt.Errorf("document: block %d has an unknown kind %q", i, b.Kind)
		}
	}
	return nil
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// ValidImageName reports whether name can be an image of a document.
func ValidImageName(name string) bool { return imageName.MatchString(name) }

// ImageSource gives the bytes of an image of the document by its name.
type ImageSource func(name string) ([]byte, error)

// Exporter writes a document as the bytes of a file format. Each format is
// one type that implements it, and the server receives the ones it offers
// through its constructor.
type Exporter interface {
	Extension() string   // without the dot: "docx"
	ContentType() string // the MIME type of the file
	Export(d *Document, images ImageSource) ([]byte, error)
}

var (
	// ErrEmpty is returned when there is nothing to write.
	ErrEmpty = errors.New("document: nothing to write")
	// ErrTooLarge is returned when there is more than the format, or the caller, takes.
	ErrTooLarge = errors.New("document: too large")
)
