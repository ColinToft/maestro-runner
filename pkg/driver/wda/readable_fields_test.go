package wda

import "testing"

// wda reads no checked (its source has none) and no focused (WDA fills hasFocus only on tvOS).
func TestReadableFieldsOmitWhatWDASourceLacks(t *testing.T) {
	fields := (&Driver{}).ReadableSelectorFields()
	for _, name := range []string{"checked", "focused"} {
		if fields[name] {
			t.Errorf("wda declares %q readable", name)
		}
	}
	for _, name := range []string{"enabled", "selected", "below", "insideOf"} {
		if !fields[name] {
			t.Errorf("wda does not declare %q readable", name)
		}
	}
}
