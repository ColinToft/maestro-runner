package wda

import (
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// wda reads no checked (its source has none) and no focused (WDA fills
// hasFocus only on tvOS), and no size where its id and text queries may answer.
func TestUnreadableFieldsOmitWhatWDASourceLacks(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"id with text, state, index and a relative selector", flow.Selector{ID: "a", Text: "b", Enabled: &yes, Selected: &yes, Index: "1", Below: &flow.Selector{Text: "c"}}, nil},
		{"checked", flow.Selector{ID: "a", Checked: &yes}, []string{"checked"}},
		{"focused", flow.Selector{ID: "a", Focused: &yes}, []string{"focused"}},
		{"web field", flow.Selector{CSS: ".a"}, []string{"css"}},
		{"id with a size", flow.Selector{ID: "a", Width: 5, Tolerance: 2}, []string{"width", "tolerance"}},
		{"text with a size at a variable index", flow.Selector{Text: "b", Height: 5, Index: "${i}"}, []string{"height"}},
		{"size alone", flow.Selector{Width: 5, Height: 5}, nil},
		{"id with a size at index 2", flow.Selector{ID: "a", Width: 5, Index: "2"}, nil},
		{"text with a size and a relative selector", flow.Selector{Text: "b", Width: 5, Below: &flow.Selector{Text: "c"}}, nil},
		{"two anchors", flow.Selector{Width: 5, Below: &flow.Selector{Text: "c"}, Above: &flow.Selector{Text: "d"}}, []string{"above"}},
		{"a state beside an anchor alone", flow.Selector{Enabled: &yes, Below: &flow.Selector{Text: "c"}}, []string{"enabled"}},
	}
	for _, c := range cases {
		if got := (&Driver{}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: UnreadableFields = %v, want %v", c.name, got, c.want)
		}
	}
}
