package uiautomator2

import (
	"fmt"
	"strings"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// UiSelectors builds the UiSelector expressions, tried in order, that AND one
// clause of every field: each field offers groups of alternative clauses, tried
// group by group, and for a tap each group's clickable variants come first.
func UiSelectors(fields [][][]string, sel flow.Selector, preferClickable bool) []string {
	groups := [][]string{{""}}
	for _, field := range fields {
		var next [][]string
		for _, group := range groups {
			for _, alternatives := range field {
				var combined []string
				for _, prefix := range group {
					for _, clause := range alternatives {
						combined = append(combined, prefix+"."+clause)
					}
				}
				next = append(next, combined)
			}
		}
		groups = next
	}

	states := StateFilters(sel)
	var selectors []string
	for _, group := range groups {
		if preferClickable {
			for _, chain := range group {
				selectors = append(selectors, "new UiSelector()"+chain+".clickable(true)"+states)
			}
		}
		for _, chain := range group {
			selectors = append(selectors, "new UiSelector()"+chain+states)
		}
	}
	return selectors
}

// StateFilters returns the UiSelector chain for the states sel sets, e.g. ".enabled(true).checked(false)".
func StateFilters(sel flow.Selector) string {
	var filters strings.Builder
	if sel.Enabled != nil {
		filters.WriteString(fmt.Sprintf(".enabled(%t)", *sel.Enabled))
	}
	if sel.Selected != nil {
		filters.WriteString(fmt.Sprintf(".selected(%t)", *sel.Selected))
	}
	if sel.Checked != nil {
		filters.WriteString(fmt.Sprintf(".checked(%t)", *sel.Checked))
	}
	if sel.Focused != nil {
		filters.WriteString(fmt.Sprintf(".focused(%t)", *sel.Focused))
	}
	return filters.String()
}
