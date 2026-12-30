package native

// The tools of NSS, which make the database of certificates PDFSig signs with.
// The database is a few files, so it goes from one run to the next as the
// Result.Files of one and the Files of the other.

// Certutil makes and changes a database: "-N", "-d", "sql:out",
// "--empty-password".
type Certutil struct{}

func (Certutil) Name() string       { return "certutil" }
func (Certutil) Paths() []string    { return inBin("certutil") }
func (Certutil) Setup(string) Setup { return Setup{} }

// PK12Util puts a .p12 file in a database. The password of the file goes in
// Secrets: "-i", "in/id.p12", "-d", "sql:out", "-w", "secret/password".
type PK12Util struct{}

func (PK12Util) Name() string       { return "pk12util" }
func (PK12Util) Paths() []string    { return inBin("pk12util") }
func (PK12Util) Setup(string) Setup { return Setup{} }
