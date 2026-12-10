package wda

import (
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// wda reads no checked (its source has none) and no focused (WDA fills
// hasFocus only on tvOS); it reads its other native fields in any combination.
func TestUnreadableFieldsOmitWhatWDASourceLacks(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"id with text, size, state, index and two anchors", flow.Selector{
			ID: "a", Text: "b", Width: 5, Tolerance: 2, Enabled: &yes, Selected: &yes, Index: "1",
			Below: &flow.Selector{Text: "c"}, Above: &flow.Selector{Text: "d"},
		}, nil},
		{"a state beside an anchor alone", flow.Selector{Enabled: &yes, Below: &flow.Selector{Text: "c"}}, nil},
		{"checked", flow.Selector{ID: "a", Checked: &yes}, []string{"checked"}},
		{"focused", flow.Selector{ID: "a", Focused: &yes}, []string{"focused"}},
		{"web field", flow.Selector{CSS: ".a"}, []string{"css"}},
		{"checked in an anchor", flow.Selector{ID: "a", Below: &flow.Selector{Text: "c", Checked: &yes}}, []string{"checked"}},
	}
	for _, c := range cases {
		if got := (&Driver{}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: UnreadableFields = %v, want %v", c.name, got, c.want)
		}
	}
}

// A relative selector applies every anchor it sets, its states whatever else
// it sets, and an anchor's own index.
func TestRelativeSelectorReadsEveryAnchorAndState(t *testing.T) {
	no := false
	el := func(label string, y int, enabled bool) *ParsedElement {
		return &ParsedElement{Label: label, Bounds: core.Bounds{X: 0, Y: y, Width: 100, Height: 10}, Enabled: enabled, Displayed: true}
	}
	all := []*ParsedElement{el("Header", 0, true), el("Alpha", 20, true), el("Beta", 40, true), el("Footer", 60, false)}
	cases := []struct {
		name string
		sel  flow.Selector
		want string // "" when nothing matches
	}{
		{"below one anchor", flow.Selector{Text: "Beta", Below: &flow.Selector{Text: "Header"}}, "Beta"},
		{"below and above", flow.Selector{Text: "Alpha", Below: &flow.Selector{Text: "Header"}, Above: &flow.Selector{Text: "Beta"}}, "Alpha"},
		{"above fails though below holds", flow.Selector{Text: "Footer", Below: &flow.Selector{Text: "Header"}, Above: &flow.Selector{Text: "Beta"}}, ""},
		{"a state beside an anchor alone", flow.Selector{Enabled: &no, Below: &flow.Selector{Text: "Alpha"}}, "Footer"},
		{"a state no candidate has", flow.Selector{Enabled: &no, Above: &flow.Selector{Text: "Footer"}}, ""},
		{"an indexed anchor", flow.Selector{Text: "Alpha", Below: &flow.Selector{Text: "^(Header|Beta)$", Index: "1"}}, ""},
	}
	for _, c := range cases {
		got := ""
		if el, err := flow.Resolve(pageTree(all), c.sel); err == nil {
			got = el.Label
		}
		if got != c.want {
			t.Errorf("%s: found %q, want %q", c.name, got, c.want)
		}
	}
}

// The page source, which answers every size selector, ANDs every field: an
// element that satisfies only one of them does not match.
func TestPageSourceANDsEveryField(t *testing.T) {
	yes := true
	row := &ParsedElement{Name: "row", Label: "Save", Bounds: core.Bounds{Width: 100, Height: 40}, Enabled: true}
	cases := []struct {
		name string
		sel  flow.Selector
		want bool
	}{
		{"id and its size", flow.Selector{ID: "row", Width: 100}, true},
		{"id and another size", flow.Selector{ID: "row", Width: 300}, false},
		{"text and another size", flow.Selector{Text: "Save", Height: 90}, false},
		{"id and other text", flow.Selector{ID: "row", Text: "Cancel"}, false},
		{"id, text, size and state", flow.Selector{ID: "row", Text: "Save", Height: 40, Enabled: &yes}, true},
		{"id, text, size and another state", flow.Selector{ID: "row", Text: "Save", Height: 40, Selected: &yes}, false},
	}
	for _, c := range cases {
		if got := matchesSelector(row, c.sel); got != c.want {
			t.Errorf("%s: matchesSelector = %v, want %v", c.name, got, c.want)
		}
	}
}
