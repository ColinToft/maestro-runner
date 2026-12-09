package cdp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// The browser finder reads its fields in any combination, and no native field.
func TestUnreadableFieldsAreTheNativeOnes(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"every web field with every state, index and nth", flow.Selector{
			CSS: ".b", TestID: "t", Name: "n", Placeholder: "p", Href: "/h", Alt: "a", Title: "t", Role: "button",
			ID: "i", Text: "Save", TextContains: "Sa", TextRegex: "S.*", Enabled: &yes, Checked: &yes, Focused: &yes,
			Selected: &yes, Index: "1", Nth: 2,
		}, nil},
		{"size", flow.Selector{Text: "a", Width: 10}, []string{"width"}},
		{"relative selector", flow.Selector{Text: "a", Below: &flow.Selector{Text: "b"}}, []string{"below"}},
		{"traits", flow.Selector{Traits: "button"}, []string{"traits"}},
	}
	for _, c := range cases {
		if got := (&Driver{}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: UnreadableFields = %v, want %v", c.name, got, c.want)
		}
	}
}

// A selector that sets several fields finds only an element that matches them
// all, whichever field the search starts from, and counts index among those.
func TestFinderANDsEveryField(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!DOCTYPE html><html><body>
			<button id="save-draft" class="plain" data-testid="draft">Save</button>
			<button id="save-final" class="primary" data-testid="final" title="Final">Save</button>
			<button id="cancel" class="primary" data-testid="cancel">Cancel</button>
			<a id="save-link" href="/save" class="primary">Save</a>
			<input id="email" name="email" placeholder="Email" disabled>
			<input id="email-2" name="email" placeholder="Email">
		</body></html>`)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	d := newTestDriver(t, ts.URL)
	defer d.Close()
	d.SetFindTimeout(300)

	no := false
	cases := []struct {
		name string
		sel  flow.Selector
		want string // the id found, or "" for none
	}{
		{"css and text", flow.Selector{CSS: "button.primary", Text: "Save"}, "save-final"},
		{"css and text no element has together", flow.Selector{CSS: "button.plain", Text: "Cancel"}, ""},
		{"testId and css", flow.Selector{TestID: "draft", CSS: ".primary"}, ""},
		{"role and css", flow.Selector{Role: "button", CSS: ".primary", Text: "Save"}, "save-final"},
		{"id and text", flow.Selector{ID: "save", Text: "Save", CSS: "button.primary"}, "save-final"},
		{"text and title", flow.Selector{Text: "Save", Title: "Final"}, "save-final"},
		{"text and a title no Save has", flow.Selector{Text: "Save", Title: "Draft"}, ""},
		{"name and a state", flow.Selector{Name: "email", Enabled: &[]bool{true}[0]}, "email-2"},
		{"placeholder and a state none has", flow.Selector{Placeholder: "Email", CSS: "#email", Enabled: &[]bool{true}[0]}, ""},
		{"css with index among whole matches", flow.Selector{CSS: ".primary", Text: "Save", Index: "1"}, "save-link"},
		{"text with nth among whole matches", flow.Selector{Text: "Save", CSS: ".primary", Nth: 1}, "save-link"},
		{"role with nth among whole matches", flow.Selector{Role: "button", Text: "Save", Nth: 1}, "save-final"},
		{"textContains and testId", flow.Selector{TextContains: "Sav", TestID: "final"}, "save-final"},
		{"textRegex and css", flow.Selector{TextRegex: "^Can", CSS: ".plain"}, ""},
		{"disabled one by name", flow.Selector{Name: "email", Enabled: &no}, "email"},
	}
	for _, c := range cases {
		elem, _, err := d.findElementOnce(c.sel)
		got := ""
		if err == nil {
			got = elem.MustEval(`() => this.id`).Str()
		}
		if got != c.want {
			t.Errorf("%s: found %q (%v), want %q", c.name, got, err, c.want)
		}
	}
}

// Of the elements matching a selector, every exact match ranks before any
// substring one, wherever it sits in the page, and nth counts along that ranking.
func TestExactMatchRanksBeforeEarlierSubstringMatch(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!DOCTYPE html><html><body>
			<button id="go-later" class="k">Go later</button>
			<button id="go" class="k">Go</button>
			<a id="more-docs" href="/docs/more">More docs</a>
			<a id="docs" href="/docs">Docs</a>
			<p id="total-due">Total due</p>
			<p id="total">Total</p>
		</body></html>`)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	d := newTestDriver(t, ts.URL)
	defer d.Close()

	cases := []struct {
		name string
		sel  flow.Selector
		want string
	}{
		{"id", flow.Selector{ID: "go"}, "go"},
		{"id beside css", flow.Selector{CSS: ".k", ID: "go"}, "go"},
		{"href", flow.Selector{Href: "/docs"}, "docs"},
		{"href beside css", flow.Selector{CSS: "a", Href: "/docs"}, "docs"},
		{"text", flow.Selector{Text: "Total"}, "total"},
		{"text beside css", flow.Selector{CSS: "p", Text: "Total"}, "total"},
		{"text beside css on buttons", flow.Selector{CSS: ".k", Text: "Go"}, "go"},
		{"textContains beside css", flow.Selector{CSS: ".k", TextContains: "Go"}, "go"},
		{"nth past the exact match", flow.Selector{CSS: ".k", Text: "Go", Nth: 1}, "go-later"},
	}
	for _, c := range cases {
		elem, _, err := d.findElementOnce(c.sel)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := elem.MustEval(`() => this.id`).Str(); got != c.want {
			t.Errorf("%s: found %q, want %q", c.name, got, c.want)
		}
	}
}

// A find that cannot read the page is an error, never "no such element":
// assertNotVisible fails on it.
func TestFindErrorFailsAssertNotVisible(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!DOCTYPE html><html><body><button class="k">Go</button></body></html>`)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	d := newTestDriver(t, ts.URL)
	defer d.Close()

	cases := []struct {
		name      string
		sel       flow.Selector
		cancelCDP bool
		wantPass  bool
	}{
		{"absent element (control)", flow.Selector{CSS: ".k", Text: "Absent"}, false, true},
		{"in-page error, one field", flow.Selector{CSS: "[["}, false, false},
		{"in-page error, several fields", flow.Selector{CSS: "[[", Text: "Go"}, false, false},
		{"error in the text check", flow.Selector{CSS: ".k", TextRegex: "("}, false, false},
		{"CDP call fails, one field", flow.Selector{CSS: ".k"}, true, false},
		{"CDP call fails, several fields", flow.Selector{CSS: ".k", Text: "Absent"}, true, false},
	}
	page := d.page
	for _, c := range cases {
		d.page = page
		if c.cancelCDP {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			d.page = page.Context(ctx)
		}
		result := d.Execute(&flow.AssertNotVisibleStep{BaseStep: flow.BaseStep{TimeoutMs: 500}, Selector: c.sel})
		if result.Success != c.wantPass {
			t.Errorf("%s: assertNotVisible success = %v (%s), want %v", c.name, result.Success, result.Message, c.wantPass)
		}
		if _, _, err := d.findElementOnce(c.sel); !c.wantPass && (err == nil || errors.Is(err, flow.ErrNoMatch)) {
			t.Errorf("%s: findElementOnce err = %v, want a read error", c.name, err)
		}
	}
	d.page = page
}
