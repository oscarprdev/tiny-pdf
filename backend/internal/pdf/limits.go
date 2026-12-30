package pdf

import "errors"

// Bounds on what a file can make the parser do. Uploads come from anyone, and
// running out of stack or memory ends the whole process, so these stop a
// crafted file well before that. Real PDFs stay far below them.
const (
	maxNesting     = 256       // arrays and dictionaries inside each other
	maxLoading     = 64        // objects that need another object to be read first
	maxObjectNum   = 8_388_607 // the largest object number the PDF specification asks readers to take
	maxInflated    = 128 << 20 // bytes one stream may inflate to
	maxContent     = 128 << 20 // bytes of content one page may have
	maxObjStms     = 256 << 20 // bytes of object streams a document keeps decoded
	maxFormDraws   = 5000      // form XObjects drawn on one page
	maxFontEntries = 1 << 17   // codes the ranges of one font map may set, repeats included
	maxMappedText  = 128       // bytes of text one code of a range may stand for

	maxCopiedAnnots = 20_000   // annotations an organized document may have copies of, the first of each aside
	maxOrganized    = 50 << 20 // bytes its dictionaries and lists may add up to, copies included
	copiedValue     = 16       // bytes one value of a copied list or dictionary counts as, about what it holds
)

// maxSearched is the bytes of content all the pages of a document may have when
// they are looked through, repeats included. A variable, so tests can lower it.
var maxSearched = 512 << 20

var errTooDeep = errors.New("pdf: objects nested too deeply")
var errTooBig = errors.New("pdf: stream too large")
var errBadXref = errors.New("pdf: bad cross-reference table")

// A string that never closes runs to the end of the data. Keeping what was
// read would cost the rest of the file for every object that opens one.
var errUnterminated = errors.New("pdf: unterminated string")
