package flow

import (
	"reflect"
	"strings"
	"testing"
)

// row is a one-dimensional element: a name at a height, inside an optional parent.
type row struct {
	name   string
	y      int
	parent *row
}

// rowTree resolves selectors over rows: text names a row, below means a greater y.
type rowTree []*row

func (t rowTree) Match(sel Selector) []*row {
	if sel.HasRelativeSelector() || sel.Index != "" {
		panic("Match was handed a relative or indexed selector")
	}
	var out []*row
	for _, r := range t {
		if sel.Text == "" || r.name == sel.Text {
			out = append(out, r)
		}
	}
	return out
}

func (t rowTree) Relate(candidates []*row, anchor *row, r Relation) []*row {
	var out []*row
	for _, c := range candidates {
		if (r == RelBelow && c.y > anchor.y) || (r == RelAbove && c.y < anchor.y) {
			out = append(out, c)
		}
	}
	return out
}

func (t rowTree) ContainsDescendants(candidates []*row, _ []*Selector) []*row { return candidates }

func (t rowTree) Pick(candidates []*row, index string) (*row, error) {
	return SelectByIndex(candidates, index, func(c []*row) *row { return c[0] })
}

// SelectByIndex counts from the start, or from the end when negative, picks
// unindexed's choice without an index, and refuses an index that is no integer
// or falls outside the candidates.
func TestSelectByIndexPicksOrRefuses(t *testing.T) {
	candidates := []string{"a", "b", "c"}
	last := func(c []string) string { return c[len(c)-1] }
	cases := []struct {
		index string
		want  string // "" when refused
	}{
		{"", "c"}, {"0", "a"}, {"2", "c"}, {"-1", "c"}, {"-3", "a"},
		{"3", ""}, {"99", ""}, {"-4", ""}, {"abc", ""}, {"${INDEX}", ""}, {"1.5", ""},
	}
	for _, c := range cases {
		got, err := SelectByIndex(candidates, c.index, last)
		if c.want == "" {
			if err == nil {
				t.Errorf("index %q: picked %q, want an error", c.index, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("index %q: got %q (%v), want %q", c.index, got, err, c.want)
		}
	}
	if _, err := SelectByIndex([]string{}, "", last); err == nil {
		t.Error("SelectByIndex picked from no candidates")
	}
}

// RelativeAnchors lists every anchor a selector sets, in field order.
func TestRelativeAnchorsListsEveryAnchor(t *testing.T) {
	a := &Selector{Text: "anchor"}
	all := Selector{Below: a, Above: a, LeftOf: a, RightOf: a, ChildOf: a, ContainsChild: a, InsideOf: a}
	var got []Relation
	for _, anchor := range RelativeAnchors(all) {
		got = append(got, anchor.Relation)
	}
	want := []Relation{RelBelow, RelAbove, RelLeftOf, RelRightOf, RelChildOf, RelContainsChild, RelInsideOf}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RelativeAnchors = %v, want %v", got, want)
	}
	if got := RelativeAnchors(Selector{Text: "x"}); got != nil {
		t.Errorf("RelativeAnchors without an anchor = %v, want none", got)
	}
}

// Resolve applies every anchor and the index; an anchor's index that is out of
// range, negative past the start, or no integer fails the find with its cause.
func TestResolveAppliesAnchorsAndIndexes(t *testing.T) {
	header := &row{name: "Header", y: 0}
	tree := rowTree{header, {name: "Item", y: 10}, {name: "Item", y: 20}, {name: "Footer", y: 30}}
	cases := []struct {
		name    string
		sel     Selector
		wantY   int
		wantErr string // "" when it resolves
	}{
		{"own fields only", Selector{Text: "Footer"}, 30, ""},
		{"indexed", Selector{Text: "Item", Index: "1"}, 20, ""},
		{"below an anchor", Selector{Text: "Item", Below: &Selector{Text: "Header"}}, 10, ""},
		{"below and above", Selector{Below: &Selector{Text: "Header"}, Above: &Selector{Text: "Footer"}, Index: "-1"}, 20, ""},
		{"an indexed anchor", Selector{Text: "Item", Below: &Selector{Text: "Item", Index: "0"}}, 20, ""},
		{"an anchor indexed from the end", Selector{Text: "Footer", Below: &Selector{Text: "Item", Index: "-1"}}, 30, ""},
		{"an anchor index out of range", Selector{Text: "Footer", Below: &Selector{Text: "Item", Index: "2"}}, 0, "out of range"},
		{"an anchor index negative past the start", Selector{Text: "Footer", Below: &Selector{Text: "Item", Index: "-3"}}, 0, "out of range"},
		{"an anchor index left a variable", Selector{Text: "Footer", Below: &Selector{Text: "Item", Index: "${N}"}}, 0, "not an integer"},
		{"an absent anchor", Selector{Text: "Footer", Below: &Selector{Text: "Nothing"}}, 0, "not found"},
		{"no candidate stands below", Selector{Text: "Header", Below: &Selector{Text: "Footer"}}, 0, "no elements match"},
		{"own index out of range", Selector{Text: "Footer", Index: "1"}, 0, "out of range"},
	}
	for _, c := range cases {
		got, err := Resolve(tree, c.sel)
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: Resolve = %v, %v; want an error containing %q", c.name, got, err, c.wantErr)
			}
			continue
		}
		if err != nil || got.y != c.wantY {
			t.Errorf("%s: Resolve = %v (%v), want y=%d", c.name, got, err, c.wantY)
		}
	}
}
