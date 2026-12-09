package cdp

import (
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// The browser finder reads one main field (role also reads text) with state
// filters and index/nth beside it; it ignores every other main field and any
// field outside its set.
func TestUnreadableFieldsFollowTheOneMainField(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"id alone", flow.Selector{ID: "a"}, nil},
		{"css alone", flow.Selector{CSS: ".btn"}, nil},
		{"each web field alone", flow.Selector{TestID: "t"}, nil},
		{"css with text", flow.Selector{CSS: ".btn", Text: "Save"}, []string{"text"}},
		{"id with text", flow.Selector{ID: "a", Text: "Save"}, []string{"text"}},
		{"testId with placeholder", flow.Selector{TestID: "t", Placeholder: "p"}, []string{"placeholder"}},
		{"role with text", flow.Selector{Role: "button", Text: "Save"}, nil},
		{"role with id", flow.Selector{Role: "button", ID: "a"}, []string{"id"}},
		{"css with role and text", flow.Selector{CSS: ".b", Role: "button", Text: "Save"}, []string{"text", "role"}},
		{"text with textContains", flow.Selector{Text: "a", TextContains: "b"}, []string{"textContains"}},
		{"state filters beside a main field", flow.Selector{CSS: ".b", Enabled: &yes, Checked: &yes, Focused: &yes, Selected: &yes}, nil},
		{"index (#67) and nth", flow.Selector{Text: "a", Index: "1", Nth: 2}, nil},
		{"size", flow.Selector{Text: "a", Width: 10}, []string{"width"}},
		{"relative selector", flow.Selector{Text: "a", Below: &flow.Selector{Text: "b"}}, []string{"below"}},
		{"traits", flow.Selector{Traits: "button"}, []string{"traits"}},
	}
	for _, c := range cases {
		if got := (&Driver{}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: UnreadableFields = %v, want %v", c.name, got, c.want)
		}
	}
}
