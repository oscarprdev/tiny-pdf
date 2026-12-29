package api

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"tinypdf/internal/pdf"
	"tinypdf/internal/storage"
)

// Every saved state of a PDF is also kept as a full copy at
// history/<id>/<unix ms>-<kind>.pdf, next to the PDFs themselves. The newest
// version always equals the current file.

// mergeWindow merges edits made shortly after the previous one into the
// same version, so typing does not create one version per keystroke.
var mergeWindow = time.Minute

var validVersion = regexp.MustCompile(`^([0-9]+)-(upload|edit|restore|merge|move|remove|split|cut)$`)

// HistoryVersion is one saved state of a PDF.
type HistoryVersion struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"` // upload | edit | restore | merge | move | remove | split | cut
	Time    time.Time `json:"time"`
	Size    int64     `json:"size"`
	Current bool      `json:"current"`
}

// Change is one difference between a version and the one before it.
type Change struct {
	Kind   string `json:"kind"` // field | text | pages | order
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
}

func historyPrefix(id string) string   { return "history/" + id + "/" }
func versionKey(id, ver string) string { return historyPrefix(id) + ver + ".pdf" }

// versions lists the history of a file, oldest first.
func (s *Server) versions(ctx context.Context, id string) ([]HistoryVersion, error) {
	objs, err := s.store.List(ctx, historyPrefix(id))
	if err != nil {
		return nil, err
	}
	out := []HistoryVersion{}
	for _, o := range objs {
		ver := strings.TrimSuffix(strings.TrimPrefix(o.Key, historyPrefix(id)), ".pdf")
		m := validVersion.FindStringSubmatch(ver)
		if m == nil {
			continue
		}
		ms, _ := strconv.ParseInt(m[1], 10, 64)
		out = append(out, HistoryVersion{ID: ver, Kind: m[2], Time: time.UnixMilli(ms), Size: o.Size})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	if len(out) > 0 {
		out[len(out)-1].Current = true
	}
	return out, nil
}

// joinsLast tells whether a change of this kind replaces the last version
// instead of adding one.
func joinsLast(vers []HistoryVersion, kind string, now time.Time) bool {
	n := len(vers)
	return n > 0 && (kind == "edit" || kind == "move") && vers[n-1].Kind == kind && now.Sub(vers[n-1].Time) < mergeWindow
}

// record adds after to the history. A file saved for the first time since
// history existed gets its previous state (before) recorded as the upload.
// History is best effort: a failure is logged, the save itself stands.
func (s *Server) record(ctx context.Context, id string, before, after []byte, kind string, now time.Time) {
	if s.isGuest {
		return // history is stored files, and nothing of a guest's is stored
	}
	vers, err := s.versions(ctx, id)
	if err != nil {
		log.Printf("history %s: %v", id, err)
		return
	}
	put := func(ver string, data []byte) {
		if err := s.store.Put(ctx, versionKey(id, ver), data); err != nil {
			log.Printf("history %s: %v", id, err)
		}
	}
	n := len(vers)
	// Versions are ordered by their time in milliseconds, so two made within
	// one would list in either order: a new one is always later than the last.
	if n > 0 && now.UnixMilli() <= vers[n-1].Time.UnixMilli() {
		now = vers[n-1].Time.Add(time.Millisecond)
	}
	switch {
	case n == 0 && before != nil:
		put(fmt.Sprintf("%d-upload", now.UnixMilli()-1), before)
	case joinsLast(vers, kind, now):
		put(vers[n-1].ID, after)
		return
	}
	put(fmt.Sprintf("%d-%s", now.UnixMilli(), kind), after)
}

func (s *Server) deleteHistory(ctx context.Context, id string) {
	objs, err := s.store.List(ctx, historyPrefix(id))
	if err != nil {
		log.Printf("history %s: %v", id, err)
		return
	}
	for _, o := range objs {
		s.store.Delete(ctx, o.Key)
	}
}

func (s *Server) history(w http.ResponseWriter, r *http.Request, id string) {
	vers, err := s.versions(r.Context(), id)
	if err != nil {
		storeFail(w, err)
		return
	}
	for i, j := 0, len(vers)-1; i < j; i, j = i+1, j-1 { // newest first
		vers[i], vers[j] = vers[j], vers[i]
	}
	reply(w, http.StatusOK, vers)
}

// historyItem serves /api/pdfs/{id}/history/{version}[/pages|/images/n|/changes|/restore].
func (s *Server) historyItem(w http.ResponseWriter, r *http.Request, id, path string) {
	ver, rest, _ := strings.Cut(path, "/")
	m := validVersion.FindStringSubmatch(ver)
	if m == nil {
		fail(w, http.StatusBadRequest, "invalid version")
		return
	}
	get, post := r.Method == http.MethodGet, r.Method == http.MethodPost
	switch {
	case rest == "" && get:
		if data, ok := s.get(w, r, versionKey(id, ver)); ok {
			ms, _ := strconv.ParseInt(m[1], 10, 64)
			stamp := time.UnixMilli(ms).Format("2006-01-02-1504")
			servePDF(w, r, data, strings.TrimSuffix(displayName(id), ".pdf")+"-"+stamp+".pdf")
		}
	case rest == "pages" && get:
		if data, ok := s.get(w, r, versionKey(id, ver)); ok {
			renderPages(w, data, linkedImages("/api/pdfs/"+id+"/history/"+ver))
		}
	case strings.HasPrefix(rest, "images/") && get:
		if data, ok := s.get(w, r, versionKey(id, ver)); ok {
			serveImage(w, data, strings.TrimPrefix(rest, "images/"))
		}
	case rest == "changes" && get:
		s.changes(w, r, id, ver)
	case rest == "restore" && post:
		s.restore(w, r, id, ver)
	default:
		fail(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

// changes compares a version with the one saved before it.
func (s *Server) changes(w http.ResponseWriter, r *http.Request, id, ver string) {
	vers, err := s.versions(r.Context(), id)
	if err != nil {
		storeFail(w, err)
		return
	}
	idx := -1
	for i, v := range vers {
		if v.ID == ver {
			idx = i
		}
	}
	if idx < 0 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	after, ok := s.get(w, r, versionKey(id, ver))
	if !ok {
		return
	}
	if idx == 0 {
		reply(w, http.StatusOK, []Change{})
		return
	}
	before, ok := s.get(w, r, versionKey(id, vers[idx-1].ID))
	if !ok {
		return
	}
	switch vers[idx].Kind {
	case "merge":
		reply(w, http.StatusOK, pageChange(before, after, "Added pages"))
		return
	case "remove":
		reply(w, http.StatusOK, pageChange(before, after, "Removed pages"))
		return
	case "move":
		reply(w, http.StatusOK, orderChange(before, after))
		return
	case "split":
		reply(w, http.StatusOK, splitChange(before, after))
		return
	}
	reply(w, http.StatusOK, diff(before, after))
}

// splitChange describes a split: how many PDFs the document is made of.
func splitChange(before, after []byte) []Change {
	count := func(data []byte) string {
		doc, err := pdf.Open(data)
		if err != nil {
			return ""
		}
		if n := len(doc.Parts()); n != 1 {
			return fmt.Sprintf("%d PDFs", n)
		}
		return "1 PDF"
	}
	return []Change{{Kind: "pages", Label: "Split into pages", Before: count(before), After: count(after)}}
}

// orderChange describes a move: the PDFs of the document, before and after.
func orderChange(before, after []byte) []Change {
	names := func(data []byte) string {
		doc, err := pdf.Open(data)
		if err != nil {
			return ""
		}
		var out []string
		for i, p := range doc.Parts() {
			if p.Name == "" {
				p.Name = fmt.Sprintf("PDF %d", i+1)
			}
			out = append(out, p.Name)
		}
		return strings.Join(out, ", ")
	}
	return []Change{{Kind: "order", Label: "Order", Before: names(before), After: names(after)}}
}

// pageChange describes a merge or a removal: how many pages the document
// had before and after. The form fields and text edits that came or went
// with the pages are not changes the user made.
func pageChange(before, after []byte, label string) []Change {
	b, errB := pdf.Open(before)
	a, errA := pdf.Open(after)
	if errB != nil || errA != nil {
		return []Change{}
	}
	pages := func(n int) string {
		if n == 1 {
			return "1 page"
		}
		return fmt.Sprintf("%d pages", n)
	}
	return []Change{{Kind: "pages", Label: label, Before: pages(b.PageCount()), After: pages(a.PageCount())}}
}

type snapshot struct {
	fields []pdf.Field
	edits  []pdf.TextEdit
}

func snap(data []byte) snapshot {
	doc, err := pdf.Open(data)
	if err != nil {
		return snapshot{}
	}
	_, edits := doc.Pages(nil)
	return snapshot{doc.Fields(), edits}
}

// diff lists changed form fields and text edits between two versions.
func diff(before, after []byte) []Change {
	b, a := snap(before), snap(after)
	out := []Change{}
	old := map[string]string{}
	for _, f := range b.fields {
		old[f.Name] = f.Value
	}
	for _, f := range a.fields {
		if prev, ok := old[f.Name]; ok && prev != f.Value {
			label := f.Label
			if label == "" {
				label = f.Name
			}
			out = append(out, Change{Kind: "field", Label: label, Before: prev, After: f.Value})
		}
	}
	key := func(e pdf.TextEdit) string { return fmt.Sprintf("%d:%d", e.Page, e.ID) }
	oldText := map[string]pdf.TextEdit{}
	for _, e := range b.edits {
		oldText[key(e)] = e
	}
	for _, e := range a.edits {
		prev := e.Original
		if o, ok := oldText[key(e)]; ok {
			prev = o.Text
			delete(oldText, key(e))
		}
		if prev != e.Text {
			out = append(out, Change{Kind: "text", Label: fmt.Sprintf("Page %d", e.Page+1), Before: prev, After: e.Text})
		}
	}
	for _, e := range b.edits { // edits that are gone put the original text back
		if _, gone := oldText[key(e)]; gone && e.Text != e.Original {
			out = append(out, Change{Kind: "text", Label: fmt.Sprintf("Page %d", e.Page+1), Before: e.Text, After: e.Original})
		}
	}
	return out
}

// restore makes a version the current file. The state it replaces stays in
// the history, so a restore can itself be undone.
func (s *Server) restore(w http.ResponseWriter, r *http.Request, id, ver string) {
	data, ok := s.get(w, r, versionKey(id, ver))
	if !ok {
		return
	}
	current, ok := s.get(w, r, id)
	if !ok {
		return
	}
	// Room for the restored state and the version that records it.
	if err := s.room(r.Context(), 2*len(data)-len(current)); err != nil {
		storeFail(w, err)
		return
	}
	ctx := storage.Approved(r.Context())
	if err := s.store.Put(ctx, id, data); err != nil {
		storeFail(w, err)
		return
	}
	s.record(ctx, id, current, data, "restore", time.Now())
	reply(w, http.StatusOK, File{ID: id, Name: displayName(id), Size: int64(len(data)), Updated: time.Now()})
}
