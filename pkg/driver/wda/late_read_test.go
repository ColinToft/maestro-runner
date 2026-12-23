package wda

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/executor"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// stuckServer is a WDA one of whose page sources takes stuck to answer. Like WDA
// it serves one request at a time, so what follows waits behind that read, even
// once the client has given up on it. Its element queries never match.
type stuckServer struct {
	present bool
	stuck   time.Duration
	stuckAt int    // which page source is stuck; 0 is the first
	refusal string // the element queries' W3C error; empty is "no such element"

	mu      sync.Mutex
	sources int
	drags   int
}

func (s *stuckServer) driver(t *testing.T, requestTimeout time.Duration) *Driver {
	t.Helper()
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/source"):
			s.sources++
			if s.sources == max(s.stuckAt, 1) {
				select {
				case <-time.After(s.stuck):
				case <-done:
				}
			}
			target := ""
			if s.present {
				target = `<XCUIElementTypeButton name="target" label="target" enabled="true" x="10" y="100" width="100" height="40"/>`
			}
			jsonResponse(w, map[string]interface{}{"value": `<XCUIElementTypeApplication name="App" enabled="true" x="0" y="0" width="390" height="844">` + target + `</XCUIElementTypeApplication>`})
		case strings.HasSuffix(r.URL.Path, "/element"):
			code := s.refusal
			if code == "" {
				code = "no such element"
			}
			w.WriteHeader(http.StatusNotFound)
			jsonResponse(w, map[string]interface{}{"value": map[string]interface{}{"error": code, "message": code}})
		default:
			if strings.Contains(strings.ToLower(r.URL.Path), "drag") {
				s.drags++
			}
			jsonResponse(w, map[string]interface{}{"value": nil})
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(done) })
	d := createTestDriver(server)
	d.client.httpClient = &http.Client{Timeout: requestTimeout}
	return d
}

// TestWaitFailsOnlyOnACompletedRead pins the rule for every wait: when the read
// in flight outlasts both the step's timeout and the request's, the next read
// decides, and a wait with no completed read fails at the cap and says so.
func TestWaitFailsOnlyOnACompletedRead(t *testing.T) {
	capLateReads(t, 700*time.Millisecond)

	base := flow.BaseStep{TimeoutMs: 200}
	sel := flow.Selector{ID: "target"}
	waits := []struct {
		name   string
		budget time.Duration // the timeout of the wait's first find
		gone   bool          // waits for absence
		run    func(*Driver) *core.CommandResult
	}{
		{"extendedWaitUntil visible", 200 * time.Millisecond, false, func(d *Driver) *core.CommandResult {
			return d.waitUntil(&flow.WaitUntilStep{BaseStep: base, Visible: &sel})
		}},
		{"extendedWaitUntil notVisible", 200 * time.Millisecond, true, func(d *Driver) *core.CommandResult {
			return d.waitUntil(&flow.WaitUntilStep{BaseStep: base, NotVisible: &sel})
		}},
		{"assertVisible", 200 * time.Millisecond, false, func(d *Driver) *core.CommandResult {
			return d.assertVisible(&flow.AssertVisibleStep{BaseStep: base, Selector: sel})
		}},
		{"assertNotVisible", 200 * time.Millisecond, true, func(d *Driver) *core.CommandResult {
			return d.assertNotVisible(&flow.AssertNotVisibleStep{BaseStep: base, Selector: sel})
		}},
		{"tapOn text", 200 * time.Millisecond, false, func(d *Driver) *core.CommandResult {
			return d.tapOn(&flow.TapOnStep{BaseStep: base, Selector: flow.Selector{Text: "target"}})
		}},
		{"scrollUntilVisible", 2 * time.Second, false, func(d *Driver) *core.CommandResult {
			return d.scrollUntilVisible(&flow.ScrollUntilVisibleStep{BaseStep: base, Element: sel, MaxScrolls: 1})
		}},
	}
	for _, wait := range waits {
		requestTimeout := wait.budget + 100*time.Millisecond
		for _, read := range []struct {
			name    string
			present bool
			stuck   time.Duration
		}{
			{"then shows the element", true, requestTimeout + 150*time.Millisecond},
			{"then shows it absent", false, requestTimeout + 150*time.Millisecond},
			{"never answers", true, time.Hour},
		} {
			t.Run(wait.name+"/"+read.name, func(t *testing.T) {
				s := &stuckServer{present: read.present, stuck: read.stuck}
				d := s.driver(t, requestTimeout)
				start := time.Now()
				result := wait.run(d)
				took := time.Since(start)

				never := read.stuck == time.Hour
				if want := !never && read.present != wait.gone; result.Success != want {
					t.Errorf("Success = %v, want %v (%s: %v)", result.Success, want, result.Message, result.Error)
				}
				if got := errors.Is(result.Error, core.ErrNoRead) && strings.Contains(result.Message, "No read completed"); got != never {
					t.Errorf("says no read completed = %v, want %v (%s: %v)", got, never, result.Message, result.Error)
				}
				if limit := wait.budget + lateReadCap + 500*time.Millisecond; never && took > limit {
					t.Errorf("took %v, want at most %v", took, limit)
				}
				if s.mu.TryLock() { // held for as long as a read is stuck
					if read.present && s.drags > 0 {
						t.Errorf("scrolled %d times past an element on screen", s.drags)
					}
					s.mu.Unlock()
				}
			})
		}
	}
}

// capLateReads shortens lateReadCap for a test.
func capLateReads(t *testing.T, to time.Duration) {
	old := lateReadCap
	lateReadCap = to
	t.Cleanup(func() { lateReadCap = old })
}

// TestAConditionTakesALateReadsAnswer covers when: and while:, whose budget is
// short: a slow read still answers them, and none at all is an error.
func TestAConditionTakesALateReadsAnswer(t *testing.T) {
	capLateReads(t, 700*time.Millisecond)
	sel := flow.Selector{ID: "target", Timeout: 200}
	for _, tt := range []struct {
		name          string
		present       bool
		stuck         time.Duration
		visible, gone bool
		unknown       bool
	}{
		{"slow, present", true, 250 * time.Millisecond, true, false, false},
		{"slow, absent", false, 250 * time.Millisecond, false, true, false},
		{"outlasts the request, present", true, 450 * time.Millisecond, true, false, false},
		{"outlasts the request, absent", false, 450 * time.Millisecond, false, true, false},
		{"never answers", true, time.Hour, false, false, true},
	} {
		for _, cond := range []struct {
			name string
			cond flow.Condition
			want bool
		}{
			{"visible", flow.Condition{Visible: &sel}, tt.visible},
			{"notVisible", flow.Condition{NotVisible: &sel}, tt.gone},
		} {
			t.Run(tt.name+"/"+cond.name, func(t *testing.T) {
				d := (&stuckServer{present: tt.present, stuck: tt.stuck}).driver(t, 300*time.Millisecond)
				se := executor.NewScriptEngine()
				defer se.Close()
				met, err := se.CheckCondition(context.Background(), cond.cond, d)
				if met != cond.want || errors.Is(err, core.ErrNoRead) != tt.unknown || (err != nil) != tt.unknown {
					t.Errorf("met = %v, err = %v; want %v, unknown %v", met, err, cond.want, tt.unknown)
				}
			})
		}
	}
}

// TestAnOptionalTapSkipsOnlyOnAbsence pins that an optional tap with nothing
// read reports that, not a missing element.
func TestAnOptionalTapSkipsOnlyOnAbsence(t *testing.T) {
	capLateReads(t, 300*time.Millisecond)
	for _, stuck := range []time.Duration{0, time.Hour} {
		d := (&stuckServer{stuck: stuck}).driver(t, 200*time.Millisecond)
		step := &flow.TapOnStep{BaseStep: flow.BaseStep{TimeoutMs: 100, Optional: true}, Selector: flow.Selector{ID: "target"}}
		result := d.tapOn(step)
		if read := stuck == 0; result.Success != read || errors.Is(result.Error, core.ErrNoRead) == read {
			t.Errorf("stuck %v: Success = %v, %s: %v", stuck, result.Success, result.Message, result.Error)
		}
	}
}

// TestARefusedQueryLeavesThePageSourcesAnswer pins that a completed page source
// decides when WDA rejects the query, as it does a text with an apostrophe.
func TestARefusedQueryLeavesThePageSourcesAnswer(t *testing.T) {
	d := (&stuckServer{refusal: "invalid selector"}).driver(t, time.Second)
	d.wdaRescues = wdaMissFlipThreshold
	base := flow.BaseStep{TimeoutMs: 100}
	sel := &flow.Selector{Text: "Colin's"}
	if result := d.waitUntil(&flow.WaitUntilStep{BaseStep: base, Visible: sel}); result.Success || !errors.Is(result.Error, flow.ErrNoMatch) {
		t.Errorf("visible: Success = %v, %s: %v", result.Success, result.Message, result.Error)
	}
	if result := d.waitUntil(&flow.WaitUntilStep{BaseStep: base, NotVisible: sel}); !result.Success {
		t.Errorf("notVisible: %s: %v", result.Message, result.Error)
	}
}

// TestAWaitEndedByItsFlowSaysWhatItRead covers a flow's deadline sooner than the step's.
func TestAWaitEndedByItsFlowSaysWhatItRead(t *testing.T) {
	capLateReads(t, 700*time.Millisecond)
	base := flow.BaseStep{TimeoutMs: 5000}
	sel := flow.Selector{ID: "target"}
	for _, tt := range []struct {
		name    string
		present bool
		stuck   time.Duration
		step    flow.Step
		want    error
	}{
		{"absent", false, 0, &flow.WaitUntilStep{BaseStep: base, Visible: &sel}, flow.ErrNoMatch},
		{"present, then paused past the deadline", true, 0, &flow.AssertNotVisibleStep{BaseStep: base, Selector: sel}, errStillVisible},
		{"never answers", true, time.Hour, &flow.WaitUntilStep{BaseStep: base, Visible: &sel}, core.ErrNoRead},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := (&stuckServer{present: tt.present, stuck: tt.stuck}).driver(t, 300*time.Millisecond)
			ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
			defer cancel()
			d.SetContext(ctx)
			start := time.Now()
			result := d.Execute(tt.step)
			if !errors.Is(result.Error, tt.want) || (tt.want != core.ErrNoRead && errors.Is(result.Error, core.ErrNoRead)) {
				t.Errorf("Error = %v, want %v", result.Error, tt.want)
			}
			if took := time.Since(start); took > 2*time.Second {
				t.Errorf("took %v past a flow deadline of 150ms", took)
			}
		})
	}
}

// TestCenteringKeepsTheUnreadError pins that an element lost to an unanswered
// read after a centering drag is reported as unread.
func TestCenteringKeepsTheUnreadError(t *testing.T) {
	capLateReads(t, 300*time.Millisecond)
	d := (&stuckServer{present: true, stuck: time.Hour, stuckAt: 3}).driver(t, 2100*time.Millisecond)
	result := d.scrollUntilVisible(&flow.ScrollUntilVisibleStep{Element: flow.Selector{ID: "target"}, CenterElement: true})
	if !errors.Is(result.Error, core.ErrNoRead) || !strings.Contains(result.Message, "No read completed") {
		t.Errorf("%s: %v", result.Message, result.Error)
	}
}

// TestAFailedPageSourceIsNotAbsence pins that a WDA miss does not stand in for
// the page source it backs up when that read failed.
func TestAFailedPageSourceIsNotAbsence(t *testing.T) {
	s := &stuckServer{present: true, stuck: 250 * time.Millisecond}
	d := s.driver(t, 200*time.Millisecond)
	d.wdaRescues = wdaMissFlipThreshold
	result := d.waitUntil(&flow.WaitUntilStep{BaseStep: flow.BaseStep{TimeoutMs: 600}, NotVisible: &flow.Selector{ID: "target"}})
	if result.Success {
		t.Errorf("notVisible passed with the element on screen: %s", result.Message)
	}
}

// TestAnElementWithAnUnansweredReadIsNotFound pins that a find whose rect or
// displayed request got no answer reports that, not the element.
func TestAnElementWithAnUnansweredReadIsNotFound(t *testing.T) {
	for _, attribute := range []string{"/displayed", "/rect", "/text", "/name"} {
		t.Run(attribute, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, attribute) {
					<-r.Context().Done()
					return
				}
				jsonResponse(w, map[string]interface{}{"value": true})
			}))
			defer server.Close()
			d := createTestDriver(server)
			d.client.httpClient = &http.Client{Timeout: 100 * time.Millisecond}
			info, err := d.getElementInfo("row")
			if err == nil || errors.Is(err, flow.ErrNoMatch) {
				t.Errorf("got %+v, %v; want an error that is not absence", info, err)
			}
		})
	}
}

// TestNoRequestOutlivesAWaitsCap covers how a request's own timeout and the cap combine.
func TestNoRequestOutlivesAWaitsCap(t *testing.T) {
	for _, tt := range []struct {
		name          string
		timeout, left time.Duration // left 0: no cap
		min, max      time.Duration
	}{
		{"no cap", time.Minute, 0, time.Minute, time.Minute},
		{"cap later than the timeout", time.Minute, time.Hour, time.Minute, time.Minute},
		{"cap sooner than the timeout", time.Minute, 10 * time.Second, 9 * time.Second, 10 * time.Second},
		{"no timeout", 0, 10 * time.Second, 9 * time.Second, 10 * time.Second},
		{"cap passed", time.Minute, -time.Second, time.Nanosecond, time.Nanosecond},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{httpClient: &http.Client{Timeout: tt.timeout}}
			if tt.left != 0 {
				c.endBy = time.Now().Add(tt.left)
			}
			if got := c.capped().Timeout; got < tt.min || got > tt.max {
				t.Errorf("Timeout = %v, want %v to %v", got, tt.min, tt.max)
			}
		})
	}
}
