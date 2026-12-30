package api

import (
	"net/http"

	"tinypdf/internal/pdf"
)

// A signature covers the exact bytes of a file, so a changed version of a
// signed PDF, or a new one made from it, no longer carries a valid one. None is
// made before the person has been told and asks for it with ?signed=break.
// What only reads or moves bytes (view, download, rename, restoring a version)
// has nothing to ask about.

const signedWarning = "This PDF is digitally signed. What is made from it won’t carry a valid signature."

// signedOK tells whether something may be made out of docs, answering when not.
func signedOK(w http.ResponseWriter, r *http.Request, docs ...*pdf.Doc) bool {
	if r.URL.Query().Get("signed") == "break" {
		return true
	}
	for _, doc := range docs {
		if doc.Signed() {
			fail(w, http.StatusPreconditionRequired, signedWarning)
			return false
		}
	}
	return true
}
