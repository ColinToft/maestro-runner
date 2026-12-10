package uiautomator2

import (
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

func TestStateFiltersChainEveryStateSet(t *testing.T) {
	tr, fa := true, false
	cases := []struct {
		name string
		sel  flow.Selector
		want string
	}{
		{"empty", flow.Selector{}, ""},
		{"enabled=true", flow.Selector{Enabled: &tr}, ".enabled(true)"},
		{"enabled=false", flow.Selector{Enabled: &fa}, ".enabled(false)"},
		{"selected=true", flow.Selector{Selected: &tr}, ".selected(true)"},
		{"checked=true", flow.Selector{Checked: &tr}, ".checked(true)"},
		{"focused=true", flow.Selector{Focused: &tr}, ".focused(true)"},
		{"multi", flow.Selector{Enabled: &tr, Selected: &fa},
			".enabled(true).selected(false)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := StateFilters(c.sel); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
