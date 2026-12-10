package uiautomator2

import (
	"fmt"
	"strings"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// Clickable is which variants of each group of UiSelectors a chain holds.
type Clickable int

const (
	// AnyElement holds the plain UiSelectors.
	AnyElement Clickable = iota
	// ClickableFirst holds the group's clickable variants, then the plain.
	ClickableFirst
	// ClickableOnly holds the clickable variants alone.
	ClickableOnly
)

// UiSelectors builds the UiSelector expressions, tried in order, that AND one
// clause of every field: each field offers groups of alternative clauses, tried
// group by group, each group's variants as clickable says.
func UiSelectors(fields [][][]string, sel flow.Selector, clickable Clickable) []string {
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
		if clickable != AnyElement {
			for _, chain := range group {
				selectors = append(selectors, "new UiSelector()"+chain+".clickable(true)"+states)
			}
		}
		if clickable != ClickableOnly {
			for _, chain := range group {
				selectors = append(selectors, "new UiSelector()"+chain+states)
			}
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
