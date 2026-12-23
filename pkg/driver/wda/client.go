// Package wda provides WebDriverAgent client for iOS automation.
package wda

import (
	"os"
	"strconv"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/devicelab-dev/maestro-runner/pkg/flow"
	"github.com/devicelab-dev/maestro-runner/pkg/logger"
)

// Client is an HTTP client for WebDriverAgent.
type Client struct {
	baseURL    string
	sessionID  string
	httpClient *http.Client
	endBy      time.Time // no request outlives it (zero: only httpClient's timeout holds)
}

// NewClient creates a new WDA client.
func NewClient(port uint16) *Client {
	return &Client{
		baseURL: fmt.Sprintf("http://localhost:%d", port),
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

// Session management

// CreateSession creates a new WDA session.
// If alertAction is non-empty ("accept" or "dismiss"), it sets defaultAlertAction
// in the session capabilities, enabling WDA's auto alert handling for permission dialogs.

// animationCoolOff returns the WDA animationCoolOffTimeout to apply.
// WDA gates BOTH page-source snapshots (FBXPath waits for quiescence-
// including-animations-idle before serializing) and post-touch
// stabilization on this value. 0 disables those waits entirely; under
// parallel-simulator load the quiescence wait dominates find latency
// because a contended RN app rarely reports "stable".
// Override with MR_ANIMATION_COOLOFF (seconds, e.g. "0", "0.5").
func animationCoolOff() float64 {
	if v := os.Getenv("MR_ANIMATION_COOLOFF"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 {
			return f
		}
	}
	return 0.5
}

func (c *Client) CreateSession(bundleID string, alertAction string) error {
	alwaysMatch := map[string]interface{}{
		"shouldWaitForQuiescence": false,
		// Keep the app alive when the session ends. Without this, WDA
		// terminates any app it launched on session teardown, so a
		// per-flow runner invocation always finds the app dead and the
		// stopApp:false warm-attach path can never engage.
		"shouldTerminateApp": false,
		"waitForIdleTimeout":      0,
		// WDA defaults animationCoolOffTimeout to 2s: every snapshot
		// request (element query, page source) waits for the app to have
		// no active animations plus a cool-off. Apps with continuously
		// running animations (React Native/Reanimated especially) pay up
		// to 2s on EVERY find, which dwarfs the actual query cost. 0.5s
		// keeps most of that win while still letting in-flight transitions
		// (modal open/close, row slide-out) settle before the next
		// snapshot — at 0 the runner outruns the UI and reads
		// mid-animation frames, which flips fast flows from slow to racy.
		"animationCoolOffTimeout": animationCoolOff(),
		"shouldUseTestManagerForVisibilityDetection": false,
	}
	// An empty bundleID creates a session WITHOUT launching any app —
	// used by the stopApp:false warm-attach path, where the app under
	// test is already running and a launch would cold-restart it.
	if bundleID != "" {
		alwaysMatch["bundleId"] = bundleID
	}
	if alertAction != "" {
		alwaysMatch["defaultAlertAction"] = alertAction
	}
	caps := map[string]interface{}{
		"capabilities": map[string]interface{}{
			"alwaysMatch": alwaysMatch,
		},
	}

	resp, err := c.post("/session", caps)
	if err != nil {
		return fmt.Errorf("failed to create session: %w", err)
	}

	// Extract session ID
	if value, ok := resp["value"].(map[string]interface{}); ok {
		if sessionID, ok := value["sessionId"].(string); ok {
			c.sessionID = sessionID
		}
	}
	if c.sessionID == "" {
		if sessionID, ok := resp["sessionId"].(string); ok {
			c.sessionID = sessionID
		}
	}

	return nil
}

// UpdateSettings updates WDA session settings.
// Supports keys like shouldWaitForQuiescence, waitForIdleTimeout, etc.
func (c *Client) UpdateSettings(settings map[string]interface{}) error {
	_, err := c.post(c.sessionPath("/appium/settings"), map[string]interface{}{
		"settings": settings,
	})
	return err
}

// DisableQuiescence disables WDA's wait-for-quiescence behavior.
// This prevents the XCTest "-[XCUIApplicationProcess waitForQuiescenceIncludingAnimationsIdle:]"
// crash on certain Xcode/iOS version combinations.
func (c *Client) DisableQuiescence() error {
	return c.UpdateSettings(map[string]interface{}{
		"shouldWaitForQuiescence": false,
		"waitForIdleTimeout":      0,
		"animationCoolOffTimeout": animationCoolOff(),
	})
}

// DeleteSession ends the current session.
func (c *Client) DeleteSession() error {
	if c.sessionID == "" {
		return nil
	}
	_, err := c.delete(fmt.Sprintf("/session/%s", c.sessionID))
	c.sessionID = ""
	return err
}

// HasSession returns true if a session is active.
func (c *Client) HasSession() bool {
	return c.sessionID != ""
}

// SessionID returns the current session ID.
func (c *Client) SessionID() string {
	return c.sessionID
}

// Status returns WDA status.
func (c *Client) Status() (map[string]interface{}, error) {
	return c.get("/status")
}

// App management

// LaunchApp launches an app by bundle ID.
func (c *Client) LaunchApp(bundleID string) error {
	return c.LaunchAppWithArgs(bundleID, nil, nil)
}

// LaunchAppWithArgs launches an app with optional arguments and environment variables.
func (c *Client) LaunchAppWithArgs(bundleID string, arguments []string, environment map[string]string) error {
	body := map[string]interface{}{
		"bundleId": bundleID,
	}
	if len(arguments) > 0 {
		body["arguments"] = arguments
	}
	if len(environment) > 0 {
		body["environment"] = environment
	}
	_, err := c.post(c.sessionPath("/wda/apps/launch"), body)
	return err
}

// TerminateApp terminates an app by bundle ID.
func (c *Client) TerminateApp(bundleID string) error {
	_, err := c.post(c.sessionPath("/wda/apps/terminate"), map[string]interface{}{
		"bundleId": bundleID,
	})
	return err
}

// ActivateApp brings an app to foreground.
func (c *Client) ActivateApp(bundleID string) error {
	_, err := c.post(c.sessionPath("/wda/apps/activate"), map[string]interface{}{
		"bundleId": bundleID,
	})
	return err
}

// Touch actions

// Tap performs a tap at coordinates.
func (c *Client) Tap(x, y float64) error {
	_, err := c.post(c.sessionPath("/wda/tap"), map[string]interface{}{
		"x": x,
		"y": y,
	})
	return err
}

// DoubleTap performs a double tap at coordinates.
func (c *Client) DoubleTap(x, y float64) error {
	_, err := c.post(c.sessionPath("/wda/doubleTap"), map[string]interface{}{
		"x": x,
		"y": y,
	})
	return err
}

// LongPress performs a long press at coordinates.
func (c *Client) LongPress(x, y float64, durationSec float64) error {
	_, err := c.post(c.sessionPath("/wda/touchAndHold"), map[string]interface{}{
		"x":        x,
		"y":        y,
		"duration": durationSec,
	})
	return err
}

// Swipe performs a swipe gesture.
// SwipeWithVelocity performs Apple's pressForDuration:thenDragToCoordinate:
// withVelocity:thenHoldForDuration: gesture (the /wda/pressAndDragWithVelocity
// endpoint). Unlike the constant-duration dragfromtoforduration, this moves
// at a fixed velocity (points/sec) after a near-zero press, which is what
// drives React-Native-Gesture-Handler swipe-to-delete reliably: a high
// velocity clears RNGH's Pan-activation threshold within the first frames,
// before the row's delayLongPress:300 timer can fire (a slow constant drag
// crawls past the threshold and trips the long-press instead).
func (c *Client) SwipeWithVelocity(fromX, fromY, toX, toY, pressDuration, velocity, holdDuration float64) error {
	_, err := c.post(c.sessionPath("/wda/pressAndDragWithVelocity"), map[string]interface{}{
		"fromX":         fromX,
		"fromY":         fromY,
		"toX":           toX,
		"toY":           toY,
		"pressDuration": pressDuration,
		"velocity":      velocity,
		"holdDuration":  holdDuration,
	})
	return err
}

func (c *Client) Swipe(fromX, fromY, toX, toY float64, durationSec float64) error {
	_, err := c.post(c.sessionPath("/wda/dragfromtoforduration"), map[string]interface{}{
		"fromX":    fromX,
		"fromY":    fromY,
		"toX":      toX,
		"toY":      toY,
		"duration": durationSec,
	})
	return err
}

// Input

// SendKeys types text. If frequency > 0, it overrides the session typing speed (keys/sec).
func (c *Client) SendKeys(text string, frequency int) error {
	body := map[string]interface{}{
		"value": strings.Split(text, ""),
	}
	if frequency > 0 {
		body["frequency"] = frequency
	}
	_, err := c.post(c.sessionPath("/wda/keys"), body)
	return err
}

// ElementSendKeys types text into an element. If frequency > 0, it overrides the session typing speed (keys/sec).
func (c *Client) ElementSendKeys(elementID, text string, frequency int) error {
	body := map[string]interface{}{
		"value": strings.Split(text, ""),
	}
	if frequency > 0 {
		body["frequency"] = frequency
	}
	_, err := c.post(c.sessionPath(fmt.Sprintf("/element/%s/value", elementID)), body)
	return err
}

// ElementClear clears an element's text.
func (c *Client) ElementClear(elementID string) error {
	_, err := c.post(c.sessionPath(fmt.Sprintf("/element/%s/clear", elementID)), nil)
	return err
}

// Screen

// Screenshot captures the screen as PNG.
func (c *Client) Screenshot() ([]byte, error) {
	resp, err := c.get(c.sessionPath("/screenshot"))
	if err != nil {
		return nil, err
	}

	if value, ok := resp["value"].(string); ok {
		return base64Decode(value)
	}
	return nil, fmt.Errorf("invalid screenshot response")
}

// Source returns the UI hierarchy as XML.
func (c *Client) Source() (string, error) {
	// Exclude the `visible` and `accessible` attributes from the XML
	// serialization. Both are resolved per-node via hit-testing/occlusion
	// checks over XCTest IPC and dominate snapshot cost (measured on a
	// ~120-element React Native tree: full source 1.3-1.7s vs 0.2-0.9s
	// excluded — the parse itself is ~1ms). The find pipeline doesn't
	// need them: candidate filtering is bounds-based (FilterOutOfBounds),
	// and XCUITest's visible flag is unreliable on RN wrapper views
	// anyway (the reason the bounds-override logic exists). Elements
	// missing the attribute parse as Displayed=true.
	resp, err := c.get(c.sessionPath("/source?format=xml&excluded_attributes=visible,accessible"))
	if err != nil {
		return "", err
	}

	if value, ok := resp["value"].(string); ok {
		return value, nil
	}
	return "", fmt.Errorf("invalid source response")
}

// WindowSize returns the screen dimensions.
func (c *Client) WindowSize() (width, height int, err error) {
	resp, err := c.get(c.sessionPath("/window/size"))
	if err != nil {
		return 0, 0, err
	}

	if value, ok := resp["value"].(map[string]interface{}); ok {
		if w, ok := value["width"].(float64); ok {
			width = int(w)
		}
		if h, ok := value["height"].(float64); ok {
			height = int(h)
		}
		if width <= 0 || height <= 0 {
			return 0, 0, fmt.Errorf("invalid window size %dx%d", width, height)
		}
		return width, height, nil
	}
	return 0, 0, fmt.Errorf("invalid window size response")
}

// Device control

// PressButton presses a hardware button (home, volumeUp, volumeDown).
func (c *Client) PressButton(button string) error {
	_, err := c.post(c.sessionPath("/wda/pressButton"), map[string]interface{}{
		"name": button,
	})
	return err
}

// Home presses the home button.
func (c *Client) Home() error {
	return c.PressButton("home")
}

// Lock locks the device.
func (c *Client) Lock() error {
	_, err := c.post(c.sessionPath("/wda/lock"), nil)
	return err
}

// Unlock unlocks the device.
func (c *Client) Unlock() error {
	_, err := c.post(c.sessionPath("/wda/unlock"), nil)
	return err
}

// AcceptAlert accepts the current system alert (taps Allow/OK).
func (c *Client) AcceptAlert() error {
	_, err := c.post(c.sessionPath("/alert/accept"), nil)
	return err
}

// DismissAlert dismisses the current system alert (taps Don't Allow/Cancel).
func (c *Client) DismissAlert() error {
	_, err := c.post(c.sessionPath("/alert/dismiss"), nil)
	return err
}

// GetOrientation returns the current orientation.
func (c *Client) GetOrientation() (string, error) {
	resp, err := c.get(c.sessionPath("/orientation"))
	if err != nil {
		return "", err
	}
	if value, ok := resp["value"].(string); ok {
		return value, nil
	}
	return "", fmt.Errorf("invalid orientation response")
}

// SetOrientation sets the device orientation.
func (c *Client) SetOrientation(orientation string) error {
	_, err := c.post(c.sessionPath("/orientation"), map[string]interface{}{
		"orientation": orientation,
	})
	return err
}

// DeepLink opens a URL or deep link on the device.
// Works for both simulator and real device via WDA.
func (c *Client) DeepLink(url string) error {
	_, err := c.post(c.sessionPath("/url"), map[string]interface{}{
		"url": url,
	})
	return err
}

// Element finding

// FindElement finds a single element.
func (c *Client) FindElement(using, value string) (string, error) {
	resp, err := c.post(c.sessionPath("/element"), map[string]interface{}{
		"using": using,
		"value": value,
	})
	if err != nil {
		return "", err
	}

	if val, ok := resp["value"].(map[string]interface{}); ok {
		if elem, ok := val["ELEMENT"].(string); ok && elem != "" {
			return elem, nil
		}
		// W3C format
		for k, v := range val {
			if str, ok := v.(string); ok && str != "" && k != "error" {
				return str, nil
			}
		}
	}
	return "", fmt.Errorf("WDA find answered no element id: %v", resp["value"])
}

// FindElements finds multiple elements.
func (c *Client) FindElements(using, value string) ([]string, error) {
	resp, err := c.post(c.sessionPath("/elements"), map[string]interface{}{
		"using": using,
		"value": value,
	})
	if err != nil {
		return nil, err
	}

	var elements []string
	if val, ok := resp["value"].([]interface{}); ok {
		for _, elem := range val {
			if m, ok := elem.(map[string]interface{}); ok {
				if id, ok := m["ELEMENT"].(string); ok {
					elements = append(elements, id)
				} else {
					// W3C format
					for _, v := range m {
						if str, ok := v.(string); ok {
							elements = append(elements, str)
							break
						}
					}
				}
			}
		}
	}
	return elements, nil
}

// ElementName returns the element's tag name (e.g., "XCUIElementTypeTextField").
func (c *Client) ElementName(elementID string) (string, error) {
	resp, err := c.get(c.sessionPath(fmt.Sprintf("/element/%s/name", elementID)))
	if err != nil {
		return "", err
	}
	if value, ok := resp["value"].(string); ok {
		return value, nil
	}
	return "", fmt.Errorf("invalid element name response")
}

// ElementText returns an element's text.
func (c *Client) ElementText(elementID string) (string, error) {
	resp, err := c.get(c.sessionPath(fmt.Sprintf("/element/%s/text", elementID)))
	if err != nil {
		return "", err
	}
	if value, ok := resp["value"].(string); ok {
		return value, nil
	}
	return "", nil
}

// ElementDisplayed checks if an element is visible.
func (c *Client) ElementDisplayed(elementID string) (bool, error) {
	resp, err := c.get(c.sessionPath(fmt.Sprintf("/element/%s/displayed", elementID)))
	if err != nil {
		return false, err
	}
	value, ok := resp["value"].(bool)
	if !ok {
		return false, fmt.Errorf("WDA displayed: value is not a bool: %v", resp["value"])
	}
	return value, nil
}

// ElementRect returns an element's bounds.
func (c *Client) ElementRect(elementID string) (x, y, width, height int, err error) {
	resp, err := c.get(c.sessionPath(fmt.Sprintf("/element/%s/rect", elementID)))
	if err != nil {
		return 0, 0, 0, 0, err
	}
	if value, ok := resp["value"].(map[string]interface{}); ok {
		if v, ok := value["x"].(float64); ok {
			x = int(v)
		}
		if v, ok := value["y"].(float64); ok {
			y = int(v)
		}
		if v, ok := value["width"].(float64); ok {
			width = int(v)
		}
		if v, ok := value["height"].(float64); ok {
			height = int(v)
		}
	}
	return x, y, width, height, nil
}

// ElementAttribute returns the value of an element attribute.
// Uses the standard WebDriver endpoint: GET /session/{id}/element/{elementId}/attribute/{name}
func (c *Client) ElementAttribute(elementID, name string) (string, error) {
	resp, err := c.get(c.sessionPath(fmt.Sprintf("/element/%s/attribute/%s", elementID, name)))
	if err != nil {
		return "", err
	}
	if value, ok := resp["value"].(string); ok {
		return value, nil
	}
	return "", fmt.Errorf("invalid element attribute response")
}

// GetActiveElement returns the currently focused element ID.
func (c *Client) GetActiveElement() (string, error) {
	resp, err := c.get(c.sessionPath("/element/active"))
	if err != nil {
		return "", err
	}
	if value, ok := resp["value"].(map[string]interface{}); ok {
		// WDA returns element ID as ELEMENT key
		if elemID, ok := value["ELEMENT"].(string); ok {
			return elemID, nil
		}
	}
	return "", fmt.Errorf("no active element")
}

// HTTP helpers

func (c *Client) sessionPath(path string) string {
	if c.sessionID != "" {
		return fmt.Sprintf("/session/%s%s", c.sessionID, path)
	}
	return path
}

// capped is httpClient with its timeout cut so that no request outlives endBy.
func (c *Client) capped() *http.Client {
	if c.endBy.IsZero() {
		return c.httpClient
	}
	h := *c.httpClient
	left := max(time.Until(c.endBy), time.Nanosecond) // 0 would mean no timeout
	if h.Timeout == 0 || left < h.Timeout {
		h.Timeout = left
	}
	return &h
}

// slowReadMs is the duration past which a read of the screen is logged as slow.
const slowReadMs = 5000

func warnSlowRead(method, path string, ms int64) {
	if ms > slowReadMs {
		logger.Warn("WDA %s %s was a slow read (%dms)", method, path, ms)
	}
}

func (c *Client) get(path string) (map[string]interface{}, error) {
	start := time.Now()
	logger.Debug("WDA GET %s", path)

	resp, err := c.capped().Get(c.baseURL + path)
	duration := time.Since(start).Milliseconds()
	warnSlowRead(http.MethodGet, path, duration)

	if err != nil {
		logger.Error("WDA GET %s failed (%dms): %v", path, duration, err)
		return nil, err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			logger.Debug("failed to close response body for GET %s: %v", path, err)
		}
	}()

	logger.Debug("WDA GET %s completed (%dms, status: %d)", path, duration, resp.StatusCode)
	return c.parseResponse(resp)
}

func (c *Client) post(path string, body interface{}) (map[string]interface{}, error) {
	start := time.Now()
	var reqBody io.Reader
	bodyStr := ""
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewReader(data)
		bodyStr = string(data)
		if len(bodyStr) > 100 {
			bodyStr = bodyStr[:100] + "..."
		}
	}

	logger.Debug("WDA POST %s body=%s", path, bodyStr)

	resp, err := c.capped().Post(c.baseURL+path, "application/json", reqBody)
	duration := time.Since(start).Milliseconds()
	if strings.HasSuffix(path, "/element") || strings.HasSuffix(path, "/elements") {
		warnSlowRead(http.MethodPost, path, duration)
	}

	if err != nil {
		logger.Error("WDA POST %s failed (%dms): %v", path, duration, err)
		return nil, err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			logger.Debug("failed to close response body for POST %s: %v", path, err)
		}
	}()

	logger.Debug("WDA POST %s completed (%dms, status: %d)", path, duration, resp.StatusCode)
	return c.parseResponse(resp)
}

func (c *Client) delete(path string) (map[string]interface{}, error) {
	start := time.Now()
	logger.Debug("WDA DELETE %s", path)

	req, err := http.NewRequest(http.MethodDelete, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.httpClient.Do(req)
	duration := time.Since(start).Milliseconds()

	if err != nil {
		logger.Error("WDA DELETE %s failed (%dms): %v", path, duration, err)
		return nil, err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			logger.Debug("failed to close response body for DELETE %s: %v", path, err)
		}
	}()
	return c.parseResponse(resp)
}

// wdaError is an error WDA reported in its response body, keeping the W3C
// error code ("no such element", "stale element reference", ...).
type wdaError struct {
	Code    string
	Message string
}

func (e *wdaError) Error() string { return "WDA error: " + e.Message }

// Unwrap makes WDA's "no such element" and "stale element reference" codes flow.ErrNoMatch: no element answers.
func (e *wdaError) Unwrap() error {
	if e.Code == "no such element" || e.Code == "stale element reference" {
		return flow.ErrNoMatch
	}
	return nil
}

func (c *Client) parseResponse(resp *http.Response) (map[string]interface{}, error) {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w (body: %s)", err, string(body))
	}

	// Check for WDA error
	if value, ok := result["value"].(map[string]interface{}); ok {
		if code, ok := value["error"].(string); ok {
			message := code
			if msg, ok := value["message"].(string); ok {
				message = msg
			}
			return nil, &wdaError{Code: code, Message: message}
		}
	}

	return result, nil
}

func base64Decode(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}
