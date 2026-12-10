package devicelab

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
	"github.com/go-rod/rod"
)

// devicelab reads a lone web field, or native fields in any combination, anchors included, in every mode.
func TestUnreadableFieldsAreTheOnesNoFinderReadsWhole(t *testing.T) {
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
		{"a web field beside text", flow.Selector{TestID: "t", Text: "Save"}, []string{"testId"}},
		{"a web field beside a state", flow.Selector{Role: "button", Enabled: &yes}, []string{"role"}},
		{"a web field beside an anchor", flow.Selector{TextContains: "a", Below: &flow.Selector{Text: "c"}}, []string{"textContains"}},
		{"a web field in an anchor", flow.Selector{Text: "Save", Below: &flow.Selector{TestID: "t"}}, []string{"testId"}},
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

// A find reads only the web finder in browser mode or for a selector the native
// finders cannot read, so it refuses at once a selector that finder cannot read whole.
func TestAFindRefusesWhatItsOneFinderCannotReadWhole(t *testing.T) {
	yes := true
	cases := []struct {
		name    string
		mode    string
		sel     flow.Selector
		refused bool
	}{
		{"web field alone", "", flow.Selector{TestID: "t"}, false},
		{"web field alone in browser mode", "browser", flow.Selector{TestID: "t"}, false},
		{"a web field beside text", "", flow.Selector{TestID: "t", Text: "Save"}, true},
		{"role with a state", "", flow.Selector{Role: "button", Enabled: &yes}, true},
		{"text with a state in browser mode", "browser", flow.Selector{Text: "Save", Enabled: &yes}, true},
		{"text with an anchor in browser mode", "browser", flow.Selector{Text: "Save", Below: &flow.Selector{Text: "c"}}, true},
		{"text with an index in browser mode", "browser", flow.Selector{Text: "Save", Index: "1"}, true},
	}
	for _, c := range cases {
		d := &Driver{knownCDPType: c.mode}
		_, _, onceErr := d.findElementOnce(c.sel)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		_, _, ctxErr := d.findElementWithContext(ctx, c.sel, false, false)
		cancel()
		for name, err := range map[string]error{"findElementOnce": onceErr, "findElementWithContext": ctxErr} {
			gotRefused := err != nil && strings.Contains(err.Error(), "one field per selector")
			if gotRefused != c.refused {
				t.Errorf("%s: %s = %v, want refused=%v", c.name, name, err, c.refused)
			}
			if c.refused && errors.Is(err, flow.ErrNoMatch) {
				t.Errorf("%s: %s refusal %v wraps ErrNoMatch", c.name, name, err)
			}
		}
	}
}

// With no CDP socket there is no web content, so a lone web field matches nothing.
func TestALoneWebFieldMatchesNothingWithoutWebContent(t *testing.T) {
	if _, _, err := (&Driver{}).findElementOnce(flow.Selector{TestID: "t"}); !errors.Is(err, flow.ErrNoMatch) {
		t.Errorf("findElementOnce = %v, want ErrNoMatch", err)
	}
	d := &Driver{knownCDPType: "webview"}
	d.webView = newWebViewManager(nil)
	if _, err := d.findWeb(flow.Selector{TestID: "t"}); err == nil || errors.Is(err, flow.ErrNoMatch) {
		t.Errorf("findWeb with an unconnected CDP target = %v, want a non-ErrNoMatch error", err)
	}
}

// assertNotVisible fails a selector no one finder reads whole; it never passes on the refusal.
func TestAssertNotVisibleFailsASelectorNoOneFinderReadsWhole(t *testing.T) {
	d := New(&mockDeviceLabClient{}, &core.PlatformInfo{}, &mockShell{})
	result := d.assertNotVisible(&flow.AssertNotVisibleStep{BaseStep: flow.BaseStep{TimeoutMs: 100}, Selector: flow.Selector{TestID: "t", Text: "Save"}})
	if result.Success || !strings.Contains(result.Error.Error(), "one field per selector") {
		t.Errorf("assertNotVisible = %v (%v), want the refusal", result.Success, result.Error)
	}
}

// In browser mode the one-field JS helper serves only a selector it reads whole;
// any other fails with the refusal, from assertVisible, assertNotVisible and waitUntil alike.
func TestBrowserHelperServesOnlyALoneWebField(t *testing.T) {
	yes := true
	browser := func() *Driver {
		d := New(&mockDeviceLabClient{}, &core.PlatformInfo{}, &mockShell{})
		d.webView = &webViewManager{page: &rod.Page{}, cdpType: "browser"}
		d.cdpStateFunc = func() *core.CDPInfo { return &core.CDPInfo{Available: true, Socket: "chrome_devtools_remote"} }
		d.knownCDPType = "browser"
		return d
	}
	if !browser().browserHelperReads(flow.Selector{TestID: "t"}) {
		t.Error("browserHelperReads(testId) = false, want true")
	}
	if (&Driver{webView: &webViewManager{page: &rod.Page{}}}).browserHelperReads(flow.Selector{TestID: "t"}) {
		t.Error("browserHelperReads outside browser mode = true, want false")
	}
	for _, sel := range []flow.Selector{
		{Text: "Save", Enabled: &yes},
		{Text: "Save", Index: "1"},
		{Text: "Save", Below: &flow.Selector{Text: "c"}},
		{TestID: "t", Text: "Save"},
	} {
		if browser().browserHelperReads(sel) {
			t.Errorf("%s: browserHelperReads = true, want false", sel.Describe())
		}
		s := sel
		for name, result := range map[string]*core.CommandResult{
			"assertVisible":        browser().assertVisible(&flow.AssertVisibleStep{BaseStep: flow.BaseStep{TimeoutMs: 100}, Selector: s}),
			"assertNotVisible":     browser().assertNotVisible(&flow.AssertNotVisibleStep{BaseStep: flow.BaseStep{TimeoutMs: 100}, Selector: s}),
			"waitUntil visible":    browser().waitUntil(&flow.WaitUntilStep{BaseStep: flow.BaseStep{TimeoutMs: 100}, Visible: &s}),
			"waitUntil notVisible": browser().waitUntil(&flow.WaitUntilStep{BaseStep: flow.BaseStep{TimeoutMs: 100}, NotVisible: &s}),
		} {
			if result.Success {
				t.Errorf("%s %s: passed, want a failure", name, sel.Describe())
			}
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

// assertNotVisible and waitUntil notVisible pass only when the find matched nothing.
func TestNotVisiblePassesOnlyOnNoMatch(t *testing.T) {
	const loginScreen = `<hierarchy><node text="Login" bounds="[0,0][100,50]" displayed="true" enabled="true"/></hierarchy>`
	cases := []struct {
		name   string
		source func() (string, error)
		sel    flow.Selector
		pass   bool
	}{
		{"no match passes", func() (string, error) { return loginScreen, nil }, flow.Selector{Text: "Logout"}, true},
		{"out-of-range index passes", func() (string, error) { return loginScreen, nil }, flow.Selector{Text: "Login", Index: "3"}, true},
		{"on-screen element fails", func() (string, error) { return loginScreen, nil }, flow.Selector{Text: "Login"}, false},
		{"malformed index fails", func() (string, error) { return loginScreen, nil }, flow.Selector{Text: "Login", Index: "first"}, false},
		{"page-source error fails", func() (string, error) { return "", errors.New("source unavailable") }, flow.Selector{Text: "Login"}, false},
		{"page-source error on an indexed find fails", func() (string, error) { return "", errors.New("source unavailable") }, flow.Selector{Text: "Login", Index: "1"}, false},
	}
	for _, c := range cases {
		d := New(&mockDeviceLabClient{sourceFunc: c.source}, &core.PlatformInfo{}, &mockShell{})
		sel := c.sel
		for name, result := range map[string]*core.CommandResult{
			"assertNotVisible": d.assertNotVisible(&flow.AssertNotVisibleStep{BaseStep: flow.BaseStep{TimeoutMs: 100}, Selector: sel}),
			"waitUntil":        d.waitUntil(&flow.WaitUntilStep{BaseStep: flow.BaseStep{TimeoutMs: 100}, NotVisible: &sel}),
		} {
			if result.Success != c.pass {
				t.Errorf("%s: %s success = %v, want %v (%v)", c.name, name, result.Success, c.pass, result.Error)
			}
		}
	}
}
