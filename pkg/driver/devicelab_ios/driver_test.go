package devicelab_ios

import (
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// devicelab_ios resolves no relative selectors and reads no focused (the
// runner's hasFocus is tvOS-only); what it reads, it reads in any combination.
func TestUnreadableFieldsOmitRelativeSelectorsAndFocused(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"id with text, state and index", flow.Selector{ID: "a", Text: "b", Enabled: &yes, Selected: &yes, Index: "1"}, nil},
		{"focused", flow.Selector{ID: "a", Focused: &yes}, []string{"focused"}},
		{"checked", flow.Selector{ID: "a", Checked: &yes}, []string{"checked"}},
		{"every relative selector", flow.Selector{
			ID: "a", ChildOf: &flow.Selector{}, Below: &flow.Selector{}, Above: &flow.Selector{}, LeftOf: &flow.Selector{},
			RightOf: &flow.Selector{}, ContainsChild: &flow.Selector{}, ContainsDescendants: []*flow.Selector{{}}, InsideOf: &flow.Selector{},
		}, []string{"childOf", "below", "above", "leftOf", "rightOf", "containsChild", "containsDescendants", "insideOf"}},
	}
	for _, c := range cases {
		if got := (&Driver{}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: UnreadableFields = %v, want %v", c.name, got, c.want)
		}
	}
}
