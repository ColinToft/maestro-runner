package uiautomator2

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
)

var (
	stock = Dialect{}
	agent = Dialect{Hints: true, LiteralRegexText: true}
)

// chains strips the common "new UiSelector()" prefix from each strategy.
func chains(t *testing.T, strategies []LocatorStrategy) []string {
	t.Helper()
	var out []string
	for _, s := range strategies {
		if s.Strategy != StrategyUIAutomator {
			t.Fatalf("strategy %q, want %q", s.Strategy, StrategyUIAutomator)
		}
		out = append(out, strings.TrimPrefix(s.Value, "new UiSelector()"))
	}
	return out
}

// Each dialect's text clauses, in order: case-sensitive, case-insensitive,
// then the text as a regex; the agent adds hints and tries a regex
// literally first.
func TestStrategiesPerDialect(t *testing.T) {
	yes, no := true, false
	ci := func(s string) string { return `(?is).*\Q` + s + `\E.*` }
	cases := []struct {
		name      string
		dialect   Dialect
		sel       flow.Selector
		clickable Clickable
		want      []string
	}{
		{"stock literal text", stock, flow.Selector{Text: "Login"}, AnyElement, []string{
			`.textContains("Login")`, `.descriptionContains("Login")`,
			`.textMatches("` + ci("Login") + `")`, `.descriptionMatches("` + ci("Login") + `")`,
		}},
		{"agent literal text", agent, flow.Selector{Text: "Login"}, AnyElement, []string{
			`.textContains("Login")`, `.descriptionContains("Login")`, `.hintContains("Login")`,
			`.textMatches("` + ci("Login") + `")`, `.descriptionMatches("` + ci("Login") + `")`, `.hintMatches("` + ci("Login") + `")`,
		}},
		{"a bare dot is literal", stock, flow.Selector{Text: "mastodon.social"}, AnyElement, []string{
			`.textContains("mastodon.social")`, `.descriptionContains("mastodon.social")`,
			`.textMatches("` + ci("mastodon.social") + `")`, `.descriptionMatches("` + ci("mastodon.social") + `")`,
		}},
		{"stock regex text", stock, flow.Selector{Text: ".+@.+"}, AnyElement, []string{
			`.textMatches("(?is).+@.+")`, `.descriptionMatches("(?is).+@.+")`,
		}},
		{"agent regex text, literal first", agent, flow.Selector{Text: ".+@.+"}, AnyElement, []string{
			`.textContains(".+@.+")`, `.descriptionContains(".+@.+")`, `.hintContains(".+@.+")`,
			`.textMatches("` + ci(".+@.+") + `")`, `.descriptionMatches("` + ci(".+@.+") + `")`, `.hintMatches("` + ci(".+@.+") + `")`,
			`.textMatches("(?is).+@.+")`, `.descriptionMatches("(?is).+@.+")`,
		}},
		{"quotes are escaped", stock, flow.Selector{Text: `say "hi"`}, AnyElement, []string{
			`.textContains("say \"hi\"")`, `.descriptionContains("say \"hi\"")`,
			`.textMatches("` + ci(`say \"hi\"`) + `")`, `.descriptionMatches("` + ci(`say \"hi\"`) + `")`,
		}},
		{"stock id: exact, then substring", stock, flow.Selector{ID: "login_btn"}, AnyElement, []string{
			`.resourceId("login_btn")`, `.resourceIdMatches(".*login_btn.*")`,
		}},
		{"agent id is the same", agent, flow.Selector{ID: `item_\d+`}, AnyElement, []string{
			`.resourceId("item_\d+")`, `.resourceIdMatches(".*item_\d+.*")`,
		}},
		{"a tap tries each group's clickable variant first", stock, flow.Selector{ID: "login_btn"}, ClickableFirst, []string{
			`.resourceId("login_btn").clickable(true)`, `.resourceId("login_btn")`,
			`.resourceIdMatches(".*login_btn.*").clickable(true)`, `.resourceIdMatches(".*login_btn.*")`,
		}},
		{"a tap on agent text", agent, flow.Selector{Text: "Go"}, ClickableFirst, []string{
			`.textContains("Go").clickable(true)`, `.descriptionContains("Go").clickable(true)`, `.hintContains("Go").clickable(true)`,
			`.textContains("Go")`, `.descriptionContains("Go")`, `.hintContains("Go")`,
			`.textMatches("` + ci("Go") + `").clickable(true)`, `.descriptionMatches("` + ci("Go") + `").clickable(true)`, `.hintMatches("` + ci("Go") + `").clickable(true)`,
			`.textMatches("` + ci("Go") + `")`, `.descriptionMatches("` + ci("Go") + `")`, `.hintMatches("` + ci("Go") + `")`,
		}},
		{"css", agent, flow.Selector{CSS: "android.widget.Button"}, AnyElement, []string{
			`.className("android.widget.Button")`,
		}},
		{"states follow every clause", stock, flow.Selector{CSS: "Box", Enabled: &yes, Checked: &no}, ClickableFirst, []string{
			`.className("Box").clickable(true).enabled(true).checked(false)`, `.className("Box").enabled(true).checked(false)`,
		}},
		{"clickable only, agent regex text", agent, flow.Selector{Text: "a(b)", Enabled: &yes}, ClickableOnly, []string{
			`.textContains("a(b)").clickable(true).enabled(true)`, `.descriptionContains("a(b)").clickable(true).enabled(true)`, `.hintContains("a(b)").clickable(true).enabled(true)`,
			`.textMatches("` + ci("a(b)") + `").clickable(true).enabled(true)`, `.descriptionMatches("` + ci("a(b)") + `").clickable(true).enabled(true)`, `.hintMatches("` + ci("a(b)") + `").clickable(true).enabled(true)`,
			`.textMatches("(?is)a(b)").clickable(true).enabled(true)`, `.descriptionMatches("(?is)a(b)").clickable(true).enabled(true)`,
		}},
		{"clickable only, stock id", stock, flow.Selector{ID: "row"}, ClickableOnly, []string{
			`.resourceId("row").clickable(true)`, `.resourceIdMatches(".*row.*").clickable(true)`,
		}},
	}
	for _, c := range cases {
		strategies, err := c.dialect.Strategies(c.sel, c.clickable)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := chains(t, strategies); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// A selector with no id, text or css has no UiSelector, in either dialect.
func TestStrategiesNeedAnIdTextOrCSS(t *testing.T) {
	yes := true
	for _, dl := range []Dialect{stock, agent} {
		for _, sel := range []flow.Selector{{}, {Enabled: &yes}, {Width: 5}} {
			if _, err := dl.Strategies(sel, AnyElement); err == nil {
				t.Errorf("%+v %s: Strategies = nil error, want one", dl, sel.Describe())
			}
		}
	}
}

// Every UiSelector built for a selector carries a clause for each of its id,
// text and css, so none of them matches an element that satisfies only one.
func TestEveryUiSelectorANDsIdTextAndCSS(t *testing.T) {
	cases := []struct {
		sel          flow.Selector
		marks        []string // a clause each strategy must contain, per field
		stock, agent int      // strategies without the clickable variants
	}{
		{flow.Selector{ID: "row"}, []string{"row"}, 2, 2},
		{flow.Selector{Text: "Save"}, []string{"Save"}, 4, 6},
		{flow.Selector{CSS: "Btn"}, []string{`className("Btn")`}, 1, 1},
		{flow.Selector{ID: "row", Text: "Save"}, []string{"row", "Save"}, 8, 12},
		{flow.Selector{ID: "row", CSS: "Btn"}, []string{"row", `className("Btn")`}, 2, 2},
		{flow.Selector{Text: "Sa.*ve", CSS: "Btn"}, []string{"Sa.*ve", `className("Btn")`}, 2, 8},
		{flow.Selector{ID: "row", Text: "Sa.*ve"}, []string{"row", "Sa.*ve"}, 4, 16},
		{flow.Selector{ID: "row", Text: "Save", CSS: "Btn"}, []string{"row", "Save", `className("Btn")`}, 8, 12},
	}
	for _, c := range cases {
		for dl, count := range map[Dialect]int{stock: c.stock, agent: c.agent} {
			for clickable, factor := range map[Clickable]int{AnyElement: 1, ClickableFirst: 2, ClickableOnly: 1} {
				strategies, err := dl.Strategies(c.sel, clickable)
				if err != nil {
					t.Fatalf("%s: %v", c.sel.Describe(), err)
				}
				if len(strategies) != count*factor {
					t.Errorf("%+v %s clickable=%d: %d strategies, want %d", dl, c.sel.Describe(), clickable, len(strategies), count*factor)
				}
				for _, s := range strategies {
					for _, mark := range c.marks {
						if !strings.Contains(s.Value, mark) {
							t.Errorf("%+v %s clickable=%d: %q lacks %q", dl, c.sel.Describe(), clickable, s.Value, mark)
						}
					}
				}
			}
		}
	}
}

func TestLooksLikeRegex(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"", false},
		{"Hello", false},
		{"Hello World", false},
		{"Hello_World", false},
		{"Login123", false},
		{"mastodon.social", false},
		{"Join mastodon.social", false},
		{"user@example.com", false},
		{"v1.2.3", false},
		{"www.google.com", false},
		{"literal.dot", false},
		{`\.escaped`, false},
		{`\*escaped`, false},
		{"middle$x", false},
		{"x^start", false},
		{"$5.00", false},
		{".*wildcard", true},
		{".+wildcard", true},
		{".?optional", true},
		{".+@.+", true},
		{"a*b", true},
		{"a+b", true},
		{"a?b", true},
		{"[a-z]", true},
		{"end]", true},
		{"a{2,3}", true},
		{"b}", true},
		{"(group)", true},
		{"close)", true},
		{"a|b", true},
		{"^anchor", true},
		{"end$", true},
	}
	for _, c := range cases {
		if got := LooksLikeRegex(c.in); got != c.want {
			t.Errorf("LooksLikeRegex(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestEscapeQuotes(t *testing.T) {
	for in, want := range map[string]string{
		"":         "",
		"plain":    "plain",
		`"quoted"`: `\"quoted\"`,
		`a"b"c`:    `a\"b\"c`,
		`single'`:  `single'`,
		`.*\d+`:    `.*\d+`,
	} {
		if got := EscapeQuotes(in); got != want {
			t.Errorf("EscapeQuotes(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeClient matches the UiSelectors in found and fails those in errs; every
// other one is a no-match. It records each one asked for.
type fakeClient struct {
	found map[string]bool
	errs  map[string]error
	asked []string
}

func (c *fakeClient) FindElement(strategy, value string) (*Element, error) {
	chain := strings.TrimPrefix(value, "new UiSelector()")
	c.asked = append(c.asked, chain)
	if err := c.errs[chain]; err != nil {
		return nil, err
	}
	if c.found[chain] {
		return NewCachedElement("el-"+chain, "text of "+chain, ElementRect{X: 1, Y: 2, Width: 3, Height: 4}), nil
	}
	return nil, fmt.Errorf("no such element: %w", flow.ErrNoMatch)
}

// fakePageSource answers with info, or err; it counts its calls.
type fakePageSource struct {
	info  *core.ElementInfo
	err   error
	calls int
}

func (p *fakePageSource) once(flow.Selector) (*Element, *core.ElementInfo, error) {
	p.calls++
	if p.err != nil {
		return nil, nil, p.err
	}
	return nil, p.info, nil
}

var (
	errBoom = errors.New("boom")
	psInfo  = &core.ElementInfo{Text: "from page source"}
	noMatch = fmt.Errorf("nothing: %w", flow.ErrNoMatch)
)

func expired() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func shortCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Millisecond)
}

// An anchor, a size or an index needs the whole tree, as does a regex id
// under RegexIDByPageSource; FindOnce and Find route them to the page source.
func TestFindersRouteWholeTreeSelectorsToThePageSource(t *testing.T) {
	cases := []struct {
		name    string
		sel     flow.Selector
		regexID bool
		want    bool
	}{
		{"plain text", flow.Selector{Text: "Go"}, false, false},
		{"an anchor", flow.Selector{Text: "Go", Below: &flow.Selector{Text: "Top"}}, false, true},
		{"a width", flow.Selector{Text: "Go", Width: 5}, false, true},
		{"a height", flow.Selector{Text: "Go", Height: 5}, false, true},
		{"an index", flow.Selector{Text: "Go", Index: "1"}, false, true},
		{"index 0", flow.Selector{Text: "Go", Index: "0"}, false, false},
		{"a regex id, stock", flow.Selector{ID: `row_\d+`}, false, false},
		{"a regex id, RegexIDByPageSource", flow.Selector{ID: `row_\d+`}, true, true},
		{"a literal id, RegexIDByPageSource", flow.Selector{ID: "row_1"}, true, false},
	}
	for _, c := range cases {
		for _, mode := range []string{"FindOnce", "Find"} {
			client := &fakeClient{}
			ps := &fakePageSource{info: psInfo}
			f := Finder{Client: client, PageSource: ps.once, RegexIDByPageSource: c.regexID}
			var info *core.ElementInfo
			var err error
			if mode == "FindOnce" {
				_, info, err = f.FindOnce(c.sel)
			} else {
				ctx, cancel := shortCtx()
				_, info, err = f.Find(ctx, c.sel, false, true)
				cancel()
			}
			routed := len(client.asked) == 0
			if routed != c.want {
				t.Errorf("%s %s: routed to page source = %v, want %v (asked %q)", c.name, mode, routed, c.want, client.asked)
			}
			if c.want && (err != nil || info != psInfo) {
				t.Errorf("%s %s: = %v, %v; want the page source's answer", c.name, mode, info, err)
			}
		}
	}
}

// Only a no-match from every strategy is a no-match: any other error stops
// the strategies at once.
func TestTryFindFastStopsAtAnErrorThatIsNotANoMatch(t *testing.T) {
	strategies := []LocatorStrategy{
		{StrategyUIAutomator, "new UiSelector().a()"},
		{StrategyUIAutomator, "new UiSelector().b()"},
		{StrategyUIAutomator, "new UiSelector().c()"},
	}
	cases := []struct {
		name   string
		client *fakeClient
		asked  []string
		match  bool
		noHit  bool // the error is a no-match
	}{
		{"all miss", &fakeClient{}, []string{".a()", ".b()", ".c()"}, false, true},
		{"second matches", &fakeClient{found: map[string]bool{".b()": true}}, []string{".a()", ".b()"}, true, false},
		{"first fails", &fakeClient{errs: map[string]error{".a()": errBoom}, found: map[string]bool{".b()": true}}, []string{".a()"}, false, false},
		{"second fails", &fakeClient{errs: map[string]error{".b()": errBoom}}, []string{".a()", ".b()"}, false, false},
	}
	for _, c := range cases {
		elem, info, err := Finder{Client: c.client}.TryFindFast(strategies)
		if !reflect.DeepEqual(c.client.asked, c.asked) {
			t.Errorf("%s: asked %q, want %q", c.name, c.client.asked, c.asked)
		}
		if c.match {
			want := &core.ElementInfo{ID: elem.ID(), Visible: true, Enabled: true}
			if err != nil || !reflect.DeepEqual(info, want) {
				t.Errorf("%s: = %+v, %v; want %+v", c.name, info, err, want)
			}
			continue
		}
		if err == nil || errors.Is(err, flow.ErrNoMatch) != c.noHit {
			t.Errorf("%s: err = %v, want no-match = %v", c.name, err, c.noHit)
		}
	}
	if _, _, err := (Finder{Client: &fakeClient{}}).TryFindFast(nil); err == nil || errors.Is(err, flow.ErrNoMatch) {
		t.Errorf("no strategies: err = %v, want a non-no-match error", err)
	}
}

// TryFind adds the match's text and bounds; TryFindFast leaves them out.
func TestTryFindReadsTextAndBounds(t *testing.T) {
	client := &fakeClient{found: map[string]bool{".a()": true}}
	f := Finder{Client: client}
	strategies := []LocatorStrategy{{StrategyUIAutomator, "new UiSelector().a()"}}
	_, fast, _ := f.TryFindFast(strategies)
	_, full, _ := f.TryFind(strategies)
	if fast.Text != "" || fast.Bounds != (core.Bounds{}) {
		t.Errorf("TryFindFast = %+v, want no text or bounds", fast)
	}
	if full.Text != "text of .a()" || full.Bounds != (core.Bounds{X: 1, Y: 2, Width: 3, Height: 4}) {
		t.Errorf("TryFind = %+v, want the element's text and bounds", full)
	}
}

// FindOnce falls back to the page source for text the UiSelectors miss; the
// page source's no-match leaves the UiSelectors' error, any other error of
// its own replaces it. A selector without text gets no fallback.
func TestFindOnceFallsBackToThePageSourceForText(t *testing.T) {
	cases := []struct {
		name     string
		sel      flow.Selector
		ps       *fakePageSource
		wantInfo *core.ElementInfo
		wantErr  error
		calls    int
	}{
		{"text found there", flow.Selector{Text: "Go"}, &fakePageSource{info: psInfo}, psInfo, nil, 1},
		{"text absent there too", flow.Selector{Text: "Go"}, &fakePageSource{err: noMatch}, nil, flow.ErrNoMatch, 1},
		{"page source fails", flow.Selector{Text: "Go"}, &fakePageSource{err: errBoom}, nil, errBoom, 1},
		{"no text, no fallback", flow.Selector{ID: "row"}, &fakePageSource{info: psInfo}, nil, flow.ErrNoMatch, 0},
	}
	for _, c := range cases {
		_, info, err := Finder{Client: &fakeClient{}, PageSource: c.ps.once}.FindOnce(c.sel)
		if info != c.wantInfo || !errors.Is(err, c.wantErr) || (c.wantErr == nil) != (err == nil) {
			t.Errorf("%s: = %v, %v; want %v, %v", c.name, info, err, c.wantInfo, c.wantErr)
		}
		if c.ps.calls != c.calls {
			t.Errorf("%s: %d page source calls, want %d", c.name, c.ps.calls, c.calls)
		}
	}
}

// Find tries the clickable variants first for a tap, and when its context
// ends gives text one page source look, wrapping the last miss otherwise.
func TestFindPollsTheStrategiesThenLooksInThePageSourceOnce(t *testing.T) {
	client := &fakeClient{found: map[string]bool{`.textContains("Go").clickable(true)`: true, `.textContains("Go")`: true}}
	f := Finder{Client: client, PageSource: (&fakePageSource{}).once}
	if _, info, err := f.Find(context.Background(), flow.Selector{Text: "Go"}, true, true); err != nil || info.ID != `el-.textContains("Go").clickable(true)` {
		t.Errorf("tap = %+v, %v; want the clickable match", info, err)
	}

	ps := &fakePageSource{info: psInfo}
	f = Finder{Client: &fakeClient{}, PageSource: ps.once}
	if _, info, err := f.Find(expired(), flow.Selector{Text: "Go"}, false, false); err != nil || info != psInfo || ps.calls != 1 {
		t.Errorf("text at the deadline = %v, %v after %d page source calls; want its one answer", info, err, ps.calls)
	}

	ps = &fakePageSource{info: psInfo}
	f = Finder{Client: &fakeClient{}, PageSource: ps.once}
	ctx, cancel := shortCtx()
	defer cancel()
	_, _, err := f.Find(ctx, flow.Selector{ID: "row"}, false, false)
	if !errors.Is(err, flow.ErrNoMatch) || !strings.Contains(err.Error(), "deadline exceeded") || ps.calls != 0 {
		t.Errorf("id at the deadline = %v after %d page source calls; want the last no-match, no page source", err, ps.calls)
	}
}

// fakeWeb is web content whose answers the test sets; it records its calls.
type fakeWeb struct {
	browser  bool
	native   bool
	refusal  error
	peek     *core.ElementInfo
	findInfo *core.ElementInfo
	findErr  error
	calls    []string
}

func (w *fakeWeb) Sync()                          { w.calls = append(w.calls, "Sync") }
func (w *fakeWeb) BrowserMode() bool              { return w.browser }
func (w *fakeWeb) NativeReads(flow.Selector) bool { return w.native }
func (w *fakeWeb) Refusal(flow.Selector) error {
	w.calls = append(w.calls, "Refusal")
	return w.refusal
}
func (w *fakeWeb) Peek(flow.Selector) *core.ElementInfo {
	w.calls = append(w.calls, "Peek")
	return w.peek
}
func (w *fakeWeb) Find(flow.Selector) (*core.ElementInfo, error) {
	w.calls = append(w.calls, "Find")
	return w.findInfo, w.findErr
}

// With web content, FindOnce reads a browser or a selector the native
// finders cannot read by the web finder alone, and otherwise peeks into the
// web view first, except for an anchored selector.
func TestFindOnceLooksInWebContentFirst(t *testing.T) {
	webInfo := &core.ElementInfo{Text: "web"}
	anchored := flow.Selector{Text: "Go", Below: &flow.Selector{Text: "Top"}}
	cases := []struct {
		name     string
		web      *fakeWeb
		sel      flow.Selector
		calls    []string
		native   bool // the native finders were asked
		wantInfo *core.ElementInfo
	}{
		{"browser", &fakeWeb{browser: true, native: true, findInfo: webInfo}, flow.Selector{Text: "Go"}, []string{"Sync", "Find"}, false, webInfo},
		{"web-only selector", &fakeWeb{findErr: noMatch}, flow.Selector{Text: "Go"}, []string{"Sync", "Find"}, false, nil},
		{"peek hits", &fakeWeb{native: true, peek: webInfo}, flow.Selector{Text: "Go"}, []string{"Sync", "Peek"}, false, webInfo},
		{"peek misses", &fakeWeb{native: true}, flow.Selector{ID: "row"}, []string{"Sync", "Peek"}, true, nil},
		{"anchored skips the peek", &fakeWeb{native: true, peek: webInfo}, anchored, []string{"Sync"}, false, psInfo},
	}
	for _, c := range cases {
		client := &fakeClient{}
		f := Finder{Client: client, PageSource: (&fakePageSource{info: psInfo}).once, Web: c.web}
		_, info, _ := f.FindOnce(c.sel)
		if !reflect.DeepEqual(c.web.calls, c.calls) {
			t.Errorf("%s: web calls %q, want %q", c.name, c.web.calls, c.calls)
		}
		if (len(client.asked) > 0) != c.native {
			t.Errorf("%s: native finders asked %q, want asked = %v", c.name, client.asked, c.native)
		}
		if info != c.wantInfo {
			t.Errorf("%s: info = %v, want %v", c.name, info, c.wantInfo)
		}
	}
}

// With web content, Find refuses up front what the web finder alone must
// read but cannot, leaves a browser's selectors out of the page source, and
// peeks into the web view at each attempt before the native finders.
func TestFindLooksInWebContentFirst(t *testing.T) {
	webInfo := &core.ElementInfo{Text: "web"}

	w := &fakeWeb{refusal: errBoom}
	if _, _, err := (Finder{Web: w}).Find(context.Background(), flow.Selector{Text: "Go"}, false, false); !errors.Is(err, errBoom) {
		t.Errorf("refused web-only selector = %v, want the refusal", err)
	}

	// A browser's anchored selector polls the web finder, not the page source.
	w = &fakeWeb{browser: true, native: true, findErr: noMatch}
	ps := &fakePageSource{info: psInfo}
	client := &fakeClient{}
	ctx, cancel := shortCtx()
	_, _, err := (Finder{Client: client, PageSource: ps.once, Web: w}).Find(ctx, flow.Selector{Text: "Go", Below: &flow.Selector{Text: "Top"}}, false, false)
	cancel()
	if ps.calls != 0 || len(client.asked) != 0 || !errors.Is(err, flow.ErrNoMatch) {
		t.Errorf("browser = %v after %d page source and %d native calls; want the web finder's no-match alone", err, ps.calls, len(client.asked))
	}
	if w.calls[0] != "Refusal" || w.calls[1] != "Sync" || w.calls[2] != "Peek" || w.calls[3] != "Find" {
		t.Errorf("browser web calls %q, want Refusal then Sync, Peek, Find", w.calls)
	}

	// A peek that hits answers before the native finders.
	w = &fakeWeb{native: true, peek: webInfo}
	client = &fakeClient{found: map[string]bool{`.textContains("Go")`: true}}
	if _, info, _ := (Finder{Client: client, Web: w}).Find(context.Background(), flow.Selector{Text: "Go"}, false, true); info != webInfo || len(client.asked) != 0 {
		t.Errorf("peek hit = %v after %q; want the web answer first", info, client.asked)
	}

	// A miss goes on to the native finders.
	w = &fakeWeb{native: true}
	client = &fakeClient{found: map[string]bool{`.textContains("Go")`: true}}
	if _, info, err := (Finder{Client: client, Web: w}).Find(context.Background(), flow.Selector{Text: "Go"}, false, true); err != nil || info.ID != `el-.textContains("Go")` {
		t.Errorf("peek miss = %v, %v; want the native match", info, err)
	}
	if !reflect.DeepEqual(w.calls, []string{"Sync", "Peek"}) {
		t.Errorf("peek miss web calls %q, want Sync, Peek", w.calls)
	}
}

// A selector the native finders cannot read polls the web finder alone, and
// gets no page source look when ctx ends.
func TestFindLeavesAWebOnlySelectorToTheWebFinder(t *testing.T) {
	w := &fakeWeb{findErr: noMatch}
	ps := &fakePageSource{info: psInfo}
	client := &fakeClient{}
	ctx, cancel := shortCtx()
	defer cancel()
	_, _, err := (Finder{Client: client, PageSource: ps.once, Web: w}).Find(ctx, flow.Selector{Text: "Go"}, false, false)
	if !errors.Is(err, flow.ErrNoMatch) || ps.calls != 0 || len(client.asked) != 0 {
		t.Errorf("= %v after %d page source and %d native calls; want the web finder's no-match alone", err, ps.calls, len(client.asked))
	}
	if !reflect.DeepEqual(w.calls[:4], []string{"Refusal", "Sync", "Peek", "Find"}) {
		t.Errorf("web calls %q, want Refusal then Sync, Peek, Find", w.calls)
	}
}

// Poll without lastLook ends on its last miss, never the page source.
func TestPollWithoutLastLookSkipsThePageSource(t *testing.T) {
	ps := &fakePageSource{info: psInfo}
	f := Finder{Client: &fakeClient{}, PageSource: ps.once}
	strategies, _ := stock.Strategies(flow.Selector{Text: "Go"}, AnyElement)
	_, _, err := f.Poll(expired(), flow.Selector{Text: "Go"}, strategies, false, false)
	if err == nil || ps.calls != 0 {
		t.Errorf("= %v after %d page source calls; want a deadline error and none", err, ps.calls)
	}
}
