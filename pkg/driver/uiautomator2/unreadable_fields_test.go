package uiautomator2

import (
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// id, text and css are alternatives where UiAutomator may answer, css reads no
// state there, a tap's text strategies read no size, and the page source reads
// no css and no checked; no web field is read anywhere.
func TestUnreadableFieldsFollowTheFinderRoute(t *testing.T) {
	yes := true
	below := &flow.Selector{Text: "c"}
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"id alone", flow.Selector{ID: "a"}, nil},
		{"text alone", flow.Selector{Text: "b"}, nil},
		{"css alone", flow.Selector{CSS: "android.widget.Button"}, nil},
		{"css with a state", flow.Selector{CSS: "x", Enabled: &yes}, []string{"enabled"}},
		{"id with text", flow.Selector{ID: "a", Text: "b"}, []string{"text", "id"}},
		{"id with css", flow.Selector{ID: "a", CSS: "x"}, []string{"id", "css"}},
		{"text with css", flow.Selector{Text: "b", CSS: "x"}, []string{"text", "css"}},
		{"id with text at index 0", flow.Selector{ID: "a", Text: "b", Index: "0"}, []string{"text", "id"}},
		{"id with text at a variable index", flow.Selector{ID: "a", Text: "b", Index: "${i}"}, []string{"text", "id"}},
		{"id with text at index 2", flow.Selector{ID: "a", Text: "b", Index: "2"}, nil},
		{"id with text and a size", flow.Selector{ID: "a", Text: "b", Width: 5}, nil},
		{"text with a size", flow.Selector{Text: "b", Width: 5, Tolerance: 2}, []string{"width", "tolerance"}},
		{"text with a size at index 2", flow.Selector{Text: "b", Width: 5, Index: "2"}, nil},
		{"id with a size", flow.Selector{ID: "a", Height: 5}, nil},
		{"id with text and a relative selector", flow.Selector{ID: "a", Text: "b", Below: below}, nil},
		{"two anchors", flow.Selector{Width: 5, Below: &flow.Selector{Text: "c"}, Above: &flow.Selector{Text: "d"}}, []string{"above"}},
		{"a state beside an anchor alone", flow.Selector{Enabled: &yes, Below: &flow.Selector{Text: "c"}}, []string{"enabled"}},
		{"css with a relative selector", flow.Selector{CSS: "x", Below: below}, []string{"css"}},
		{"css with a size", flow.Selector{CSS: "x", Height: 5}, []string{"css"}},
		{"css at a variable index", flow.Selector{CSS: "x", Index: "${i}"}, []string{"css"}},
		{"id with checked", flow.Selector{ID: "a", Checked: &yes}, nil},
		{"text with checked", flow.Selector{Text: "b", Checked: &yes}, []string{"checked"}},
		{"id with checked and a relative selector", flow.Selector{ID: "a", Checked: &yes, Below: below}, []string{"checked"}},
		{"id with every other state, an index, a size and a relative selector", flow.Selector{
			ID: "a", Text: "b", Enabled: &yes, Selected: &yes, Focused: &yes, Index: "1", Width: 5, Below: below,
		}, nil},
		{"web fields", flow.Selector{Text: "a", TestID: "t", Role: "button"}, []string{"role", "testId"}},
		{"traits", flow.Selector{Traits: "t"}, []string{"traits"}},
	}
	for _, c := range cases {
		if got := (&Driver{}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: UnreadableFields = %v, want %v", c.name, got, c.want)
		}
	}
}
