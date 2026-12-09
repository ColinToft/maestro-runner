package appium

import (
	"reflect"
	"testing"
)

// Appium's iOS set is its Android set less checked and focused, which the iOS source lacks.
func TestReadableFieldsPerPlatform(t *testing.T) {
	ios := (&Driver{platform: "ios"}).ReadableSelectorFields()
	android := (&Driver{platform: "android"}).ReadableSelectorFields()
	want := map[string]bool{}
	for name := range android {
		want[name] = true
	}
	delete(want, "checked")
	delete(want, "focused")
	if len(want) != len(android)-2 {
		t.Fatalf("android set %v lacks checked or focused", android)
	}
	if !reflect.DeepEqual(ios, want) {
		t.Errorf("ios set = %v, want android's less checked and focused: %v", ios, want)
	}
}

// A driver on a platform with no declared set panics rather than read nothing.
func TestReadableFieldsPanicOnUnknownPlatform(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("ReadableSelectorFields did not panic for platform \"tvos\"")
		}
	}()
	(&Driver{platform: "tvos"}).ReadableSelectorFields()
}
