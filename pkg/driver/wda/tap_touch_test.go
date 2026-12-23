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

// touchServer is a WDA whose page source never matches, so every find resolves
// by element id. Its click answers 200 without a touch, as WDA does for an
// element XCTest judges not hittable; only gestures at a point are recorded.
type touchServer struct {
	class     string
	displayed bool
	rects     []core.Bounds // successive /rect answers; the last one repeats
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
			value(`<XCUIElementTypeApplication name="App" enabled="true" visible="true" x="0" y="0" width="390" height="844"/>`)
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
