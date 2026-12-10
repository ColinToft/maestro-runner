package core

import "testing"

// A trait matches as an exact token, in any position of the list.
func TestHasTrait(t *testing.T) {
	cases := []struct {
		traits string
		want   bool
	}{
		{"Selected", true},
		{"Selected, Button", true},
		{"Button, Selected", true},
		{"PlaysSound, KeyboardKey, Selected", true},
		{"Button,Selected", true},
		{"", false},
		{"Button", false},
		{"ToggleButton, Button", false},
		{"NotEnabled", false},
		{"Unselected", false},
		{"Selectedness", false},
		{"selected", false},
	}
	for _, c := range cases {
		if got := HasTrait(c.traits, "Selected"); got != c.want {
			t.Errorf("HasTrait(%q, Selected) = %v, want %v", c.traits, got, c.want)
		}
	}
}
