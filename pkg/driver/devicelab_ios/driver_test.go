package devicelab_ios

import "testing"

// devicelab_ios resolves no relative selectors and reads no focused (the runner's hasFocus is tvOS-only).
func TestReadableFieldsOmitRelativeSelectorsAndFocused(t *testing.T) {
	fields := (&Driver{}).ReadableSelectorFields()
	for _, name := range []string{
		"focused", "checked",
		"childOf", "below", "above", "leftOf", "rightOf", "containsChild", "containsDescendants", "insideOf",
	} {
		if fields[name] {
			t.Errorf("devicelab_ios declares %q readable", name)
		}
	}
	for _, name := range []string{"text", "id", "enabled", "selected"} {
		if !fields[name] {
			t.Errorf("devicelab_ios does not declare %q readable", name)
		}
	}
}
