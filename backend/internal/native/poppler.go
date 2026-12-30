package native

// The programs of Poppler.

// PDFToPPM draws pages as pictures: "-r", "150", "-png", "in/a.pdf", "out/page".
type PDFToPPM struct{}

func (PDFToPPM) Name() string       { return "pdftoppm" }
func (PDFToPPM) Paths() []string    { return inBin("pdftoppm") }
func (PDFToPPM) Setup(string) Setup { return Setup{} }

// PDFToCairo draws pages as pictures or as SVG, PS and PDF.
type PDFToCairo struct{}

func (PDFToCairo) Name() string       { return "pdftocairo" }
func (PDFToCairo) Paths() []string    { return inBin("pdftocairo") }
func (PDFToCairo) Setup(string) Setup { return Setup{} }

// PDFInfo prints what a PDF says about itself.
type PDFInfo struct{}

func (PDFInfo) Name() string       { return "pdfinfo" }
func (PDFInfo) Paths() []string    { return inBin("pdfinfo") }
func (PDFInfo) Setup(string) Setup { return Setup{} }

// PDFSig signs a PDF and checks the signatures in one. It never asks a server
// whether a certificate was revoked, as there is no network.
//
// Its options for passwords (-nss-pwd, -kpw) put them in the arguments, so don't
// use them. Give it a database without a password, made for the one run with
// Certutil and PK12Util, which is as private as the folder it is in.
type PDFSig struct{}

func (PDFSig) Name() string    { return "pdfsig" }
func (PDFSig) Paths() []string { return inBin("pdfsig") }
func (PDFSig) Setup(string) Setup {
	// It prints when a PDF was signed in local time, without saying which.
	return Setup{Args: []string{"-no-ocsp"}, Env: []string{"TZ=UTC"}}
}
