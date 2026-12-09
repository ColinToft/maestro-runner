package uiautomator2

import (
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// uiautomator2 reads its native fields in any combination and no web field.
func TestUnreadableFieldsAreTheWebOnes(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"id with text, every state, index, size and a relative selector", flow.Selector{
			ID: "a", Text: "b", Enabled: &yes, Selected: &yes, Checked: &yes, Focused: &yes, Index: "1", Width: 5, Below: &flow.Selector{Text: "c"},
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
