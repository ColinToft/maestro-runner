package wda

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// touchServer is a WDA whose element queries all match one element. Its click answers 200 without a touch, as WDA does for an
// element XCTest judges not hittable; only gestures at a point are recorded.
type touchServer struct {
	source    string // the page source's children; empty, so every find resolves by id, unless set
	class     string
	displayed bool
	rects     []core.Bounds // successive /rect answers; the last one repeats
	rotated   *core.Bounds  // the window size after a rotation; nil answers none
	focusedAt int           // touches needed before a field is focused
	rectReads int
	touches   []touch
}

type touch struct {
	path string
	x, y float64
}

func (s *touchServer) driver(t *testing.T) *Driver {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		value := func(v interface{}) { jsonResponse(w, map[string]interface{}{"value": v}) }
		switch {
		case strings.HasSuffix(path, "/source"):
			value(`<XCUIElementTypeApplication name="App" enabled="true" visible="true" x="0" y="0" width="390" height="844">` + s.source + `</XCUIElementTypeApplication>`)
		case strings.HasSuffix(path, "/element/active"):
			if len(s.touches) < s.focusedAt {
				w.WriteHeader(http.StatusNotFound)
				value(map[string]interface{}{"error": "no such element"})
				return
			}
			value(map[string]interface{}{"ELEMENT": "row"})
		case strings.HasSuffix(path, "/element"):
			value(map[string]interface{}{"ELEMENT": "row"})
		case strings.HasSuffix(path, "/displayed"):
			value(s.displayed)
		case strings.HasSuffix(path, "/name"):
			value(s.class)
		case strings.HasSuffix(path, "/rect"):
			b := s.rects[min(s.rectReads, len(s.rects)-1)]
			s.rectReads++
			value(map[string]interface{}{"x": b.X, "y": b.Y, "width": b.Width, "height": b.Height})
		case strings.HasSuffix(path, "/window/size"):
			if s.rotated == nil {
				value(nil)
				return
			}
			value(map[string]interface{}{"width": s.rotated.Width, "height": s.rotated.Height})
		case strings.HasSuffix(path, "/pressAndDragWithVelocity"):
			var body struct{ FromX, FromY float64 }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode %s: %v", path, err)
			}
			s.touches = append(s.touches, touch{"drag", body.FromX, body.FromY})
			value(nil)
		case strings.HasSuffix(path, "/wda/tap"), strings.HasSuffix(path, "/wda/doubleTap"), strings.HasSuffix(path, "/wda/touchAndHold"):
			var body struct{ X, Y float64 }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode %s: %v", path, err)
			}
			s.touches = append(s.touches, touch{path[strings.LastIndex(path, "/")+1:], body.X, body.Y})
			value(nil)
		default:
			value("")
		}
	}))
	t.Cleanup(server.Close)
	return createTestDriver(server) // 390x844
}

// TestTapPassesOnlyWithATouch pins the rule: a tap step passes only if a touch
// was sent, whatever XCTest says of the element.
func TestTapPassesOnlyWithATouch(t *testing.T) {
	sel := flow.Selector{ID: "event-row-.*", Text: "swim"}
	base := flow.BaseStep{TimeoutMs: 1000}
	row := core.Bounds{X: 0, Y: 227, Width: 369, Height: 47}
	tap := func(d *Driver) *core.CommandResult { return d.tapOn(&flow.TapOnStep{BaseStep: base, Selector: sel}) }
	point := func(at string) func(*Driver) *core.CommandResult {
		return func(d *Driver) *core.CommandResult {
			return d.tapOn(&flow.TapOnStep{BaseStep: base, Selector: sel, Point: at})
		}
	}
	swipe := func(d *Driver) *core.CommandResult {
		return d.swipe(&flow.SwipeStep{BaseStep: base, Selector: &sel, Direction: "left"})
	}
	rotateAndTap := func(d *Driver) *core.CommandResult {
		if result := d.setOrientation(&flow.SetOrientationStep{Orientation: "landscape"}); !result.Success {
			return result
		}
		return tap(d)
	}

	tests := []struct {
		name   string
		server touchServer
		run    func(*Driver) *core.CommandResult
		want   []touch // empty: the step must fail
	}{
		{"not displayed", touchServer{rects: []core.Bounds{row}}, tap, []touch{{"tap", 184.5, 250.5}}},
		{"displayed", touchServer{displayed: true, rects: []core.Bounds{row}}, tap, []touch{{"tap", 184.5, 250.5}}},
		{"one point above the bottom edge", touchServer{displayed: true, rects: []core.Bounds{{X: 186, Y: 843, Width: 154, Height: 35}}}, tap, []touch{{"tap", 263, 843.5}}},
		{"wholly below the screen", touchServer{displayed: true, rects: []core.Bounds{{X: 0, Y: 844, Width: 100, Height: 40}}}, tap, nil},
		{"no size", touchServer{displayed: true, rects: []core.Bounds{{}}}, tap, nil},
		{"still moving when found", touchServer{displayed: true, rects: []core.Bounds{{X: 0, Y: 600, Width: 100, Height: 40}, {X: 0, Y: 500, Width: 100, Height: 40}, {X: 0, Y: 400, Width: 100, Height: 40}}}, tap, []touch{{"tap", 50, 420}}},
		{"field focused by the first touch", touchServer{class: "XCUIElementTypeTextField", displayed: true, focusedAt: 1, rects: []core.Bounds{row}}, tap, []touch{{"tap", 184.5, 250.5}}},
		{"field not focused by the first touch", touchServer{class: "XCUIElementTypeSecureTextField", displayed: true, focusedAt: 2, rects: []core.Bounds{row}}, tap, []touch{{"tap", 184.5, 250.5}, {"tap", 184.5, 250.5}}},
		{"no size, but the page source has it", touchServer{displayed: true, rects: []core.Bounds{{X: 10, Y: 10}}, source: `<XCUIElementTypeButton name="event-row-1" label="swim" enabled="true" x="100" y="200" width="50" height="40"/>`}, tap, []touch{{"tap", 125, 220}}},
		{"point on the element and the screen", touchServer{displayed: true, rects: []core.Bounds{row}}, point("50%,50%"), []touch{{"tap", 184, 250}}},
		{"point on the element's part below the screen", touchServer{displayed: true, rects: []core.Bounds{{X: 0, Y: 800, Width: 100, Height: 100}}}, point("50%,90%"), nil},
		{"point on the element's part left of the screen", touchServer{displayed: true, rects: []core.Bounds{{X: -50, Y: 100, Width: 100, Height: 100}}}, point("10%,50%"), nil},
		{"swipe from a row cut by the bottom edge", touchServer{displayed: true, rects: []core.Bounds{{X: 0, Y: 840, Width: 100, Height: 40}}}, swipe, []touch{{"drag", 50, 842}}},
		{"swipe from below the screen", touchServer{displayed: true, rects: []core.Bounds{{X: 0, Y: 844, Width: 100, Height: 40}}}, swipe, nil},
		{"swipe to an element below the screen", touchServer{displayed: true, rects: []core.Bounds{{X: 0, Y: 844, Width: 100, Height: 40}}}, func(d *Driver) *core.CommandResult {
			return d.swipe(&flow.SwipeStep{BaseStep: base, Selector: &sel, To: &sel})
		}, nil},
		{"right of the portrait screen, after a rotation", touchServer{displayed: true, rotated: &core.Bounds{Width: 844, Height: 390}, rects: []core.Bounds{{X: 600, Y: 100, Width: 100, Height: 40}}}, rotateAndTap, []touch{{"tap", 650, 120}}},
		{"rotation whose screen size cannot be read", touchServer{displayed: true, rects: []core.Bounds{row}}, rotateAndTap, nil},
		{"press", touchServer{rects: []core.Bounds{row}}, func(d *Driver) *core.CommandResult {
			return d.tapOn(&flow.TapOnStep{BaseStep: base, Selector: sel, LongPress: true})
		}, []touch{{"touchAndHold", 184.5, 250.5}}},
		{"double tap off screen", touchServer{displayed: true, rects: []core.Bounds{{X: 0, Y: 844, Width: 100, Height: 40}}}, func(d *Driver) *core.CommandResult {
			return d.doubleTapOn(&flow.DoubleTapOnStep{BaseStep: base, Selector: sel})
		}, nil},
		{"long press off screen", touchServer{displayed: true, rects: []core.Bounds{{X: 0, Y: 844, Width: 100, Height: 40}}}, func(d *Driver) *core.CommandResult {
			return d.longPressOn(&flow.LongPressOnStep{BaseStep: base, Selector: sel})
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := tt.server
			result := tt.run(s.driver(t))
			if result.Success != (len(tt.want) > 0) {
				t.Errorf("Success = %v (%v) with touches %v", result.Success, result.Error, s.touches)
			}
			if len(s.touches) != len(tt.want) {
				t.Fatalf("touches = %v, want %v", s.touches, tt.want)
			}
			for i := range tt.want {
				if s.touches[i] != tt.want[i] {
					t.Errorf("touch %d = %v, want %v", i, s.touches[i], tt.want[i])
				}
			}
		})
	}
}
