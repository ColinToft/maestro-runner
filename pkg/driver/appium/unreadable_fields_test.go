package appium

import (
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// Appium reads its platform's fields; the iOS source lacks checked and
// focused, which Android reads.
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

// A native find answers only a selector that sets nothing but its one field,
// so any combination goes to the page source, which reads them all; its
// relative resolver applies one anchor and reads states only beside text,
// id or size.
func TestUnreadableFieldsInAnyCombination(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"id with text", flow.Selector{ID: "a", Text: "b"}, nil},
		{"id with a size", flow.Selector{ID: "a", Width: 5, Tolerance: 2}, nil},
		{"text with a state", flow.Selector{Text: "b", Enabled: &yes}, nil},
		{"id with text, a state and a size", flow.Selector{ID: "a", Text: "b", Enabled: &yes, Width: 5}, nil},
		{"two anchors", flow.Selector{Width: 5, Below: &flow.Selector{Text: "c"}, Above: &flow.Selector{Text: "d"}}, []string{"above"}},
		{"a state beside an anchor alone", flow.Selector{Enabled: &yes, Below: &flow.Selector{Text: "c"}}, []string{"enabled"}},
	}
	for _, platform := range []string{"android", "ios"} {
		for _, c := range cases {
			if got := (&Driver{platform: platform}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s %s: UnreadableFields = %v, want %v", platform, c.name, got, c.want)
			}
		}
	}
}
