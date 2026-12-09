package cdp

import (
	"errors"
	"fmt"
	"log"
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

// findElementOnce performs a single attempt to find an element (no polling).
// Priority: CSS > attribute selectors > role > ID > text matching; the search
// reads the field it picks, and every candidate must match the rest.
func (d *Driver) findElementOnce(sel flow.Selector) (*rod.Element, *core.ElementInfo, error) {
	q := query{Selector: sel, rest: flow.Selector{
		CSS: sel.CSS, TestID: sel.TestID, Name: sel.Name, Placeholder: sel.Placeholder, Href: sel.Href, Alt: sel.Alt,
		Title: sel.Title, Role: sel.Role, ID: sel.ID, Text: sel.Text, TextContains: sel.TextContains, TextRegex: sel.TextRegex,
	}}
	switch {
	// 1. CSS (most specific)
	case sel.CSS != "":
		q.rest.CSS = ""
		return d.findByCSS(q)

	// 2. Attribute selectors
	case sel.TestID != "":
		q.rest.TestID = ""
		return d.findByAttribute("data-testid", sel.TestID, q)
	case sel.Name != "":
		q.rest.Name = ""
		return d.findByAttribute("name", sel.Name, q)
	case sel.Placeholder != "":
		q.rest.Placeholder = ""
		return d.findByAttribute("placeholder", sel.Placeholder, q)
	case sel.Href != "":
		q.rest.Href = ""
		return d.findByHref(q)
	case sel.Alt != "":
		q.rest.Alt = ""
		return d.findByAttribute("alt", sel.Alt, q)
	case sel.Title != "":
		q.rest.Title = ""
		return d.findByAttribute("title", sel.Title, q)

	// 3. Role (+ optional text combination)
	case sel.Role != "":
		q.rest.Role, q.rest.Text = "", ""
		return d.findByRole(q)

	// 4. ID cascade
	case sel.ID != "":
		q.rest.ID = ""
		return d.findByID(q)

	// 5. Text matching
	case sel.Text != "":
		q.rest.Text = ""
		return d.findByText(q)
	case sel.TextContains != "":
		q.rest.TextContains = ""
		return d.findByTextContains(q)
	case sel.TextRegex != "":
		q.rest.TextRegex = ""
		return d.findByTextRegex(q)

	default:
		return nil, nil, fmt.Errorf("no selector specified")
	}
}

// query is a selector and the fields its search does not read, which every candidate must match.
type query struct {
	flow.Selector
	rest flow.Selector
}

// matchesRest reports whether elem matches every field of rest: css, the
// attribute fields and the id cascade as the finders read them; role, text,
// textContains and textRegex on its accessible name or its text content.
func (d *Driver) matchesRest(elem *rod.Element, rest flow.Selector) bool {
	if rest.IsEmpty() {
		return true
	}
	res, err := elem.Eval(`(c) => {
		const el = this.nodeType === 1 ? this : this.parentElement;
		if (!el) return null;
		const a = (n) => el.getAttribute(n);
		const id = el.id || "";
		const ok = (!c.css || el.matches(c.css)) &&
			(!c.testId || a("data-testid") === c.testId) &&
			(!c.name || a("name") === c.name) &&
			(!c.placeholder || a("placeholder") === c.placeholder) &&
			(!c.href || (a("href") || "").includes(c.href)) &&
			(!c.alt || a("alt") === c.alt) &&
			(!c.title || a("title") === c.title) &&
			(!c.id || id === c.id || a("data-testid") === c.id || id.includes(c.id) || a("name") === c.id || a("aria-label") === c.id);
		return ok ? (el.textContent || "") : null;
	}`, map[string]string{
		"css": rest.CSS, "testId": rest.TestID, "name": rest.Name, "placeholder": rest.Placeholder,
		"href": rest.Href, "alt": rest.Alt, "title": rest.Title, "id": rest.ID,
	})
	if err != nil || res.Value.Nil() {
		return false
	}
	if rest.Role == "" && rest.Text == "" && rest.TextContains == "" && rest.TextRegex == "" {
		return true
	}
	textContent := res.Value.Str()
	described, err := elem.Describe(0, false)
	if err != nil {
		return false
	}
	ax, err := proto.AccessibilityGetPartialAXTree{ObjectID: elem.Object.ObjectID}.Call(d.page)
	if err != nil {
		return false
	}
	var role, name string
	for _, node := range ax.Nodes {
		if node.BackendDOMNodeID != described.BackendNodeID {
			continue
		}
		if node.Role != nil {
			role = node.Role.Value.Str()
		}
		if node.Name != nil {
			name = node.Name.Value.Str()
		}
	}
	contains := func(s string) bool { return strings.Contains(name, s) || strings.Contains(textContent, s) }
	matchesRegex := func(pattern string) bool {
		re, err := regexp.Compile(pattern)
		return err == nil && (re.MatchString(name) || re.MatchString(textContent))
	}
	text := rest.Text == "" || (looksLikeRegex(rest.Text) && matchesRegex(rest.Text)) || name == rest.Text || strings.Contains(textContent, rest.Text)
	return (rest.Role == "" || role == rest.Role) && text &&
		(rest.TextContains == "" || contains(rest.TextContains)) &&
		(rest.TextRegex == "" || matchesRegex(rest.TextRegex))
}

// findByCSS finds an element by CSS selector.
// Falls back to a same-origin-iframe walk when the top-frame query misses.
func (d *Driver) findByCSS(sel query) (*rod.Element, *core.ElementInfo, error) {
	return d.findByCSSWithNth(sel.CSS, sel, fmt.Sprintf("CSS selector '%s'", sel.CSS))
}

// findByID finds an element by ID using a cascade of strategies.
// Uses one-shot lookups (NotFoundSleeper) so failed strategies don't waste time retrying.
// Falls back to a same-origin-iframe walk if every top-frame strategy misses.
func (d *Driver) findByID(sel query) (*rod.Element, *core.ElementInfo, error) {
	selectors := []string{
		"#" + cssEscape(sel.ID),
		fmt.Sprintf("[data-testid=%q]", sel.ID),
		fmt.Sprintf("[id*=%q]", sel.ID),
		fmt.Sprintf("[name=%q]", sel.ID),
		fmt.Sprintf("[aria-label=%q]", sel.ID),
	}

	// The first strategy with a match answers, at the selector's nth.
	for _, css := range selectors {
		elem, info, err := d.nthMatch(css, sel, fmt.Sprintf("id '%s' (%s)", sel.ID, css))
		if err == nil || !errors.Is(err, errNoMatch) {
			return elem, info, err
		}
	}
	if sel.EffectiveNth() > 0 {
		return nil, nil, fmt.Errorf("element with id '%s' not found", sel.ID)
	}

	// Iframe fallback: try each strategy across same-origin frames.
	for _, css := range selectors {
		elem, info, err := d.findByCSSAcrossFrames(css, sel, fmt.Sprintf("id '%s' (%s)", sel.ID, css))
		if err == nil {
			return elem, info, nil
		}
	}

	return nil, nil, fmt.Errorf("element with id '%s' not found", sel.ID)
}

// findByText finds an element by text content using a multi-stage cascade:
// 1. AX tree query (clickable roles first, then input roles, then all roles)
// 2. Rod page.Search() fallback (Shadow DOM support)
// 3. JS fallback (last resort)
//
// When the selector specifies an `index`/`nth` slot, we bypass the AX-tree
// cascade entirely: AX queries root at the top-frame body and don't
// enumerate cross-frame / shadow-DOM matches, which would silently make
// `index: N` resolve to the closest in-range top-frame match. Instead use
// the JS helper that walks every same-origin root and indexes deterministically
// (issue #72).
func (d *Driver) findByText(sel query) (*rod.Element, *core.ElementInfo, error) {
	text := sel.Text

	// If text looks like a regex pattern, delegate to regex matching
	if looksLikeRegex(text) {
		regexSel := sel
		regexSel.TextRegex = text
		regexSel.Text = ""
		return d.findByTextRegex(regexSel)
	}

	if nth := sel.EffectiveNth(); nth > 0 {
		return d.findByTextAtAcrossRoots(text, nth, sel)
	}

	// Stage 1a: AX tree — clickable roles
	clickableRoles := []string{"button", "link", "menuitem", "tab", "checkbox", "radio"}
	for _, role := range clickableRoles {
		elem, info, err := d.findByAXTree(text, role, sel)
		if err == nil {
			return elem, info, nil
		}
	}

	// Stage 1b: AX tree — input roles
	inputRoles := []string{"textbox", "combobox", "searchbox", "spinbutton"}
	for _, role := range inputRoles {
		elem, info, err := d.findByAXTree(text, role, sel)
		if err == nil {
			return elem, info, nil
		}
	}

	// Stage 1c: AX tree — no role filter (all roles)
	elem, info, err := d.findByAXTree(text, "", sel)
	if err == nil {
		return elem, info, nil
	}

	// Stage 2: Rod page.Search() — handles Shadow DOM
	elem, info, err = d.findBySearch(text, sel)
	if err == nil {
		return elem, info, nil
	}

	// Stage 3: JS fallback — last resort
	elem, info, err = d.findByJS(text, sel)
	if err == nil {
		return elem, info, nil
	}

	return nil, nil, fmt.Errorf("element with text '%s' not found", text)
}

// findByAttribute finds an element by a CSS attribute selector (exact match).
func (d *Driver) findByAttribute(attr, value string, sel query) (*rod.Element, *core.ElementInfo, error) {
	css := fmt.Sprintf("[%s=%q]", attr, value)
	return d.findByCSSWithNth(css, sel, fmt.Sprintf("%s '%s'", attr, value))
}

// findByHref finds a link element by href attribute.
// Tries exact match first, then partial (contains) match.
func (d *Driver) findByHref(sel query) (*rod.Element, *core.ElementInfo, error) {
	// Exact match
	css := fmt.Sprintf("[href=%q]", sel.Href)
	elem, info, err := d.findByCSSWithNth(css, sel, fmt.Sprintf("href '%s'", sel.Href))
	if err == nil {
		return elem, info, nil
	}

	// Partial match (contains)
	css = fmt.Sprintf("[href*=%q]", sel.Href)
	return d.findByCSSWithNth(css, sel, fmt.Sprintf("href contains '%s'", sel.Href))
}

// findByRole finds an element by ARIA role using the accessibility tree.
// If sel.Text is also set, filters by accessible name + role.
func (d *Driver) findByRole(sel query) (*rod.Element, *core.ElementInfo, error) {
	text := sel.Text
	return d.findByAXTree(text, sel.Role, sel)
}

// findByTextContains finds elements whose accessible name contains the given substring.
func (d *Driver) findByTextContains(sel query) (*rod.Element, *core.ElementInfo, error) {
	text := sel.TextContains

	// Query AX tree for all nodes (no name filter), then match by contains
	body, err := d.page.Timeout(2 * time.Second).Element("body")
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get body: %w", err)
	}

	query := &proto.AccessibilityQueryAXTree{
		ObjectID: body.Object.ObjectID,
	}
	result, err := query.Call(d.page)
	if err != nil {
		return nil, nil, fmt.Errorf("AX tree query failed: %w", err)
	}

	var matches []*proto.AccessibilityAXNode
	for i := range result.Nodes {
		node := result.Nodes[i]
		if node.Name != nil && strings.Contains(node.Name.Value.Str(), text) {
			matches = append(matches, node)
		}
	}

	if len(matches) == 0 {
		// Fallback: JS textContent contains
		return d.findByJSTextContains(text, sel)
	}

	return d.resolveAXNodes(matches, sel, fmt.Sprintf("textContains '%s'", text))
}

// findByTextRegex finds elements whose accessible name matches a regex pattern.
func (d *Driver) findByTextRegex(sel query) (*rod.Element, *core.ElementInfo, error) {
	re, err := regexp.Compile(sel.TextRegex)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid textRegex pattern %q: %w", sel.TextRegex, err)
	}

	// Query AX tree for all nodes, filter by regex
	body, err := d.page.Timeout(2 * time.Second).Element("body")
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get body: %w", err)
	}

	query := &proto.AccessibilityQueryAXTree{
		ObjectID: body.Object.ObjectID,
	}
	result, err := query.Call(d.page)
	if err != nil {
		return nil, nil, fmt.Errorf("AX tree query failed: %w", err)
	}

	var matches []*proto.AccessibilityAXNode
	for i := range result.Nodes {
		node := result.Nodes[i]
		if node.Name != nil && re.MatchString(node.Name.Value.Str()) {
			matches = append(matches, node)
		}
	}

	if len(matches) == 0 {
		// Fallback: JS textContent regex match
		return d.findByJSTextRegex(sel.TextRegex, re, sel)
	}

	return d.resolveAXNodes(matches, sel, fmt.Sprintf("textRegex '%s'", sel.TextRegex))
}

// findByCSSWithNth finds the nth element matching css and the whole selector.
// Falls back to a same-origin-iframe walk when the top-frame query misses (nth=0 only).
func (d *Driver) findByCSSWithNth(css string, sel query, desc string) (*rod.Element, *core.ElementInfo, error) {
	elem, info, err := d.nthMatch(css, sel, desc)
	if err == nil || !errors.Is(err, errNoMatch) || sel.EffectiveNth() > 0 {
		return elem, info, err
	}
	return d.findByCSSAcrossFrames(css, sel, desc)
}

// errNoMatch reports that no top-frame element matched at all.
var errNoMatch = errors.New("no element matches")

// nthMatch returns the nth top-frame element matching css that matches the whole selector.
func (d *Driver) nthMatch(css string, sel query, desc string) (*rod.Element, *core.ElementInfo, error) {
	elems, err := d.page.Sleeper(rod.NotFoundSleeper).Elements(css)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w (%v)", desc, errNoMatch, err)
	}
	var matched rod.Elements
	for _, elem := range elems {
		if d.matchesStateFilters(elem, sel) {
			matched = append(matched, elem)
		}
	}
	if len(matched) == 0 {
		return nil, nil, fmt.Errorf("%s: %w", desc, errNoMatch)
	}
	if sel.EffectiveNth() >= len(matched) {
		return nil, nil, fmt.Errorf("%s: nth=%d but only %d elements match", desc, sel.EffectiveNth(), len(matched))
	}
	elem := matched[sel.EffectiveNth()]
	return elem, d.elementInfo(elem), nil
}

// resolveAXNodes resolves a list of AX nodes to a visible element, applying nth and state filters.
func (d *Driver) resolveAXNodes(nodes []*proto.AccessibilityAXNode, sel query, desc string) (*rod.Element, *core.ElementInfo, error) {
	var visibleIdx int
	for _, node := range nodes {
		if node.BackendDOMNodeID == 0 {
			continue
		}
		elem, err := d.axNodeToElement(node)
		if err != nil {
			continue
		}
		visible, err := elem.Visible()
		if err != nil || !visible {
			continue
		}
		if !d.matchesStateFiltersFromAXNode(node, sel) || !d.matchesRest(elem, sel.rest) {
			continue
		}

		// Apply nth filter
		if sel.EffectiveNth() > 0 && visibleIdx < sel.EffectiveNth() {
			visibleIdx++
			continue
		}

		info := d.elementInfo(elem)
		return elem, info, nil
	}
	return nil, nil, fmt.Errorf("no visible element found for %s", desc)
}

// findByJSTextContains finds leaf elements whose textContent contains text, as a fallback.
func (d *Driver) findByJSTextContains(text string, sel query) (*rod.Element, *core.ElementInfo, error) {
	elems, err := d.page.ElementsByJS(rod.Eval(`(text) => [...document.querySelectorAll('*')].filter(
		(el) => el.children.length === 0 && el.textContent && el.textContent.includes(text))`, text))
	if err != nil {
		return nil, nil, fmt.Errorf("JS textContains failed: %w", err)
	}
	return d.nthOf(elems, sel, fmt.Sprintf("JS textContains '%s'", text))
}

// findByJSTextRegex finds leaf elements whose textContent matches pattern, as a fallback.
func (d *Driver) findByJSTextRegex(pattern string, re *regexp.Regexp, sel query) (*rod.Element, *core.ElementInfo, error) {
	_ = re // regex already validated by caller
	elems, err := d.page.ElementsByJS(rod.Eval(`(pattern) => { const re = new RegExp(pattern);
		return [...document.querySelectorAll('*')].filter((el) => el.children.length === 0 && el.textContent && re.test(el.textContent)); }`, pattern))
	if err != nil {
		return nil, nil, fmt.Errorf("JS textRegex failed: %w", err)
	}
	return d.nthOf(elems, sel, fmt.Sprintf("JS textRegex '%s'", pattern))
}

// nthOf returns the nth of elems that matches the whole selector.
func (d *Driver) nthOf(elems rod.Elements, sel query, desc string) (*rod.Element, *core.ElementInfo, error) {
	n := 0
	for _, elem := range elems {
		if !d.matchesStateFilters(elem, sel) {
			continue
		}
		if n == sel.EffectiveNth() {
			return elem, d.elementInfo(elem), nil
		}
		n++
	}
	return nil, nil, fmt.Errorf("%s: %d element(s) match the whole selector, nth=%d", desc, n, sel.EffectiveNth())
}

// findByAXTree queries the accessibility tree via CDP for elements matching text and role.
func (d *Driver) findByAXTree(text, role string, sel query) (*rod.Element, *core.ElementInfo, error) {
	// Get the document body's remote object
	body, err := d.page.Timeout(2 * time.Second).Element("body")
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get body: %w", err)
	}
	query := &proto.AccessibilityQueryAXTree{
		ObjectID:       body.Object.ObjectID,
		AccessibleName: text,
	}
	if role != "" {
		query.Role = role
	}

	result, err := query.Call(d.page)
	if err != nil {
		return nil, nil, fmt.Errorf("AX tree query failed: %w", err)
	}

	if len(result.Nodes) == 0 {
		return nil, nil, fmt.Errorf("no AX nodes found for text '%s' role '%s'", text, role)
	}

	// The nth visible AX node that matches the whole selector answers.
	var visibleIdx int
	for _, node := range result.Nodes {
		if node.BackendDOMNodeID == 0 {
			continue
		}

		elem, err := d.axNodeToElement(node)
		if err != nil {
			continue
		}

		// Skip non-renderable metadata tags. <title>, <script type="application/ld+json">,
		// etc. expose accessible names via the AX tree (some SPAs put the route
		// label into document.title), and Rod's Visible() check below doesn't
		// reliably reject them. Filter at the source so the cascade falls
		// through to a real visible element when the AX tree's first hit is
		// off-screen metadata.
		if isNonRenderableTag(elem) {
			continue
		}

		visible, err := elem.Visible()
		if err != nil {
			log.Printf("[browser] findByAXTree: Visible() check failed: %v", err)
			continue
		}
		if !visible {
			continue
		}

		if !d.matchesStateFiltersFromAXNode(node, sel) || !d.matchesRest(elem, sel.rest) {
			continue
		}
		if visibleIdx < sel.EffectiveNth() {
			visibleIdx++
			continue
		}

		info := d.elementInfo(elem)
		return elem, info, nil
	}

	return nil, nil, fmt.Errorf("no visible AX node found for text '%s' role '%s'", text, role)
}

// isNonRenderableTag returns true for elements that never paint anything
// visible (head metadata, inert containers). Used by finders to skip past
// elements whose accessible name happens to match the query but which the
// user couldn't possibly interact with.
func isNonRenderableTag(elem *rod.Element) bool {
	res, err := elem.Eval(`() => this.tagName`)
	if err != nil || res == nil {
		return false
	}
	switch res.Value.Str() {
	case "TITLE", "SCRIPT", "STYLE", "META", "LINK", "BASE", "HEAD", "NOSCRIPT", "TEMPLATE":
		return true
	}
	return false
}

// findBySearch uses Rod's page.Search() which handles Shadow DOM via DOMPerformSearch.
//
// Reject non-tappable text containers: CDP DOM.performSearch matches against
// the serialized HTML of every node, including the source text of <script>
// and <style> blocks and the srcdoc attribute of <iframe>. For a page whose
// JS source happens to contain "Close" (a button label coincidentally also
// found in the source code), the <script> element itself is returned — it's
// never visible, never tappable, and any subsequent click translates to
// nonsense coordinates that the hit-target verifier then reports as occluded
// by whatever real content sits at the page origin. Same shape for <style>,
// <template>, and other inert text containers; same shape for <iframe> when
// its srcdoc contains the search text. Falling through here lets the cascade
// reach the JS findByText path, which walks _collectRoots() into the iframe
// document and shadow DOM and returns the actual visible match. (Issues
// #71/#72 acting layer.)
func (d *Driver) findBySearch(text string, sel query) (*rod.Element, *core.ElementInfo, error) {
	p := d.page.Timeout(2 * time.Second)
	res, err := p.Search(text)
	if err != nil {
		return nil, nil, fmt.Errorf("search failed: %w", err)
	}
	defer res.Release()

	if res.First == nil {
		return nil, nil, fmt.Errorf("search result empty for text '%s'", text)
	}

	elem := res.First
	if tag, _ := elem.Eval(`() => this.tagName`); tag != nil {
		switch tag.Value.Str() {
		case "IFRAME", "FRAME":
			return nil, nil, fmt.Errorf("search returned iframe element (likely srcdoc text match) — falling through to JS findByText")
		case "SCRIPT", "STYLE", "TEMPLATE", "NOSCRIPT", "TITLE", "META", "LINK", "HEAD":
			return nil, nil, fmt.Errorf("search returned non-tappable %s element (text matched in source/inert content) — falling through to JS findByText", strings.ToLower(tag.Value.Str()))
		}
	}
	if !d.matchesStateFilters(elem, sel) {
		return nil, nil, fmt.Errorf("search found element but state filters don't match")
	}

	info := d.elementInfo(elem)
	return elem, info, nil
}

// findByJS uses the injected JS helper as a last resort.
func (d *Driver) findByJS(text string, sel query) (*rod.Element, *core.ElementInfo, error) {
	obj, err := d.page.Evaluate(rod.Eval(`(text) => window.__maestro.findByText(text)`, text).ByObject())
	if err != nil {
		return nil, nil, fmt.Errorf("JS findByText failed: %w", err)
	}

	elem, err := d.page.ElementFromObject(obj)
	if err != nil {
		return nil, nil, fmt.Errorf("JS findByText: failed to get element from object: %w", err)
	}

	if !d.matchesStateFilters(elem, sel) {
		return nil, nil, fmt.Errorf("JS found element but state filters don't match")
	}

	info := d.elementInfo(elem)
	return elem, info, nil
}

// findByCSSAcrossFrames runs a CSS selector across the top document and every
// reachable same-origin iframe. Used as a fallback when Rod's top-frame query
// misses (e.g. Flutter Web rendered inside an iframe — see issue #65).
func (d *Driver) findByCSSAcrossFrames(css string, sel query, desc string) (*rod.Element, *core.ElementInfo, error) {
	obj, err := d.page.Evaluate(rod.Eval(`(s) => window.__maestro.findByCSSAcrossFrames(s)`, css).ByObject())
	if err != nil {
		return nil, nil, fmt.Errorf("%s not found across frames: %w", desc, err)
	}
	elem, err := d.page.ElementFromObject(obj)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: element from object failed: %w", desc, err)
	}
	if !d.matchesStateFilters(elem, sel) {
		return nil, nil, fmt.Errorf("%s found across frames but state filters don't match", desc)
	}
	info := d.elementInfo(elem)
	return elem, info, nil
}

// findByTextAtAcrossRoots returns the Nth (0-based) text match that matches the
// whole selector across every
// same-origin root reachable from the top frame — top doc, same-origin
// iframe documents, and open shadow roots. This is the index-aware sibling
// of findByCSSAcrossFrames and the cross-root sibling of findByText's
// AX-tree cascade. AX-tree queries root at the top-frame body and can't
// enumerate iframe / shadow-DOM matches, so combining `text` + `nth` used
// to silently fall back to the closest in-range top-frame element (issue
// #72). Routing index-bearing text selectors through this path makes the
// match list deterministic and surfaces a clear out-of-range error.
func (d *Driver) findByTextAtAcrossRoots(text string, nth int, sel query) (*rod.Element, *core.ElementInfo, error) {
	n := 0
	for i := 0; ; i++ {
		countRes, err := d.page.Evaluate(rod.Eval(`(t, n) => window.__maestro.findByTextAt_count(t, n)`, text, i))
		if err != nil {
			return nil, nil, fmt.Errorf("text '%s' index %d: %w", text, nth, err)
		}
		if countRes == nil || i >= countRes.Value.Int() {
			return nil, nil, fmt.Errorf("text '%s' index %d: only %d match(es) found across same-origin roots", text, nth, n)
		}
		res, err := d.page.Evaluate(rod.Eval(`() => window.__maestro.findByTextAt_get()`).ByObject())
		if err != nil {
			return nil, nil, fmt.Errorf("text '%s' index %d: %w", text, nth, err)
		}
		elem, err := d.page.ElementFromObject(res)
		if err != nil {
			return nil, nil, fmt.Errorf("text '%s' index %d: element from object failed: %w", text, nth, err)
		}
		if !d.matchesStateFilters(elem, sel) {
			continue
		}
		if n == nth {
			return elem, d.elementInfo(elem), nil
		}
		n++
	}
}

// axNodeToElement converts an AX tree node to a Rod Element.
// Walks up text-node hits to their parent Element so callers always get an
// interactable handle (Rod's Click() does not work on Node-but-not-Element
// handles, and the AX tree's BackendDOMNodeID can legitimately point at a
// #text node when the accessible name comes from a single text child).
func (d *Driver) axNodeToElement(node *proto.AccessibilityAXNode) (*rod.Element, error) {
	resolve := &proto.DOMResolveNode{
		BackendNodeID: node.BackendDOMNodeID,
	}
	remote, err := resolve.Call(d.page)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve node: %w", err)
	}

	elem, err := d.page.ElementFromObject(remote.Object)
	if err != nil {
		return nil, fmt.Errorf("failed to get element from object: %w", err)
	}

	// If the resolved handle is a text node (or other non-Element), walk up
	// to the nearest ancestor Element. nodeType 1 === Element. Rod's
	// elem.Parent() returns the parent in the DOM tree which, for a text
	// node, is the element whose accessible name was just derived from it.
	if nt, err := elem.Eval(`() => this && this.nodeType`); err == nil && nt != nil && nt.Value.Int() != 1 {
		if pelem, err := elem.Parent(); err == nil && pelem != nil {
			return pelem, nil
		}
	}

	return elem, nil
}

// matchesStateFilters checks if a Rod element matches the selector's state filters and the rest of its fields.
func (d *Driver) matchesStateFilters(elem *rod.Element, sel query) bool {
	if sel.Enabled != nil {
		disabled, err := elem.Attribute("disabled")
		if err != nil {
			log.Printf("[browser] matchesStateFilters: Attribute(disabled) failed: %v", err)
		}
		isEnabled := disabled == nil
		if isEnabled != *sel.Enabled {
			return false
		}
	}
	if sel.Checked != nil {
		checked, err := elem.Property("checked")
		if err == nil {
			isChecked := checked.Bool()
			if isChecked != *sel.Checked {
				return false
			}
		}
	}
	if sel.Focused != nil {
		// Check if element is focused using Evaluate
		isFocused, err := elem.Eval(`() => document.activeElement === this`)
		if err == nil {
			if isFocused.Value.Bool() != *sel.Focused {
				return false
			}
		}
	}
	if sel.Selected != nil {
		selected, err := elem.Property("selected")
		if err == nil {
			isSelected := selected.Bool()
			if isSelected != *sel.Selected {
				return false
			}
		}
	}
	return d.matchesRest(elem, sel.rest)
}

// matchesStateFiltersFromAXNode checks state filters using AX node properties.
func (d *Driver) matchesStateFiltersFromAXNode(node *proto.AccessibilityAXNode, sel query) bool {
	props := make(map[string]*proto.AccessibilityAXValue)
	for _, p := range node.Properties {
		props[string(p.Name)] = p.Value
	}

	if sel.Enabled != nil {
		if v, ok := props["disabled"]; ok {
			isDisabled := v.Value.Bool()
			if (*sel.Enabled) == isDisabled {
				return false
			}
		}
	}
	if sel.Checked != nil {
		if v, ok := props["checked"]; ok {
			isChecked := v.Value.Str() == "true"
			if *sel.Checked != isChecked {
				return false
			}
		}
	}
	if sel.Focused != nil {
		if v, ok := props["focused"]; ok {
			isFocused := v.Value.Bool()
			if *sel.Focused != isFocused {
				return false
			}
		}
	}
	if sel.Selected != nil {
		if v, ok := props["selected"]; ok {
			isSelected := v.Value.Bool()
			if *sel.Selected != isSelected {
				return false
			}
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

// cssEscape escapes a string for use in a CSS selector.
func cssEscape(s string) string {
	var b strings.Builder
	for _, c := range s {
		switch {
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_':
			b.WriteRune(c)
		default:
			b.WriteRune('\\')
			b.WriteRune(c)
		}
	}
	return b.String()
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
