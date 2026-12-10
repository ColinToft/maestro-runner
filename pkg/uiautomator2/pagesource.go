package uiautomator2

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// ParsedElement represents an element from page source XML.
type ParsedElement struct {
	Text        string
	ResourceID  string
	ContentDesc string
	HintText    string // hint attribute for EditText fields
	ClassName   string
	Bounds      core.Bounds
	Enabled     bool
	Selected    bool
	Checked     bool
	Focused     bool
	Displayed   bool
	Clickable   bool
	Scrollable  bool
	Children    []*ParsedElement
	Parent      *ParsedElement // parent element for clickable lookup
	Depth       int            // depth in hierarchy (for deepestMatchingElement)
}

// ParsePageSource parses Android UI hierarchy XML into elements, from
// either a UIAutomator dump (the class name as the tag) or Appium's
// <node> elements.
func ParsePageSource(xmlData string) ([]*ParsedElement, error) {
	// Use a flexible decoder that handles any element names
	decoder := xml.NewDecoder(strings.NewReader(xmlData))

	var elements []*ParsedElement
	foundHierarchy := false
	var parseElement func() (*ParsedElement, error)

	parseElement = func() (*ParsedElement, error) {
		for {
			token, err := decoder.Token()
			if err != nil {
				return nil, err
			}

			switch t := token.(type) {
			case xml.StartElement:
				// Skip the hierarchy element
				if t.Name.Local == "hierarchy" {
					foundHierarchy = true
					continue
				}

				// Parse attributes
				elem := &ParsedElement{
					ClassName: t.Name.Local, // Class name is the element tag
				}

				for _, attr := range t.Attr {
					switch attr.Name.Local {
					case "text":
						elem.Text = attr.Value
					case "resource-id":
						elem.ResourceID = attr.Value
					case "content-desc":
						elem.ContentDesc = attr.Value
					case "hint":
						elem.HintText = attr.Value
					case "class":
						elem.ClassName = attr.Value // overrides the tag
					case "bounds":
						elem.Bounds = parseBounds(attr.Value)
					case "enabled":
						elem.Enabled = attr.Value == "true"
					case "selected":
						elem.Selected = attr.Value == "true"
					case "checked":
						elem.Checked = attr.Value == "true"
					case "focused":
						elem.Focused = attr.Value == "true"
					case "displayed":
						elem.Displayed = attr.Value != "false"
					case "clickable":
						elem.Clickable = attr.Value == "true"
					case "scrollable":
						elem.Scrollable = attr.Value == "true"
					}
				}

				// Parse children recursively
				for {
					child, err := parseElement()
					if err != nil || child == nil {
						break
					}
					elem.Children = append(elem.Children, child)
				}

				return elem, nil

			case xml.EndElement:
				return nil, nil // End of current element
			}
		}
	}

	// Parse all root-level elements under hierarchy
	var parseErr error
	for {
		elem, err := parseElement()
		if err != nil {
			// io.EOF is expected at end of document
			if err.Error() != "EOF" {
				parseErr = err
			}
			break
		}
		if elem != nil {
			elements = append(elements, flattenElement(elem, 0)...)
		}
	}

	// Return error for invalid XML
	if parseErr != nil && len(elements) == 0 {
		return nil, parseErr
	}

	// Return error if no valid hierarchy found
	if !foundHierarchy {
		return nil, fmt.Errorf("invalid page source: no hierarchy element found")
	}

	return elements, nil
}

// flattenElement flattens a tree into a list, setting depth and parent.
func flattenElement(elem *ParsedElement, depth int) []*ParsedElement {
	elem.Depth = depth
	result := []*ParsedElement{elem}
	for _, child := range elem.Children {
		child.Parent = elem // Set parent reference
		result = append(result, flattenElement(child, depth+1)...)
	}
	return result
}

// parseBounds parses Android bounds string "[x1,y1][x2,y2]" to Bounds.
func parseBounds(s string) core.Bounds {
	// Format: [x1,y1][x2,y2]
	s = strings.ReplaceAll(s, "][", ",")
	s = strings.Trim(s, "[]")
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return core.Bounds{}
	}

	x1, _ := strconv.Atoi(parts[0])
	y1, _ := strconv.Atoi(parts[1])
	x2, _ := strconv.Atoi(parts[2])
	y2, _ := strconv.Atoi(parts[3])

	return core.Bounds{
		X:      x1,
		Y:      y1,
		Width:  x2 - x1,
		Height: y2 - y1,
	}
}

// FilterBySelector filters elements by non-relative selector properties.
func FilterBySelector(elements []*ParsedElement, sel flow.Selector) []*ParsedElement {
	var result []*ParsedElement

	for _, elem := range elements {
		if !matchesSelector(elem, sel) {
			continue
		}
		result = append(result, elem)
	}

	return result
}

func matchesSelector(elem *ParsedElement, sel flow.Selector) bool {
	// Text matching - supports regex patterns and literal contains
	// Checks text, content-desc (accessibility text), and hint text
	if sel.Text != "" {
		if !matchesText(sel.Text, elem.Text, elem.ContentDesc, elem.HintText) {
			return false
		}
	}

	// ID matching (partial, supports regex)
	if sel.ID != "" {
		if !matchesID(sel.ID, elem.ResourceID) {
			return false
		}
	}

	// css names the class, as the UiAutomator className strategy reads it.
	if sel.CSS != "" && elem.ClassName != sel.CSS {
		return false
	}

	// Size matching with tolerance
	if sel.Width > 0 || sel.Height > 0 {
		tolerance := sel.Tolerance
		if tolerance == 0 {
			tolerance = 5 // default 5px tolerance
		}
		if sel.Width > 0 && !withinTolerance(elem.Bounds.Width, sel.Width, tolerance) {
			return false
		}
		if sel.Height > 0 && !withinTolerance(elem.Bounds.Height, sel.Height, tolerance) {
			return false
		}
	}

	// State filters
	if sel.Enabled != nil && elem.Enabled != *sel.Enabled {
		return false
	}
	if sel.Selected != nil && elem.Selected != *sel.Selected {
		return false
	}
	if sel.Focused != nil && elem.Focused != *sel.Focused {
		return false
	}
	if sel.Checked != nil && elem.Checked != *sel.Checked {
		return false
	}

	return true
}

// withinTolerance checks if actual is within tolerance of expected.
func withinTolerance(actual, expected, tolerance int) bool {
	diff := actual - expected
	if diff < 0 {
		diff = -diff
	}
	return diff <= tolerance
}

// matchesID matches id against pattern as a regex, or as a substring when
// pattern does not compile.
func matchesID(pattern, id string) bool {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return strings.Contains(id, pattern)
	}
	return re.MatchString(id)
}

// matchesText matches pattern against an element's text, content-desc or
// hint, as Maestro does: as a regex when it looks like one, else as a
// case-insensitive substring.
func matchesText(pattern, text, contentDesc, hintText string) bool {
	// Check if pattern looks like a regex
	if LooksLikeRegex(pattern) {
		re, err := regexp.Compile("(?i)" + pattern)
		if err != nil {
			// Invalid regex - fall back to literal matching
			return containsIgnoreCase(text, pattern) ||
				containsIgnoreCase(contentDesc, pattern) ||
				containsIgnoreCase(hintText, pattern)
		}

		// Match against text (with newline stripping like Maestro)
		if text != "" {
			strippedText := strings.ReplaceAll(text, "\n", " ")
			if re.MatchString(text) || re.MatchString(strippedText) || pattern == text || pattern == strippedText {
				return true
			}
		}

		// Match against content-desc (accessibility text)
		if contentDesc != "" {
			strippedDesc := strings.ReplaceAll(contentDesc, "\n", " ")
			if re.MatchString(contentDesc) || re.MatchString(strippedDesc) || pattern == contentDesc || pattern == strippedDesc {
				return true
			}
		}

		// Match against hint text
		if hintText != "" {
			strippedHint := strings.ReplaceAll(hintText, "\n", " ")
			if re.MatchString(hintText) || re.MatchString(strippedHint) || pattern == hintText || pattern == strippedHint {
				return true
			}
		}

		return false
	}

	// Literal text - case-insensitive contains
	return containsIgnoreCase(text, pattern) ||
		containsIgnoreCase(contentDesc, pattern) ||
		containsIgnoreCase(hintText, pattern)
}

// containsIgnoreCase checks if s contains substr (case-insensitive).
func containsIgnoreCase(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}

// Position filter functions

// FilterBelow returns elements below the anchor element.
func FilterBelow(elements []*ParsedElement, anchor *ParsedElement) []*ParsedElement {
	anchorBottom := anchor.Bounds.Y + anchor.Bounds.Height
	var result []*ParsedElement

	for _, elem := range elements {
		// Element's top must be below anchor's bottom
		if elem.Bounds.Y >= anchorBottom {
			result = append(result, elem)
		}
	}

	// Sort by distance (closest first)
	sortByDistanceY(result, anchorBottom)
	return result
}

// FilterAbove returns elements above the anchor element.
func FilterAbove(elements []*ParsedElement, anchor *ParsedElement) []*ParsedElement {
	anchorTop := anchor.Bounds.Y
	var result []*ParsedElement

	for _, elem := range elements {
		// Element's bottom must be above anchor's top
		elemBottom := elem.Bounds.Y + elem.Bounds.Height
		if elemBottom <= anchorTop {
			result = append(result, elem)
		}
	}

	// Sort by distance (closest first - highest Y value)
	sortByDistanceYReverse(result, anchorTop)
	return result
}

// FilterLeftOf returns elements left of the anchor element.
func FilterLeftOf(elements []*ParsedElement, anchor *ParsedElement) []*ParsedElement {
	anchorLeft := anchor.Bounds.X
	var result []*ParsedElement

	for _, elem := range elements {
		// Element's right must be left of anchor's left
		elemRight := elem.Bounds.X + elem.Bounds.Width
		if elemRight <= anchorLeft {
			result = append(result, elem)
		}
	}

	sortByDistanceXReverse(result, anchorLeft)
	return result
}

// FilterRightOf returns elements right of the anchor element.
func FilterRightOf(elements []*ParsedElement, anchor *ParsedElement) []*ParsedElement {
	anchorRight := anchor.Bounds.X + anchor.Bounds.Width
	var result []*ParsedElement

	for _, elem := range elements {
		// Element's left must be right of anchor's right
		if elem.Bounds.X >= anchorRight {
			result = append(result, elem)
		}
	}

	sortByDistanceX(result, anchorRight)
	return result
}

// FilterChildOf returns elements that are children of anchor.
func FilterChildOf(elements []*ParsedElement, anchor *ParsedElement) []*ParsedElement {
	// Element must be fully inside anchor bounds
	var result []*ParsedElement

	for _, elem := range elements {
		if isInside(elem.Bounds, anchor.Bounds) {
			result = append(result, elem)
		}
	}

	return result
}

// FilterContainsChild returns elements that contain anchor as child.
func FilterContainsChild(elements []*ParsedElement, anchor *ParsedElement) []*ParsedElement {
	var result []*ParsedElement

	for _, elem := range elements {
		if isInside(anchor.Bounds, elem.Bounds) {
			result = append(result, elem)
		}
	}

	return result
}

// FilterInsideOf returns elements whose center point is inside anchor bounds.
// Different from ChildOf - uses visual center containment, not full bounds.
func FilterInsideOf(elements []*ParsedElement, anchor *ParsedElement) []*ParsedElement {
	var result []*ParsedElement

	for _, elem := range elements {
		if elem.Bounds.CenterInside(anchor.Bounds) {
			result = append(result, elem)
		}
	}

	return result
}

func isInside(inner, outer core.Bounds) bool {
	return inner.X >= outer.X &&
		inner.Y >= outer.Y &&
		inner.X+inner.Width <= outer.X+outer.Width &&
		inner.Y+inner.Height <= outer.Y+outer.Height
}

// Simple sorting by distance (not using sort package to keep it simple)
func sortByDistanceY(elements []*ParsedElement, refY int) {
	for i := 0; i < len(elements); i++ {
		for j := i + 1; j < len(elements); j++ {
			distI := elements[i].Bounds.Y - refY
			distJ := elements[j].Bounds.Y - refY
			if distJ < distI {
				elements[i], elements[j] = elements[j], elements[i]
			}
		}
	}
}

func sortByDistanceYReverse(elements []*ParsedElement, refY int) {
	for i := 0; i < len(elements); i++ {
		for j := i + 1; j < len(elements); j++ {
			distI := refY - (elements[i].Bounds.Y + elements[i].Bounds.Height)
			distJ := refY - (elements[j].Bounds.Y + elements[j].Bounds.Height)
			if distJ < distI {
				elements[i], elements[j] = elements[j], elements[i]
			}
		}
	}
}

func sortByDistanceX(elements []*ParsedElement, refX int) {
	for i := 0; i < len(elements); i++ {
		for j := i + 1; j < len(elements); j++ {
			distI := elements[i].Bounds.X - refX
			distJ := elements[j].Bounds.X - refX
			if distJ < distI {
				elements[i], elements[j] = elements[j], elements[i]
			}
		}
	}
}

func sortByDistanceXReverse(elements []*ParsedElement, refX int) {
	for i := 0; i < len(elements); i++ {
		for j := i + 1; j < len(elements); j++ {
			distI := refX - (elements[i].Bounds.X + elements[i].Bounds.Width)
			distJ := refX - (elements[j].Bounds.X + elements[j].Bounds.Width)
			if distJ < distI {
				elements[i], elements[j] = elements[j], elements[i]
			}
		}
	}
}

// FilterContainsDescendants returns the elements whose bounds hold a match
// for every descendant selector.
func FilterContainsDescendants(elements []*ParsedElement, allElements []*ParsedElement, descendants []*flow.Selector) []*ParsedElement {
	var result []*ParsedElement

	for _, elem := range elements {
		if containsAllDescendants(elem, allElements, descendants) {
			result = append(result, elem)
		}
	}

	return result
}

func containsAllDescendants(parent *ParsedElement, allElements []*ParsedElement, descendants []*flow.Selector) bool {
	for _, descSel := range descendants {
		found := false
		for _, elem := range allElements {
			// Check if elem is inside parent and matches selector
			if isInside(elem.Bounds, parent.Bounds) && matchesSelector(elem, *descSel) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// DeepestMatchingElement returns the deepest element, so a tap prefers the
// most specific match to its containers.
func DeepestMatchingElement(elements []*ParsedElement) *ParsedElement {
	if len(elements) == 0 {
		return nil
	}

	deepest := elements[0]
	for _, elem := range elements[1:] {
		if elem.Depth > deepest.Depth {
			deepest = elem
		}
	}
	return deepest
}

// SortClickableFirst reorders elements to prioritize clickable ones.
// Clickable elements come first, maintaining relative order within each group.
func SortClickableFirst(elements []*ParsedElement) []*ParsedElement {
	var clickable, nonClickable []*ParsedElement

	for _, elem := range elements {
		if elem.Clickable {
			clickable = append(clickable, elem)
		} else {
			nonClickable = append(nonClickable, elem)
		}
	}

	return append(clickable, nonClickable...)
}

// GetClickableElement returns the element a tap on elem lands on: elem
// when clickable, else its nearest clickable ancestor (React Native text
// sits in a clickable container), else elem.
func GetClickableElement(elem *ParsedElement) *ParsedElement {
	if elem == nil {
		return nil
	}

	// If element itself is clickable, use it
	if elem.Clickable {
		return elem
	}

	// Walk up parent chain to find clickable parent
	parent := elem.Parent
	for parent != nil {
		if parent.Clickable {
			return parent
		}
		parent = parent.Parent
	}

	// No clickable parent found - return original element
	return elem
}

// PageSource resolves selectors in a UiAutomator2 server's page source.
type PageSource struct {
	// Source fetches the page source XML.
	Source func() (string, error)
	// SkipHidden leaves elements marked displayed="false" out of the tree.
	SkipHidden bool
	// ScreenSize, when it answers, leaves out of the tree every element
	// less than 10% on screen.
	ScreenSize func() (width, height int, err error)
}

// Find resolves sel, relative or not, in one page source fetch. The info
// carries the bounds of the match's clickable parent, where a tap lands.
func (p PageSource) Find(sel flow.Selector) (*core.ElementInfo, error) {
	source, err := p.Source()
	if err != nil {
		return nil, fmt.Errorf("failed to get page source: %w", err)
	}
	elements, err := ParsePageSource(source)
	if err != nil {
		return nil, fmt.Errorf("failed to parse page source: %w", err)
	}
	selected, err := flow.Resolve(pageTree(p.keep(elements)), sel)
	if err != nil {
		return nil, err
	}
	return &core.ElementInfo{
		Text:    selected.Text,
		Bounds:  GetClickableElement(selected).Bounds,
		Enabled: selected.Enabled,
		Visible: selected.Displayed,
	}, nil
}

// keep is the elements p leaves in the tree.
func (p PageSource) keep(elements []*ParsedElement) []*ParsedElement {
	onScreen := func(*ParsedElement) bool { return true }
	if p.ScreenSize != nil {
		if width, height, err := p.ScreenSize(); err == nil {
			onScreen = func(e *ParsedElement) bool {
				return e.Bounds.VisiblePercentage(width, height) >= 0.1
			}
		}
	}
	kept := make([]*ParsedElement, 0, len(elements))
	for _, e := range elements {
		if (!p.SkipHidden || e.Displayed) && onScreen(e) {
			kept = append(kept, e)
		}
	}
	return kept
}

// pageTree is a parsed page source as flow.Resolve reads it.
type pageTree []*ParsedElement

func (t pageTree) Match(sel flow.Selector) []*ParsedElement { return FilterBySelector(t, sel) }

func (t pageTree) ContainsDescendants(candidates []*ParsedElement, descendants []*flow.Selector) []*ParsedElement {
	return FilterContainsDescendants(candidates, t, descendants)
}

// Pick prefers clickable candidates, then the deepest one when no index is set.
func (t pageTree) Pick(candidates []*ParsedElement, index string) (*ParsedElement, error) {
	return flow.SelectByIndex(SortClickableFirst(candidates), index, DeepestMatchingElement)
}

func (t pageTree) Relate(candidates []*ParsedElement, anchor *ParsedElement, r flow.Relation) []*ParsedElement {
	switch r {
	case flow.RelBelow:
		return FilterBelow(candidates, anchor)
	case flow.RelAbove:
		return FilterAbove(candidates, anchor)
	case flow.RelLeftOf:
		return FilterLeftOf(candidates, anchor)
	case flow.RelRightOf:
		return FilterRightOf(candidates, anchor)
	case flow.RelChildOf:
		return FilterChildOf(candidates, anchor)
	case flow.RelContainsChild:
		return FilterContainsChild(candidates, anchor)
	case flow.RelInsideOf:
		return FilterInsideOf(candidates, anchor)
	default:
		panic(fmt.Sprintf("uiautomator2: unknown relation %d", r))
	}
}
