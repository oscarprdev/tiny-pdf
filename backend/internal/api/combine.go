package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"tinypdf/internal/pdf"
)

// Combining makes a new PDF out of one PDF followed by others. Every PDF
// involved is only read; /merge is the one that changes a PDF in place.

// combine makes a new PDF: POST /api/pdfs/{id}/combine with
// {"sources": ["<id>", ...]}. The new PDF has the pages of {id} followed by
// those of each source, in the order given, and is named after {id}. It
// replies with the new file. Nothing is made unless every PDF could be added.
func (s *Server) combine(w http.ResponseWriter, r *http.Request, id string) {
	var body struct {
		Sources []string `json:"sources"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be {\"sources\": [\"<id>\", ...]}")
		return
	}
	switch n := len(body.Sources); {
	case n == 0:
		fail(w, http.StatusBadRequest, "Choose at least one PDF to add.")
		return
	case n > maxCombine:
		fail(w, http.StatusBadRequest, fmt.Sprintf("That would add %d PDFs. Up to %d at a time.", n, maxCombine))
		return
	}
	seen := map[string]bool{id: true}
	for _, source := range body.Sources {
		if !validID.MatchString(source) {
			fail(w, http.StatusBadRequest, "invalid source")
			return
		}
		if seen[source] {
			fail(w, http.StatusBadRequest, "Each PDF can only be added once.")
			return
		}
		seen[source] = true
	}

	data, ok := s.get(w, r, id)
	if !ok {
		return
	}
	out := data
	for _, source := range body.Sources {
		other, ok := s.get(w, r, source)
		if !ok {
			return
		}
		doc, err := pdf.Open(out)
		if err != nil {
			fail(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		add, err := pdf.Open(other)
		if err != nil {
			fail(w, http.StatusUnprocessableEntity, "“"+displayName(source)+"”: "+err.Error())
			return
		}
		// The first time, doc is the PDF itself, and after that what was made of it.
		if !signedOK(w, r, doc, add) {
			return
		}
		if out, err = doc.Merge(add, displayName(id), displayName(source)); err != nil {
			fail(w, http.StatusUnprocessableEntity, "“"+displayName(source)+"”: "+err.Error())
			return
		}
		if len(out) > maxPDFSize {
			tooLarge(w)
			return
		}
	}

	out = compact(out)
	if err := s.room(r.Context(), 2*len(out)); err != nil {
		storeFail(w, err)
		return
	}
	now := time.Now()
	newID := fmt.Sprintf("%d-%s-merged.pdf", now.UnixMilli(), cleanName(displayName(id), ".pdf"))
	if err := s.store.Put(r.Context(), newID, out); err != nil {
		storeFail(w, err)
		return
	}
	s.record(r.Context(), newID, nil, out, "upload", time.Now())
	reply(w, http.StatusCreated, File{ID: newID, Name: displayName(newID), Size: int64(len(out)), Updated: now})
}
