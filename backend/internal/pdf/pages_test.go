package pdf

import (
	"strings"
	"testing"
)

// However a tree is written, one walk of it stops after maxPageNodes nodes.
func TestPageTreeWalkIsBounded(t *testing.T) {
	d, err := Open([]byte("%PDF-1.4\n1 0 obj <</Type/Catalog/Pages 2 0 R>> endobj\n2 0 obj <</Type/Pages/Kids[" +
		strings.Repeat("3 0 R ", maxPageNodes+10) + "]>> endobj\n3 0 obj <</Type/Page>> endobj\ntrailer <</Root 1 0 R>>\n%%EOF"))
	if err != nil {
		t.Fatal(err)
	}
	if n := d.PageCount(); n >= maxPageNodes {
		t.Errorf("PageCount = %d, want fewer than %d", n, maxPageNodes)
	}
}

// A page tree is a tree: a branch that is met again is not walked again.
func TestPageTreeBranchIsWalkedOnce(t *testing.T) {
	for name, tree := range map[string]string{
		"same node": "2 0 obj <</Type/Pages/Kids[3 0 R 3 0 R]>> endobj\n" +
			"3 0 obj <</Type/Pages/Kids[4 0 R]>> endobj\n",
		"same list of kids": "2 0 obj <</Type/Pages/Kids[<</Type/Pages/Kids 3 0 R>> <</Type/Pages/Kids 3 0 R>>]>> endobj\n" +
			"3 0 obj [4 0 R] endobj\n",
	} {
		t.Run(name, func(t *testing.T) {
			d, err := Open([]byte("%PDF-1.4\n1 0 obj <</Type/Catalog/Pages 2 0 R>> endobj\n" + tree +
				"4 0 obj <</Type/Page>> endobj\ntrailer <</Root 1 0 R>>\n%%EOF"))
			if err != nil {
				t.Fatal(err)
			}
			if n := d.PageCount(); n != 1 {
				t.Errorf("PageCount = %d, want 1", n)
			}
		})
	}
}
