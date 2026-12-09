// Package flow handles parsing and representation of Maestro YAML flow files.
package flow

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Selector represents element selection criteria.
// This mirrors Maestro's YamlElementSelector exactly.
// Pure data structure - executor decides how to use it.
type Selector struct {
	// Primary selectors
	Text string `yaml:"text"` // Text to match
	ID   string `yaml:"id"`   // Resource ID or accessibility ID

	// Size matching
	Width     int `yaml:"width"`
	Height    int `yaml:"height"`
	Tolerance int `yaml:"tolerance"`

	// State filters
	Enabled  *bool `yaml:"enabled"`
	Selected *bool `yaml:"selected"`
	Checked  *bool `yaml:"checked"`
	Focused  *bool `yaml:"focused"`

	// Index for multiple matches (string for variable support)
	Index string `yaml:"index"`

	// Traits (comma-separated string, e.g., "button,heading")
	Traits string `yaml:"traits"`

	// CSS selector for web views
	CSS string `yaml:"css"`

	// Web-specific selectors
	Placeholder  string `yaml:"placeholder"`  // Match by HTML placeholder attribute
	Role         string `yaml:"role"`         // Match by ARIA role (button, link, tab, etc.)
	TextContains string `yaml:"textContains"` // Partial text match (contains)
	Href         string `yaml:"href"`         // Match links by href attribute
	Alt          string `yaml:"alt"`          // Match by alt attribute (images)
	Title        string `yaml:"title"`        // Match by title attribute (tooltips)
	Name         string `yaml:"name"`         // Match by form field name attribute
	TestID       string `yaml:"testId"`       // Match by data-testid attribute
	TextRegex    string `yaml:"textRegex"`    // Match text by regex pattern
	Nth          int    `yaml:"nth"`          // Pick Nth match (0-based) when multiple elements match

	// Relative selectors
	ChildOf             *Selector   `yaml:"childOf"`
	Below               *Selector   `yaml:"below"`
	Above               *Selector   `yaml:"above"`
	LeftOf              *Selector   `yaml:"leftOf"`
	RightOf             *Selector   `yaml:"rightOf"`
	ContainsChild       *Selector   `yaml:"containsChild"`
	ContainsDescendants []*Selector `yaml:"containsDescendants"`
	InsideOf            *Selector   `yaml:"insideOf"` // Visual containment (center point inside anchor bounds)

	// Inline step properties (parsed with selector for YAML convenience)
	Optional              *bool  `yaml:"optional"`
	RetryTapIfNoChange    *bool  `yaml:"retryTapIfNoChange"`
	WaitUntilVisible      *bool  `yaml:"waitUntilVisible"`
	Point                 string `yaml:"point"`                 // Tap point "x%, y%"
	Start                 string `yaml:"start"`                 // Swipe start "x%, y%"
	End                   string `yaml:"end"`                   // Swipe end "x%, y%"
	Repeat                int    `yaml:"repeat"`                // Tap repeat count
	Delay                 int    `yaml:"delay"`                 // Delay between repeats (ms)
	WaitToSettleTimeoutMs int    `yaml:"waitToSettleTimeoutMs"` // Wait for UI settle (ms)
	Timeout               int    `yaml:"timeout"`               // Timeout in ms for element finding
	Label                 string `yaml:"label"`                 // Step label
}

// selectorRaw is used for YAML parsing to capture the "element" field.
type selectorRaw struct {
	Text                  string      `yaml:"text"`
	Element               string      `yaml:"element"` // Shorthand for text (used in scrollUntilVisible, etc.)
	ID                    string      `yaml:"id"`
	Width                 int         `yaml:"width"`
	Height                int         `yaml:"height"`
	Tolerance             int         `yaml:"tolerance"`
	Enabled               *bool       `yaml:"enabled"`
	Selected              *bool       `yaml:"selected"`
	Checked               *bool       `yaml:"checked"`
	Focused               *bool       `yaml:"focused"`
	Index                 string      `yaml:"index"`
	Traits                string      `yaml:"traits"`
	CSS                   string      `yaml:"css"`
	Placeholder           string      `yaml:"placeholder"`
	Role                  string      `yaml:"role"`
	TextContains          string      `yaml:"textContains"`
	Href                  string      `yaml:"href"`
	Alt                   string      `yaml:"alt"`
	Title                 string      `yaml:"title"`
	Name                  string      `yaml:"name"`
	TestID                string      `yaml:"testId"`
	TextRegex             string      `yaml:"textRegex"`
	Nth                   int         `yaml:"nth"`
	ChildOf               *Selector   `yaml:"childOf"`
	Below                 *Selector   `yaml:"below"`
	Above                 *Selector   `yaml:"above"`
	LeftOf                *Selector   `yaml:"leftOf"`
	RightOf               *Selector   `yaml:"rightOf"`
	ContainsChild         *Selector   `yaml:"containsChild"`
	ContainsDescendants   []*Selector `yaml:"containsDescendants"`
	InsideOf              *Selector   `yaml:"insideOf"`
	Optional              *bool       `yaml:"optional"`
	RetryTapIfNoChange    *bool       `yaml:"retryTapIfNoChange"`
	WaitUntilVisible      *bool       `yaml:"waitUntilVisible"`
	Point                 string      `yaml:"point"`
	Start                 string      `yaml:"start"`
	End                   string      `yaml:"end"`
	Repeat                int         `yaml:"repeat"`
	Delay                 int         `yaml:"delay"`
	WaitToSettleTimeoutMs int         `yaml:"waitToSettleTimeoutMs"`
	Timeout               int         `yaml:"timeout"`
	Label                 string      `yaml:"label"`
}

// UnmarshalYAML allows Selector to be unmarshaled from string or struct.
func (s *Selector) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		s.Text = node.Value
		return nil
	}

	var raw selectorRaw
	if err := node.Decode(&raw); err != nil {
		return err
	}

	// Copy fields
	s.Text = raw.Text
	s.ID = raw.ID
	s.Width = raw.Width
	s.Height = raw.Height
	s.Tolerance = raw.Tolerance
	s.Enabled = raw.Enabled
	s.Selected = raw.Selected
	s.Checked = raw.Checked
	s.Focused = raw.Focused
	s.Index = raw.Index
	s.Traits = raw.Traits
	s.CSS = raw.CSS
	s.Placeholder = raw.Placeholder
	s.Role = raw.Role
	s.TextContains = raw.TextContains
	s.Href = raw.Href
	s.Alt = raw.Alt
	s.Title = raw.Title
	s.Name = raw.Name
	s.TestID = raw.TestID
	s.TextRegex = raw.TextRegex
	s.Nth = raw.Nth
	s.ChildOf = raw.ChildOf
	s.Below = raw.Below
	s.Above = raw.Above
	s.LeftOf = raw.LeftOf
	s.RightOf = raw.RightOf
	s.ContainsChild = raw.ContainsChild
	s.ContainsDescendants = raw.ContainsDescendants
	s.InsideOf = raw.InsideOf
	s.Optional = raw.Optional
	s.RetryTapIfNoChange = raw.RetryTapIfNoChange
	s.WaitUntilVisible = raw.WaitUntilVisible
	s.Point = raw.Point
	s.Start = raw.Start
	s.End = raw.End
	s.Repeat = raw.Repeat
	s.Delay = raw.Delay
	s.WaitToSettleTimeoutMs = raw.WaitToSettleTimeoutMs
	s.Timeout = raw.Timeout
	s.Label = raw.Label

	// "element" is a shorthand for "text" (used in scrollUntilVisible, etc.)
	if raw.Element != "" && s.Text == "" {
		s.Text = raw.Element
	}

	return nil
}

// IsEmpty returns true if no selector properties are set.
func (s *Selector) IsEmpty() bool {
	return s.Text == "" &&
		s.ID == "" &&
		s.CSS == "" &&
		s.Placeholder == "" &&
		s.Role == "" &&
		s.TextContains == "" &&
		s.Href == "" &&
		s.Alt == "" &&
		s.Title == "" &&
		s.Name == "" &&
		s.TestID == "" &&
		s.TextRegex == "" &&
		s.Width == 0 &&
		s.Height == 0 &&
		s.ChildOf == nil &&
		s.Below == nil &&
		s.Above == nil &&
		s.LeftOf == nil &&
		s.RightOf == nil &&
		s.ContainsChild == nil &&
		len(s.ContainsDescendants) == 0 &&
		s.InsideOf == nil
}

// HasRelativeSelector returns true if any relative selector is set.
func (s *Selector) HasRelativeSelector() bool {
	return s.ChildOf != nil ||
		s.Below != nil ||
		s.Above != nil ||
		s.LeftOf != nil ||
		s.RightOf != nil ||
		s.ContainsChild != nil ||
		len(s.ContainsDescendants) > 0 ||
		s.InsideOf != nil
}

// HasNonZeroIndex returns true if the selector has an index that is not zero.
// Used to route element finding through page source (which returns all matches)
// instead of native APIs (which return a single match).
func (s *Selector) HasNonZeroIndex() bool {
	if s.Index == "" {
		return false
	}
	idx, err := strconv.Atoi(s.Index)
	return err == nil && idx != 0
}

// IndexMayBeNonZero reports whether the index as written may be non-zero once expanded: anything but empty or a literal zero.
func (s *Selector) IndexMayBeNonZero() bool {
	idx, err := strconv.Atoi(s.Index)
	return s.Index != "" && (err != nil || idx != 0)
}

// EffectiveNth returns the integer index to use when picking among multiple
// matches, unifying the mobile-style `index` (string) and web-style `nth`
// (int) selectors. When both are set, `nth` wins (it's already typed and was
// the original web spelling). Negative or unparseable values are treated as 0.
//
// This lets the web driver accept the same `index: N` syntax that flows on
// Android/iOS use, instead of forcing users to remember a separate `nth` field
// per platform.
func (s *Selector) EffectiveNth() int {
	if s.Nth > 0 {
		return s.Nth
	}
	if s.Index == "" {
		return 0
	}
	idx, err := strconv.Atoi(strings.TrimSpace(s.Index))
	if err != nil || idx < 0 {
		return 0
	}
	return idx
}

// Describe returns a human-readable description.
func (s *Selector) Describe() string {
	switch {
	case s.Text != "":
		return s.Text
	case s.ID != "":
		return "#" + s.ID
	case s.CSS != "":
		return "css:" + s.CSS
	case s.TestID != "":
		return "testId:" + s.TestID
	case s.Role != "":
		return "role:" + s.Role
	case s.Placeholder != "":
		return "placeholder:" + s.Placeholder
	case s.Href != "":
		return "href:" + s.Href
	case s.Alt != "":
		return "alt:" + s.Alt
	case s.Title != "":
		return "title:" + s.Title
	case s.Name != "":
		return "name:" + s.Name
	case s.TextContains != "":
		return "textContains:" + s.TextContains
	case s.TextRegex != "":
		return "textRegex:" + s.TextRegex
	default:
		return ""
	}
}

// DescribeQuoted returns a quoted description like text="value" or id="value".
func (s *Selector) DescribeQuoted() string {
	switch {
	case s.Text != "":
		return "text=\"" + s.Text + "\""
	case s.ID != "":
		return "id=\"" + s.ID + "\""
	case s.CSS != "":
		return "css=\"" + s.CSS + "\""
	case s.TestID != "":
		return "testId=\"" + s.TestID + "\""
	case s.Role != "":
		return "role=\"" + s.Role + "\""
	case s.Placeholder != "":
		return "placeholder=\"" + s.Placeholder + "\""
	case s.Href != "":
		return "href=\"" + s.Href + "\""
	case s.Alt != "":
		return "alt=\"" + s.Alt + "\""
	case s.Title != "":
		return "title=\"" + s.Title + "\""
	case s.Name != "":
		return "name=\"" + s.Name + "\""
	case s.TextContains != "":
		return "textContains=\"" + s.TextContains + "\""
	case s.TextRegex != "":
		return "textRegex=\"" + s.TextRegex + "\""
	default:
		return ""
	}
}

// selectorFieldNames maps each selector field to its YAML tag name.
// Only includes fields that are actual element-matching criteria (not inline step properties).
type selectorField struct {
	Name  string
	IsSet func(s *Selector) bool
}

var selectorFields = []selectorField{
	{"text", func(s *Selector) bool { return s.Text != "" }},
	{"id", func(s *Selector) bool { return s.ID != "" }},
	{"css", func(s *Selector) bool { return s.CSS != "" }},
	{"width", func(s *Selector) bool { return s.Width != 0 }},
	{"height", func(s *Selector) bool { return s.Height != 0 }},
	{"tolerance", func(s *Selector) bool { return s.Tolerance != 0 }},
	{"enabled", func(s *Selector) bool { return s.Enabled != nil }},
	{"selected", func(s *Selector) bool { return s.Selected != nil }},
	{"checked", func(s *Selector) bool { return s.Checked != nil }},
	{"focused", func(s *Selector) bool { return s.Focused != nil }},
	{"index", func(s *Selector) bool { return s.Index != "" }},
	{"traits", func(s *Selector) bool { return s.Traits != "" }},
	{"placeholder", func(s *Selector) bool { return s.Placeholder != "" }},
	{"role", func(s *Selector) bool { return s.Role != "" }},
	{"textContains", func(s *Selector) bool { return s.TextContains != "" }},
	{"href", func(s *Selector) bool { return s.Href != "" }},
	{"alt", func(s *Selector) bool { return s.Alt != "" }},
	{"title", func(s *Selector) bool { return s.Title != "" }},
	{"name", func(s *Selector) bool { return s.Name != "" }},
	{"testId", func(s *Selector) bool { return s.TestID != "" }},
	{"textRegex", func(s *Selector) bool { return s.TextRegex != "" }},
	{"nth", func(s *Selector) bool { return s.Nth != 0 }},
	{"childOf", func(s *Selector) bool { return s.ChildOf != nil }},
	{"below", func(s *Selector) bool { return s.Below != nil }},
	{"above", func(s *Selector) bool { return s.Above != nil }},
	{"leftOf", func(s *Selector) bool { return s.LeftOf != nil }},
	{"rightOf", func(s *Selector) bool { return s.RightOf != nil }},
	{"containsChild", func(s *Selector) bool { return s.ContainsChild != nil }},
	{"containsDescendants", func(s *Selector) bool { return len(s.ContainsDescendants) > 0 }},
	{"insideOf", func(s *Selector) bool { return s.InsideOf != nil }},
}

// SelectorFieldSet is the set of the named selector fields (YAML names), the
// form in which a driver declares the fields it reads; it panics on a name that
// is no selector field.
func SelectorFieldSet(names ...string) map[string]bool {
	known := make(map[string]bool, len(selectorFields))
	for _, f := range selectorFields {
		known[f.Name] = true
	}
	set := make(map[string]bool, len(names))
	for _, n := range names {
		if !known[n] {
			panic(fmt.Sprintf("flow: %q is not a selector field", n))
		}
		set[n] = true
	}
	return set
}

// SetFields returns the fields sel itself sets, in field order; nested relative selectors are not entered.
func SetFields(sel Selector) []string {
	var set []string
	for _, f := range selectorFields {
		if f.IsSet(&sel) {
			set = append(set, f.Name)
		}
	}
	return set
}

// FieldsOutside returns the fields sel itself sets that are not in readable.
func FieldsOutside(sel Selector, readable map[string]bool) []string {
	var outside []string
	for _, name := range SetFields(sel) {
		if !readable[name] {
			outside = append(outside, name)
		}
	}
	return outside
}

// relativeAnchorFields are the anchors the native relative resolvers pick one of, in their order.
var relativeAnchorFields = []string{"below", "above", "leftOf", "rightOf", "childOf", "containsChild", "insideOf"}

// RelativeResolverIgnores returns the fields of a relative sel that the native
// page-source resolvers ignore: every anchor but the one they pick, and the
// states when no text, id or size picks the candidates.
func RelativeResolverIgnores(sel Selector) []string {
	if !sel.HasRelativeSelector() {
		return nil
	}
	anchor := FirstSet(sel, relativeAnchorFields)
	statesRead := sel.Text != "" || sel.ID != "" || sel.Width > 0 || sel.Height > 0
	var ignored []string
	for _, name := range SetFields(sel) {
		isState := name == "enabled" || name == "selected" || name == "checked" || name == "focused"
		if (slices.Contains(relativeAnchorFields, name) && name != anchor) || (isState && !statesRead) {
			ignored = append(ignored, name)
		}
	}
	return ignored
}

// FirstSet returns the first field in order that sel sets, or "" if it sets none of them.
func FirstSet(sel Selector, order []string) string {
	set := SetFields(sel)
	for _, name := range order {
		if slices.Contains(set, name) {
			return name
		}
	}
	return ""
}

// CheckUnsupportedFields returns the fields that unreadable reports for sel
// and for each relative selector nested in it, each once. Nil if none.
func CheckUnsupportedFields(sel *Selector, unreadable func(Selector) []string) []string {
	var unsupported []string
	seen := map[string]bool{}
	var walk func(*Selector)
	walk = func(s *Selector) {
		if s == nil {
			return
		}
		for _, name := range unreadable(*s) {
			if !seen[name] {
				seen[name] = true
				unsupported = append(unsupported, name)
			}
		}
		for _, r := range []*Selector{s.ChildOf, s.Below, s.Above, s.LeftOf, s.RightOf, s.ContainsChild, s.InsideOf} {
			walk(r)
		}
		for _, r := range s.ContainsDescendants {
			walk(r)
		}
	}
	walk(sel)
	return unsupported
}

// UnsupportedFieldsError is the one refusal for a step whose selectors set a
// field that unreadable reports: such a step would otherwise run with that field
// ignored and check less than it states. A condition that ruledOut excludes
// (its platform: names another platform) never reads its selectors, so they
// are not refused. Nil when the step may run.
func UnsupportedFieldsError(step Step, unreadable func(Selector) []string, ruledOut func(Condition) bool) error {
	sels := ExtractSelectors(step)
	for _, c := range StepConditions(step) {
		if !ruledOut(*c) {
			sels = append(sels, c.Visible, c.NotVisible)
		}
	}
	for _, sel := range sels {
		if fields := CheckUnsupportedFields(sel, unreadable); len(fields) > 0 {
			return fmt.Errorf("selector %s uses %s, which this driver cannot read", sel.Describe(), strings.Join(fields, ", "))
		}
	}
	return nil
}

// StepConditions returns the conditions a step carries.
func StepConditions(step Step) []*Condition {
	switch s := step.(type) {
	case *AssertConditionStep:
		return []*Condition{&s.Condition}
	case *RunFlowStep:
		if s.When != nil {
			return []*Condition{s.When}
		}
	case *RepeatStep:
		return []*Condition{&s.While}
	}
	return nil
}

// CopyStep returns a shallow copy of step, which must be a pointer to a struct.
func CopyStep(step Step) Step {
	v := reflect.ValueOf(step).Elem()
	c := reflect.New(v.Type())
	c.Elem().Set(v)
	return c.Interface().(Step)
}

// ReplaceSelectors sets each selector step itself carries to f of it, the one
// list of a step's own selectors; a condition's selectors are StepConditions'.
func ReplaceSelectors(step Step, f func(*Selector) *Selector) {
	ptr := func(p **Selector) {
		if *p != nil {
			*p = f(*p)
		}
	}
	val := func(v *Selector) { *v = *f(v) }
	switch s := step.(type) {
	case *TapOnStep:
		val(&s.Selector)
	case *DoubleTapOnStep:
		val(&s.Selector)
	case *LongPressOnStep:
		val(&s.Selector)
	case *SwipeStep:
		// From is not listed: the parser folds it into Selector.
		ptr(&s.Selector)
		ptr(&s.To)
	case *ScrollUntilVisibleStep:
		val(&s.Element)
	case *InputTextStep:
		val(&s.Selector)
	case *CopyTextFromStep:
		val(&s.Selector)
	case *AssertVisibleStep:
		val(&s.Selector)
	case *AssertNotVisibleStep:
		val(&s.Selector)
	case *WaitUntilStep:
		ptr(&s.Visible)
		ptr(&s.NotVisible)
	case *UploadFileStep:
		val(&s.Selector)
	case *TakeScreenshotStep:
		ptr(&s.CropOn)
	}
}

// ExtractSelectors returns the selectors step itself carries, those
// ReplaceSelectors lists. Relative selectors nested inside them are left to the
// reader. Returns nil for steps without selectors.
func ExtractSelectors(step Step) []*Selector {
	var selectors []*Selector
	ReplaceSelectors(step, func(s *Selector) *Selector {
		selectors = append(selectors, s)
		return s
	})
	return selectors
}
