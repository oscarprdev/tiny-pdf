package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"tinypdf/internal/document"
	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// A converted PDF is a new file next to the PDFs, never a change to one. Its
// text is stored as JSON (a document.Document) at docs/<id>.json and its
// images at docs/<id>/<name>. The id ends in the extension of the format it
// was converted to, which is also the format it downloads as.

const maxDocBody = 16 << 20 // an edited document, as sent by the page

var validDoc = regexp.MustCompile(`^[0-9]+-[A-Za-z0-9._-]+\.([a-z0-9]+)$`)

func docKey(id string) string            { return "docs/" + id + ".json" }
func docImageKey(id, name string) string { return "docs/" + id + "/" + name }

// WithExporters sets the file formats a PDF can be converted to and a
// document downloaded as. The default is Word.
func (s *Server) WithExporters(exporters ...document.Exporter) *Server {
	s.exporters = map[string]document.Exporter{}
	for _, e := range exporters {
		s.exporters[e.Extension()] = e
	}
	return s
}

// exporterOf is the exporter for a document id, by its extension.
func (s *Server) exporterOf(id string) (document.Exporter, bool) {
	m := validDoc.FindStringSubmatch(id)
	if m == nil {
		return nil, false
	}
	e, ok := s.exporters[m[1]]
	return e, ok
}

// convert creates a document from a PDF: POST /api/pdfs/{id}/convert?to=docx.
// The PDF is only read.
func (s *Server) convert(w http.ResponseWriter, r *http.Request, id string) {
	ext := r.URL.Query().Get("to")
	if _, ok := s.exporters[ext]; !ok {
		fail(w, http.StatusBadRequest, "unknown format")
		return
	}
	data, ok := s.get(w, r, id)
	if !ok {
		return
	}
	src, err := pdf.Open(data)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	content, images, err := src.Extract()
	if errors.Is(err, document.ErrEmpty) {
		fail(w, http.StatusUnprocessableEntity, "There is no text or picture in this PDF to convert.")
		return
	}
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	content.Source = displayName(id)
	body, err := json.Marshal(content)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	name := strings.TrimSuffix(displayName(id), ".pdf")
	docID := fmt.Sprintf("%d-%s.%s", time.Now().UnixMilli(), name, ext)
	size := int64(len(body))
	var stored []string
	undo := func() {
		for _, key := range stored {
			s.store.Delete(context.WithoutCancel(r.Context()), key)
		}
	}
	for img, data := range images {
		key := docImageKey(docID, img)
		if err := s.store.Put(r.Context(), key, data); err != nil {
			undo()
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		stored = append(stored, key)
		size += int64(len(data))
	}
	// The text goes last: the document shows in the list once it is whole.
	if err := s.store.Put(r.Context(), docKey(docID), body); err != nil {
		undo()
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	reply(w, http.StatusCreated, File{ID: docID, Name: displayName(docID), Size: size, Updated: time.Now()})
}

// docs serves /api/docs.
func (s *Server) docs(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/docs"), "/")
	id, sub, _ := strings.Cut(path, "/")
	if id == "" {
		if r.Method != http.MethodGet {
			fail(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		s.listDocs(w, r)
		return
	}
	if _, ok := s.exporterOf(id); !ok {
		fail(w, http.StatusBadRequest, "invalid id")
		return
	}
	switch {
	case sub == "" && r.Method == http.MethodGet:
		if d, ok := s.loadDoc(w, r, id); ok {
			w.Header().Set("Cache-Control", "no-store")
			reply(w, http.StatusOK, d)
		}
	case sub == "" && r.Method == http.MethodPut:
		s.saveDoc(w, r, id)
	case sub == "" && r.Method == http.MethodPatch:
		s.renameDoc(w, r, id)
	case sub == "" && r.Method == http.MethodDelete:
		s.deleteDoc(w, r, id)
	case sub == "download" && r.Method == http.MethodGet:
		s.downloadDoc(w, r, id)
	case sub == "save" && r.Method == http.MethodPost:
		if !adminOnly(w, r) {
			return
		}
		if file, contentType, ok := s.exportDoc(w, r, id); ok {
			s.saveCopy(w, r, displayName(id), contentType, file)
		}
	case strings.HasPrefix(sub, "images/") && r.Method == http.MethodGet:
		s.docImage(w, r, id, strings.TrimPrefix(sub, "images/"))
	default:
		fail(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// listDocs lists the documents, newest first. A document's size counts its
// images, as the file it downloads as will.
func (s *Server) listDocs(w http.ResponseWriter, r *http.Request) {
	objs, err := s.store.List(r.Context(), "docs/")
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	size := map[string]int64{}
	text := map[string]storage.Object{}
	for _, o := range objs {
		rest := strings.TrimPrefix(o.Key, "docs/")
		if id, ok := strings.CutSuffix(rest, ".json"); ok && !strings.Contains(id, "/") {
			text[id] = o
			size[id] += o.Size
		} else if id, _, ok := strings.Cut(rest, "/"); ok {
			size[id] += o.Size
		}
	}
	ids := make([]string, 0, len(text))
	for id := range text {
		if _, ok := s.exporterOf(id); ok {
			ids = append(ids, id)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	files := []File{}
	for _, id := range ids {
		files = append(files, File{ID: id, Name: displayName(id), Size: size[id], Updated: text[id].Updated})
	}
	reply(w, http.StatusOK, files)
}

func (s *Server) loadDoc(w http.ResponseWriter, r *http.Request, id string) (*document.Document, bool) {
	body, ok := s.get(w, r, docKey(id))
	if !ok {
		return nil, false
	}
	var d document.Document
	if err := json.Unmarshal(body, &d); err != nil {
		fail(w, http.StatusUnprocessableEntity, "the document is damaged")
		return nil, false
	}
	return &d, true
}

// saveDoc replaces the text of a document with what the page sends. Only the
// document changes; the PDF it came from is not touched.
func (s *Server) saveDoc(w http.ResponseWriter, r *http.Request, id string) {
	var d document.Document
	if err := json.NewDecoder(io.LimitReader(r.Body, maxDocBody)).Decode(&d); err != nil {
		fail(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := d.Validate(); err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.loadDoc(w, r, id) // a save never creates a document
	if !ok {
		return
	}
	d.Source = old.Source
	body, err := json.Marshal(d)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.Put(r.Context(), docKey(id), body); err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	reply(w, http.StatusOK, File{ID: id, Name: displayName(id), Size: int64(len(body)), Updated: time.Now()})
}

// exportDoc writes the document as a file in the format of its id, and
// gives its content type.
func (s *Server) exportDoc(w http.ResponseWriter, r *http.Request, id string) ([]byte, string, bool) {
	d, ok := s.loadDoc(w, r, id)
	if !ok {
		return nil, "", false
	}
	exp, _ := s.exporterOf(id)
	file, err := exp.Export(d, func(name string) ([]byte, error) {
		return s.store.Get(r.Context(), docImageKey(id, name))
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return nil, "", false
	}
	return file, exp.ContentType(), true
}

// downloadDoc writes the document in the format of its id.
func (s *Server) downloadDoc(w http.ResponseWriter, r *http.Request, id string) {
	file, contentType, ok := s.exportDoc(w, r, id)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", displayName(id)))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(file)
}

func (s *Server) docImage(w http.ResponseWriter, r *http.Request, id, name string) {
	if !document.ValidImageName(name) {
		fail(w, http.StatusBadRequest, "invalid image")
		return
	}
	data, ok := s.get(w, r, docImageKey(id, name))
	if !ok {
		return
	}
	w.Header().Set("Content-Type", map[bool]string{true: "image/jpeg", false: "image/png"}[strings.HasSuffix(name, ".jpg")])
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(data)
}
