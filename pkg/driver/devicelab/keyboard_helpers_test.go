package devicelab

import (
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
)

// =============================================================================
// Keyboard helpers
// =============================================================================

func TestParseKeyboardFrame_NotShown(t *testing.T) {
	// Explicit isOnScreen=false should short-circuit to nil.
	if b := parseKeyboardFrame("blah isOnScreen=false blah"); b != nil {
		t.Errorf("expected nil for isOnScreen=false, got %+v", b)
	}
	// mViewVisibility=0x8 (GONE) should also short-circuit.
	if b := parseKeyboardFrame("blah mViewVisibility=0x8 blah"); b != nil {
		t.Errorf("expected nil for mViewVisibility=0x8, got %+v", b)
	}
	// No recognizable frame → nil.
	if b := parseKeyboardFrame("irrelevant text"); b != nil {
		t.Errorf("expected nil for unrecognized input, got %+v", b)
	}
}

func TestParseKeyboardFrame_TouchableRegion(t *testing.T) {
	// Regex is: `touchable region=SkRegion\(\((\d+),(\d+),(\d+),(\d+)\)\)`
	// Note the space between "touchable" and "region", and the lowercase r.
	out := "blah touchable region=SkRegion((0,1200,1080,2400)) blah"
	b := parseKeyboardFrame(out)
	if b == nil {
		t.Fatalf("expected bounds from touchable region")
	}
	if b.X != 0 || b.Y != 1200 || b.Width != 1080 || b.Height != 1200 {
		t.Errorf("unexpected bounds from touchableRegion: %+v", b)
	}
}

func TestBoundsFromMatches(t *testing.T) {
	// Positive
	b := boundsFromMatches([]string{"", "10", "20", "110", "220"})
	if b == nil || b.X != 10 || b.Y != 20 || b.Width != 100 || b.Height != 200 {
		t.Errorf("unexpected bounds: %+v", b)
	}

	// Zero / negative dimensions — should return nil
	if b := boundsFromMatches([]string{"", "10", "20", "10", "30"}); b != nil {
		t.Errorf("expected nil for zero-width bounds, got %+v", b)
	}
	if b := boundsFromMatches([]string{"", "10", "20", "30", "20"}); b != nil {
		t.Errorf("expected nil for zero-height bounds, got %+v", b)
	}
}

func TestTapWouldHitKeyboard(t *testing.T) {
	keyboard := core.Bounds{X: 0, Y: 1500, Width: 1080, Height: 900}
	// Element above keyboard (with margin)
	above := core.Bounds{X: 100, Y: 100, Width: 200, Height: 200}
	if tapWouldHitKeyboard(above, keyboard) {
		t.Error("element well above keyboard should not collide")
	}
	// Element overlapping keyboard
	overlap := core.Bounds{X: 100, Y: 1700, Width: 200, Height: 100}
	if !tapWouldHitKeyboard(overlap, keyboard) {
		t.Error("element overlapping keyboard should collide")
	}
}

func TestConsumeInputFlag(t *testing.T) {
	d := &Driver{lastStepWasInput: true}
	if !d.consumeInputFlag() {
		t.Error("first consume should return true")
	}
	if d.consumeInputFlag() {
		t.Error("flag should be reset after consume")
	}
}
