package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"tinypdf/internal/storage"
)

// What a PDF was converted to, other than a document the app can edit (docs.go),
// is a file to download: an Excel file, a page as a picture. It is stored at
// files/<id>, and the id ends in the extension of its kind. The app never opens
// one, so it has no history and is always sent as an attachment.

const filesPrefix = "files/"

// fileKinds is every kind there is, by extension: what it is called on the web,
// and how the data of one starts.
var fileKinds = map[string]struct{ contentType, start string }{
	"xlsx": {"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "PK\x03\x04"},
	"pptx": {"application/vnd.openxmlformats-officedocument.presentationml.presentation", "PK\x03\x04"},
	"html": {"text/html; charset=utf-8", "<!doctype html>"},
	"png":  {"image/png", "\x89PNG\r\n\x1a\n"},
	"jpg":  {"image/jpeg", "\xff\xd8\xff"},
	"zip":  {"application/zip", "PK\x03\x04"},
}

var validFile = regexp.MustCompile(`^[0-9]+-[A-Za-z0-9._-]+\.(xlsx|pptx|html|png|jpg|zip)$`)

// fileExt is the extension of a valid id.
func fileExt(id string) string { return id[strings.LastIndex(id, ".")+1:] }

// madeFiles serves /api/files.
func (s *Server) madeFiles(w http.ResponseWriter, r *http.Request) {
	id, sub, _ := strings.Cut(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/files"), "/"), "/")
	switch {
	case id == "" && r.Method == http.MethodGet:
		s.listFiles(w, r)
	case id == "":
		fail(w, http.StatusMethodNotAllowed, "method not allowed")
	case !validFile.MatchString(id):
		fail(w, http.StatusBadRequest, "invalid id")
	case sub == "" && r.Method == http.MethodGet:
		if data, ok := s.get(w, r, filesPrefix+id); ok {
			w.Header().Set("Content-Type", fileKinds[fileExt(id)].contentType)
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", displayName(id)))
			w.Write(data)
		}
	case sub == "" && r.Method == http.MethodPatch:
		s.renameFile(w, r, id)
	case sub == "" && r.Method == http.MethodDelete:
		if err := s.store.Delete(r.Context(), filesPrefix+id); err != nil && !errors.Is(err, storage.ErrNotFound) {
			storeFail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case sub == "save" && r.Method == http.MethodPost:
		if !adminOnly(w, r) {
			return
		}
		if data, ok := s.get(w, r, filesPrefix+id); ok {
			s.saveCopy(w, r, displayName(id), fileKinds[fileExt(id)].contentType, data)
		}
	default:
		fail(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) listFiles(w http.ResponseWriter, r *http.Request) {
	objs, err := s.store.List(r.Context(), filesPrefix)
	if err != nil {
		storeFail(w, err)
		return
	}
	files := []File{}
	for i := len(objs) - 1; i >= 0; i-- { // newest first, as in list
		if id := strings.TrimPrefix(objs[i].Key, filesPrefix); validFile.MatchString(id) {
			files = append(files, File{ID: id, Name: displayName(id), Size: objs[i].Size, Updated: objs[i].Updated})
		}
	}
	reply(w, http.StatusOK, files)
}

// renameFile gives a file a new name: PATCH /api/files/{id} {"name": "..."}. The
// extension stays, as it is the file's format.
func (s *Server) renameFile(w http.ResponseWriter, r *http.Request, id string) {
	raw, ok := readName(w, r)
	if !ok {
		return
	}
	ext := fileExt(id)
	to := renamedID(id, cleanName(raw, "."+ext), ext)
	data, ok := s.get(w, r, filesPrefix+id)
	if !ok {
		return
	}
	if to != id {
		if !s.moveFree(w, r, filesPrefix+to) {
			return
		}
		ctx := storage.Approved(r.Context())
		err := s.store.Put(ctx, filesPrefix+to, data)
		if err == nil {
			err = s.store.Delete(ctx, filesPrefix+id)
		}
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			s.undo(ctx, []string{filesPrefix + to})
			storeFail(w, err)
			return
		}
	}
	reply(w, http.StatusOK, File{ID: to, Name: displayName(to), Size: int64(len(data)), Updated: time.Now()})
}

// storeOther is storeNew for files that aren't PDFs, all of the kind ext.
func (s *Server) storeOther(ctx context.Context, ext string, made []NewFile) ([]File, error) {
	total := 0
	for _, f := range made {
		total += len(f.Data)
	}
	if err := s.room(ctx, total); err != nil {
		return nil, err
	}
	now := time.Now()
	files := make([]File, len(made))
	var stored []string
	for i, f := range made {
		id := fmt.Sprintf("%d-%s.%s", now.UnixMilli()+int64(len(made)-1-i), cleanName(f.Name, "."+ext), ext)
		if err := s.store.Put(ctx, filesPrefix+id, f.Data); err != nil {
			s.undo(ctx, stored)
			return nil, err
		}
		stored = append(stored, filesPrefix+id)
		files[i] = File{ID: id, Name: displayName(id), Size: int64(len(f.Data)), Updated: now}
	}
	return files, nil
}

// isKind tells whether data is a file of the kind ext, or a PDF for "".
func isKind(ext string, data []byte) bool {
	if ext == "" {
		return bytes.HasPrefix(data, []byte("%PDF-"))
	}
	kind, ok := fileKinds[ext]
	return ok && bytes.HasPrefix(data, []byte(kind.start))
}
