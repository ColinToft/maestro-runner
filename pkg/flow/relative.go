package flow

import (
	"errors"
	"fmt"
	"strconv"
)

// ErrNoMatch is the one error a find wraps when no element matches; any other find error says nothing of absence.
var ErrNoMatch = errors.New("no element matches")

// Relation is how a relative selector's anchor places the candidates.
type Relation int

const (
	RelBelow Relation = iota
	RelAbove
	RelLeftOf
	RelRightOf
	RelChildOf
	RelContainsChild
	RelInsideOf
)

// RelativeAnchor is one relative selector and the relation it imposes.
type RelativeAnchor struct {
	Sel      *Selector
	Relation Relation
}

// RelativeAnchors returns every anchor sel sets, in field order; each one narrows the candidates.
func RelativeAnchors(sel Selector) []RelativeAnchor {
	var anchors []RelativeAnchor
	for _, a := range []RelativeAnchor{
		{sel.Below, RelBelow}, {sel.Above, RelAbove}, {sel.LeftOf, RelLeftOf}, {sel.RightOf, RelRightOf},
		{sel.ChildOf, RelChildOf}, {sel.ContainsChild, RelContainsChild}, {sel.InsideOf, RelInsideOf},
	} {
		if a.Sel != nil {
			anchors = append(anchors, a)
		}
	}
	return anchors
}

// ElementTree is a driver's parsed page source, as Resolve reads it.
type ElementTree[E any] interface {
	// Match returns every element sel's own fields match; sel sets no relative selector and no index.
	Match(sel Selector) []E
	// Relate returns the candidates that stand in r to anchor.
	Relate(candidates []E, anchor E, r Relation) []E
	// ContainsDescendants returns the candidates that hold a match for every descendant selector.
	ContainsDescendants(candidates []E, descendants []*Selector) []E
	// Pick ranks the candidates as the driver prefers and picks one by index (see SelectByIndex).
	Pick(candidates []E, index string) (E, error)
}

// Resolve returns the element sel picks in t: its own fields choose the
// candidates, each anchor narrows them, and Pick applies its index. Anchors are
// read by their own element, never a driver's tap target for it.
func Resolve[E any](t ElementTree[E], sel Selector) (E, error) {
	var zero E
	own := sel
	own.Below, own.Above, own.LeftOf, own.RightOf = nil, nil, nil, nil
	own.ChildOf, own.ContainsChild, own.InsideOf, own.ContainsDescendants = nil, nil, nil, nil
	own.Index = ""
	candidates := t.Match(own)
	for _, a := range RelativeAnchors(sel) {
		anchors, err := anchorElements(t, *a.Sel)
		if err != nil {
			return zero, fmt.Errorf("anchor %s: %w", a.Sel.Describe(), err)
		}
		if len(anchors) == 0 {
			return zero, fmt.Errorf("anchor %s: %w", a.Sel.Describe(), ErrNoMatch)
		}
		var matching []E
		for _, anchor := range anchors {
			if filtered := t.Relate(candidates, anchor, a.Relation); len(filtered) > 0 {
				matching = filtered
				break
			}
		}
		candidates = matching
	}
	if len(sel.ContainsDescendants) > 0 {
		candidates = t.ContainsDescendants(candidates, sel.ContainsDescendants)
	}
	if len(candidates) == 0 {
		return zero, ErrNoMatch
	}
	return t.Pick(candidates, sel.Index)
}

// anchorElements returns the elements an anchor may be: the one it resolves to
// when it is relative or indexed, else every element it matches.
func anchorElements[E any](t ElementTree[E], anchor Selector) ([]E, error) {
	if !anchor.HasRelativeSelector() && anchor.Index == "" {
		return t.Match(anchor), nil
	}
	e, err := Resolve(t, anchor)
	if err != nil {
		return nil, err
	}
	return []E{e}, nil
}

// SelectByIndex picks candidates[index], counting from the end when index is
// negative, or unindexed(candidates) when index is empty; no candidates or an
// index outside them is ErrNoMatch, an index that is no integer another error.
func SelectByIndex[E any](candidates []E, index string, unindexed func([]E) E) (E, error) {
	var zero E
	if index == "" {
		if len(candidates) == 0 {
			return zero, ErrNoMatch
		}
		return unindexed(candidates), nil
	}
	i, err := ParseIndex(index)
	if err != nil {
		return zero, err
	}
	pos := i
	if pos < 0 {
		pos += len(candidates)
	}
	if pos < 0 || pos >= len(candidates) {
		return zero, fmt.Errorf("index %d with %d matches: %w", i, len(candidates), ErrNoMatch)
	}
	return candidates[pos], nil
}

// ParseIndex reads a selector's index, which must be an integer.
func ParseIndex(index string) (int, error) {
	i, err := strconv.Atoi(index)
	if err != nil {
		return 0, fmt.Errorf("index %q is not an integer", index)
	}
	return i, nil
}

// CheckIndexes returns the first error ParseIndex finds in sels or a selector nested in them.
func CheckIndexes(sels ...*Selector) error {
	var first error
	for _, sel := range sels {
		walkSelectors(sel, func(s *Selector) {
			if s.Index == "" || first != nil {
				return
			}
			if _, err := ParseIndex(s.Index); err != nil {
				first = fmt.Errorf("selector %s: %w", s.Describe(), err)
			}
		})
	}
	return first
}

// walkSelectors calls visit on sel and every relative selector nested in it; a nil sel visits nothing.
func walkSelectors(sel *Selector, visit func(*Selector)) {
	if sel == nil {
		return
	}
	visit(sel)
	for _, r := range []*Selector{sel.ChildOf, sel.Below, sel.Above, sel.LeftOf, sel.RightOf, sel.ContainsChild, sel.InsideOf} {
		walkSelectors(r, visit)
	}
	for _, r := range sel.ContainsDescendants {
		walkSelectors(r, visit)
	}
}
