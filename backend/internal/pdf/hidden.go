package pdf

import (
	"context"
	"strconv"
)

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
	seen := map[int]bool{}
	rd := d.reader(ctx)
	var forms func(resources Dict, depth int)
	forms = func(resources Dict, depth int) {
		if depth > 16 {
			return
		}
		for _, o := range d.dict(resources["XObject"]) {
			ref, ok := o.(Ref)
			if !ok || seen[ref.Num] {
				continue
			}
			seen[ref.Num] = true
			s, ok := d.Resolve(ref).(*Stream)
			if !ok || d.name(s.Dict["Subtype"]) != "Form" {
				continue
			}
			if data, err := rd.stream(s); err == nil {
				if out := unhidden(data); out != nil {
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
	done := map[Ref]bool{} // pages looked through: one can be listed again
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
		forms(pg.resources, 0)
		var content []byte
		whole := false
		if pg.ref.Num != 0 {
			content, whole = rd.page(pg)
		}
		if rd.err != nil {
			return nil, rd.err
		}
		if !whole {
			continue // written anew from a part of itself it would lose the rest
		}
		if out := unhidden(content); out != nil {
			dict := pg.dict.clone()
			dict["Contents"] = Ref{Num: next}
			changed[next], changed[pg.ref.Num] = flateStream(out), dict
			next++
		}
	}
	if len(changed) == 0 {
		return nil, nil
	}
	return d.rewrite(changed, limit)
}

// unhidden is content without what is shown by the text objects that show
// nothing to be seen, or nil when there is nothing to take out. The rest of what
// such an object says is kept, as it holds for what follows. An object that also
// shows seen text keeps all of it, which is placed after what is not.
func unhidden(data []byte) []byte {
	ops := parseContent(data)
	mode, saved := 0, []int(nil)
	var hidden []int // the shows of the text object being read
	seen := false    // whether it also shows text to be seen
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
			if len(o.args) == 1 {
				if v, err := strconv.Atoi(string(writeContent([]op{{args: o.args}}))[:1]); err == nil {
					mode = v
				}
			}
		case "BT":
			hidden, seen = nil, false
		case "Tj", "TJ", "'", `"`:
			if mode == invisible {
				hidden = append(hidden, i)
			} else {
				seen = true
			}
		case "ET":
			if !seen {
				for _, j := range hidden {
					drop[j] = true
				}
			}
			hidden, seen = nil, false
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
