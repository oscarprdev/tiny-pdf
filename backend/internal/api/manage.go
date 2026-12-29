package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"tinypdf/internal/storage"
)

// A file's name is part of its id (<unix ms>-<name>.<ext>), so renaming a
// file moves it to a new id. The timestamp stays, so the file keeps its
// place in the list, and everything stored under the old id moves with it.

const maxNameLength = 200

// cleanName makes a name safe for an id: its base name without ext, with
// every run of other characters turned into a dash.
func cleanName(raw, ext string) string {
	name := unsafe.ReplaceAllString(strings.TrimSuffix(filepath.Base(raw), ext), "-")
	if name = strings.Trim(name, "-."); name == "" {
		return "document"
	}
	return name
}

// renamedID is id with a new name and the same timestamp.
func renamedID(id, name, ext string) string {
	stamp, _, _ := strings.Cut(id, "-")
	return stamp + "-" + name + "." + ext
}

// readName reads {"name": "..."} from a rename request.
func readName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be {\"name\": \"...\"}")
		return "", false
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		fail(w, http.StatusBadRequest, "Give the file a name.")
		return "", false
	}
	if len(name) > maxNameLength {
		fail(w, http.StatusBadRequest, fmt.Sprintf("Names can be up to %d characters.", maxNameLength))
		return "", false
	}
	return name, true
}

// taken tells whether key is already stored.
func (s *Server) taken(ctx context.Context, key string) (bool, error) {
	_, err := s.store.Get(ctx, key)
	if errors.Is(err, storage.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// copyAll copies every key under from to the same place under to, and
// returns the keys it wrote and the bytes it copied.
func (s *Server) copyAll(ctx context.Context, from, to string) ([]string, int64, error) {
	objs, err := s.store.List(ctx, from)
	if err != nil {
		return nil, 0, err
	}
	var written []string
	var size int64
	for _, o := range objs {
		data, err := s.store.Get(ctx, o.Key)
		if err != nil {
			return written, size, err
		}
		key := to + strings.TrimPrefix(o.Key, from)
		if err := s.store.Put(ctx, key, data); err != nil {
			return written, size, err
		}
		written = append(written, key)
		size += int64(len(data))
	}
	return written, size, nil
}

// deleteAll removes every key under prefix. A failure is only logged: what
// stays behind is not listed anywhere.
func (s *Server) deleteAll(ctx context.Context, prefix string) {
	objs, err := s.store.List(ctx, prefix)
	if err != nil {
		log.Printf("delete %s: %v", prefix, err)
		return
	}
	for _, o := range objs {
		s.store.Delete(ctx, o.Key)
	}
}

// undo removes keys written by a move that could not finish.
func (s *Server) undo(ctx context.Context, keys []string) {
	for _, key := range keys {
		s.store.Delete(context.WithoutCancel(ctx), key)
	}
}

// rename gives a PDF a new name: PATCH /api/pdfs/{id} {"name": "..."}. Its
// history moves with it.
func (s *Server) rename(w http.ResponseWriter, r *http.Request, id string) {
	raw, ok := readName(w, r)
	if !ok {
		return
	}
	to := renamedID(id, cleanName(raw, ".pdf"), "pdf")
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.get(w, r, id)
	if !ok {
		return
	}
	if to != id {
		if !s.moveFree(w, r, to) {
			return
		}
		ctx := r.Context()
		if err := s.store.Put(ctx, to, data); err != nil {
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		history, _, err := s.copyAll(ctx, historyPrefix(id), historyPrefix(to))
		if err != nil {
			s.undo(ctx, append(history, to))
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		if err := s.store.Delete(ctx, id); err != nil && !errors.Is(err, storage.ErrNotFound) {
			s.undo(ctx, append(history, to))
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		s.deleteHistory(ctx, id)
		owner, _ := storage.Owner(ctx)
		s.upMu.Lock()
		for k, u := range s.recent {
			if u.owner == owner && u.id == id {
				s.recent[k] = recentUpload{owner, to, u.at}
			}
		}
		s.upMu.Unlock()
	}
	reply(w, http.StatusOK, File{ID: to, Name: displayName(to), Size: int64(len(data)), Updated: time.Now()})
}

// renameDoc gives a document a new name: PATCH /api/docs/{id} {"name": "..."}.
// Its pictures move with it. The extension stays, as it is the file's format.
func (s *Server) renameDoc(w http.ResponseWriter, r *http.Request, id string) {
	raw, ok := readName(w, r)
	if !ok {
		return
	}
	exp, _ := s.exporterOf(id)
	ext := exp.Extension()
	to := renamedID(id, cleanName(raw, "."+ext), ext)
	s.mu.Lock()
	defer s.mu.Unlock()
	body, ok := s.get(w, r, docKey(id))
	if !ok {
		return
	}
	size := int64(len(body))
	if to != id {
		if !s.moveFree(w, r, docKey(to)) {
			return
		}
		ctx := r.Context()
		images, n, err := s.copyAll(ctx, docImageKey(id, ""), docImageKey(to, ""))
		if err != nil {
			s.undo(ctx, images)
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		size += n
		// The text goes last, as in convert: the document lists once it is whole.
		if err := s.store.Put(ctx, docKey(to), body); err != nil {
			s.undo(ctx, images)
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		if err := s.store.Delete(ctx, docKey(id)); err != nil && !errors.Is(err, storage.ErrNotFound) {
			s.undo(ctx, append(images, docKey(to)))
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		s.deleteAll(ctx, docImageKey(id, ""))
	}
	reply(w, http.StatusOK, File{ID: to, Name: displayName(to), Size: size, Updated: time.Now()})
}

// moveFree answers 409 when key is already taken.
func (s *Server) moveFree(w http.ResponseWriter, r *http.Request, key string) bool {
	busy, err := s.taken(r.Context(), key)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return false
	}
	if busy {
		fail(w, http.StatusConflict, "There is already a file with that name.")
		return false
	}
	return true
}

// deleteDoc removes a document and its pictures: DELETE /api/docs/{id}. The
// PDF it came from stays.
func (s *Server) deleteDoc(w http.ResponseWriter, r *http.Request, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// The text goes first, so the document leaves the list even if a picture stays behind.
	if err := s.store.Delete(r.Context(), docKey(id)); err != nil && !errors.Is(err, storage.ErrNotFound) {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	s.deleteAll(r.Context(), docImageKey(id, ""))
	w.WriteHeader(http.StatusNoContent)
}
