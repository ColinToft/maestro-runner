package appium

import (
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// Appium reads its platform's fields in any combination; the iOS source lacks
// checked and focused, which Android reads.
func TestUnreadableFieldsPerPlatform(t *testing.T) {
	yes := true
	both := flow.Selector{ID: "a", Text: "b", Enabled: &yes, Selected: &yes, Index: "1", Width: 5, Below: &flow.Selector{Text: "c"}}
	stateful := flow.Selector{ID: "a", Text: "b", Checked: &yes, Focused: &yes}
	cases := []struct {
		platform string
		sel      flow.Selector
		want     []string
	}{
		{"android", both, nil},
		{"ios", both, nil},
		{"android", stateful, nil},
		{"ios", stateful, []string{"checked", "focused"}},
		{"android", flow.Selector{CSS: ".a", Traits: "t"}, []string{"css", "traits"}},
		{"ios", flow.Selector{CSS: ".a"}, []string{"css"}},
	}
	for _, c := range cases {
		if got := (&Driver{platform: c.platform}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s: UnreadableFields = %v, want %v", c.platform, c.sel.Describe(), got, c.want)
		}
	}
}

// A driver on a platform with no declared set panics rather than read nothing.
func TestUnreadableFieldsPanicOnUnknownPlatform(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("UnreadableFields did not panic for platform \"tvos\"")
		}
	}()
	(&Driver{platform: "tvos"}).UnreadableFields(flow.Selector{ID: "a"})
}
