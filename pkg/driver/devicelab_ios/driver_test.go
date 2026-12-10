package devicelab_ios

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// devicelab_ios resolves no relative selectors and reads no focused (the
// runner's hasFocus is tvOS-only); what it reads, it reads in any combination.
func TestUnreadableFieldsOmitRelativeSelectorsAndFocused(t *testing.T) {
	yes := true
	cases := []struct {
		name string
		sel  flow.Selector
		want []string
	}{
		{"id with text, state and index", flow.Selector{ID: "a", Text: "b", Enabled: &yes, Selected: &yes, Index: "1"}, nil},
		{"focused", flow.Selector{ID: "a", Focused: &yes}, []string{"focused"}},
		{"checked", flow.Selector{ID: "a", Checked: &yes}, []string{"checked"}},
		{"every relative selector", flow.Selector{
			ID: "a", ChildOf: &flow.Selector{}, Below: &flow.Selector{}, Above: &flow.Selector{}, LeftOf: &flow.Selector{},
			RightOf: &flow.Selector{}, ContainsChild: &flow.Selector{}, ContainsDescendants: []*flow.Selector{{}}, InsideOf: &flow.Selector{},
		}, []string{"childOf", "below", "above", "leftOf", "rightOf", "containsChild", "containsDescendants", "insideOf"}},
	}
	for _, c := range cases {
		if got := (&Driver{}).UnreadableFields(c.sel); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: UnreadableFields = %v, want %v", c.name, got, c.want)
		}
	}
}

// snapshotDriver is a Driver whose runner answers every command with resp.
func snapshotDriver(t *testing.T, resp Response) *Driver {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(server.Close)
	return &Driver{client: &Client{baseURL: server.URL, httpClient: server.Client()}, findTimeout: 300}
}

// assertNotVisible and waitUntil notVisible pass only on flow.ErrNoMatch or a picked node not displayed; a failed snapshot or a malformed index fails.
func TestNotVisiblePassesOnlyOnNoMatch(t *testing.T) {
	shown := SnapshotNode{Type: "StaticText", Label: "Hello", Rect: SnapshotRect{Width: 100, Height: 20}}
	hidden := SnapshotNode{Type: "StaticText", Label: "Hello"}
	screen := func(nodes ...SnapshotNode) Response {
		return Response{Ok: true, Data: &ResponseData{Nodes: nodes}}
	}
	cases := []struct {
		name string
		resp Response
		sel  flow.Selector
		pass bool
	}{
		{"no match", screen(), flow.Selector{Text: "Hello"}, true},
		{"match not displayed", screen(hidden), flow.Selector{Text: "Hello"}, true},
		{"a displayed match among hidden ones", screen(hidden, shown), flow.Selector{Text: "Hello"}, false},
		{"index outside the matches", screen(shown), flow.Selector{Text: "Hello", Index: "1"}, true},
		{"index picks a displayed match", screen(hidden, shown), flow.Selector{Text: "Hello", Index: "1"}, false},
		{"malformed index with the element shown", screen(shown), flow.Selector{Text: "Hello", Index: "first"}, false},
		{"snapshot fails", Response{Ok: false, Error: &ErrorPayload{Code: "INTERNAL", Message: "boom"}}, flow.Selector{Text: "Hello"}, false},
		{"snapshot answers no data", Response{Ok: true}, flow.Selector{Text: "Hello"}, false},
	}
	for _, c := range cases {
		d := snapshotDriver(t, c.resp)
		sel := c.sel
		if got := d.handleAssertNotVisible(&flow.AssertNotVisibleStep{Selector: sel}).Success; got != c.pass {
			t.Errorf("%s: assertNotVisible success = %v, want %v", c.name, got, c.pass)
		}
		d.invalidateSnapshotCache()
		wait := &flow.WaitUntilStep{NotVisible: &sel}
		wait.TimeoutMs = 300
		if got := d.handleWaitUntil(wait).Success; got != c.pass {
			t.Errorf("%s: waitUntil notVisible success = %v, want %v", c.name, got, c.pass)
		}
	}
}

// findElement fails at once on a malformed index and wraps flow.ErrNoMatch when nothing matches by its deadline.
func TestFindElementFailsAtOnceOnMalformedIndex(t *testing.T) {
	shown := SnapshotNode{Type: "StaticText", Label: "Hello", Rect: SnapshotRect{Width: 100, Height: 20}}
	d := snapshotDriver(t, Response{Ok: true, Data: &ResponseData{Nodes: []SnapshotNode{shown}}})
	_, err := d.findElement(flow.Selector{Text: "Hello", Index: "first"}, false, 60_000)
	if err == nil || errors.Is(err, flow.ErrNoMatch) {
		t.Errorf("malformed index: err = %v, want a non-ErrNoMatch error", err)
	}
	d = snapshotDriver(t, Response{Ok: true, Data: &ResponseData{}})
	_, err = d.findElement(flow.Selector{ID: "missing", Enabled: new(bool)}, false, 300)
	if !errors.Is(err, flow.ErrNoMatch) {
		t.Errorf("no match: err = %v, want flow.ErrNoMatch", err)
	}
}

// Text is a regex only by flow.LooksLikeRegex: a $ or ^ inside, or an
// escaped symbol, is literal text, which the runner's literal query answers.
func TestSelectorsReadRegexByTheSharedRule(t *testing.T) {
	cases := []struct {
		sel     flow.Selector
		literal bool // simpleSelectorKeyValue sends it to the runner's query
	}{
		{flow.Selector{Text: "Price $5"}, true},
		{flow.Selector{Text: "5^2"}, true},
		{flow.Selector{Text: `a\.b`}, true},
		{flow.Selector{Text: `Step \d`}, false},
		{flow.Selector{Text: "mastodon.social"}, true},
		{flow.Selector{ID: "price$tag"}, true},
		{flow.Selector{Text: "Total$"}, false},
		{flow.Selector{Text: "^Login"}, false},
		{flow.Selector{Text: "Log.*"}, false},
		{flow.Selector{ID: `row_\d+`}, false},
	}
	for _, c := range cases {
		if _, _, ok := simpleSelectorKeyValue(c.sel); ok != c.literal {
			t.Errorf("%s: simpleSelectorKeyValue ok = %v, want %v", c.sel.Describe(), ok, c.literal)
		}
	}

	texts := []struct {
		pattern, text string
		want          bool
	}{
		{"Price $5", "Price $5", true},
		{"price $5", "Total: Price $5.00", true},
		{"Price $5", "Price 5", false},
		{`Item \d`, "Item 1", true},
		{`Item \d+`, "Item 12", true},
		{"^Log", "Login", true},
		{"^Log", "Blog", false},
	}
	for _, c := range texts {
		if got := matchesText(c.pattern, c.text); got != c.want {
			t.Errorf("matchesText(%q, %q) = %v, want %v", c.pattern, c.text, got, c.want)
		}
	}
}
