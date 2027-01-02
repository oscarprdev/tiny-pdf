package pdf

import (
	"bytes"
	"fmt"
	"maps"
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

// leftAlone checks that a file opens as its tables alone describe it.
func leftAlone(t *testing.T, data []byte) {
	t.Helper()
	want, err := open(data)
	if err != nil {
		t.Fatal(err)
	}
	got := mustOpen(t, data)
	if got.rebuilt != want.rebuilt || !maps.Equal(got.xref, want.xref) {
		t.Errorf("rebuilt = %v with %d objects, want %v with %d",
			got.rebuilt, len(got.xref), want.rebuilt, len(want.xref))
	}
}

func addOnePage(t *testing.T) save {
	return func(d *Doc) ([]byte, error) {
		return d.Merge(mustOpen(t, pagesPDF(1)), "a.pdf", "b.pdf")
	}
}

// later appends an update, as another program would to a file with usable
// tables: the objects, and a table of them and of the freed numbers.
func later(t *testing.T, data []byte, objs map[int]string, freed ...int) []byte {
	t.Helper()
	d, err := open(data)
	if err != nil {
		t.Fatal(err)
	}
	b := bytes.NewBuffer(bytes.Clone(data))
	var table bytes.Buffer
	for num, body := range objs {
		fmt.Fprintf(&table, "%d 1\n%010d 00000 n\r\n", num, b.Len())
		fmt.Fprintf(b, "%d 0 obj\n%s\nendobj\n", num, body)
	}
	for _, num := range freed {
		fmt.Fprintf(&table, "%d 1\n0000000000 00001 f\r\n", num)
	}
	xref := b.Len()
	fmt.Fprintf(b, "xref\n%strailer\n<< /Size 100 /Root 1 0 R /Prev %d >>\nstartxref\n%d\n%%%%EOF\n",
		table.String(), d.startxref, xref)
	return b.Bytes()
}

// onePageLeft is the page tree of pagesPDF(3) with its first page alone.
const onePageLeft = "<< /Type /Pages /Kids [4 0 R] /Count 1 /MediaBox [0 0 300 400] /Resources << /Font << /F1 3 0 R >> >> >>"

// objectStream is an object stream holding one object.
func objectStream(num int, body string) string {
	head := fmt.Sprintf("%d 0 ", num)
	return streamObj(fmt.Sprintf("/Type /ObjStm /N 1 /First %d", len(head)), head+body)
}

func TestOpenKeepsRemovedPagesAway(t *testing.T) {
	t.Run("removed before the save", func(t *testing.T) {
		base := later(t, pagesPDF(3), map[int]string{2: onePageLeft})
		damaged := earlier(t, withPosition(base, "0"), addOnePage(t))
		if got, want := shown(t, mustOpen(t, damaged)), "1,1"; got != want {
			t.Errorf("pages = %s, want %s", got, want)
		}
	})
	t.Run("removed after the save", func(t *testing.T) {
		damaged := earlier(t, withPosition(pagesPDF(3), "0"), addOnePage(t))
		whole := mustOpen(t, damaged)
		root, _, _ := whole.partsRoot()
		one := later(t, damaged, map[int]string{
			root.Num: "<< /Type /Pages /Kids [4 0 R] /Count 1 /Resources << /Font << /F1 3 0 R >> >> >>",
		})
		if got := mustOpen(t, one).PageCount(); got != 1 {
			t.Errorf("%d pages, want 1", got)
		}
	})
	t.Run("freed after the save", func(t *testing.T) {
		damaged := earlier(t, withPosition(pagesPDF(3), "0"), addOnePage(t))
		got := mustOpen(t, later(t, damaged, nil, 5))
		if o := got.object(5); o != nil || !got.rebuilt {
			t.Errorf("rebuilt = %v, object 5 = %v, want a freed object", got.rebuilt, o)
		}
	})
}

// An object stream written after the object holds another version of it, without
// the removed pages: which one is the newest is not certain.
func TestOpenLeavesAFileWithUnclearVersions(t *testing.T) {
	base := append(pagesPDF(3), fmt.Sprintf("50 0 obj\n%s\nendobj\nstartxref\n0\n%%%%EOF\n", objectStream(2, onePageLeft))...)
	leftAlone(t, earlier(t, base, addOnePage(t)))
}

func TestOpenTakesNothingFromInsideAStream(t *testing.T) {
	attached := "20 0 obj\n(attached)\nendobj\n21 0 obj\n" + objectStream(22, "(attached)") + "\nendobj\n"
	base := buildPDF("",
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 800] >>",
		streamObj("/Type /EmbeddedFile", attached))
	got := mustOpen(t, earlier(t, withPosition(base, "0"), addOnePage(t)))
	if !got.rebuilt || got.PageCount() != 2 {
		t.Fatalf("rebuilt = %v, %d pages", got.rebuilt, got.PageCount())
	}
	for _, num := range []int{20, 21, 22} {
		if e, ok := got.xref[num]; ok {
			t.Errorf("object %d was taken: %+v", num, e)
		}
	}
}

func TestOpenLeavesAHealthyFileAlone(t *testing.T) {
	merged := merge(t, Sample(true), pagesPDF(2))
	for name, data := range map[string][]byte{
		"a table":                      Sample(false),
		"a stream":                     Sample(true),
		"updated":                      merged,
		"an update of a rebuilt file":  earlier(t, merged, addOnePage(t)),
		"a good base, a bad way back":  bytes.Replace(merge(t, pagesPDF(3), pagesPDF(1)), []byte("/Prev "), []byte("/Prev 9"), 1),
		"a table not from object zero": bytes.Replace(pagesPDF(1), []byte("xref\n0 6\n0000000000 65535 f\r\n"), []byte("xref\n1 5\n"), 1),
	} {
		t.Run(name, func(t *testing.T) {
			leftAlone(t, data)
			if mustOpen(t, data).rebuilt {
				t.Error("the file was rebuilt")
			}
		})
	}
}

// signedOver is data with a signature added the way pdfsig adds one to a file
// whose table can't be used: its table lists object 0 and points back to the
// position the file had.
func signedOver(data []byte, position int) []byte {
	b := bytes.NewBuffer(bytes.Clone(data))
	var table bytes.Buffer
	table.WriteString("xref\n0 1\n0000000000 65535 f\r\n")
	object := func(num int, body string) {
		fmt.Fprintf(&table, "%d 1\n%010d 00000 n\r\n", num, b.Len())
		fmt.Fprintf(b, "%d 0 obj\n%s\nendobj\n", num, body)
	}
	object(1, "<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [60 0 R] /SigFlags 3 >> >>")
	object(60, "<< /FT /Sig /T (signature) /V 61 0 R >>")
	object(61, "<< /Type /Sig /SubFilter /adbe.pkcs7.detached /ByteRange [0 AAAAAAAAAA BBBBBBBBBB CCCCCCCCCC] /Contents <00000000> >>")
	xref := b.Len()
	fmt.Fprintf(b, "%strailer\n<< /Size 62 /Root 1 0 R /Prev %d >>\nstartxref\n%d\n%%%%EOF\n", table.String(), position, xref)
	out := b.Bytes()
	from := bytes.LastIndex(out, []byte("<00000000>"))
	to := from + len("<00000000>")
	for mark, n := range map[string]int{"AAAAAAAAAA": from, "BBBBBBBBBB": to, "CCCCCCCCCC": len(out) - to} {
		out = bytes.Replace(out, []byte(mark), fmt.Appendf(nil, "%010d", n), 1)
	}
	return out
}

func TestOpenKeepsASignatureOverARecoveredFile(t *testing.T) {
	signed := signedOver(withPosition(pagesPDF(3), "0"), 0)
	got := mustOpen(t, signed)
	if s := shown(t, got); s != "1,2,3" {
		t.Errorf("pages = %s", s)
	}
	fields := got.SignatureFields(10).Fields
	if len(fields) != 1 || !fields[0].Signed || !fields[0].Whole {
		t.Errorf("signatures = %+v", fields)
	}
}

// Another program may have written its update from an older version than the
// one the scan picks.
func TestOpenLeavesASignedFileWithOldVersionsInAStream(t *testing.T) {
	base := withPosition(merge(t, Sample(true), pagesPDF(2)), "0")
	leftAlone(t, signedOver(base, 0))
}

// Tables are untrusted: none of these may break opening, or have anything added.
func TestOpenLeavesMalformedChainsAlone(t *testing.T) {
	const catalog = "<< /Type /Catalog /Pages 2 0 R >>"
	// update adds the catalog to base, in a table that also has more.
	update := func(base []byte, more string, prev func(table int) int) []byte {
		off := len(base)
		b := bytes.NewBuffer(bytes.Clone(base))
		fmt.Fprintf(b, "1 0 obj\n%s\nendobj\n", catalog)
		xref := b.Len()
		fmt.Fprintf(b, "xref\n1 1\n%010d 00000 n\r\n%strailer\n<< /Root 1 0 R /Prev %d >>\nstartxref\n%d\n%%%%EOF\n",
			off, more, prev(xref), xref)
		return b.Bytes()
	}
	zero := func(int) int { return 0 }
	base := withPosition(pagesPDF(2), "0")
	with := func(more string) []byte { return append(bytes.Clone(base), more...) }
	// Without anything wrong, such a file is recovered.
	if !mustOpen(t, update(base, "", zero)).rebuilt {
		t.Fatal("the fixture is not recovered")
	}
	for name, data := range map[string][]byte{
		"an entry at zero":       update(base, "70 1\n0000000000 00000 n\r\n", zero),
		"a negative entry":       update(base, "70 1\n-000000001 00000 n\r\n", zero),
		"a table back to itself": update(base, "", func(table int) int { return table }),
		"a base with no catalog": update([]byte("%PDF-1.4\n2 0 obj\nnull\nendobj\nstartxref\n0\n"), "", zero),
		"an encrypted base":      update(with("trailer\n<< /Root 1 0 R /Encrypt 9 0 R >>\nstartxref\n0\n"), "", zero),
		"an unreadable object stream": update(with("50 0 obj\n"+
			streamObj("/Type /ObjStm /N 1 /First 4 /Filter /Unknown", "2 0 null")+"\nendobj\nstartxref\n0\n"), "", zero),
	} {
		t.Run(name, func(t *testing.T) {
			leftAlone(t, data)
		})
	}
	t.Run("entries past the end", func(t *testing.T) {
		mustOpen(t, update(base, "70 2\n0099999999 00000 n\r\n9999999999 00000 n\r\n", zero))
	})
}
