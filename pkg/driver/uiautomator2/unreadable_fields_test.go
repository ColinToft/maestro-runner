package uiautomator2

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// uiautomator2 reads its native fields in any combination and no web field.
func TestUnreadableFieldsAreTheWebOnes(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"id, text and css with every state, index, size and two anchors", flow.Selector{
			ID: "a", Text: "b", CSS: "c", Enabled: &yes, Selected: &yes, Checked: &yes, Focused: &yes, Index: "1", Width: 5,
			Below: &flow.Selector{Text: "c"}, Above: &flow.Selector{Text: "d"},
		}, nil},
		{"web fields", flow.Selector{Text: "a", TestID: "t", Role: "button"}, []string{"role", "testId"}},
		{"traits", flow.Selector{Traits: "t"}, []string{"traits"}},
	}
	for _, c := range cases {
		if got := (&Driver{}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: UnreadableFields = %v, want %v", c.name, got, c.want)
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
		{flow.Selector{Text: "Save"}, []string{"Save"}, 4},
		{flow.Selector{CSS: "Btn"}, []string{`className("Btn")`}, 1},
		{flow.Selector{ID: "row", Text: "Save"}, []string{"row", "Save"}, 8},
		{flow.Selector{ID: "row", CSS: "Btn"}, []string{"row", `className("Btn")`}, 2},
		{flow.Selector{Text: "Sa.*ve", CSS: "Btn"}, []string{"Sa.*ve", `className("Btn")`}, 2},
		{flow.Selector{ID: "row", Text: "Save", CSS: "Btn"}, []string{"row", "Save", `className("Btn")`}, 8},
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
		_, info, err := (&Driver{}).findElementRelativeWithElements(c.sel, all)
		got := ""
		if err == nil {
			got = info.Text
		}
		if got != c.want {
			t.Errorf("%s: found %q (%v), want %q", c.name, got, err, c.want)
		}
	}
}

// inputText on an element only the page source answers focuses it by tapping
// its centre, then types; it never needs a native element.
func TestInputTextIntoAPageSourceElementTapsThenTypes(t *testing.T) {
	var calls []string
	record := func(name string) func(w http.ResponseWriter, r *http.Request) {
		return func(w http.ResponseWriter, r *http.Request) {
			calls = append(calls, name)
			writeJSON(w, map[string]interface{}{"value": nil})
		}
	}
	server := setupMockServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"GET /appium/device/info": func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, map[string]interface{}{"value": map[string]interface{}{"realDisplaySize": "1080x2400"}})
		},
		"GET /source": func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, map[string]interface{}{
				"value": `<hierarchy><node text="Email" class="android.widget.EditText" bounds="[0,100][200,140]" enabled="true" displayed="true"/></hierarchy>`,
			})
		},
		"POST /appium/gestures/click": record("click"),
		"POST /actions":               record("type"),
	})
	defer server.Close()

	driver := New(newMockHTTPClient(server.URL).Client, nil, nil)
	result := driver.Execute(&flow.InputTextStep{Text: "a@b.c", Selector: flow.Selector{Text: "Email", Width: 200, Height: 40}})
	if !result.Success {
		t.Fatalf("inputText failed: %v", result.Error)
	}
	if strings.Join(calls, ",") != "click,type" {
		t.Errorf("calls = %v, want a tap then typing", calls)
	}
}
