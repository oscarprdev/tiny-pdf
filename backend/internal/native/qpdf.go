package native

// QPDF rewrites PDFs: encryption, structure, compression. It exits with 3 when
// it worked with a warning. A password goes in a file of arguments of its own:
// Secrets{"args": "--password=…"} and the argument "@secret/args".
type QPDF struct{}

func (QPDF) Name() string       { return "qpdf" }
func (QPDF) Paths() []string    { return inBin("qpdf") }
func (QPDF) Setup(string) Setup { return Setup{} }
