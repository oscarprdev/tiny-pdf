package api

import (
	"time"

	"tinypdf/internal/native"
)

// Every limit of the API. What the parser allows a single file is in
// pdf/limits.go.

// Sizes and counts of requests.
const (
	maxUpload     = 25 << 20 // one uploaded PDF
	maxDocBody    = 16 << 20 // an edited document, as sent by the page
	maxSplitFiles = 100      // PDFs made by one split
	maxCombine    = 20       // PDFs added to the first by one request
	maxOrganize   = 500      // pages of a PDF to organize, and of the one it makes
	maxNameLength = 200      // characters of a file's new name
)

// Signing, see sign_draw.go.
const (
	maxSignPages   = 2000    // of the PDF
	maxDrawing     = 1 << 20 // the PNG of a drawn signature
	maxDrawingSide = 2400    // its width and height in pixels
	maxSignatures  = 50      // checked in one PDF

	maxCertificate         = 256 << 10 // a .p12 file
	maxCertificatePassword = 512       // bytes
	maxTrailingSpaces      = 2         // of the name of a certificate
)

// Watermarks. What a picture may measure is in pdf/watermark.go.
const (
	maxWatermarkPages = 500     // of the PDF to mark
	maxWatermarkText  = 100     // characters
	maxWatermarkImage = 2 << 20 // bytes of the picture
)

// Guests: POST /api/guest.
const (
	maxGuestRequest = 64 << 20  // files and body of one request
	maxGuestMemory  = 128 << 20 // those plus everything the request makes
	maxGuestImages  = 40 << 20  // pictures written into the pages of one view
	maxGuestParts   = 10_000    // parts of one request, mostly pictures of a document
	guestSlots      = 4         // guest requests held at once

	guestSlotsPerClient = 2 // of those, for one address
)

// The processes guest requests are worked on in.
const (
	guestWorkers    = 2                // running at once
	guestQueueWait  = 30 * time.Second // waiting for one
	guestTimeout    = 30 * time.Second // working, once one has started
	maxWorkerMemory = 512 << 20
	maxWorkerStack  = 64 << 20
)

// What one guest reply may carry, the result and every changed file, as the
// server holds it until the guest has read it. A variable, so tests can lower it.
var maxGuestReply = 64 << 20

// What the multipart framing of a reply may add to that.
const guestReplyFraming = 4 << 20

// Signed-in request bodies, which are held in memory until the request is done.
// Only the large ones are counted: autosave and rename send little.
const (
	smallBody        = 1 << 20
	bodySlots        = 12 // large bodies at once
	bodySlotsPerUser = 2
)

// The server's connections, for main.
const (
	ReadHeaderTimeout = 10 * time.Second
	IdleTimeout       = 90 * time.Second // longer than a proxy's 60 s, so the proxy is the one that closes
	ReadTimeout       = 12 * time.Minute // backstops; the paces below are tighter
	WriteTimeout      = 12 * time.Minute
	MaxConnections    = 512
)

// How fast a signed-in body must arrive.
var bodyPace = pace{idle: 15 * time.Second, grace: 10 * time.Second, minRate: 32 << 10, max: 10 * time.Minute}

// How fast a reply must be read.
var replyPace = pace{idle: time.Minute, grace: 10 * time.Second, minRate: 32 << 10, max: 12 * time.Minute}

// The processes signed-in PDF work is done in. Each user has one at a time, so
// none can take them all.
const (
	pdfWorkers         = 2                // running at once
	pdfQueueWait       = 30 * time.Second // waiting for one
	pdfTimeout         = 60 * time.Second // working, once one has started
	maxPDFWorkerMemory = 768 << 20
)

// The tools, see tools.go.
const (
	usualToolTime  = 2 * time.Minute // for one that doesn't say
	maxToolTime    = 4 * time.Minute // with the waits around it, still less than proxies allow
	usualToolPages = 500
	maxDrawnPages  = 100   // of a PDF turned into pictures or slides, which takes long
	pictureDPI     = 150.0 // of the picture of a page
	maxPictureSide = 5000  // its pixels; a larger page gets fewer dots per inch
	// A tool that runs no program shares the processes that view and edit, and
	// has to be done before pdfTimeout or guestTimeout ends them.
	lightToolTime      = 45 * time.Second
	guestLightToolTime = 25 * time.Second
	// What a worker gets on top of the time of its tool, to read the file, to
	// wait for the turn to store the result and to store it.
	toolGrace = 30 * time.Second
)

// OCR (ocr.go). A page at 300 dots per inch takes Tesseract a few seconds, so
// that many pages leave room within maxToolTime.
const (
	maxOCRPages = 20               // pages without text, recognized by one request
	ocrDPI      = 300.0            // of the picture of a page that is read
	minOCRDPI   = 100.0            // a page too large for this at maxPictureSide is refused
	ocrPageTime = 90 * time.Second // for one run of a program, on one page
)

// The processes of the tools that run programs. They come on top of the others,
// which view and edit, and each has a program beside it (native.Limits).
const (
	toolWorkers   = 2                // for those signed in, one per user
	toolQueueWait = 30 * time.Second // waiting for one

	guestToolWorkers        = 1
	guestToolTime           = time.Minute // whatever the tool says
	guestToolSlots          = 2           // requests held at once
	guestToolSlotsPerClient = 1
)

// The most a program may use for a guest.
var guestPrograms = native.Limits{Memory: 512 << 20, Output: 64 << 20, Processes: 64}

// What a request may write. Variables, so tests can lower them.
var (
	maxPDFSize    = 50 << 20  // one PDF, after a merge, a combine or an edit
	maxSplitTotal = 100 << 20 // all the files of one split
)

// What each signed-in user may keep, unless USER_QUOTA_MB says otherwise.
const DefaultUserQuota = 500 << 20

// How fast a body must arrive, so a stalled sender gives its slot back.
var guestBodyPace = pace{idle: 15 * time.Second, grace: 10 * time.Second, minRate: 64 << 10, max: 5 * time.Minute}
