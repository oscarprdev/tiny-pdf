package pdf

import "context"

// invisible is the text rendering mode that neither fills nor strokes: text that
// can be selected and searched, and is not seen, as in the layer OCR lays.
const invisible = 3

// WithoutHiddenText returns the document without the text it hides, for readers
// that paint it anyway, or nil when it takes none out. A page or form that can't
// be read whole keeps all it has. The new document is at most limit bytes; this
// one is only read. Pages that take too much to look through are
// ErrTooMuchToMark.
func (d *Doc) WithoutHiddenText(ctx context.Context, limit int) ([]byte, error) {
	changed := map[int]Object{}
	next := 1
	for n := range d.xref {
		next = max(next, n+1)
	}
	rd := d.reader(ctx)
	h := &hiding{d: d, rd: rd, only: map[int]bool{}, walked: map[drawing]bool{}, unfollowed: map[int]bool{}}
	done := map[Ref]bool{} // pages looked through: one can be listed again
	var listed []Dict      // their resources
	for _, pg := range d.pages() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if pg.ref.Num != 0 {
			if done[pg.ref] {
				continue
			}
			done[pg.ref] = true
		}
		listed = append(listed, pg.resources)
		content, whole := rd.page(pg)
		var out []byte
		if whole {
			out = unhidden(content, false, func(name Name, hidden bool) { h.follow(pg.resources, name, hidden, 0) })
		} else {
			h.lose(pg.resources)
		}
		if rd.err != nil {
			return nil, rd.err
		}
		if out != nil && pg.ref.Num != 0 {
			dict := pg.dict.clone()
			dict["Contents"] = Ref{Num: next}
			changed[next], changed[pg.ref.Num] = flateStream(out), dict
			next++
		}
	}

	// Only now is it known where each form is drawn.
	seen := map[int]bool{}
	var forms func(resources Dict, depth int)
	forms = func(resources Dict, depth int) {
		if depth > 16 {
			return
		}
		for _, o := range d.dict(resources["XObject"]) {
			ref, s := d.formXObject(o)
			if s == nil || seen[ref.Num] {
				continue
			}
			seen[ref.Num] = true
			if data, err := rd.stream(s); err == nil {
				if out := unhidden(data, h.only[ref.Num], nil); out != nil {
					form := flateStream(out)
					for k, v := range s.Dict {
						if k != "Filter" && k != "DecodeParms" && k != "Length" {
							form.Dict[k] = v
						}
					}
					changed[ref.Num] = form
				}
			}
			forms(d.dict(s.Dict["Resources"]), depth+1)
		}
	}
	for _, resources := range listed {
		forms(resources, 0)
		if rd.err != nil {
			return nil, rd.err
		}
	}
	if len(changed) == 0 {
		return nil, nil
	}
	return d.rewrite(changed, limit)
}

// formXObject is the form o refers to, if it does.
func (d *Doc) formXObject(o Object) (Ref, *Stream) {
	ref, ok := o.(Ref)
	if !ok {
		return Ref{}, nil
	}
	s, ok := d.Resolve(ref).(*Stream)
	if !ok || d.name(s.Dict["Subtype"]) != "Form" {
		return Ref{}, nil
	}
	return ref, s
}

// Text is hidden by the mode it is shown in, which a form takes over from
// whoever draws it. So the forms are followed from the pages that draw them, and
// text is only hidden by its caller when that is so wherever the form is drawn.
type hiding struct {
	d    *Doc
	rd   *reader
	only map[int]bool // of the forms drawn: whether text is hidden wherever they are

	walked     map[drawing]bool
	unfollowed map[int]bool // forms lose has been through
}

// drawing is a form drawn with text hidden or not.
type drawing struct {
	form   int
	hidden bool
}

// follow goes into the XObject drawn as name, if it is a form.
func (h *hiding) follow(resources Dict, name Name, hidden bool, depth int) {
	ref, s := h.d.formXObject(h.d.dict(resources["XObject"])[name])
	if s == nil {
		return
	}
	before, drawn := h.only[ref.Num]
	h.only[ref.Num] = hidden && (before || !drawn)
	// A form without resources of its own draws from those of its caller, so
	// what it did for one says nothing of the next.
	if own := h.d.dict(s.Dict["Resources"]); own != nil {
		if h.walked[drawing{ref.Num, hidden}] {
			return
		}
		h.walked[drawing{ref.Num, hidden}] = true
		resources = own
	}
	data, err := h.rd.stream(s)
	if err != nil || depth > 16 {
		h.lose(resources)
		return
	}
	unhidden(data, hidden, func(name Name, hidden bool) { h.follow(resources, name, hidden, depth+1) })
}

// lose is for content that can't be followed: any form it names may be drawn
// where text is seen.
func (h *hiding) lose(resources Dict) {
	for _, o := range h.d.dict(resources["XObject"]) {
		ref, s := h.d.formXObject(o)
		if s == nil {
			continue
		}
		h.only[ref.Num] = false
		if !h.unfollowed[ref.Num] {
			h.unfollowed[ref.Num] = true
			h.lose(h.d.dict(s.Dict["Resources"]))
		}
	}
}

// unhidden is content without what is shown by the text objects that show
// nothing to be seen, or nil when there is nothing to take out. The rest of what
// such an object says is kept, as it holds for what follows. An object that also
// shows seen text keeps all of it, which is placed after what is not. hidden
// says that the content is drawn with text hidden already. draw, unless nil, is
// told of each XObject drawn, and whether text is hidden there.
func unhidden(data []byte, hidden bool, draw func(name Name, hidden bool)) []byte {
	ops := parseContent(data)
	mode, saved := 0, []int(nil)
	if hidden {
		mode = invisible
	}
	var shows []int // of hidden text, in the text object being read
	seen := false   // whether it also shows text to be seen
	drop := map[int]bool{}
	for i, o := range ops {
		switch o.name {
		case "q":
			saved = append(saved, mode)
		case "Q":
			if n := len(saved); n > 0 {
				mode, saved = saved[n-1], saved[:n-1]
			}
		case "Tr":
			if v := nums(o.args); len(v) == 1 {
				mode = int(v[0])
			}
		case "Do":
			if draw != nil && len(o.args) == 1 {
				if name, ok := o.args[0].(Name); ok {
					draw(name, mode == invisible)
				}
			}
		case "BT":
			shows, seen = nil, false
		case "Tj", "TJ", "'", `"`:
			if mode == invisible {
				shows = append(shows, i)
			} else {
				seen = true
			}
		case "ET":
			if !seen {
				for _, j := range shows {
					drop[j] = true
				}
			}
			shows, seen = nil, false
		}
	}
	if len(drop) == 0 {
		return nil
	}
	out := make([]op, 0, len(ops))
	for i, o := range ops {
		switch {
		case !drop[i]:
			out = append(out, o)
		case o.name == `"` && len(o.args) == 3: // it also sets the spacing
			out = append(out, op{name: "Tw", args: o.args[:1]}, op{name: "Tc", args: o.args[1:2]})
		}
	}
	return writeContent(out)
}
