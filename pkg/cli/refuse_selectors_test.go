package cli

import (
	"strings"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// A run is refused before any device work when a flow's step sets a selector
// field the platform cannot read; the error names every offending flow.
func TestRefuseUnsupportedSelectors(t *testing.T) {
	yes := true
	ok := flow.Flow{SourcePath: "ok.yaml", Steps: []flow.Step{&flow.TapOnStep{Selector: flow.Selector{ID: "a", Selected: &yes}}}}
	focused := flow.Flow{SourcePath: "focused.yaml", Steps: []flow.Step{&flow.TapOnStep{Selector: flow.Selector{ID: "a", Focused: &yes}}}}
	checked := flow.Flow{SourcePath: "checked.yaml", Steps: []flow.Step{&flow.AssertVisibleStep{Selector: flow.Selector{ID: "b", Checked: &yes}}}}

	if err := refuseUnsupportedSelectors([]flow.Flow{ok}, "ios"); err != nil {
		t.Errorf("supported fields refused: %v", err)
	}
	err := refuseUnsupportedSelectors([]flow.Flow{ok, focused, checked}, "ios")
	if err == nil {
		t.Fatal("expected a refusal")
	}
	for _, want := range []string{"focused.yaml", "focused", "checked.yaml", "checked"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal should mention %q, got %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "ok.yaml") {
		t.Errorf("refusal names a flow with only supported fields: %v", err)
	}
	if err := refuseUnsupportedSelectors([]flow.Flow{checked}, "android"); err != nil {
		t.Errorf("checked is readable on android, refused: %v", err)
	}
}
