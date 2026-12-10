package uiautomator2

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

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

