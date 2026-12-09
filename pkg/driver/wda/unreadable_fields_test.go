package wda

import (
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// wda reads no checked (its source has none) and no focused (WDA fills
// hasFocus only on tvOS); what it reads, it reads in any combination.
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
	}
	for _, c := range cases {
		if got := (&Driver{}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: UnreadableFields = %v, want %v", c.name, got, c.want)
		}
	}
}
