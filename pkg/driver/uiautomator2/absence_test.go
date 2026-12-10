package uiautomator2

import (
	"errors"
	"net/http"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
)

// TestNotVisiblePassesOnlyOnNoMatch: assertNotVisible and waitUntil notVisible pass only when the find matched nothing.
func TestNotVisiblePassesOnlyOnNoMatch(t *testing.T) {
	const loginScreen = `<hierarchy><node text="Login" bounds="[0,0][100,50]" displayed="true" enabled="true"/></hierarchy>`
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
		{"page-source error on an indexed find fails", "", flow.Selector{Text: "Login", Index: "1"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := setupMockServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
				"POST /element": func(w http.ResponseWriter, r *http.Request) { writeNoSuchElement(w) },
				"GET /source": func(w http.ResponseWriter, r *http.Request) {
					if c.source == "" {
						w.WriteHeader(http.StatusInternalServerError)
						writeJSON(w, map[string]interface{}{"value": map[string]string{"error": "unknown error", "message": "source unavailable"}})
						return
					}
					writeJSON(w, map[string]interface{}{"value": c.source})
				},
			})
			defer server.Close()
			d := New(newMockHTTPClient(server.URL).Client, nil, nil)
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
	server := setupMockServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"POST /element": func(w http.ResponseWriter, r *http.Request) { writeNoSuchElement(w) },
		"GET /source": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			writeJSON(w, map[string]interface{}{"value": map[string]string{"error": "unknown error", "message": "boom"}})
		},
	})
	defer server.Close()
	client := newMockHTTPClient(server.URL).Client
	if _, err := client.FindElement("id", "x"); !errors.Is(err, flow.ErrNoMatch) {
		t.Errorf("FindElement on no such element: %v, want ErrNoMatch", err)
	}
	if _, err := client.Source(); err == nil || errors.Is(err, flow.ErrNoMatch) {
		t.Errorf("Source on unknown error: %v, want a non-ErrNoMatch error", err)
	}
}
