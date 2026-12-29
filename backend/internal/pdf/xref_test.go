package pdf

import "testing"

// A file says how many entries its xref table has. Neither case may be taken
// at its word. The counts stay small so a regression fails instead of hanging.
func TestXrefTableDoesNotTrustItsCount(t *testing.T) {
	for name, table := range map[string]string{
		"entry that does not advance": "xref\n0 3\n(\nstartxref\n9\n%%EOF\n",
		"count past the end":          "xref\n0 100000\n0000000000 65535 f \n0000000009 00000 n \n",
	} {
		t.Run(name, func(t *testing.T) {
			d := &Doc{data: []byte(table)}
			d.reset()
			if _, _, err := d.readXref(0); err == nil {
				t.Error("readXref accepted the table")
			}
			if len(d.xref) != 0 {
				t.Errorf("readXref recorded %d entries, want none", len(d.xref))
			}
		})
	}
}
