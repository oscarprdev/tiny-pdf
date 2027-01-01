package pdf

import (
	"errors"
	"fmt"
)

// ExtractPages makes a new PDF of some pages of the document, in the order
// given (0-based indexes, each at most once). The document is only read.
// The result is built from the pages taken alone, as Organize does it: form
// fields keep working when a widget of theirs is on a page taken, web links
// stay, and a link that jumps to a page not taken loses its target.
func (d *Doc) ExtractPages(indexes []int) ([]byte, error) {
	if len(indexes) == 0 {
		return nil, errors.New("pdf: there are no pages to take")
	}
	count := d.PageCount()
	picks := make([]PagePick, len(indexes))
	taken := map[int]bool{}
	for n, i := range indexes {
		switch {
		case i < 0 || i >= count:
			return nil, fmt.Errorf("pdf: there is no page %d", i+1)
		case taken[i]:
			return nil, fmt.Errorf("pdf: page %d was asked for twice", i+1)
		}
		taken[i] = true
		picks[n] = PagePick{Index: i}
	}
	return d.Organize(picks)
}
