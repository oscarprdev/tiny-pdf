package pdf

import (
	"bytes"
	"fmt"
	"testing"
)

// earlier saves a change the way earlier versions did for a file whose table
// had to be rebuilt: the new table lists only what the change wrote.
func earlier(t *testing.T, data []byte, save func(*Doc) ([]byte, error)) []byte {
	t.Helper()
	d, err := open(data)
	if err != nil {
		t.Fatal(err)
	}
	d.rebuilt = false
	out, err := save(d)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type save = func(*Doc) ([]byte, error)

type history struct {
	name  string
	bases [][]byte
	saves []save
}

// histories are the saves after which an incomplete table hid content.
func histories(t *testing.T) []history {
	t.Helper()
	// A sample in object streams can't be rebuilt until something is added
	// to it, which leaves its catalog outside them.
	sample := [][]byte{Sample(false), merge(t, Sample(true), pagesPDF(2))}
	plain := [][]byte{pagesPDF(3)}
	var out []history
	one := map[string]save{}
	for _, c := range changes(t) {
		one[c.name] = c.save
		bases := sample
		if c.name == "split part" {
			bases = [][]byte{c.base(false), sample[1]}
		}
		out = append(out, history{c.name, bases, []save{c.save}})
	}
	addPages := func(d *Doc) ([]byte, error) {
		return d.Merge(mustOpen(t, pagesPDF(2)), "a.pdf", "c.pdf")
	}
	return append(out,
		history{"merge several times", sample, []save{addPages, addPages, addPages}},
		history{"split into parts", plain, []save{func(d *Doc) ([]byte, error) { return d.SplitPart(0, "a.pdf") }}},
		history{"merge onto plain pages", plain, []save{one["merge"]}},
		history{"edit then fill", sample, []save{one["edit text"], one["fill"]}},
		history{"move then fill", sample, []save{one["move piece"], one["fill"]}},
		history{"move then merge", sample, []save{one["move piece"], one["merge"]}},
		history{"stamp, fill, merge", plain, []save{one["stamp"], one["fill"], addPages}},
	)
}

// same checks that got shows what want shows and misses no object.
func same(t *testing.T, got, want *Doc) {
	t.Helper()
	if n := lost(got); n != 0 {
		t.Errorf("%d objects lost", n)
	}
	gotPages, _ := got.Pages(nil)
	wantPages, _ := want.Pages(nil)
	if len(gotPages) != len(wantPages) {
		t.Fatalf("%d pages, want %d", len(gotPages), len(wantPages))
	}
	for i := range wantPages {
		if gotPages[i].SVG != wantPages[i].SVG {
			t.Errorf("page %d differs", i+1)
		}
	}
	if g, w := fmt.Sprint(got.Fields()), fmt.Sprint(want.Fields()); g != w {
		t.Errorf("fields = %s, want %s", g, w)
	}
}

func TestOpenRecoversAFileSavedWithAnIncompleteTable(t *testing.T) {
	for _, h := range histories(t) {
		for i, base := range h.bases {
			for _, u := range unindexed {
				t.Run(fmt.Sprintf("%s/base %d/%s", h.name, i, u.name), func(t *testing.T) {
					good, damaged := base, u.damage(base)
					for _, s := range h.saves {
						out, err := s(mustOpen(t, good))
						if err != nil {
							t.Fatal(err)
						}
						good, damaged = out, earlier(t, damaged, s)
					}
					stored := bytes.Clone(damaged)
					same(t, mustOpen(t, damaged), mustOpen(t, good))
					if !bytes.Equal(damaged, stored) {
						t.Fatal("opening changed the bytes")
					}

					// The next save keeps them and writes a complete table.
					var saved []byte
					got := keeps(t, good, damaged, func(d *Doc) ([]byte, error) {
						out, err := again(t)(d)
						saved = out
						return out, err
					})
					if !bytes.HasPrefix(saved, damaged) {
						t.Error("the next save changed the bytes of the file")
					}
					if got.rebuilt || got.trailer["Prev"] != nil {
						t.Error("the next save has no complete table of its own")
					}
				})
			}
		}
	}
}
