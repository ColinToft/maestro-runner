package cdp

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// findElement finds an element using the selector with polling until timeout.
// Uses Rod's clone-based timeout: creates a new page object with deadline.
func (d *Driver) findElement(sel flow.Selector, optional bool, stepTimeoutMs int) (*rod.Element, *core.ElementInfo, error) {
	timeout := d.calculateTimeout(optional, stepTimeoutMs)
	deadline := time.Now().Add(timeout)

	var lastErr error
	for time.Now().Before(deadline) {
		elem, info, err := d.findElementOnce(sel)
		if err == nil {
			return elem, info, nil
		}
		lastErr = err
		time.Sleep(100 * time.Millisecond)
	}

	hint := d.crossOriginHint()
	if lastErr != nil {
		return nil, nil, fmt.Errorf("element '%s' not found within %v%s: %w", sel.Describe(), timeout, hint, lastErr)
	}
	return nil, nil, fmt.Errorf("element '%s' not found within %v%s", sel.Describe(), timeout, hint)
}

// crossOriginHint returns a human-readable suffix listing how many cross-origin
// iframes the most recent JS-side traversal had to skip, or an empty string if
// none were skipped (or the helper was never invoked). Same-origin iframe
// traversal is automatic; cross-origin / OOPIF support requires CDP-level
// frame enumeration which is not yet implemented (see issue #65).
func (d *Driver) crossOriginHint() string {
	obj, err := d.page.Evaluate(rod.Eval(`() => (window.__maestro && window.__maestro.getLastCrossOriginSkips && window.__maestro.getLastCrossOriginSkips()) || 0`))
	if err != nil || obj == nil {
		return ""
	}
	n := obj.Value.Int()
	if n <= 0 {
		return ""
	}
	plural := "iframe"
	if n > 1 {
		plural = "iframes"
	}
	return fmt.Sprintf(" (skipped %d cross-origin %s — full OOPIF support not implemented yet)", n, plural)
}

// errNotFound reports that no element matches the whole selector; any other
// find error means the page could not be read.
var errNotFound = errors.New("no element matches")

// search offers candidate elements for a selector; finding none is not an error.
type search func() (rod.Elements, error)

// findElementOnce performs a single attempt to find an element (no polling).
// A selector with a DOM field searches the DOM for elements matching every DOM
// field; one with only role and text fields searches the accessibility tree,
// then the fallbacks. Of the first search offering any element that matches
// every field and state, the nth match answers, exact matches before
// substring ones.
func (d *Driver) findElementOnce(sel flow.Selector) (*rod.Element, *core.ElementInfo, error) {
	searches, err := d.searches(sel)
	if err != nil {
		return nil, nil, err
	}
	for _, s := range searches {
		cands, err := s()
		if err != nil {
			return nil, nil, err
		}
		matches, err := d.rank(cands, sel)
		if err != nil {
			return nil, nil, err
		}
		if len(matches) == 0 {
			continue
		}
		want, err := sel.EffectiveNth()
		if err != nil {
			return nil, nil, err
		}
		nth := want
		if nth < 0 {
			nth += len(matches)
		}
		if nth < 0 || nth >= len(matches) {
			return nil, nil, fmt.Errorf("%w at nth=%d: only %d match", errNotFound, want, len(matches))
		}
		return matches[nth], d.elementInfo(matches[nth]), nil
	}
	return nil, nil, errNotFound
}

// domFields are sel's fields the DOM search reads, keyed as __maestro.findByFields reads them.
func domFields(sel flow.Selector) map[string]string {
	fields := map[string]string{}
	for k, v := range map[string]string{
		"css": sel.CSS, "testId": sel.TestID, "name": sel.Name, "placeholder": sel.Placeholder,
		"href": sel.Href, "alt": sel.Alt, "title": sel.Title, "id": sel.ID,
	} {
		if v != "" {
			fields[k] = v
		}
	}
	return fields
}

// searches are sel's searches in the order they answer.
func (d *Driver) searches(sel flow.Selector) ([]search, error) {
	if fields := domFields(sel); len(fields) > 0 {
		return []search{func() (rod.Elements, error) {
			return d.findByJS(`(f) => { const m = window.__maestro.findByFields(f); return m.exact.concat(m.partial); }`, fields)
		}}, nil
	}
	text := sel.Text
	switch {
	case sel.Role != "":
		if looksLikeRegex(text) {
			text = ""
		}
		return []search{func() (rod.Elements, error) { return d.findByAXTree(text, sel.Role, nil) }}, nil
	case text != "" && looksLikeRegex(text):
		return d.regexSearches(text)
	case text != "" && (sel.HasNonZeroIndex() || sel.Nth > 0):
		// AX queries do not reach iframes or shadow roots, which an index must count.
		return []search{func() (rod.Elements, error) { return d.findByJS(`(t) => window.__maestro.findAllByText(t)`, text) }}, nil
	case text != "":
		var searches []search
		// Clickable roles first, then input roles, then any.
		for _, role := range []string{"button", "link", "menuitem", "tab", "checkbox", "radio", "textbox", "combobox", "searchbox", "spinbutton", ""} {
			searches = append(searches, func() (rod.Elements, error) { return d.findByAXTree(text, role, nil) })
		}
		return append(searches,
			func() (rod.Elements, error) { return d.findBySearch(text) },
			func() (rod.Elements, error) {
				return d.findByJS(`(t) => { const el = window.__maestro.findByText(t); return el ? [el] : []; }`, text)
			}), nil
	case sel.TextContains != "":
		want := sel.TextContains
		return []search{
			func() (rod.Elements, error) {
				return d.findByAXTree("", "", func(name string) bool { return strings.Contains(name, want) })
			},
			func() (rod.Elements, error) {
				return d.findByJS(`(t) => [...document.querySelectorAll('*')].filter(
					(el) => el.children.length === 0 && el.textContent && el.textContent.includes(t))`, want)
			},
		}, nil
	case sel.TextRegex != "":
		return d.regexSearches(sel.TextRegex)
	default:
		return nil, fmt.Errorf("no selector specified")
	}
}

// regexSearches are the searches for a text pattern: accessible names, then leaf text.
func (d *Driver) regexSearches(pattern string) ([]search, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("invalid text pattern %q: %w", pattern, err)
	}
	return []search{
		func() (rod.Elements, error) { return d.findByAXTree("", "", re.MatchString) },
		func() (rod.Elements, error) {
			return d.findByJS(`(p) => { const re = new RegExp(p);
				return [...document.querySelectorAll('*')].filter((el) => el.children.length === 0 && el.textContent && re.test(el.textContent)); }`, pattern)
		},
	}, nil
}

// rank returns the candidates that match every role and text field and every
// state of sel, exact matches before substring ones, in search order within each.
func (d *Driver) rank(cands rod.Elements, sel flow.Selector) (rod.Elements, error) {
	if sel.Role == "" && sel.Text == "" && sel.TextContains == "" && sel.TextRegex == "" &&
		sel.Enabled == nil && sel.Checked == nil && sel.Focused == nil && sel.Selected == nil {
		return cands, nil
	}
	var exact, partial rod.Elements
	for _, elem := range cands {
		node, content, err := d.axNode(elem)
		if err != nil {
			return nil, err
		}
		tier, err := textTier(node, content, sel)
		if err != nil {
			return nil, err
		}
		switch {
		case tier < 0 || !matchesStates(node, sel):
		case tier == 0:
			exact = append(exact, elem)
		default:
			partial = append(partial, elem)
		}
	}
	return append(exact, partial...), nil
}

// textTier is the worst tier of node's role and name, and the text content,
// over sel's role and text fields: 0 exact, 1 substring, -1 no match.
func textTier(node *proto.AccessibilityAXNode, content string, sel flow.Selector) (int, error) {
	var role, name string
	if node.Role != nil {
		role = node.Role.Value.Str()
	}
	if node.Name != nil {
		name = node.Name.Value.Str()
	}
	tiers := []int{}
	if sel.Role != "" {
		tiers = append(tiers, map[bool]int{true: 0, false: -1}[role == sel.Role])
	}
	for _, f := range []struct {
		value   string
		isRegex bool
	}{{sel.Text, looksLikeRegex(sel.Text)}, {sel.TextContains, false}, {sel.TextRegex, true}} {
		switch {
		case f.value == "":
		case f.isRegex:
			re, err := regexp.Compile(f.value)
			if err != nil {
				return 0, fmt.Errorf("invalid text pattern %q: %w", f.value, err)
			}
			tiers = append(tiers, map[bool]int{true: 0, false: -1}[re.MatchString(name) || re.MatchString(content)])
		default:
			tiers = append(tiers, stringTier(f.value, name, content))
		}
	}
	worst := 0
	for _, t := range tiers {
		if t < 0 {
			return -1, nil
		}
		worst = max(worst, t)
	}
	return worst, nil
}

// stringTier is the one rule for a text value: 0 if the accessible name or the
// trimmed text content equals want, 1 if either contains it, -1 otherwise.
func stringTier(want, name, content string) int {
	switch {
	case name == want || strings.TrimSpace(content) == want:
		return 0
	case strings.Contains(name, want) || strings.Contains(content, want):
		return 1
	default:
		return -1
	}
}

// axNode returns elem's own accessibility node (empty if the tree has none) and its text content.
func (d *Driver) axNode(elem *rod.Element) (*proto.AccessibilityAXNode, string, error) {
	res, err := elem.Eval(`() => this.textContent || ""`)
	if err != nil {
		return nil, "", fmt.Errorf("read text content: %w", err)
	}
	described, err := elem.Describe(0, false)
	if err != nil {
		return nil, "", fmt.Errorf("describe element: %w", err)
	}
	ax, err := proto.AccessibilityGetPartialAXTree{ObjectID: elem.Object.ObjectID}.Call(d.page)
	if err != nil {
		return nil, "", fmt.Errorf("read accessibility node: %w", err)
	}
	for _, node := range ax.Nodes {
		if node.BackendDOMNodeID == described.BackendNodeID {
			return node, res.Value.Str(), nil
		}
	}
	return &proto.AccessibilityAXNode{}, res.Value.Str(), nil
}

// findByJS offers the elements the in-page function js returns for arg.
func (d *Driver) findByJS(js string, arg any) (rod.Elements, error) {
	elems, err := d.page.ElementsByJS(rod.Eval(js, arg))
	if err != nil {
		return nil, fmt.Errorf("in-page search failed: %w", err)
	}
	return elems, nil
}

// findByAXTree offers the visible, renderable elements of the AX nodes with
// accessible name name and role role ("" for any) whose name keep accepts (nil for all).
func (d *Driver) findByAXTree(name, role string, keep func(string) bool) (rod.Elements, error) {
	body, err := d.page.Timeout(2 * time.Second).Element("body")
	if err != nil {
		return nil, fmt.Errorf("failed to get body: %w", err)
	}
	result, err := proto.AccessibilityQueryAXTree{ObjectID: body.Object.ObjectID, AccessibleName: name, Role: role}.Call(d.page)
	if err != nil {
		return nil, fmt.Errorf("AX tree query failed: %w", err)
	}
	var cands rod.Elements
	for _, node := range result.Nodes {
		if node.BackendDOMNodeID == 0 || (keep != nil && (node.Name == nil || !keep(node.Name.Value.Str()))) {
			continue
		}
		elem, err := d.axNodeToElement(node)
		if err != nil {
			return nil, err
		}
		// Head metadata (e.g. a <title> sharing a button's label) has a name but never renders.
		inert, err := isNonRenderableTag(elem)
		if err != nil {
			return nil, err
		}
		if inert {
			continue
		}
		visible, err := elem.Visible()
		if err != nil {
			return nil, fmt.Errorf("visibility check failed: %w", err)
		}
		if visible {
			cands = append(cands, elem)
		}
	}
	return cands, nil
}

// isNonRenderableTag reports whether elem is a tag that never paints (head metadata, inert containers).
func isNonRenderableTag(elem *rod.Element) (bool, error) {
	res, err := elem.Eval(`() => this.tagName`)
	if err != nil {
		return false, fmt.Errorf("read tag name: %w", err)
	}
	switch res.Value.Str() {
	case "TITLE", "SCRIPT", "STYLE", "META", "LINK", "BASE", "HEAD", "NOSCRIPT", "TEMPLATE":
		return true, nil
	}
	return false, nil
}

// findBySearch offers DOM.performSearch's first hit (it pierces shadow DOM),
// unless that is an iframe (a srcdoc match) or inert source text, which the
// JS fallback after it reads properly.
func (d *Driver) findBySearch(text string) (rod.Elements, error) {
	// Search results resolve to node ids only once the DOM agent holds the document.
	if _, err := (proto.DOMGetDocument{}).Call(d.page); err != nil {
		return nil, fmt.Errorf("get document: %w", err)
	}
	res, err := d.page.Sleeper(rod.NotFoundSleeper).Search(text)
	if errors.Is(err, &rod.ElementNotFoundError{}) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("search failed: %w", err)
	}
	defer res.Release()

	elem, err := toElement(res.First)
	if err != nil {
		return nil, err
	}
	tag, err := elem.Eval(`() => this.tagName`)
	if err != nil {
		return nil, fmt.Errorf("read tag name: %w", err)
	}
	switch tag.Value.Str() {
	case "IFRAME", "FRAME", "SCRIPT", "STYLE", "TEMPLATE", "NOSCRIPT", "TITLE", "META", "LINK", "HEAD":
		return nil, nil
	}
	return rod.Elements{elem}, nil
}

// axNodeToElement converts an AX tree node to its Element.
func (d *Driver) axNodeToElement(node *proto.AccessibilityAXNode) (*rod.Element, error) {
	remote, err := proto.DOMResolveNode{BackendNodeID: node.BackendDOMNodeID}.Call(d.page)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve node: %w", err)
	}
	elem, err := d.page.ElementFromObject(remote.Object)
	if err != nil {
		return nil, fmt.Errorf("failed to get element from object: %w", err)
	}
	return toElement(elem)
}

// toElement returns node if it is an Element, else its parent: an accessible
// name or a search hit can be a #text node, which Rod's Click() rejects.
func toElement(node *rod.Element) (*rod.Element, error) {
	nt, err := node.Eval(`() => this.nodeType`)
	if err != nil {
		return nil, fmt.Errorf("read node type: %w", err)
	}
	if nt.Value.Int() == 1 {
		return node, nil
	}
	parent, err := node.Parent()
	if err != nil {
		return nil, fmt.Errorf("parent of text node: %w", err)
	}
	return parent, nil
}

// matchesStates reports whether node's states match sel's state filters; the
// tree reports disabled, focused and selected only when true.
func matchesStates(node *proto.AccessibilityAXNode, sel flow.Selector) bool {
	props := map[string]string{}
	for _, p := range node.Properties {
		props[string(p.Name)] = p.Value.Value.String()
	}
	for _, f := range []struct {
		want *bool
		has  bool
	}{
		{sel.Enabled, props["disabled"] != "true"},
		{sel.Checked, props["checked"] == "true"},
		{sel.Focused, props["focused"] == "true"},
		{sel.Selected, props["selected"] == "true"},
	} {
		if f.want != nil && *f.want != f.has {
			return false
		}
	}
	return true
}

// elementInfo builds an ElementInfo from a Rod Element.
func (d *Driver) elementInfo(elem *rod.Element) *core.ElementInfo {
	info := &core.ElementInfo{
		Visible: true,
		Enabled: true,
	}

	if text, err := elem.Text(); err == nil {
		info.Text = text
	}

	if shape, err := elem.Shape(); err == nil && shape != nil && len(shape.Quads) > 0 {
		box := shape.Box()
		info.Bounds = core.Bounds{
			X:      int(box.X),
			Y:      int(box.Y),
			Width:  int(box.Width),
			Height: int(box.Height),
		}
	}

	// Route visibility through __maestro._isElementVisible rather than Rod's
	// own check. Rod's elem.Visible() does intrinsic-only checks (display,
	// computed style, getBoundingClientRect) that report iframe-clipped
	// elements as visible. The shared helper additionally intersects against
	// each ancestor iframe's content viewport, which is what scrollUntilVisible
	// and waitForVisible need to correctly identify scrolled-out targets.
	if v, err := elem.Eval(`() => window.__maestro._isElementVisible(this)`); err == nil {
		info.Visible = v.Value.Bool()
	}

	// Skip attribute lookups for text nodes
	tagName, err := elem.Eval(`() => this.tagName`)
	if err == nil && tagName.Value.Str() != "" {
		info.Class = tagName.Value.Str()

		disabled, err := elem.Property("disabled")
		if err == nil && disabled.Bool() {
			info.Enabled = false
		}

		if checked, err := elem.Property("checked"); err == nil {
			info.Checked = checked.Bool()
		}

		if ariaLabel, err := elem.Attribute("aria-label"); err == nil && ariaLabel != nil {
			info.AccessibilityLabel = *ariaLabel
		}
	}

	return info
}

// calculateTimeout returns the appropriate timeout duration.
func (d *Driver) calculateTimeout(optional bool, stepTimeoutMs int) time.Duration {
	if stepTimeoutMs > 0 {
		return time.Duration(stepTimeoutMs) * time.Millisecond
	}
	if optional {
		return time.Duration(optionalFindTimeoutMs) * time.Millisecond
	}
	return time.Duration(d.findTimeoutMs) * time.Millisecond
}

// looksLikeRegex returns true if the text contains regex metacharacters.
// Matches the behavior of the mobile drivers.
func looksLikeRegex(text string) bool {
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
