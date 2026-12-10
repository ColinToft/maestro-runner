// Package uiautomator2 provides Android automation driver using UIAutomator2 server.
package uiautomator2

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
	"github.com/devicelab-dev/maestro-runner/pkg/uiautomator2"
)

// ShellExecutor runs shell commands on a device.
// Implemented by device.AndroidDevice.
type ShellExecutor interface {
	Shell(cmd string) (string, error)
}

// UIA2Client defines the interface for UIAutomator2 client operations.
// Implemented by uiautomator2.Client. Allows mocking in tests.
type UIA2Client interface {
	// Element finding
	FindElement(strategy, selector string) (*uiautomator2.Element, error)
	ActiveElement() (*uiautomator2.Element, error)

	// Timeouts
	SetImplicitWait(timeout time.Duration) error

	// Gestures
	Click(x, y int) error
	DoubleClick(x, y int) error
	DoubleClickElement(elementID string) error
	LongClick(x, y, durationMs int) error
	LongClickElement(elementID string, durationMs int) error
	ScrollInArea(area uiautomator2.RectModel, direction string, percent float64, speed int) error
	SwipeInArea(area uiautomator2.RectModel, direction string, percent float64, speed int) error

	// Navigation
	Back() error
	HideKeyboard() error
	PressKeyCode(keyCode int) error
	SendKeyActions(text string) error

	// Device state
	Screenshot() ([]byte, error)
	Source() (string, error)
	GetOrientation() (string, error)
	SetOrientation(orientation string) error
	GetClipboard() (string, error)
	SetClipboard(text string) error
	GetDeviceInfo() (*uiautomator2.DeviceInfo, error)

	// App lifecycle
	LaunchApp(appID string, arguments map[string]interface{}) error

	// Settings
	SetAppiumSettings(settings map[string]interface{}) error
}

// Driver implements core.Driver using UIAutomator2.
type Driver struct {
	client UIA2Client
	info   *core.PlatformInfo
	device ShellExecutor // for ADB commands (launchApp, stopApp, clearState)

	// Parent context for element-finding operations (nil = context.Background())
	ctx context.Context

	// Timeouts (0 = use defaults)
	findTimeout         int // ms, for required elements
	optionalFindTimeout int // ms, for optional elements

	// Keyboard auto-dismiss: set after inputText/inputRandom, checked on next tap/assert
	lastStepWasInput bool
}

// New creates a new UIAutomator2 driver.
func New(client UIA2Client, info *core.PlatformInfo, device ShellExecutor) *Driver {
	return &Driver{
		client: client,
		info:   info,
		device: device,
	}
}

// screenSize returns cached screen dimensions from PlatformInfo.
func (d *Driver) screenSize() (int, int, error) {
	if d.info != nil && d.info.ScreenWidth > 0 && d.info.ScreenHeight > 0 {
		return d.info.ScreenWidth, d.info.ScreenHeight, nil
	}
	return 0, 0, fmt.Errorf("screen dimensions not available")
}

// SetContext sets the parent context for element-finding operations.
func (d *Driver) SetContext(ctx context.Context) {
	d.ctx = ctx
}

// parentContext returns the parent context for element-finding operations.
func (d *Driver) parentContext() context.Context {
	if d.ctx != nil {
		return d.ctx
	}
	return context.Background()
}

// SetFindTimeout sets the timeout for finding required elements.
// Useful for testing with shorter timeouts.
func (d *Driver) SetFindTimeout(ms int) {
	d.findTimeout = ms
}

// SetOptionalFindTimeout sets the timeout for finding optional elements.
func (d *Driver) SetOptionalFindTimeout(ms int) {
	d.optionalFindTimeout = ms
}

// SetWaitForIdleTimeout sets the wait for idle timeout.
// 0 = disabled, >0 = wait up to N ms for device to be idle.
// Negative values are treated as 0 (disabled).
func (d *Driver) SetWaitForIdleTimeout(ms int) error {
	if ms < 0 {
		ms = 0
	}
	return d.client.SetAppiumSettings(map[string]interface{}{
		"waitForIdleTimeout": ms,
	})
}

// Execute runs a single step and returns the result.
func (d *Driver) Execute(step flow.Step) *core.CommandResult {
	start := time.Now()

	var result *core.CommandResult
	switch s := step.(type) {
	// Tap commands
	case *flow.TapOnStep:
		result = d.tapOn(s)
	case *flow.DoubleTapOnStep:
		result = d.doubleTapOn(s)
	case *flow.LongPressOnStep:
		result = d.longPressOn(s)
	case *flow.TapOnPointStep:
		result = d.tapOnPoint(s)

	// Assert commands
	case *flow.AssertVisibleStep:
		result = d.assertVisible(s)
	case *flow.AssertNotVisibleStep:
		result = d.assertNotVisible(s)

	// Input commands
	case *flow.InputTextStep:
		result = d.inputText(s)
	case *flow.EraseTextStep:
		result = d.eraseText(s)
	case *flow.HideKeyboardStep:
		result = d.hideKeyboard(s)
	case *flow.InputRandomStep:
		result = d.inputRandom(s)

	// Scroll/Swipe commands
	case *flow.ScrollStep:
		result = d.scroll(s)
	case *flow.ScrollUntilVisibleStep:
		result = d.scrollUntilVisible(s)
	case *flow.SwipeStep:
		result = d.swipe(s)

	// Navigation commands
	case *flow.BackStep:
		result = d.back(s)
	case *flow.PressKeyStep:
		result = d.pressKey(s)
	case *flow.OpenNotificationsStep:
		result = d.openNotifications(s)

	// App lifecycle
	case *flow.LaunchAppStep:
		result = d.launchApp(s)
	case *flow.StopAppStep:
		result = d.stopApp(s)
	case *flow.KillAppStep:
		result = d.killApp(s)
	case *flow.ClearStateStep:
		result = d.clearState(s)

	// Clipboard
	case *flow.CopyTextFromStep:
		result = d.copyTextFrom(s)
	case *flow.PasteTextStep:
		result = d.pasteText(s)
	case *flow.SetClipboardStep:
		result = d.setClipboard(s)

	// Device control
	case *flow.SetOrientationStep:
		result = d.setOrientation(s)
	case *flow.OpenLinkStep:
		result = d.openLink(s)
	case *flow.OpenBrowserStep:
		result = d.openBrowser(s)
	case *flow.SetLocationStep:
		result = d.setLocation(s)
	case *flow.SetAirplaneModeStep:
		result = d.setAirplaneMode(s)
	case *flow.ToggleAirplaneModeStep:
		result = d.toggleAirplaneMode(s)
	case *flow.TravelStep:
		result = d.travel(s)

	// Wait commands
	case *flow.WaitUntilStep:
		result = d.waitUntil(s)
	case *flow.WaitForAnimationToEndStep:
		result = d.waitForAnimationToEnd(s)

	// Media
	case *flow.TakeScreenshotStep:
		result = d.takeScreenshot(s)
	case *flow.StartRecordingStep:
		result = d.startRecording(s)
	case *flow.StopRecordingStep:
		result = d.stopRecording(s)
	case *flow.RemoveMediaStep:
		result = d.removeMedia(s)
	case *flow.AddMediaStep:
		result = d.addMedia(s)

	default:
		result = &core.CommandResult{
			Success: false,
			Error:   fmt.Errorf("unknown step type: %T", step),
			Message: fmt.Sprintf("Step type '%T' is not supported", step),
		}
	}

	// Track whether this step was an input step (for keyboard auto-dismiss on next tap/assert)
	switch step.(type) {
	case *flow.InputTextStep, *flow.InputRandomStep:
		d.lastStepWasInput = result.Success
	default:
		d.lastStepWasInput = false
	}

	result.Duration = time.Since(start)
	return result
}

// Screenshot captures the current screen as PNG.
func (d *Driver) Screenshot() ([]byte, error) {
	return d.client.Screenshot()
}

// Hierarchy captures the UI hierarchy as XML.
func (d *Driver) Hierarchy() ([]byte, error) {
	source, err := d.client.Source()
	if err != nil {
		return nil, err
	}
	return []byte(source), nil
}

// GetState returns the current device/app state.
func (d *Driver) GetState() *core.StateSnapshot {
	state := &core.StateSnapshot{}

	if orientation, err := d.client.GetOrientation(); err == nil {
		state.Orientation = strings.ToLower(orientation)
	}

	if clipboard, err := d.client.GetClipboard(); err == nil {
		state.ClipboardText = clipboard
	}

	return state
}

// readableFields are the selector fields uiautomator2 matches.
var readableFields = flow.SelectorFieldSet(
	"text", "id", "css", "width", "height", "tolerance",
	"enabled", "selected", "checked", "focused", "index",
	"childOf", "below", "above", "leftOf", "rightOf",
	"containsChild", "containsDescendants", "insideOf",
)

// UnreadableFields implements core.Driver: any field outside readableFields, in any combination.
func (d *Driver) UnreadableFields(sel flow.Selector) []string {
	return flow.TreeFieldsOutside(sel, readableFields)
}

// GetPlatformInfo returns device/platform information.
func (d *Driver) GetPlatformInfo() *core.PlatformInfo {
	return d.info
}

// findElement finds an element using a selector with client-side polling.
// Tries multiple locator strategies in order until one succeeds.
// For relative selectors or regex patterns, uses page source parsing.
// If stepTimeoutMs > 0, uses that; otherwise uses 17s for required, 7s for optional.
// Returns full element info including text and bounds (3 HTTP calls).
func (d *Driver) findElement(sel flow.Selector, optional bool, stepTimeoutMs int) (*uiautomator2.Element, *core.ElementInfo, error) {
	return d.findElementWithOptions(sel, optional, stepTimeoutMs, false, false)
}

// findElementFast finds an element with minimal HTTP calls (1 call).
// Use for visibility checks where we only need to know element exists.
func (d *Driver) findElementFast(sel flow.Selector, optional bool, stepTimeoutMs int) (*uiautomator2.Element, *core.ElementInfo, error) {
	return d.findElementWithOptions(sel, optional, stepTimeoutMs, false, true)
}

// findElementForTap finds an element for tap commands, prioritizing clickable elements.
// When multiple elements match (e.g., "Login" title and "Login" button), prefers the clickable one.
// Strategy for text-based selectors:
//  1. Try UiAutomator with .clickable(true) - fast if element itself is clickable
//  2. If fails, check if text exists at all
//  3. If text exists but not clickable → page source with clickable parent lookup
//  4. If text doesn't exist → keep polling
//
// This handles React Native pattern where text nodes aren't clickable but parent containers are.
func (d *Driver) findElementForTap(sel flow.Selector, optional bool, stepTimeoutMs int) (*uiautomator2.Element, *core.ElementInfo, error) {
	// Text and states alone take the clickable-first strategy; the rest route as every find does.
	if sel.Text != "" && flow.OnlyFields(sel, "text", "enabled", "selected", "checked", "focused") {
		timeout := d.calculateTimeout(optional, stepTimeoutMs)
		ctx, cancel := context.WithTimeout(d.parentContext(), timeout)
		defer cancel()
		return d.findElementForTapWithContext(ctx, sel)
	}
	return d.findElementWithOptions(sel, optional, stepTimeoutMs, true, false)
}

// findElementForTapWithContext implements the smart tap element finding strategy.
// Tries clickable UiAutomator first, falls back to page source if text exists but isn't clickable.
func (d *Driver) findElementForTapWithContext(ctx context.Context, sel flow.Selector) (*uiautomator2.Element, *core.ElementInfo, error) {
	// Build clickable-only strategies
	clickableStrategies, err := buildClickableOnlyStrategies(sel)
	if err != nil {
		return nil, nil, err
	}

	// Build text-exists strategies (without clickable filter)
	textExistsStrategies, err := d.finder().Strategies(sel, uiautomator2.AnyElement)
	if err != nil {
		return nil, nil, err
	}

	var lastErr error
	for {
		select {
		case <-ctx.Done():
			return nil, nil, uiautomator2.DeadlineErr(ctx, sel, lastErr)
		default:
			// Step 1: Try clickable strategies first (fast path)
			elem, info, err := d.finder().TryFind(clickableStrategies)
			if err == nil {
				return elem, info, nil
			}

			// Step 2: Check if text exists at all (via UiAutomator)
			_, _, existsErr := d.finder().TryFindFast(textExistsStrategies)
			if existsErr != nil {
				// Text not found via UiAutomator - try page source as fallback
				// (handles hint text, content-desc, etc. that UiAutomator misses)
				_, info, err = d.findElementByPageSourceOnce(sel)
				if err == nil {
					return nil, info, nil
				}
				// Still not found - keep polling
				lastErr = existsErr
				continue
			}

			// Step 3: Text exists but not clickable → use page source with parent lookup
			_, info, err = d.findElementByPageSourceOnce(sel)
			if err == nil {
				return nil, info, nil
			}
			lastErr = err
		}
	}
}

// buildClickableOnlyStrategies builds UiAutomator strategies that only match clickable elements.
func buildClickableOnlyStrategies(sel flow.Selector) ([]uiautomator2.LocatorStrategy, error) {
	var strategies []uiautomator2.LocatorStrategy
	stateFilters := uiautomator2.StateFilters(sel)

	if sel.Text != "" {
		if uiautomator2.LooksLikeRegex(sel.Text) {
			pattern := "(?is)" + uiautomator2.EscapeQuotes(sel.Text)
			strategies = append(strategies, uiautomator2.LocatorStrategy{
				Strategy: uiautomator2.StrategyUIAutomator,
				Value:    `new UiSelector().textMatches("` + pattern + `").clickable(true)` + stateFilters,
			})
			strategies = append(strategies, uiautomator2.LocatorStrategy{
				Strategy: uiautomator2.StrategyUIAutomator,
				Value:    `new UiSelector().descriptionMatches("` + pattern + `").clickable(true)` + stateFilters,
			})
		} else {
			escaped := uiautomator2.EscapeQuotes(sel.Text)
			strategies = append(strategies, uiautomator2.LocatorStrategy{
				Strategy: uiautomator2.StrategyUIAutomator,
				Value:    `new UiSelector().textContains("` + escaped + `").clickable(true)` + stateFilters,
			})
			strategies = append(strategies, uiautomator2.LocatorStrategy{
				Strategy: uiautomator2.StrategyUIAutomator,
				Value:    `new UiSelector().descriptionContains("` + escaped + `").clickable(true)` + stateFilters,
			})
		}
	}

	if len(strategies) == 0 {
		return nil, fmt.Errorf("no text selector specified")
	}

	return strategies, nil
}

// findElementWithOptions is the internal implementation with clickable preference option.
// Set fastMode=true for visibility checks (1 HTTP call), false for full info (3 HTTP calls).
func (d *Driver) findElementWithOptions(sel flow.Selector, optional bool, stepTimeoutMs int, preferClickable bool, fastMode bool) (*uiautomator2.Element, *core.ElementInfo, error) {
	timeout := d.calculateTimeout(optional, stepTimeoutMs)
	ctx, cancel := context.WithTimeout(d.parentContext(), timeout)
	defer cancel()

	return d.finder().Find(ctx, sel, preferClickable, fastMode)
}

// finder finds elements through a stock UiAutomator2 server.
func (d *Driver) finder() uiautomator2.Finder {
	return uiautomator2.Finder{Client: d.client, PageSource: d.findElementByPageSourceOnce}
}

// calculateTimeout returns the appropriate timeout duration based on optional flag and step timeout.
func (d *Driver) calculateTimeout(optional bool, stepTimeoutMs int) time.Duration {
	var timeoutMs int
	if stepTimeoutMs > 0 {
		timeoutMs = stepTimeoutMs
	} else if optional {
		timeoutMs = OptionalFindTimeout
		if d.optionalFindTimeout > 0 {
			timeoutMs = d.optionalFindTimeout
		}
	} else {
		timeoutMs = DefaultFindTimeout
		if d.findTimeout > 0 {
			timeoutMs = d.findTimeout
		}
	}
	return time.Duration(timeoutMs) * time.Millisecond
}

// findElementByPageSourceOnce resolves sel, relative or not, in one page source fetch.
func (d *Driver) findElementByPageSourceOnce(sel flow.Selector) (*uiautomator2.Element, *core.ElementInfo, error) {
	pageSource, err := d.client.Source()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get page source: %w", err)
	}

	allElements, err := ParsePageSource(pageSource)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse page source: %w", err)
	}

	// Filter out off-screen elements — page source XML includes elements
	// from the full accessibility tree, not just the visible viewport.
	if w, h, err := d.screenSize(); err == nil {
		allElements = FilterOutOfBounds(allElements, w, h)
	}

	selected, err := flow.Resolve(pageTree(allElements), sel)
	if err != nil {
		return nil, nil, err
	}
	return nil, tapInfo(selected), nil
}

// tapInfo describes selected with the bounds of its clickable parent, the one a tap lands on.
func tapInfo(selected *ParsedElement) *core.ElementInfo {
	return &core.ElementInfo{
		Text:    selected.Text,
		Bounds:  GetClickableElement(selected).Bounds,
		Enabled: selected.Enabled,
		Visible: selected.Displayed,
	}
}

// Element finding timeouts (milliseconds).
// Matches Maestro's defaults for compatibility.
const (
	DefaultFindTimeout  = 17000 // 17 seconds for required elements
	OptionalFindTimeout = 7000  // 7 seconds for optional elements
	QuickFindTimeout    = 1000  // 1 second for quick checks (assertNotVisible, waitUntil)
)

// successResult creates a success result.
func successResult(msg string, elem *core.ElementInfo) *core.CommandResult {
	return core.SuccessResult(msg, elem)
}

func errorResult(err error, msg string) *core.CommandResult {
	return core.ErrorResult(err, msg)
}
