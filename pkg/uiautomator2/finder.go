package uiautomator2

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// LocatorStrategy is one find request: a locator strategy and its value.
type LocatorStrategy struct {
	Strategy string
	Value    string
}

// Dialect is the UiSelector text clauses a server understands. The zero
// value is a stock UiAutomator2 server.
type Dialect struct {
	// Hints: the server matches an EditText's hint (hintContains,
	// hintMatches) beside its text and description.
	Hints bool
	// LiteralRegexText: text that looks like a regex is tried as literal
	// text before it is tried as a regex.
	LiteralRegexText bool
}

// Strategies builds UiSelectors, tried in order, that each AND every id,
// text and css sel sets, in the variants clickable says.
func (dl Dialect) Strategies(sel flow.Selector, clickable Clickable) ([]LocatorStrategy, error) {
	// Each field offers groups of alternative clauses, tried group by group.
	var fields [][][]string
	if sel.ID != "" {
		escaped := EscapeQuotes(sel.ID)
		// Exact id first: a substring match can scroll to an unrelated element.
		fields = append(fields, [][]string{
			{`resourceId("` + escaped + `")`},
			{`resourceIdMatches(".*` + escaped + `.*")`},
		})
	}
	if sel.Text != "" {
		fields = append(fields, dl.textGroups(sel.Text))
	}
	if sel.CSS != "" {
		fields = append(fields, [][]string{{`className("` + EscapeQuotes(sel.CSS) + `")`}})
	}
	if len(fields) == 0 {
		return nil, fmt.Errorf("no selector specified")
	}

	var strategies []LocatorStrategy
	for _, value := range UiSelectors(fields, sel, clickable) {
		strategies = append(strategies, LocatorStrategy{Strategy: StrategyUIAutomator, Value: value})
	}
	return strategies, nil
}

// textGroups matches text case-sensitively, then case-insensitively (for
// textAllCaps labels: "CANCEL" for "Cancel"), then, when it looks like a
// regex, as a regex.
func (dl Dialect) textGroups(text string) [][]string {
	escaped := EscapeQuotes(text)
	regex := LooksLikeRegex(text)
	var groups [][]string
	if !regex || dl.LiteralRegexText {
		ci := `(?is).*\Q` + escaped + `\E.*`
		sensitive := []string{`textContains("` + escaped + `")`, `descriptionContains("` + escaped + `")`}
		insensitive := []string{`textMatches("` + ci + `")`, `descriptionMatches("` + ci + `")`}
		if dl.Hints {
			sensitive = append(sensitive, `hintContains("`+escaped+`")`)
			insensitive = append(insensitive, `hintMatches("`+ci+`")`)
		}
		groups = append(groups, sensitive, insensitive)
	}
	if regex {
		pattern := "(?is)" + escaped
		groups = append(groups, []string{`textMatches("` + pattern + `")`, `descriptionMatches("` + pattern + `")`})
	}
	return groups
}

// LooksLikeRegex reports whether text holds an unescaped regex metacharacter:
// a quantified dot, *, +, ?, a bracket, brace, paren or |, a leading ^ or a
// trailing $. A bare dot ("mastodon.social") is literal.
func LooksLikeRegex(text string) bool {
	for i := 0; i < len(text); i++ {
		c := text[i]
		if i > 0 && text[i-1] == '\\' {
			continue
		}
		switch c {
		case '.':
			if i+1 < len(text) {
				next := text[i+1]
				if next == '*' || next == '+' || next == '?' {
					return true
				}
			}
		case '*', '+', '?', '[', ']', '{', '}', '|', '(', ')':
			return true
		case '^':
			if i == 0 {
				return true
			}
		case '$':
			if i == len(text)-1 {
				return true
			}
		}
	}
	return false
}

// EscapeQuotes escapes the double quotes of s for a UiSelector string
// argument, leaving any regex in it intact.
func EscapeQuotes(s string) string {
	return strings.ReplaceAll(s, `"`, `\"`)
}

// ElementFinder is the one client call the native finders make.
type ElementFinder interface {
	FindElement(strategy, selector string) (*Element, error)
}

// WebFinder is web content a Finder looks in beside the native tree.
type WebFinder interface {
	// Sync brings the web connection in line with the screen.
	Sync()
	// BrowserMode reports whether the screen is a browser, whose content
	// only the web finder reads.
	BrowserMode() bool
	// NativeReads reports whether the native finders read every field sel
	// sets.
	NativeReads(sel flow.Selector) bool
	// Refusal is why the web finder cannot read sel whole; nil when it can.
	Refusal(sel flow.Selector) error
	// Peek is one look in a connected web view; nil when it finds nothing.
	Peek(sel flow.Selector) *core.ElementInfo
	// Find is one look by the web finder alone.
	Find(sel flow.Selector) (*core.ElementInfo, error)
}

// Finder finds elements in a UiAutomator2 server's tree.
type Finder struct {
	Dialect
	Client ElementFinder
	// PageSource resolves sel in one page source fetch.
	PageSource func(sel flow.Selector) (*core.ElementInfo, error)
	// Web, when set, gets the first look at each attempt and alone reads
	// a browser or a selector the native finders cannot read.
	Web WebFinder
	// RegexIDByPageSource resolves an id that looks like a regex from the
	// page source rather than by resourceIdMatches.
	RegexIDByPageSource bool
}

// byPageSource reports whether sel needs the whole tree: an anchor, a size,
// an index, or a regex id under RegexIDByPageSource.
func (f Finder) byPageSource(sel flow.Selector) bool {
	return sel.HasRelativeSelector() || sel.Width > 0 || sel.Height > 0 || sel.HasNonZeroIndex() ||
		(f.RegexIDByPageSource && sel.ID != "" && LooksLikeRegex(sel.ID))
}

func (f Finder) browserMode() bool { return f.Web != nil && f.Web.BrowserMode() }

// Find polls for sel until ctx ends. fast skips the text and bounds reads
// (one call per strategy instead of three); preferClickable tries each
// UiSelector's clickable variant first. Text that the UiSelectors never
// match gets one page source look when ctx ends.
func (f Finder) Find(ctx context.Context, sel flow.Selector, preferClickable, fast bool) (*Element, *core.ElementInfo, error) {
	native := f.Web == nil || f.Web.NativeReads(sel)
	if f.browserMode() || !native {
		if err := f.Web.Refusal(sel); err != nil {
			return nil, nil, err
		}
	}
	// A browser has no native tree to read.
	if !f.browserMode() && f.byPageSource(sel) {
		return f.pageSourceUntil(ctx, sel)
	}

	var strategies []LocatorStrategy
	if native {
		clickable := AnyElement
		if preferClickable {
			clickable = ClickableFirst
		}
		var err error
		if strategies, err = f.Strategies(sel, clickable); err != nil {
			return nil, nil, err
		}
	}
	return f.Poll(ctx, sel, strategies, fast, true)
}

// Poll tries strategies for sel until ctx ends, after a look in web content
// each attempt; a browser, or a selector the native finders cannot read, is
// left to the web finder. lastLook gives native text one page source look
// when ctx ends.
func (f Finder) Poll(ctx context.Context, sel flow.Selector, strategies []LocatorStrategy, fast, lastLook bool) (*Element, *core.ElementInfo, error) {
	native := f.Web == nil || f.Web.NativeReads(sel)
	find := f.TryFind
	if fast {
		find = f.TryFindFast
	}
	var lastErr error
	for {
		select {
		case <-ctx.Done():
			if lastLook && !f.browserMode() && native && sel.Text != "" {
				if info, err := f.PageSource(sel); err == nil {
					return nil, info, nil
				}
			}
			return nil, nil, DeadlineErr(ctx, sel, lastErr)
		default:
			if f.Web != nil {
				f.Web.Sync()
				if info := f.Web.Peek(sel); info != nil {
					return nil, info, nil
				}
				if f.Web.BrowserMode() || !native {
					_, lastErr = f.Web.Find(sel)
					time.Sleep(100 * time.Millisecond)
					continue
				}
			}
			elem, info, err := find(strategies)
			if err == nil {
				return elem, info, nil
			}
			lastErr = err
		}
	}
}

// FindOnce looks for sel once. A text miss falls back to the page source,
// whose no-match leaves the UiSelectors' error standing.
func (f Finder) FindOnce(sel flow.Selector) (*Element, *core.ElementInfo, error) {
	if f.Web != nil {
		f.Web.Sync()
		if f.Web.BrowserMode() || !f.Web.NativeReads(sel) {
			info, err := f.Web.Find(sel)
			return nil, info, err
		}
		if !sel.HasRelativeSelector() {
			if info := f.Web.Peek(sel); info != nil {
				return nil, info, nil
			}
		}
	}
	if f.byPageSource(sel) {
		info, err := f.PageSource(sel)
		return nil, info, err
	}

	strategies, err := f.Strategies(sel, AnyElement)
	if err != nil {
		return nil, nil, err
	}
	elem, info, err := f.TryFind(strategies)
	if err == nil {
		return elem, info, nil
	}
	if sel.Text != "" {
		info, psErr := f.PageSource(sel)
		if psErr == nil {
			return nil, info, nil
		}
		if !errors.Is(psErr, flow.ErrNoMatch) {
			return nil, nil, psErr
		}
	}
	return nil, nil, err
}

// TryFindFast tries each strategy once, in order, and describes the first
// match by its id alone: the server returns only displayed elements. Only a
// no-match from every strategy is a no-match.
//
// Batching the strategies into one findFirstOf call is ~6x faster but
// catches fewer transient states: each sequential call snapshots the tree
// afresh, giving a brief mid-animation state more chances to be seen.
func (f Finder) TryFindFast(strategies []LocatorStrategy) (*Element, *core.ElementInfo, error) {
	var lastErr error
	for _, s := range strategies {
		elem, err := f.Client.FindElement(s.Strategy, s.Value)
		if err != nil {
			if !errors.Is(err, flow.ErrNoMatch) {
				return nil, nil, err
			}
			lastErr = err
			continue
		}
		return elem, &core.ElementInfo{ID: elem.ID(), Visible: true, Enabled: true}, nil
	}
	if lastErr != nil {
		return nil, nil, lastErr
	}
	return nil, nil, fmt.Errorf("no locator strategies to try")
}

// TryFind is TryFindFast plus the match's text and bounds, where the server
// gives them.
func (f Finder) TryFind(strategies []LocatorStrategy) (*Element, *core.ElementInfo, error) {
	elem, info, err := f.TryFindFast(strategies)
	if err != nil {
		return nil, nil, err
	}
	if text, err := elem.Text(); err == nil {
		info.Text = text
	}
	if rect, err := elem.Rect(); err == nil {
		info.Bounds = core.Bounds{X: rect.X, Y: rect.Y, Width: rect.Width, Height: rect.Height}
	}
	return elem, info, nil
}

// pageSourceUntil polls the page source for sel until ctx ends.
func (f Finder) pageSourceUntil(ctx context.Context, sel flow.Selector) (*Element, *core.ElementInfo, error) {
	var lastErr error
	for {
		select {
		case <-ctx.Done():
			return nil, nil, DeadlineErr(ctx, sel, lastErr)
		default:
			info, err := f.PageSource(sel)
			if err == nil {
				return nil, info, nil
			}
			lastErr = err
		}
	}
}

// DeadlineErr is a poll's error at ctx's end, wrapping its last miss.
func DeadlineErr(ctx context.Context, sel flow.Selector, lastErr error) error {
	if lastErr != nil {
		return fmt.Errorf("%s: %w", ctx.Err(), lastErr)
	}
	return fmt.Errorf("element '%s' not found: %w", sel.Describe(), ctx.Err())
}
