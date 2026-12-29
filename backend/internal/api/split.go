package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"tinypdf/internal/pdf"
)

// Splitting makes new PDFs from some pages of one: a PDF for each page, or
// one for each range of pages asked for. The PDF itself is only read.

// pageRange is a run of pages, counted from 1, both ends included.
type pageRange struct{ from, to int }

func (p pageRange) indexes() []int {
	out := make([]int, 0, p.to-p.from+1)
	for n := p.from; n <= p.to; n++ {
		out = append(out, n-1)
	}
	return out
}

// name is what the PDF made from this range is called, without the extension.
func (p pageRange) name(base string) string {
	if p.from == p.to {
		return fmt.Sprintf("%s-page-%d", base, p.from)
	}
	return fmt.Sprintf("%s-pages-%d-%d", base, p.from, p.to)
}

var dashes = strings.NewReplacer("–", "-", "—", "-")

// parseRanges reads "1-3, 5, 7-9" for a PDF of total pages. The messages
// are for the person who typed it.
func parseRanges(text string, total int) ([]pageRange, error) {
	var out []pageRange
	for _, part := range strings.Split(dashes.Replace(text), ",") {
		part = strings.Join(strings.Fields(part), "")
		if part == "" {
			continue
		}
		from, to, isRange := strings.Cut(part, "-")
		a, errA := strconv.Atoi(from)
		b, errB := a, error(nil)
		if isRange {
			b, errB = strconv.Atoi(to)
		}
		switch {
		case errA != nil || errB != nil:
			return nil, fmt.Errorf("“%s” isn’t a page or a range. Use numbers like 1-3, 5.", part)
		case a < 1 || b < 1:
			return nil, fmt.Errorf("Pages start at 1, so “%s” doesn’t work.", part)
		case a > b:
			return nil, fmt.Errorf("“%s” runs backwards. Write it as %d-%d.", part, b, a)
		case b > total:
			return nil, fmt.Errorf("This PDF has %d pages, and “%s” goes past the end.", total, part)
		}
		if slices.Contains(out, pageRange{a, b}) {
			return nil, fmt.Errorf("“%s” is there twice. List each range once.", part)
		}
		out = append(out, pageRange{a, b})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("Enter the pages to split, like 1-3, 5.")
	}
	return out, nil
}

// splitRanges is what to make for a mode: "pages" (one PDF for each page) or
// "ranges" (one for each range in text).
func splitRanges(mode, text string, total int) ([]pageRange, error) {
	var out []pageRange
	switch mode {
	case "pages":
		if total < 2 {
			return nil, fmt.Errorf("This PDF has a single page, so there is nothing to split.")
		}
		for n := 1; n <= total; n++ {
			out = append(out, pageRange{n, n})
		}
	case "ranges":
		var err error
		if out, err = parseRanges(text, total); err != nil {
			return nil, err
		}
		if len(out) == 1 && out[0].from == 1 && out[0].to == total {
			return nil, fmt.Errorf("That’s the whole PDF. Pick only some of its pages.")
		}
	default:
		return nil, fmt.Errorf("Choose how to split: every page, or page ranges.")
	}
	if len(out) > maxSplitFiles {
		return nil, fmt.Errorf("That would make %d PDFs. Up to %d at a time.", len(out), maxSplitFiles)
	}
	return out, nil
}

// split makes new PDFs from a PDF: POST /api/pdfs/{id}/split with
// {"mode": "pages"} or {"mode": "ranges", "ranges": "1-3, 5"}. It replies
// with the new files, in the order of the ranges. Nothing is made unless
// every PDF could be.
func (s *Server) split(w http.ResponseWriter, r *http.Request, id string) {
	var body struct {
		Mode   string `json:"mode"`
		Ranges string `json:"ranges"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be {\"mode\": \"pages\"} or {\"mode\": \"ranges\", \"ranges\": \"1-3, 5\"}")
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
	ranges, err := splitRanges(body.Mode, body.Ranges, src.PageCount())
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	parts := make([][]byte, len(ranges))
	total := 0
	for i, rg := range ranges {
		if parts[i], err = src.ExtractPages(rg.indexes()); err != nil {
			fail(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		if total += len(parts[i]); total > maxSplitTotal {
			fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Those PDFs would add up to more than %d MB. Pick fewer pages.", maxSplitTotal>>20))
			return
		}
	}
	// Room for the files and their first versions.
	if err := s.room(r.Context(), 2*total); err != nil {
		storeFail(w, err)
		return
	}

	// The first PDF gets the newest id, so a list that shows the newest first reads in page order.
	base := cleanName(displayName(id), ".pdf")
	now := time.Now()
	stamp := now.UnixMilli()
	files := make([]File, len(ranges))
	var stored []string
	for i, rg := range ranges {
		newID := fmt.Sprintf("%d-%s.pdf", stamp+int64(len(ranges)-1-i), rg.name(base))
		if err := s.store.Put(r.Context(), newID, parts[i]); err != nil {
			s.undo(r.Context(), stored)
			storeFail(w, err)
			return
		}
		stored = append(stored, newID)
		files[i] = File{ID: newID, Name: displayName(newID), Size: int64(len(parts[i])), Updated: now}
	}
	for i, f := range files {
		s.record(r.Context(), f.ID, nil, parts[i], "upload", time.Now())
	}
	reply(w, http.StatusCreated, files)
}
