package appium

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// Appium reads its platform's fields; the iOS source lacks checked and
// focused, which Android reads.
func TestUnreadableFieldsPerPlatform(t *testing.T) {
	yes := true
	both := flow.Selector{ID: "a", Text: "b", Enabled: &yes, Selected: &yes, Index: "1", Width: 5, Below: &flow.Selector{Text: "c"}}
	stateful := flow.Selector{ID: "a", Text: "b", Checked: &yes, Focused: &yes}
	cases := []struct {
		platform string
		sel      flow.Selector
		want     []string
	}{
		{"android", both, nil},
		{"ios", both, nil},
		{"android", stateful, nil},
		{"ios", stateful, []string{"checked", "focused"}},
		{"android", flow.Selector{CSS: ".a", Traits: "t"}, []string{"css", "traits"}},
		{"ios", flow.Selector{CSS: ".a"}, []string{"css"}},
	}
	for _, c := range cases {
		if got := (&Driver{platform: c.platform}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %s: UnreadableFields = %v, want %v", c.platform, c.sel.Describe(), got, c.want)
		}
	}
}

// A driver on a platform with no declared set panics rather than read nothing.
func TestUnreadableFieldsPanicOnUnknownPlatform(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("UnreadableFields did not panic for platform \"tvos\"")
		}
	}()
	(&Driver{platform: "tvos"}).UnreadableFields(flow.Selector{ID: "a"})
}

// Appium reads its platform's fields in any combination: a native find answers
// only a selector that sets nothing but its one field, and the page source,
// which takes the rest, reads every anchor and state.
func TestUnreadableFieldsInAnyCombination(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
	}{
		{"id with text", flow.Selector{ID: "a", Text: "b"}},
		{"id with a size", flow.Selector{ID: "a", Width: 5, Tolerance: 2}},
		{"text with a state", flow.Selector{Text: "b", Enabled: &yes}},
		{"id with text, a state and a size", flow.Selector{ID: "a", Text: "b", Enabled: &yes, Width: 5}},
		{"two anchors", flow.Selector{Width: 5, Below: &flow.Selector{Text: "c"}, Above: &flow.Selector{Text: "d"}}},
		{"a state beside an anchor alone", flow.Selector{Enabled: &yes, Below: &flow.Selector{Text: "c"}}},
	}
	for _, platform := range []string{"android", "ios"} {
		for _, c := range cases {
			if got := (&Driver{platform: platform}).UnreadableFields(c.sel); got != nil {
				t.Errorf("%s %s: UnreadableFields = %v, want none", platform, c.name, got)
			}
		}
	}
}

// A selector beside its text runs on every appium finder and matches on every
// field: assertVisible and tap find the disabled "Save", never the enabled one
// a text-only find would answer first.
func TestTextWithStatesOrSizeRunsOnEveryFinder(t *testing.T) {
	no := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/source") {
			writeJSON(w, map[string]interface{}{"value": `<?xml version="1.0" encoding="UTF-8"?>
<hierarchy rotation="0">
  <android.widget.Button text="Save" clickable="true" enabled="true" displayed="true" bounds="[0,0][100,50]"/>
  <android.widget.Button text="Save" clickable="true" enabled="false" displayed="true" bounds="[0,100][300,150]"/>
</hierarchy>`})
			return
		}
		// Every native find answers the enabled "Save".
		writeJSON(w, map[string]interface{}{"value": map[string]interface{}{"ELEMENT": "enabled-save"}})
	}))
	defer server.Close()
	driver := createTestAppiumDriver(server)

	for _, sel := range []flow.Selector{
		{Text: "Save", Enabled: &no},
		{Text: "Save", Width: 300},
	} {
		result := driver.Execute(&flow.AssertVisibleStep{Selector: sel, BaseStep: flow.BaseStep{TimeoutMs: 500}})
		if !result.Success || result.Element == nil || result.Element.Bounds.Y != 100 {
			t.Errorf("assertVisible %+v: success=%v element=%+v (%v), want the disabled Save at y=100", sel, result.Success, result.Element, result.Error)
		}
		info, err := driver.findElementForTap(sel, 500*time.Millisecond)
		if err != nil || info.Bounds.Y != 100 {
			t.Errorf("tap find %+v: %+v (%v), want the disabled Save at y=100", sel, info, err)
		}
	}
}

// An anchor is read by its own bounds, indexed or not; only the element a tap
// lands on is its clickable parent.
func TestAnchorIsReadByItsOwnBounds(t *testing.T) {
	row := &ParsedElement{Clickable: true, Bounds: core.Bounds{X: 0, Y: 0, Width: 100, Height: 200}}
	title := &ParsedElement{Text: "Title", Bounds: core.Bounds{X: 0, Y: 0, Width: 100, Height: 20}, Parent: row}
	item := &ParsedElement{Text: "Item", Bounds: core.Bounds{X: 0, Y: 50, Width: 100, Height: 20}, Parent: row}
	all := []*ParsedElement{row, title, item}
	for _, index := range []string{"", "0", "-1"} {
		sel := flow.Selector{Text: "Item", Below: &flow.Selector{Text: "Title", Index: index}}
		got, err := flow.Resolve(pageTree{all, "android"}, sel)
		if err != nil || got != item {
			t.Errorf("anchor index %q: Resolve = %+v (%v), want Item", index, got, err)
		}
	}
	if got := GetClickableElement(item); got != row {
		t.Errorf("GetClickableElement(Item) = %+v, want its clickable row", got)
	}
}
