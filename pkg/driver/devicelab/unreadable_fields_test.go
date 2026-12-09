package devicelab

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// devicelab reads each native field in any combination and each web field,
// in every mode: a static set.
func TestUnreadableFieldsAreTheOnesNoFinderReads(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"id alone", flow.Selector{ID: "a"}, nil},
		{"web field alone", flow.Selector{TestID: "t"}, nil},
		{"id, text and css with every state, index, size and two anchors", flow.Selector{
			ID: "a", Text: "b", CSS: "c", Enabled: &yes, Selected: &yes, Checked: &yes, Focused: &yes, Index: "1", Width: 5,
			Below: &flow.Selector{Text: "c"}, Above: &flow.Selector{Text: "d"},
		}, nil},
		{"a web field beside text", flow.Selector{TestID: "t", Text: "Save"}, nil},
		{"read by neither", flow.Selector{Traits: "button", Text: "Save"}, []string{"traits"}},
	}
	for _, mode := range []string{"", "browser"} {
		for _, c := range cases {
			if got := (&Driver{knownCDPType: mode}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
				t.Errorf("mode %q, %s: UnreadableFields = %v, want %v", mode, c.name, got, c.want)
			}
		}
	}
}

// A find fails at once a selector that neither the native finders nor
// findWebOnce read whole: a web field beside any other field.
func TestAFindFailsASelectorNoOneFinderReadsWhole(t *testing.T) {
	yes := true
	cases := []struct {
		name    string
		sel     flow.Selector
		refused bool
	}{
		{"web field alone", flow.Selector{TestID: "t"}, false},
		{"textRegex alone", flow.Selector{TextRegex: "a.*"}, false},
		{"native fields together", flow.Selector{ID: "a", Text: "b", Enabled: &yes, Below: &flow.Selector{Text: "c"}}, false},
		{"a web field beside text", flow.Selector{TestID: "t", Text: "Save"}, true},
		{"role with a state", flow.Selector{Role: "button", Enabled: &yes}, true},
		{"textContains with an anchor", flow.Selector{TextContains: "a", Below: &flow.Selector{Text: "c"}}, true},
	}
	for _, c := range cases {
		if err := checkFinders(c.sel); (err != nil) != c.refused {
			t.Errorf("%s: checkFinders = %v, want refused=%v", c.name, err, c.refused)
		}
		if !c.refused {
			continue
		}
		if _, _, err := (&Driver{}).findElementOnce(c.sel); err == nil || !strings.Contains(err.Error(), "only as a selector's one field") {
			t.Errorf("%s: findElementOnce = %v, want the refusal", c.name, err)
		}
		if _, _, err := (&Driver{}).findElementWithContext(context.Background(), c.sel, false, false); err == nil || !strings.Contains(err.Error(), "only as a selector's one field") {
			t.Errorf("%s: findElementWithContext = %v, want the refusal", c.name, err)
		}
	}
}

// findWebOnce refuses, before any CDP call, a selector that sets more than one field.
func TestWebFinderRefusesASelectorItCannotReadWhole(t *testing.T) {
	yes := true
	for _, sel := range []flow.Selector{
		{ID: "a", Text: "b"},
		{CSS: ".btn", Text: "Save"},
		{Role: "button", Text: "Save"},
		{Text: "a", Enabled: &yes},
		{ID: "a", Index: "1"},
		{Text: "a", Below: &flow.Selector{Text: "b"}},
	} {
		if _, err := (&webViewManager{}).findWebOnce(sel); err == nil || !strings.Contains(err.Error(), "one field per selector") {
			t.Errorf("%s: findWebOnce = %v, want a refusal", sel.Describe(), err)
		}
	}
}

// Every UiSelector built for a selector carries a clause for each of its id,
// text and css, so none of them matches an element that satisfies only one.
func TestEveryUiSelectorANDsIdTextAndCSS(t *testing.T) {
	cases := []struct {
		sel   flow.Selector
		marks []string // a clause each strategy must contain, per field
		count int      // strategies without the clickable variants
	}{
		{flow.Selector{ID: "row"}, []string{"row"}, 2},
		{flow.Selector{Text: "Save"}, []string{"Save"}, 6},
		{flow.Selector{CSS: "Btn"}, []string{`className("Btn")`}, 1},
		{flow.Selector{ID: "row", Text: "Save"}, []string{"row", "Save"}, 12},
		{flow.Selector{ID: "row", CSS: "Btn"}, []string{"row", `className("Btn")`}, 2},
		{flow.Selector{Text: "Sa.*ve", CSS: "Btn"}, []string{"Sa.*ve", `className("Btn")`}, 8},
		{flow.Selector{ID: "row", Text: "Sa.*ve"}, []string{"row", "Sa.*ve"}, 16},
		{flow.Selector{ID: "row", Text: "Save", CSS: "Btn"}, []string{"row", "Save", `className("Btn")`}, 12},
	}
	for _, c := range cases {
		for _, tap := range []bool{false, true} {
			strategies, err := buildSelectorsWithOptions(c.sel, 0, tap)
			if err != nil {
				t.Fatalf("%s: %v", c.sel.Describe(), err)
			}
			want := c.count
			if tap {
				want *= 2
			}
			if len(strategies) != want {
				t.Errorf("%s tap=%v: %d strategies, want %d", c.sel.Describe(), tap, len(strategies), want)
			}
			for _, s := range strategies {
				for _, mark := range c.marks {
					if !strings.Contains(s.Value, mark) {
						t.Errorf("%s tap=%v: %q lacks %q", c.sel.Describe(), tap, s.Value, mark)
					}
				}
			}
		}
	}
}

// The page source matches css on the class and checked on the checked attribute.
func TestPageSourceReadsCSSAndChecked(t *testing.T) {
	yes, no := true, false
	button := &ParsedElement{Text: "Save", ClassName: "android.widget.Button", Selected: true, Checked: false}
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
	el := func(text string, y int, enabled bool) *ParsedElement {
		return &ParsedElement{Text: text, Bounds: core.Bounds{X: 0, Y: y, Width: 100, Height: 10}, Enabled: enabled, Displayed: true}
	}
	all := []*ParsedElement{el("Header", 0, true), el("Alpha", 20, true), el("Beta", 40, true), el("Footer", 60, false)}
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

// inputClient answers finds from its page source only and records taps and typing.
type inputClient struct {
	*mockDeviceLabClient
	calls []string
}

func (c *inputClient) Click(x, y int) error {
	c.calls = append(c.calls, fmt.Sprintf("click %d,%d", x, y))
	return nil
}

func (c *inputClient) SendKeyActions(text string) error {
	c.calls = append(c.calls, "type "+text)
	return nil
}

// inputText on an element only the page source answers focuses it by tapping
// its centre, then types; it never needs a native or web element.
func TestInputTextIntoAPageSourceElementTapsThenTypes(t *testing.T) {
	client := &inputClient{mockDeviceLabClient: &mockDeviceLabClient{sourceFunc: func() (string, error) {
		return `<hierarchy><node text="Email" class="android.widget.EditText" bounds="[0,100][200,140]" enabled="true" displayed="true"/></hierarchy>`, nil
	}}}
	driver := New(client, &core.PlatformInfo{}, &mockShell{})
	result := driver.inputText(&flow.InputTextStep{Text: "a@b.c", Selector: flow.Selector{Text: "Email", Width: 200, Height: 40}})
	if !result.Success {
		t.Fatalf("inputText failed: %v", result.Error)
	}
	if got, want := strings.Join(client.calls, ","), "click 100,120,type a@b.c"; got != want {
		t.Errorf("calls = %q, want %q", got, want)
	}
}

// An anchor is read by its own bounds, indexed or not; only the element a tap
// lands on is its clickable parent.
func TestAnchorIsReadByItsOwnBounds(t *testing.T) {
	row := &ParsedElement{Clickable: true, Bounds: core.Bounds{X: 0, Y: 0, Width: 100, Height: 200}, Displayed: true}
	title := &ParsedElement{Text: "Title", Bounds: core.Bounds{X: 0, Y: 0, Width: 100, Height: 20}, Parent: row, Displayed: true}
	item := &ParsedElement{Text: "Item", Bounds: core.Bounds{X: 0, Y: 50, Width: 100, Height: 20}, Parent: row, Displayed: true}
	all := []*ParsedElement{row, title, item}
	for _, index := range []string{"", "0", "-1"} {
		sel := flow.Selector{Text: "Item", Below: &flow.Selector{Text: "Title", Index: index}}
		got, err := flow.Resolve(pageTree(all), sel)
		if err != nil || got != item {
			t.Errorf("anchor index %q: Resolve = %+v (%v), want Item", index, got, err)
		}
	}
	if got := GetClickableElement(item); got != row {
		t.Errorf("GetClickableElement(Item) = %+v, want its clickable row", got)
	}
}

// A tap's strategies AND every field the selector sets; only text and states
// alone take the clickable text queries, which read nothing else.
func TestTapStrategiesANDEveryField(t *testing.T) {
	yes := true
	cases := []struct {
		sel   flow.Selector
		marks []string
	}{
		{flow.Selector{Text: "Save", Enabled: &yes}, []string{"Save", ".enabled(true)"}},
		{flow.Selector{ID: "row", Text: "Save"}, []string{"row", "Save"}},
		{flow.Selector{Text: "Save", CSS: "Btn"}, []string{"Save", `className("Btn")`}},
		{flow.Selector{ID: "row", Text: "Sa.*ve", Checked: &yes}, []string{"row", "Sa.*ve", ".checked(true)"}},
	}
	for _, c := range cases {
		strategies, err := tapStrategies(c.sel)
		if err != nil || len(strategies) == 0 {
			t.Fatalf("%s: tapStrategies = %v, %v", c.sel.Describe(), strategies, err)
		}
		if !strings.Contains(strategies[0].Value, ".clickable(true)") {
			t.Errorf("%s: first strategy %q is not a clickable one", c.sel.Describe(), strategies[0].Value)
		}
		for _, s := range strategies {
			for _, mark := range c.marks {
				if !strings.Contains(s.Value, mark) {
					t.Errorf("%s: %q lacks %q", c.sel.Describe(), s.Value, mark)
				}
			}
		}
	}
}
