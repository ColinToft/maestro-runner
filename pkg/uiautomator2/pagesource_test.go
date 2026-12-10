package uiautomator2

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

const sampleHierarchy = `<?xml version="1.0" encoding="UTF-8"?>
<hierarchy rotation="0">
  <node index="0" text="" resource-id="" class="android.widget.FrameLayout" bounds="[0,0][1080,1920]" clickable="false" enabled="true">
    <node index="0" text="Login" resource-id="com.app:id/login_btn" class="android.widget.Button" bounds="[100,200][300,280]" clickable="true" enabled="true"/>
    <node index="1" text="Sign Up" resource-id="com.app:id/signup_btn" class="android.widget.Button" bounds="[100,300][300,380]" clickable="true" enabled="true"/>
    <node index="2" text="" resource-id="com.app:id/container" class="android.widget.LinearLayout" bounds="[0,400][1080,800]" clickable="false" enabled="true">
      <node index="0" text="Username" resource-id="com.app:id/label" class="android.widget.TextView" bounds="[50,420][200,460]" clickable="false" enabled="true"/>
      <node index="1" text="" resource-id="com.app:id/input" class="android.widget.EditText" bounds="[50,470][500,530]" clickable="true" enabled="true" focused="true"/>
    </node>
  </node>
</hierarchy>`

func TestParsePageSource(t *testing.T) {
	elements, err := parsePageSource(sampleHierarchy)
	if err != nil {
		t.Fatalf("parsePageSource failed: %v", err)
	}

	if len(elements) == 0 {
		t.Fatal("expected elements, got none")
	}

	// Should have 6 elements total (1 root + 3 children + 2 grandchildren)
	if len(elements) != 6 {
		t.Errorf("expected 6 elements, got %d", len(elements))
	}

	// Check first button
	var loginBtn *parsedElement
	for _, e := range elements {
		if e.Text == "Login" {
			loginBtn = e
			break
		}
	}
	if loginBtn == nil {
		t.Fatal("Login button not found")
	}
	if loginBtn.ResourceID != "com.app:id/login_btn" {
		t.Errorf("expected resource-id com.app:id/login_btn, got %s", loginBtn.ResourceID)
	}
	if !loginBtn.Clickable {
		t.Error("expected Login button to be clickable")
	}
}

func TestParsePageSourceInvalidXML(t *testing.T) {
	_, err := parsePageSource("not xml")
	if err == nil {
		t.Error("expected error for invalid XML")
	}
}

func TestParseBounds(t *testing.T) {
	tests := []struct {
		input    string
		expected core.Bounds
	}{
		{"[0,0][100,200]", core.Bounds{X: 0, Y: 0, Width: 100, Height: 200}},
		{"[50,100][150,300]", core.Bounds{X: 50, Y: 100, Width: 100, Height: 200}},
		{"invalid", core.Bounds{}},
		{"[0,0]", core.Bounds{}},
	}

	for _, tt := range tests {
		got := parseBounds(tt.input)
		if got != tt.expected {
			t.Errorf("parseBounds(%q) = %+v, want %+v", tt.input, got, tt.expected)
		}
	}
}

func TestFilterBySelector(t *testing.T) {
	elements, _ := parsePageSource(sampleHierarchy)

	// Filter by text
	sel := flow.Selector{Text: "Login"}
	result := filterBySelector(elements, sel)
	if len(result) != 1 {
		t.Errorf("expected 1 element with text 'Login', got %d", len(result))
	}

	// Filter by ID (partial match)
	sel = flow.Selector{ID: "login_btn"}
	result = filterBySelector(elements, sel)
	if len(result) != 1 {
		t.Errorf("expected 1 element with ID containing 'login_btn', got %d", len(result))
	}

	// Filter by text case-insensitive
	sel = flow.Selector{Text: "login"}
	result = filterBySelector(elements, sel)
	if len(result) != 1 {
		t.Errorf("expected 1 element with text 'login' (case-insensitive), got %d", len(result))
	}
}

func TestFilterBySelectorSize(t *testing.T) {
	elements, _ := parsePageSource(sampleHierarchy)

	// Login button is 200x80 [100,200][300,280]
	sel := flow.Selector{Width: 200, Height: 80}
	result := filterBySelector(elements, sel)
	if len(result) != 2 { // Login and Sign Up buttons have same size
		t.Errorf("expected 2 elements with size 200x80, got %d", len(result))
	}

	// With tolerance
	sel = flow.Selector{Width: 195, Height: 75, Tolerance: 10}
	result = filterBySelector(elements, sel)
	if len(result) != 2 {
		t.Errorf("expected 2 elements within tolerance, got %d", len(result))
	}
}

func TestFilterBySelectorState(t *testing.T) {
	elements, _ := parsePageSource(sampleHierarchy)

	enabled := true
	sel := flow.Selector{Enabled: &enabled}
	result := filterBySelector(elements, sel)
	if len(result) != 6 { // All elements are enabled
		t.Errorf("expected 6 enabled elements, got %d", len(result))
	}

	disabled := false
	sel = flow.Selector{Enabled: &disabled}
	result = filterBySelector(elements, sel)
	if len(result) != 0 {
		t.Errorf("expected 0 disabled elements, got %d", len(result))
	}
}

func TestFilterBelow(t *testing.T) {
	elements, _ := parsePageSource(sampleHierarchy)

	// Find Login button as anchor
	var anchor *parsedElement
	for _, e := range elements {
		if e.Text == "Login" {
			anchor = e
			break
		}
	}

	result := filterBelow(elements, anchor)

	// Sign Up and container elements are below Login
	if len(result) < 1 {
		t.Error("expected elements below Login button")
	}

	// First result should be closest (Sign Up)
	if result[0].Text != "Sign Up" {
		t.Errorf("expected Sign Up to be first below, got %s", result[0].Text)
	}
}

func TestFilterAbove(t *testing.T) {
	elements, _ := parsePageSource(sampleHierarchy)

	// Find Sign Up button as anchor
	var anchor *parsedElement
	for _, e := range elements {
		if e.Text == "Sign Up" {
			anchor = e
			break
		}
	}

	result := filterAbove(elements, anchor)

	// Login button is above Sign Up
	found := false
	for _, e := range result {
		if e.Text == "Login" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected Login button to be above Sign Up")
	}
}

func TestFilterChildOf(t *testing.T) {
	elements, _ := parsePageSource(sampleHierarchy)

	// Find container as anchor
	var container *parsedElement
	for _, e := range elements {
		if e.ResourceID == "com.app:id/container" {
			container = e
			break
		}
	}

	result := filterChildOf(elements, container)

	// Username label and input are children of container
	if len(result) < 2 {
		t.Errorf("expected at least 2 children of container, got %d", len(result))
	}
}

func TestFilterContainsChild(t *testing.T) {
	elements, _ := parsePageSource(sampleHierarchy)

	// Find Username label as anchor
	var label *parsedElement
	for _, e := range elements {
		if e.Text == "Username" {
			label = e
			break
		}
	}

	result := filterContainsChild(elements, label)

	// Container should contain Username label
	found := false
	for _, e := range result {
		if e.ResourceID == "com.app:id/container" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected container to be found as parent of Username")
	}
}

func TestFilterContainsDescendants(t *testing.T) {
	elements, _ := parsePageSource(sampleHierarchy)

	// Find elements that contain both "Username" and an input field
	descendants := []*flow.Selector{
		{Text: "Username"},
		{ID: "input"},
	}

	result := filterContainsDescendants(elements, elements, descendants)

	// Should find container and root
	if len(result) < 1 {
		t.Error("expected at least 1 element containing both descendants")
	}
}

func TestDeepestMatchingElement(t *testing.T) {
	elements, _ := parsePageSource(sampleHierarchy)

	// Filter to get multiple matches
	sel := flow.Selector{ID: "com.app"}
	matches := filterBySelector(elements, sel)

	deepest := deepestMatchingElement(matches)
	if deepest == nil {
		t.Fatal("expected deepest element, got nil")
	}

	// Deepest should have highest depth
	for _, e := range matches {
		if e.Depth > deepest.Depth {
			t.Errorf("found element with depth %d > deepest depth %d", e.Depth, deepest.Depth)
		}
	}
}

func TestDeepestMatchingElementEmpty(t *testing.T) {
	result := deepestMatchingElement(nil)
	if result != nil {
		t.Error("expected nil for empty slice")
	}
}

func TestSortClickableFirst(t *testing.T) {
	elements := []*parsedElement{
		{Text: "A", Clickable: false},
		{Text: "B", Clickable: true},
		{Text: "C", Clickable: false},
		{Text: "D", Clickable: true},
	}

	result := sortClickableFirst(elements)

	// First two should be clickable
	if !result[0].Clickable || !result[1].Clickable {
		t.Error("expected clickable elements first")
	}
	if result[2].Clickable || result[3].Clickable {
		t.Error("expected non-clickable elements last")
	}
}

func TestWithinTolerance(t *testing.T) {
	tests := []struct {
		actual, expected, tolerance int
		want                        bool
	}{
		{100, 100, 5, true},
		{102, 100, 5, true},
		{98, 100, 5, true},
		{105, 100, 5, true},
		{95, 100, 5, true},
		{106, 100, 5, false},
		{94, 100, 5, false},
	}

	for _, tt := range tests {
		got := withinTolerance(tt.actual, tt.expected, tt.tolerance)
		if got != tt.want {
			t.Errorf("withinTolerance(%d, %d, %d) = %v, want %v",
				tt.actual, tt.expected, tt.tolerance, got, tt.want)
		}
	}
}

func TestMatchesSelector(t *testing.T) {
	elem := &parsedElement{
		Text:        "Login Button",
		ContentDesc: "Sign in to your account",
		ResourceID:  "com.app:id/login",
		Enabled:     true,
		Selected:    false,
		Bounds:      core.Bounds{Width: 200, Height: 80},
	}

	tests := []struct {
		name string
		sel  flow.Selector
		want bool
	}{
		{"text match", flow.Selector{Text: "Login"}, true},
		{"text no match", flow.Selector{Text: "Signup"}, false},
		{"text in content-desc", flow.Selector{Text: "Sign in"}, true},
		{"id match", flow.Selector{ID: "login"}, true},
		{"id no match", flow.Selector{ID: "signup"}, false},
		{"size match", flow.Selector{Width: 200, Height: 80}, true},
		{"size no match", flow.Selector{Width: 300, Height: 80}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := matchesSelector(elem, tt.sel)
			if got != tt.want {
				t.Errorf("matchesSelector() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMatchesSelectorRegexID(t *testing.T) {
	tests := []struct {
		name string
		elem *parsedElement
		sel  flow.Selector
		want bool
	}{
		{
			"regex matches resource ID",
			&parsedElement{ResourceID: "com.app:id/item_123"},
			flow.Selector{ID: "item_\\d+"},
			true,
		},
		{
			"regex no match",
			&parsedElement{ResourceID: "com.app:id/item_abc"},
			flow.Selector{ID: "item_\\d+$"},
			false,
		},
		{
			"wildcard regex matches",
			&parsedElement{ResourceID: "com.app:id/my-item-id_456"},
			flow.Selector{ID: "my-item-id_.*"},
			true,
		},
		{
			"literal ID still works as contains",
			&parsedElement{ResourceID: "com.app:id/login_btn"},
			flow.Selector{ID: "login_btn"},
			true,
		},
		{
			"invalid regex falls back to contains",
			&parsedElement{ResourceID: "com.app:id/test[invalid"},
			flow.Selector{ID: "test[invalid"},
			true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := matchesSelector(tt.elem, tt.sel)
			if got != tt.want {
				t.Errorf("matchesSelector() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMatchesID(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		id      string
		want    bool
	}{
		{"literal contains", "login", "com.app:id/login_btn", true},
		{"literal no match", "signup", "com.app:id/login_btn", false},
		{"regex match", "login_\\d+", "com.app:id/login_123", true},
		{"regex no match", "^login$", "com.app:id/login", false},
		{"wildcard match", "item_.*", "item_abc", true},
		{"invalid regex fallback", "[invalid", "test[invalid", true},
		{"invalid regex, no substring", "[invalid", "test", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := matchesID(tt.pattern, tt.id)
			if got != tt.want {
				t.Errorf("matchesID(%q, %q) = %v, want %v", tt.pattern, tt.id, got, tt.want)
			}
		})
	}
}

func TestMatchesSelectorStateFilters(t *testing.T) {
	elem := &parsedElement{
		Text:     "Checkbox",
		Enabled:  true,
		Selected: false,
		Focused:  true,
	}

	enabled := true
	if !matchesSelector(elem, flow.Selector{Enabled: &enabled}) {
		t.Error("expected match for enabled=true")
	}

	selected := true
	if matchesSelector(elem, flow.Selector{Selected: &selected}) {
		t.Error("expected no match for selected=true (elem is not selected)")
	}

	focused := true
	if !matchesSelector(elem, flow.Selector{Focused: &focused}) {
		t.Error("expected match for focused=true")
	}
}

func TestMatchesSelectorEmptyText(t *testing.T) {
	elem := &parsedElement{
		Text: "",
	}

	// Empty selector should match
	if !matchesSelector(elem, flow.Selector{}) {
		t.Error("expected empty selector to match")
	}
}

func TestFilterLeftOf(t *testing.T) {
	// Create elements in a horizontal layout
	elements := []*parsedElement{
		{Text: "Left", Bounds: core.Bounds{X: 0, Y: 100, Width: 100, Height: 50}},
		{Text: "Middle", Bounds: core.Bounds{X: 150, Y: 100, Width: 100, Height: 50}},
		{Text: "Right", Bounds: core.Bounds{X: 300, Y: 100, Width: 100, Height: 50}},
	}

	// Find elements left of Middle
	anchor := elements[1] // Middle
	result := filterLeftOf(elements, anchor)

	if len(result) != 1 {
		t.Errorf("expected 1 element left of Middle, got %d", len(result))
	}
	if result[0].Text != "Left" {
		t.Errorf("expected 'Left', got %s", result[0].Text)
	}
}

func TestFilterRightOf(t *testing.T) {
	// Create elements in a horizontal layout
	elements := []*parsedElement{
		{Text: "Left", Bounds: core.Bounds{X: 0, Y: 100, Width: 100, Height: 50}},
		{Text: "Middle", Bounds: core.Bounds{X: 150, Y: 100, Width: 100, Height: 50}},
		{Text: "Right", Bounds: core.Bounds{X: 300, Y: 100, Width: 100, Height: 50}},
	}

	// Find elements right of Middle
	anchor := elements[1] // Middle (ends at x=250)
	result := filterRightOf(elements, anchor)

	if len(result) != 1 {
		t.Errorf("expected 1 element right of Middle, got %d", len(result))
	}
	if result[0].Text != "Right" {
		t.Errorf("expected 'Right', got %s", result[0].Text)
	}
}

func TestFilterLeftOfMultiple(t *testing.T) {
	// Multiple elements left - should sort by closest first
	elements := []*parsedElement{
		{Text: "Far", Bounds: core.Bounds{X: 0, Y: 100, Width: 50, Height: 50}},
		{Text: "Near", Bounds: core.Bounds{X: 100, Y: 100, Width: 50, Height: 50}},
		{Text: "Anchor", Bounds: core.Bounds{X: 200, Y: 100, Width: 50, Height: 50}},
	}

	anchor := elements[2]
	result := filterLeftOf(elements, anchor)

	if len(result) != 2 {
		t.Errorf("expected 2 elements, got %d", len(result))
	}
	// Nearest (highest right edge) should be first
	if result[0].Text != "Near" {
		t.Errorf("expected 'Near' first (closest), got %s", result[0].Text)
	}
}

func TestFilterRightOfMultiple(t *testing.T) {
	// Multiple elements right - should sort by closest first
	elements := []*parsedElement{
		{Text: "Anchor", Bounds: core.Bounds{X: 0, Y: 100, Width: 50, Height: 50}},
		{Text: "Near", Bounds: core.Bounds{X: 100, Y: 100, Width: 50, Height: 50}},
		{Text: "Far", Bounds: core.Bounds{X: 200, Y: 100, Width: 50, Height: 50}},
	}

	anchor := elements[0]
	result := filterRightOf(elements, anchor)

	if len(result) != 2 {
		t.Errorf("expected 2 elements, got %d", len(result))
	}
	// Nearest (lowest left edge) should be first
	if result[0].Text != "Near" {
		t.Errorf("expected 'Near' first (closest), got %s", result[0].Text)
	}
}

func TestFilterBelowMultiple(t *testing.T) {
	// Multiple elements below - should sort by closest first
	elements := []*parsedElement{
		{Text: "Anchor", Bounds: core.Bounds{X: 100, Y: 0, Width: 50, Height: 50}},
		{Text: "Near", Bounds: core.Bounds{X: 100, Y: 100, Width: 50, Height: 50}},
		{Text: "Far", Bounds: core.Bounds{X: 100, Y: 200, Width: 50, Height: 50}},
	}

	anchor := elements[0]
	result := filterBelow(elements, anchor)

	if len(result) != 2 {
		t.Errorf("expected 2 elements, got %d", len(result))
	}
	if result[0].Text != "Near" {
		t.Errorf("expected 'Near' first (closest), got %s", result[0].Text)
	}
}

func TestFilterAboveMultiple(t *testing.T) {
	// Multiple elements above - should sort by closest first
	elements := []*parsedElement{
		{Text: "Far", Bounds: core.Bounds{X: 100, Y: 0, Width: 50, Height: 50}},
		{Text: "Near", Bounds: core.Bounds{X: 100, Y: 100, Width: 50, Height: 50}},
		{Text: "Anchor", Bounds: core.Bounds{X: 100, Y: 200, Width: 50, Height: 50}},
	}

	anchor := elements[2]
	result := filterAbove(elements, anchor)

	if len(result) != 2 {
		t.Errorf("expected 2 elements, got %d", len(result))
	}
	if result[0].Text != "Near" {
		t.Errorf("expected 'Near' first (closest), got %s", result[0].Text)
	}
}

func TestFilterContainsDescendantsNoMatch(t *testing.T) {
	elements := []*parsedElement{
		{Text: "Parent", Bounds: core.Bounds{X: 0, Y: 0, Width: 200, Height: 200}},
		{Text: "Child", Bounds: core.Bounds{X: 10, Y: 10, Width: 50, Height: 50}},
	}

	// Look for descendants that don't exist
	descendants := []*flow.Selector{
		{Text: "NonExistent"},
	}

	result := filterContainsDescendants(elements, elements, descendants)
	if len(result) != 0 {
		t.Errorf("expected 0 elements, got %d", len(result))
	}
}

func TestIsInside(t *testing.T) {
	outer := core.Bounds{X: 0, Y: 0, Width: 100, Height: 100}

	tests := []struct {
		name  string
		inner core.Bounds
		want  bool
	}{
		{"fully inside", core.Bounds{X: 10, Y: 10, Width: 50, Height: 50}, true},
		{"same bounds", core.Bounds{X: 0, Y: 0, Width: 100, Height: 100}, true},
		{"left edge outside", core.Bounds{X: -10, Y: 10, Width: 50, Height: 50}, false},
		{"right edge outside", core.Bounds{X: 60, Y: 10, Width: 50, Height: 50}, false},
		{"top edge outside", core.Bounds{X: 10, Y: -10, Width: 50, Height: 50}, false},
		{"bottom edge outside", core.Bounds{X: 10, Y: 60, Width: 50, Height: 50}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isInside(tt.inner, outer)
			if got != tt.want {
				t.Errorf("isInside() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSortByDistanceY(t *testing.T) {
	elements := []*parsedElement{
		{Text: "Far", Bounds: core.Bounds{Y: 200}},
		{Text: "Near", Bounds: core.Bounds{Y: 110}},
		{Text: "Middle", Bounds: core.Bounds{Y: 150}},
	}

	sortByDistanceY(elements, 100)

	if elements[0].Text != "Near" {
		t.Errorf("expected 'Near' first, got %s", elements[0].Text)
	}
	if elements[1].Text != "Middle" {
		t.Errorf("expected 'Middle' second, got %s", elements[1].Text)
	}
	if elements[2].Text != "Far" {
		t.Errorf("expected 'Far' third, got %s", elements[2].Text)
	}
}

func TestSortByDistanceYReverse(t *testing.T) {
	elements := []*parsedElement{
		{Text: "Far", Bounds: core.Bounds{Y: 0, Height: 50}},     // bottom at 50
		{Text: "Near", Bounds: core.Bounds{Y: 80, Height: 50}},   // bottom at 130
		{Text: "Middle", Bounds: core.Bounds{Y: 40, Height: 50}}, // bottom at 90
	}

	sortByDistanceYReverse(elements, 150)

	if elements[0].Text != "Near" {
		t.Errorf("expected 'Near' first (bottom at 130), got %s", elements[0].Text)
	}
}

func TestSortByDistanceX(t *testing.T) {
	elements := []*parsedElement{
		{Text: "Far", Bounds: core.Bounds{X: 200}},
		{Text: "Near", Bounds: core.Bounds{X: 110}},
		{Text: "Middle", Bounds: core.Bounds{X: 150}},
	}

	sortByDistanceX(elements, 100)

	if elements[0].Text != "Near" {
		t.Errorf("expected 'Near' first, got %s", elements[0].Text)
	}
}

func TestSortByDistanceXReverse(t *testing.T) {
	elements := []*parsedElement{
		{Text: "Far", Bounds: core.Bounds{X: 0, Width: 50}},
		{Text: "Near", Bounds: core.Bounds{X: 80, Width: 50}},
		{Text: "Middle", Bounds: core.Bounds{X: 40, Width: 50}},
	}

	sortByDistanceXReverse(elements, 150)

	if elements[0].Text != "Near" {
		t.Errorf("expected 'Near' first, got %s", elements[0].Text)
	}
}

// keep leaves in the tree only what every option set lets through: a hidden
// element under SkipHidden, and one less than 10% on a screen that answers
// its size, are left out.
func TestPageSourceKeepsWhatEveryOptionLetsThrough(t *testing.T) {
	el := func(text string, x, y int, displayed bool) *parsedElement {
		return &parsedElement{Text: text, Displayed: displayed, Bounds: core.Bounds{X: x, Y: y, Width: 200, Height: 80}}
	}
	elements := []*parsedElement{
		el("on", 100, 200, true),
		el("hidden", 100, 200, false),
		el("off right", 1200, 200, true),
		el("off below", 100, 2000, true),
		el("half on", 980, 200, true), // 100 of 200 wide on screen
		el("5% on", 1070, 200, true),  // 10 of 200 wide on screen
		el("hidden and off", 1200, 200, false),
	}
	screen := func() (int, int, error) { return 1080, 1920, nil }
	noScreen := func() (int, int, error) { return 0, 0, errors.New("no size") }
	all := "on,hidden,off right,off below,half on,5% on,hidden and off"
	cases := []struct {
		name string
		p    PageSource
		want string
	}{
		{"no options", PageSource{}, all},
		{"a screen with no size", PageSource{ScreenSize: noScreen}, all},
		{"SkipHidden", PageSource{SkipHidden: true}, "on,off right,off below,half on,5% on"},
		{"a screen", PageSource{ScreenSize: screen}, "on,hidden,half on"},
		{"SkipHidden and a screen", PageSource{SkipHidden: true, ScreenSize: screen}, "on,half on"},
		{"SkipHidden and a screen with no size", PageSource{SkipHidden: true, ScreenSize: noScreen}, "on,off right,off below,half on,5% on"},
	}
	for _, c := range cases {
		var got []string
		for _, e := range c.p.keep(elements) {
			got = append(got, e.Text)
		}
		if strings.Join(got, ",") != c.want {
			t.Errorf("%s: kept %v, want %s", c.name, got, c.want)
		}
	}
}

// Find reads the tree keep leaves: under SkipHidden a hidden element matches
// no target, anchor or descendant.
func TestPageSourceFindReadsOnlyTheKeptTree(t *testing.T) {
	const source = `<hierarchy>
<node text="Row" bounds="[0,0][100,100]" displayed="true">
<node text="Save" bounds="[10,10][50,50]" displayed="false"/>
</node>
<node text="Save" bounds="[0,200][100,250]" displayed="true"/>
</hierarchy>`
	cases := []struct {
		sel                 flow.Selector
		wantAll, wantShownY int // the match's y, or -1 for none
	}{
		{flow.Selector{Text: "Save"}, 10, 200},
		{flow.Selector{Text: "Row", ContainsDescendants: []*flow.Selector{{Text: "Save"}}}, 0, -1},
		{flow.Selector{Text: "Row", Above: &flow.Selector{Text: "Save"}}, 0, 0},
		{flow.Selector{Text: "Row", ContainsChild: &flow.Selector{Text: "Save"}}, 0, -1},
	}
	y := func(p PageSource, sel flow.Selector) int {
		info, err := p.Find(sel)
		if errors.Is(err, flow.ErrNoMatch) {
			return -1
		}
		if err != nil {
			t.Fatalf("%s: Find = %v", sel.Describe(), err)
		}
		return info.Bounds.Y
	}
	src := func() (string, error) { return source, nil }
	for _, c := range cases {
		if got := y(PageSource{Source: src}, c.sel); got != c.wantAll {
			t.Errorf("%s: found y=%d, want %d", c.sel.Describe(), got, c.wantAll)
		}
		if got := y(PageSource{Source: src, SkipHidden: true}, c.sel); got != c.wantShownY {
			t.Errorf("%s under SkipHidden: found y=%d, want %d", c.sel.Describe(), got, c.wantShownY)
		}
	}
}

// Find describes the match by its own text and state and by the bounds of
// its clickable parent, where a tap lands; it wraps a fetch or parse error.
func TestPageSourceFindAnswersWithTheTapTarget(t *testing.T) {
	src := func(s string, err error) func() (string, error) {
		return func() (string, error) { return s, err }
	}
	info, err := PageSource{Source: src(`<hierarchy>
<node bounds="[0,0][100,100]" clickable="true">
<node text="Save" bounds="[10,10][50,50]" enabled="true" displayed="false"/>
</node></hierarchy>`, nil)}.Find(flow.Selector{Text: "Save"})
	want := core.ElementInfo{Text: "Save", Bounds: core.Bounds{Width: 100, Height: 100}, Enabled: true}
	if err != nil || !reflect.DeepEqual(*info, want) {
		t.Errorf("Find = %+v (%v), want %+v", info, err, want)
	}
	boom := errors.New("boom")
	if _, err := (PageSource{Source: src("", boom)}).Find(flow.Selector{Text: "a"}); !errors.Is(err, boom) {
		t.Errorf("Find on a fetch error = %v, want it wrapped", err)
	}
	if _, err := (PageSource{Source: src("<node", nil)}).Find(flow.Selector{Text: "a"}); err == nil || !strings.Contains(err.Error(), "parse") {
		t.Errorf("Find on bad XML = %v, want a parse error", err)
	}
}

// makeElement is a tiny helper for building parsedElement test fixtures.
func makeElement(x, y, w, h, depth int) *parsedElement {
	return &parsedElement{
		Bounds: core.Bounds{X: x, Y: y, Width: w, Height: h},
		Depth:  depth,
	}
}

func TestMatchesText(t *testing.T) {
	cases := []struct {
		name                         string
		pattern, text, content, hint string
		want                         bool
	}{
		{"literal text match", "Login", "Login Button", "", "", true},
		{"literal case-insensitive", "LOGIN", "login button", "", "", true},
		{"literal content-desc", "submit", "", "Submit form", "", true},
		{"literal hint", "search", "", "", "Search...", true},
		{"literal no match", "logout", "Login", "", "", false},
		{"regex match text", "^Login$", "Login", "", "", true},
		{"regex no match", "^Login$", "Logout", "", "", false},
		{"regex match content-desc", "^Submit$", "", "Submit", "", true},
	}
	for _, c := range cases {
		if got := matchesText(c.pattern, c.text, c.content, c.hint); got != c.want {
			t.Errorf("%s: matchesText(%q,%q,%q,%q) = %v, want %v",
				c.name, c.pattern, c.text, c.content, c.hint, got, c.want)
		}
	}
}

// Each position filter counts an element flush with the anchor's edge as on
// that side.
func TestPositionFiltersCountAFlushEdge(t *testing.T) {
	cases := []struct {
		name   string
		filter func([]*parsedElement, *parsedElement) []*parsedElement
		anchor *parsedElement
		flush  *parsedElement
		over   *parsedElement // crosses the edge by one pixel
	}{
		{"below", filterBelow, makeElement(0, 100, 50, 50, 0), makeElement(0, 150, 10, 10, 0), makeElement(0, 149, 10, 10, 0)},
		{"above", filterAbove, makeElement(0, 100, 50, 50, 0), makeElement(0, 0, 10, 100, 0), makeElement(0, 0, 10, 101, 0)},
		{"left of", filterLeftOf, makeElement(100, 0, 50, 10, 0), makeElement(60, 0, 40, 10, 0), makeElement(61, 0, 40, 10, 0)},
		{"right of", filterRightOf, makeElement(100, 0, 50, 10, 0), makeElement(150, 0, 10, 10, 0), makeElement(149, 0, 10, 10, 0)},
		{"child of", filterChildOf, makeElement(0, 0, 100, 100, 0), makeElement(0, 0, 100, 100, 1), makeElement(-1, 0, 10, 10, 1)},
	}
	for _, c := range cases {
		got := c.filter([]*parsedElement{c.flush, c.over}, c.anchor)
		if len(got) != 1 || got[0] != c.flush {
			t.Errorf("%s: kept %d elements, want only the flush one", c.name, len(got))
		}
	}
}

// pageTree.Relate applies the filter each relation names.
func TestPageTreeRelateAppliesEachRelation(t *testing.T) {
	anchor := makeElement(0, 100, 50, 50, 0)
	below := makeElement(0, 200, 10, 10, 0)
	above := makeElement(0, 50, 10, 10, 0)
	elems := []*parsedElement{below, above}
	cases := []struct {
		r      flow.Relation
		expect int
	}{
		{flow.RelBelow, 1},
		{flow.RelAbove, 1},
		{flow.RelLeftOf, 0}, // none has a right edge left of x=0
		{flow.RelRightOf, 0},
		{flow.RelChildOf, 0},
		{flow.RelContainsChild, 0},
		{flow.RelInsideOf, 0},
	}
	for _, c := range cases {
		if got := pageTree(elems).Relate(elems, anchor, c.r); len(got) != c.expect {
			t.Errorf("relation %v: got %d results, want %d", c.r, len(got), c.expect)
		}
	}
}

func TestContainsAllDescendants(t *testing.T) {
	parent := makeElement(0, 0, 100, 100, 0)
	innerA := &parsedElement{Text: "Submit", Bounds: core.Bounds{X: 10, Y: 10, Width: 50, Height: 20}}
	innerB := &parsedElement{ResourceID: "com.app:id/username", Bounds: core.Bounds{X: 10, Y: 50, Width: 50, Height: 20}}
	outsideC := &parsedElement{Text: "Cancel", Bounds: core.Bounds{X: 200, Y: 200, Width: 50, Height: 20}}
	all := []*parsedElement{parent, innerA, innerB, outsideC}
	cases := []struct {
		desc []*flow.Selector
		want bool
	}{
		{[]*flow.Selector{{Text: "Submit"}, {ID: "username"}}, true},
		// Cancel lies outside the parent.
		{[]*flow.Selector{{Text: "Submit"}, {Text: "Cancel"}}, false},
		{[]*flow.Selector{{Text: "DoesNotExist"}}, false},
	}
	for i, c := range cases {
		if got := containsAllDescendants(parent, all, c.desc); got != c.want {
			t.Errorf("case %d: containsAllDescendants = %v, want %v", i, got, c.want)
		}
	}
}

func TestFilterInsideOf(t *testing.T) {
	anchor := makeElement(0, 0, 100, 100, 0)
	elems := []*parsedElement{
		makeElement(40, 40, 10, 10, 0),   // center (45,45) inside
		makeElement(90, 90, 20, 20, 0),   // center (100,100) on the edge
		makeElement(150, 150, 10, 10, 0), // center way outside
	}
	got := filterInsideOf(elems, anchor)
	if len(got) != 2 || got[0] != elems[0] || got[1] != elems[1] {
		t.Errorf("filterInsideOf = %v, want the first two", got)
	}
}

func TestParsePageSourceReadsBothFormats(t *testing.T) {
	cases := []struct {
		name, xml string
	}{
		{"node tags", `<hierarchy><node class="android.widget.TextView" text="hello" bounds="[10,10][100,40]"/></hierarchy>`},
		{"class-name tags", `<hierarchy><android.widget.TextView text="hello" bounds="[10,10][100,40]"/></hierarchy>`},
	}
	for _, c := range cases {
		elems, err := parsePageSource(c.xml)
		if err != nil || len(elems) != 1 {
			t.Fatalf("%s: parsePageSource = %v, %v", c.name, elems, err)
		}
		got := fmt.Sprintf("%s %s %+v", elems[0].ClassName, elems[0].Text, elems[0].Bounds)
		if want := "android.widget.TextView hello {X:10 Y:10 Width:90 Height:30}"; got != want {
			t.Errorf("%s: parsed %q, want %q", c.name, got, want)
		}
	}
	for attr, want := range map[string]bool{
		"":                   true,
		` displayed="true"`:  true,
		` displayed="false"`: false,
		` displayed="other"`: true,
	} {
		elems, err := parsePageSource(`<hierarchy><node text="a"` + attr + `/></hierarchy>`)
		if err != nil {
			t.Fatalf("%q: %v", attr, err)
		}
		if elems[0].Displayed != want {
			t.Errorf("%q: Displayed = %v, want %v", attr, elems[0].Displayed, want)
		}
	}
	for _, bad := range []string{"", "<not closed", "<root/>"} {
		if _, err := parsePageSource(bad); err == nil {
			t.Errorf("parsePageSource(%q) = nil error, want one", bad)
		}
	}
}

func TestGetClickableElement(t *testing.T) {
	if e := getClickableElement(nil); e != nil {
		t.Error("getClickableElement(nil) should return nil")
	}
	self := &parsedElement{Clickable: true}
	if e := getClickableElement(self); e != self {
		t.Error("self-clickable should return itself")
	}
	grandparent := &parsedElement{Clickable: true}
	parent := &parsedElement{Parent: grandparent}
	child := &parsedElement{Parent: parent}
	if e := getClickableElement(child); e != grandparent {
		t.Errorf("expected grandparent, got %+v", e)
	}
	deadend := &parsedElement{}
	if e := getClickableElement(deadend); e != deadend {
		t.Error("no clickable parent → return original")
	}
}

// The page source matches css on the class, checked on the checked attribute.
func TestPageSourceReadsCSSAndChecked(t *testing.T) {
	yes, no := true, false
	button := &parsedElement{Text: "Save", ClassName: "android.widget.Button", Selected: true, Checked: false}
	cases := []struct {
		name string
		sel  flow.Selector
		want bool
	}{
		{"text and its class", flow.Selector{Text: "Save", CSS: "android.widget.Button"}, true},
		{"text and another class", flow.Selector{Text: "Save", CSS: "android.widget.TextView"}, false},
		{"checked on a selected, unchecked element", flow.Selector{Text: "Save", Checked: &yes}, false},
		{"unchecked on a selected, unchecked element", flow.Selector{Text: "Save", Checked: &no}, true},
	}
	for _, c := range cases {
		if got := matchesSelector(button, c.sel); got != c.want {
			t.Errorf("%s: matchesSelector = %v, want %v", c.name, got, c.want)
		}
	}
}

// A relative selector applies every anchor it sets, its states whatever else
// it sets, and an anchor's own index.
func TestRelativeSelectorReadsEveryAnchorAndState(t *testing.T) {
	no := false
	el := func(text string, y int, enabled bool) *parsedElement {
		return &parsedElement{Text: text, Bounds: core.Bounds{X: 0, Y: y, Width: 100, Height: 10}, Enabled: enabled, Displayed: true}
	}
	all := []*parsedElement{el("Header", 0, true), el("Alpha", 20, true), el("Beta", 40, true), el("Footer", 60, false)}
	cases := []struct {
		name string
		sel  flow.Selector
		want string // "" when nothing matches
	}{
		{"below one anchor", flow.Selector{Text: "Beta", Below: &flow.Selector{Text: "Header"}}, "Beta"},
		{"below and above", flow.Selector{Text: "Alpha", Below: &flow.Selector{Text: "Header"}, Above: &flow.Selector{Text: "Beta"}}, "Alpha"},
		{"above fails though below holds", flow.Selector{Text: "Footer", Below: &flow.Selector{Text: "Header"}, Above: &flow.Selector{Text: "Beta"}}, ""},
		{"a state beside an anchor alone", flow.Selector{Enabled: &no, Below: &flow.Selector{Text: "Alpha"}}, "Footer"},
		{"a state no candidate has", flow.Selector{Enabled: &no, Above: &flow.Selector{Text: "Footer"}}, ""},
		{"an indexed anchor", flow.Selector{Text: "Alpha", Below: &flow.Selector{Text: "^(Header|Beta)$", Index: "1"}}, ""},
	}
	for _, c := range cases {
		got := ""
		if el, err := flow.Resolve(pageTree(all), c.sel); err == nil {
			got = el.Text
		}
		if got != c.want {
			t.Errorf("%s: found %q, want %q", c.name, got, c.want)
		}
	}
}

// An anchor is read by its own bounds, indexed or not; only the element a tap
// lands on is its clickable parent.
func TestAnchorIsReadByItsOwnBounds(t *testing.T) {
	row := &parsedElement{Clickable: true, Bounds: core.Bounds{X: 0, Y: 0, Width: 100, Height: 200}}
	title := &parsedElement{Text: "Title", Bounds: core.Bounds{X: 0, Y: 0, Width: 100, Height: 20}, Parent: row}
	item := &parsedElement{Text: "Item", Bounds: core.Bounds{X: 0, Y: 50, Width: 100, Height: 20}, Parent: row}
	all := []*parsedElement{row, title, item}
	for _, index := range []string{"", "0", "-1"} {
		sel := flow.Selector{Text: "Item", Below: &flow.Selector{Text: "Title", Index: index}}
		got, err := flow.Resolve(pageTree(all), sel)
		if err != nil || got != item {
			t.Errorf("anchor index %q: Resolve = %+v (%v), want Item", index, got, err)
		}
	}
	if got := getClickableElement(item); got != row {
		t.Errorf("getClickableElement(Item) = %+v, want its clickable row", got)
	}
}
