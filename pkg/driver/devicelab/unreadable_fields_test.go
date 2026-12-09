package devicelab

import (
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// Whether or not a WebView is connected, a selector with a main field reads
// that field alone, since the WebView finder reads nothing else; one without
// a main field is the native path's, which reads its state, size, index and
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
		{"state filter alone", flow.Selector{Enabled: &yes, Checked: &yes}, nil},
		{"size alone", flow.Selector{Width: 10, Height: 20, Tolerance: 2}, nil},
		{"relative selector alone", flow.Selector{Below: &flow.Selector{Text: "b"}}, nil},
		{"read by neither path", flow.Selector{Traits: "button"}, []string{"traits"}},
		{"nth without a main field", flow.Selector{Nth: 1}, []string{"nth"}},
	}
	for _, c := range cases {
		if got := (&Driver{}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: UnreadableFields = %v, want %v", c.name, got, c.want)
		}
	}
}
