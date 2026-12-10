package core

import "strings"

// HasTrait reports whether WDA's traits attribute, a comma-separated list of
// UIAccessibilityTraits names ("Selected, Button") in no fixed order, holds
// trait. It is the only place an iOS page source reports selection: WDA
// writes no selected attribute.
func HasTrait(traits, trait string) bool {
	for _, t := range strings.Split(traits, ",") {
		if strings.TrimSpace(t) == trait {
			return true
		}
	}
	return false
}
