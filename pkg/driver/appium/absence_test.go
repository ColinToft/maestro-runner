package appium

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// absenceServer serves source as the page source, or a W3C error when source is empty.
func absenceServer(source string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/source") {
			if source == "" {
				w.WriteHeader(http.StatusInternalServerError)
				writeJSON(w, map[string]interface{}{"value": map[string]interface{}{"error": "unknown error", "message": "source unavailable"}})
				return
			}
			writeJSON(w, map[string]interface{}{"value": source})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		writeJSON(w, map[string]interface{}{"value": map[string]interface{}{"error": "no such element", "message": "not found"}})
	}))
}

// TestNotVisiblePassesOnlyOnNoMatch: assertNotVisible and waitUntil notVisible pass only when the find matched nothing.
func TestNotVisiblePassesOnlyOnNoMatch(t *testing.T) {
	const loginScreen = `<hierarchy><android.widget.Button text="Login" bounds="[0,0][100,50]"/></hierarchy>`
	cases := []struct {
		name   string
		source string
		sel    flow.Selector
		pass   bool
	}{
		{"no match passes", loginScreen, flow.Selector{Text: "Logout"}, true},
		{"out-of-range index passes", loginScreen, flow.Selector{Text: "Login", Index: "3"}, true},
		{"on-screen element fails", loginScreen, flow.Selector{Text: "Login"}, false},
		{"malformed index fails", loginScreen, flow.Selector{Text: "Login", Index: "first"}, false},
		{"page-source error fails", "", flow.Selector{Text: "Login"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := absenceServer(c.source)
			defer server.Close()
			d := createTestAppiumDriver(server)
			sel := c.sel
			for name, result := range map[string]*core.CommandResult{
				"assertNotVisible": d.assertNotVisible(&flow.AssertNotVisibleStep{BaseStep: flow.BaseStep{TimeoutMs: 100}, Selector: sel}),
				"waitUntil":        d.waitUntil(&flow.WaitUntilStep{BaseStep: flow.BaseStep{TimeoutMs: 100}, NotVisible: &sel}),
			} {
				if result.Success != c.pass {
					t.Errorf("%s: success = %v, want %v (%v)", name, result.Success, c.pass, result.Error)
				}
			}
		})
	}
}

// TestNoSuchElementIsNoMatch: the server's W3C "no such element" answer wraps flow.ErrNoMatch; other errors do not.
func TestNoSuchElementIsNoMatch(t *testing.T) {
	server := absenceServer("")
	defer server.Close()
	d := createTestAppiumDriver(server)
	if _, err := d.client.FindElement("id", "x"); !errors.Is(err, flow.ErrNoMatch) {
		t.Errorf("FindElement on no such element: %v, want ErrNoMatch", err)
	}
	if _, err := d.client.Source(); err == nil || errors.Is(err, flow.ErrNoMatch) {
		t.Errorf("Source on unknown error: %v, want a non-ErrNoMatch error", err)
	}
}
