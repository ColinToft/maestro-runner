package devicelab

import "testing"

// devicelab declares the web fields its WebView path matches, beside the native ones.
func TestReadableFieldsIncludeWebViewFields(t *testing.T) {
	fields := (&Driver{}).ReadableSelectorFields()
	for _, name := range []string{
		"css", "testId", "name", "placeholder", "href", "alt", "title", "role", "textRegex", "textContains",
		"text", "id", "checked", "focused", "below",
	} {
		if !fields[name] {
			t.Errorf("devicelab does not declare %q readable", name)
		}
	}
}
