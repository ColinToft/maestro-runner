package flow

import (
	"errors"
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

// SelectByIndex counts from the start, or from the end when negative, and
// picks unindexed's choice without an index; no candidates or an index outside
// them is ErrNoMatch, and an index that is no integer is another error, matches or not.
func TestSelectByIndexPicksOrRefuses(t *testing.T) {
	three := []string{"a", "b", "c"}
	last := func(c []string) string { return c[len(c)-1] }
	cases := []struct {
		candidates []string
		index      string
		want       string // the pick, or "noMatch" or "malformed"
	}{
		{three, "", "c"}, {three, "0", "a"}, {three, "2", "c"}, {three, "-1", "c"}, {three, "-3", "a"},
		{three, "3", "noMatch"}, {three, "99", "noMatch"}, {three, "-4", "noMatch"},
		{nil, "", "noMatch"}, {nil, "0", "noMatch"}, {nil, "-1", "noMatch"},
		{three, "abc", "malformed"}, {three, "${INDEX}", "malformed"}, {three, "1.5", "malformed"}, {nil, "first", "malformed"},
	}
	for _, c := range cases {
		got, err := SelectByIndex(c.candidates, c.index, last)
		switch c.want {
		case "noMatch":
			if !errors.Is(err, ErrNoMatch) {
				t.Errorf("%v index %q: %q (%v), want ErrNoMatch", c.candidates, c.index, got, err)
			}
		case "malformed":
			if err == nil || errors.Is(err, ErrNoMatch) {
				t.Errorf("%v index %q: %q (%v), want a non-ErrNoMatch error", c.candidates, c.index, got, err)
			}
		default:
			if err != nil || got != c.want {
				t.Errorf("%v index %q: got %q (%v), want %q", c.candidates, c.index, got, err, c.want)
			}
		}
	}
}

// CheckIndexes finds a malformed index on any selector or nested anchor, and passes integers and no index.
func TestCheckIndexesReadsEveryNestedIndex(t *testing.T) {
	cases := []struct {
		name string
		sels []*Selector
		bad  bool
	}{
		{"none", nil, false},
		{"a nil selector", []*Selector{nil}, false},
		{"integers", []*Selector{{Text: "a", Index: "0"}, {Text: "b", Index: "-1", Below: &Selector{Text: "c", Index: "2"}}}, false},
		{"own index", []*Selector{{Text: "a", Index: "first"}}, true},
		{"the second selector", []*Selector{{Text: "a"}, {Text: "b", Index: "x"}}, true},
		{"an anchor", []*Selector{{Text: "a", Below: &Selector{Text: "c", Index: "last"}}}, true},
		{"a descendant", []*Selector{{ContainsDescendants: []*Selector{{Text: "c", Index: "1.5"}}}}, true},
	}
	for _, c := range cases {
		if err := CheckIndexes(c.sels...); (err != nil) != c.bad {
			t.Errorf("%s: CheckIndexes = %v, want bad=%v", c.name, err, c.bad)
		}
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

// Resolve applies every anchor and the index; an anchor or candidate that is
// absent or out of range is ErrNoMatch, an index that is no integer another error.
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
		{"an anchor index out of range", Selector{Text: "Footer", Below: &Selector{Text: "Item", Index: "2"}}, 0, "noMatch"},
		{"an anchor index negative past the start", Selector{Text: "Footer", Below: &Selector{Text: "Item", Index: "-3"}}, 0, "noMatch"},
		{"an anchor index left a variable", Selector{Text: "Footer", Below: &Selector{Text: "Item", Index: "${N}"}}, 0, "not an integer"},
		{"an absent anchor", Selector{Text: "Footer", Below: &Selector{Text: "Nothing"}}, 0, "noMatch"},
		{"no candidate stands below", Selector{Text: "Header", Below: &Selector{Text: "Footer"}}, 0, "noMatch"},
		{"own index out of range", Selector{Text: "Footer", Index: "1"}, 0, "noMatch"},
	}
	for _, c := range cases {
		got, err := Resolve(tree, c.sel)
		if c.wantErr == "noMatch" {
			if !errors.Is(err, ErrNoMatch) {
				t.Errorf("%s: Resolve = %v, %v; want ErrNoMatch", c.name, got, err)
			}
			continue
		}
		if c.wantErr != "" {
			if err == nil || errors.Is(err, ErrNoMatch) || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: Resolve = %v, %v; want a non-ErrNoMatch error containing %q", c.name, got, err, c.wantErr)
			}
			continue
		}
		if err != nil || got.y != c.wantY {
			t.Errorf("%s: Resolve = %v (%v), want y=%d", c.name, got, err, c.wantY)
		}
	}
}
