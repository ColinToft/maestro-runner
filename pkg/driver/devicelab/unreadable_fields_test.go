package devicelab

import (
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// In native and browser mode alike, a selector with a main field reads that
// field alone, since findWebOnce may answer it; one without a main field is
// the page source's, which reads its state but checked, size, index and
// relative fields.
func TestUnreadableFieldsAllowOnlyWhatBothPathsHonour(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"id alone", flow.Selector{ID: "a"}, nil},
		{"text alone", flow.Selector{Text: "Save"}, nil},
		{"web field alone", flow.Selector{TestID: "t"}, nil},
		{"css with text", flow.Selector{CSS: ".btn", Text: "Save"}, []string{"text"}},
		{"id with text", flow.Selector{ID: "a", Text: "Save"}, []string{"text"}},
		{"role with text", flow.Selector{Role: "button", Text: "Save"}, []string{"text"}},
		{"text with a state filter", flow.Selector{Text: "Save", Enabled: &yes}, []string{"enabled"}},
		{"id with index", flow.Selector{ID: "a", Index: "1"}, []string{"index"}},
		{"text with a relative selector", flow.Selector{Text: "a", Below: &flow.Selector{Text: "b"}}, []string{"below"}},
		{"state filter alone", flow.Selector{Enabled: &yes, Selected: &yes}, nil},
		{"checked with a relative selector", flow.Selector{Checked: &yes, Below: &flow.Selector{Text: "b"}}, []string{"checked"}},
		{"text with a size", flow.Selector{Text: "a", Width: 5}, []string{"width"}},
		{"size alone", flow.Selector{Width: 10, Height: 20, Tolerance: 2}, nil},
		{"relative selector alone", flow.Selector{Below: &flow.Selector{Text: "b"}}, nil},
		{"two anchors", flow.Selector{Width: 5, Below: &flow.Selector{Text: "c"}, Above: &flow.Selector{Text: "d"}}, []string{"above"}},
		{"a state beside an anchor alone", flow.Selector{Enabled: &yes, Below: &flow.Selector{Text: "c"}}, []string{"enabled"}},
		{"read by neither path", flow.Selector{Traits: "button"}, []string{"traits"}},
		{"nth without a main field", flow.Selector{Nth: 1}, []string{"nth"}},
	}
	for _, mode := range []string{"", "browser"} {
		for _, c := range cases {
			if got := (&Driver{knownCDPType: mode}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
				t.Errorf("mode %q, %s: UnreadableFields = %v, want %v", mode, c.name, got, c.want)
			}
		}
	}
}
