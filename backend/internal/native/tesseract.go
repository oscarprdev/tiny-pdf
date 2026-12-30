package native

import "time"

// Tesseract reads the text in a picture: "in/page.png", "out/page", "-l",
// "eng+spa", "pdf". The languages in the image are eng and spa.
type Tesseract struct{}

func (Tesseract) Name() string    { return "Tesseract" }
func (Tesseract) Paths() []string { return inBin("tesseract") }
func (Tesseract) Setup(string) Setup {
	return Setup{
		Env:    []string{"OMP_THREAD_LIMIT=1"}, // more threads barely help one page, and starve the server
		Limits: Limits{Time: 2 * time.Minute},
	}
}
