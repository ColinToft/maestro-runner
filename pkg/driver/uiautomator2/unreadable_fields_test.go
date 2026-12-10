package uiautomator2

import (
	"encoding/json"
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
		{"a web field in an anchor", flow.Selector{Text: "a", Below: &flow.Selector{TestID: "t"}}, []string{"testId"}},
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
		got := ""
		if el, err := flow.Resolve(pageTree(all), c.sel); err == nil {
			got = el.Text
		}
		if got != c.want {
			t.Errorf("%s: found %q, want %q", c.name, got, c.want)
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

// A tap routes as every find does: text with css sends only UiSelectors that
// carry the class, and text with a size goes to the page source, which picks
// the sized element; neither falls to a text-only clickable query.
func TestTapFinderRoutesLikeEveryFind(t *testing.T) {
	cases := []struct {
		name  string
		sel   flow.Selector
		wantY int // the element the tap finds
	}{
		{"text and css", flow.Selector{Text: "Save", CSS: "android.widget.Button"}, 100},
		{"text and a size", flow.Selector{Text: "Save", Width: 300, Height: 50}, 100},
	}
	for _, c := range cases {
		var queries []string
		server := setupMockServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
			"GET /appium/device/info": func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, map[string]interface{}{"value": map[string]interface{}{"realDisplaySize": "1080x2400"}})
			},
			"GET /source": func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, map[string]interface{}{"value": `<hierarchy>` +
					`<node text="Save" class="android.widget.TextView" clickable="true" bounds="[0,0][100,50]" enabled="true" displayed="true"/>` +
					`<node text="Save" class="android.widget.Button" clickable="true" bounds="[0,100][300,150]" enabled="true" displayed="true"/>` +
					`</hierarchy>`})
			},
			"POST /element": func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Selector string `json:"selector"`
				}
				_ = json.NewDecoder(r.Body).Decode(&req)
				queries = append(queries, req.Selector)
				if !strings.Contains(req.Selector, `className("android.widget.Button")`) {
					// A text-only query would answer the TextView.
					writeJSON(w, map[string]interface{}{"value": map[string]interface{}{"ELEMENT": "textview"}})
					return
				}
				w.WriteHeader(http.StatusNotFound)
				writeJSON(w, map[string]interface{}{"value": map[string]interface{}{"error": "no such element"}})
			},
		})
		driver := New(newMockHTTPClient(server.URL).Client, nil, nil)
		_, info, err := driver.findElementForTap(c.sel, false, 300)
		server.Close()
		if c.sel.CSS != "" {
			if len(queries) == 0 {
				t.Errorf("%s: sent no UiSelector", c.name)
			}
			for _, q := range queries {
				if !strings.Contains(q, `className("android.widget.Button")`) {
					t.Errorf("%s: sent %q, which drops the css", c.name, q)
				}
			}
		} else if len(queries) != 0 {
			t.Errorf("%s: sent UiSelectors %v, which read no size", c.name, queries)
		}
		if err != nil || info.Bounds.Y != c.wantY {
			t.Errorf("%s: found %+v (%v), want the element at y=%d", c.name, info, err, c.wantY)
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
		got, err := flow.Resolve(pageTree(all), sel)
		if err != nil || got != item {
			t.Errorf("anchor index %q: Resolve = %+v (%v), want Item", index, got, err)
		}
	}
	if got := GetClickableElement(item); got != row {
		t.Errorf("GetClickableElement(Item) = %+v, want its clickable row", got)
	}
}
