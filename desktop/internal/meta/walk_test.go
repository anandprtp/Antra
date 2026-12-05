package meta

import "testing"

func TestWalkPagesEmptyFirstKeyIsNotARepeat(t *testing.T) {
	pages := [][]string{{"", "a"}, {"b"}}
	n := 0
	items, trunc, _ := walkPages(func(off int) ([]string, int, error) {
		if n >= len(pages) {
			return nil, 0, nil
		}
		p := pages[n]
		n++
		return p, 3, nil
	}, func(s string) string { return s })
	if len(items) != 3 || trunc {
		t.Fatalf("items=%v trunc=%v", items, trunc)
	}
}

func TestWalkPagesRepeatedFirstItemEnds(t *testing.T) {
	items, trunc, _ := walkPages(func(off int) ([]string, int, error) { return []string{"a", "b"}, 10, nil },
		func(s string) string { return s })
	if len(items) != 2 || !trunc {
		t.Fatalf("items=%v trunc=%v", items, trunc)
	}
}
