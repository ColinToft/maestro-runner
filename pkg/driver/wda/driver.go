package wda

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
	"github.com/devicelab-dev/maestro-runner/pkg/logger"
)

// Driver implements core.Driver using WebDriverAgent for iOS.
type Driver struct {
	client *Client
	info   *core.PlatformInfo
	udid   string // Device UDID for simctl commands

	// Parent context for element-finding operations (nil = context.Background())
	ctx context.Context

	// App file path for clearState (uninstall+reinstall)
	appFile string

	// WDA alert action for real device permission handling ("accept", "dismiss", or "")
	alertAction string

	// Timeouts (0 = use defaults)
	findTimeout         int // ms, for required elements
	optionalFindTimeout int // ms, for optional elements

	// Typing speed (0 = use WDA default of 60 keys/sec)
	typingFrequency int

	// Adaptive find-strategy ordering. WDA server-side queries (class
	// chain / predicate string) are fast on native hierarchies but slow
	// and erratic on deep React Native trees: they routinely miss
	// elements the page source clearly contains, charging their full
	// latency (hundreds of ms, sometimes a whole find budget) before
	// every page-source rescue. Each time the WDA strategies miss and the
	// page source then finds the element we count a rescue; after
	// wdaMissFlipThreshold rescues the session flips to page-source-first
	// and pays the query tax no more.
	wdaRescues int

	// Crash-loop detection. When the app under test keeps dying immediately
	// after launch (debug builds, signing mismatch, runtime crash on startup)
	// we get a flood of "app not running" / "session lost" errors. Without
	// this gate, the runner would chew through the full flow-level timeout
	// retrying every step against a dead app.
	appDeathCount    int
	appDeathFirstAt  time.Time
	crashAbortReason string
}

// Crash-loop detection thresholds.
const (
	crashLoopThreshold  = 4               // N app-death errors → abort
	crashLoopTimeWindow = 6 * time.Second // ...within this window
)

// NewDriver creates a new WDA driver.
func NewDriver(client *Client, info *core.PlatformInfo, udid string) *Driver {
	return &Driver{
		client: client,
		info:   info,
		udid:   udid,
		// Default to "" so WDA's alerts monitor is NOT registered at session
		// creation. We rely on PrepareForFlow (core.FlowAware) to set this to
		// "accept"/"dismiss" if the flow has a launchApp step BEFORE
		// EnsureSession runs — see PrepareForFlow below.
		//
		// Rationale: WDA only registers the alerts monitor when
		// defaultAlertAction is in the session-creation capabilities (see
		// FBSessionCommands.m). Setting it later via /appium/settings just
		// changes the value and cannot start the monitor retroactively. The
		// previous "always accept" default ($COMMIT 2702939, Refs #64) fixed
		// permission-dialog auto-handling but also caused WDA to auto-dismiss
		// in-app confirmation alerts ("Discard changes?" etc.). Pre-scanning
		// the flow gives us the right monitor state without that regression
		// and matches upstream maestro's behavior (SystemPermissionHelper
		// short-circuits when no permissions are configured).
		alertAction: "",
	}
}

// PrepareForFlow implements core.FlowAware. Called once before EnsureSession,
// it scans the flow's steps for a LaunchAppStep and sets d.alertAction to the
// resolved value (so the WDA alerts monitor is registered with the right
// behavior at session creation). Flows without launchApp leave alertAction
// at "", which means no monitor is registered and in-app dialogs aren't
// auto-handled.
func (d *Driver) PrepareForFlow(steps []flow.Step) {
	for _, s := range steps {
		if launchApp, ok := s.(*flow.LaunchAppStep); ok {
			d.alertAction = resolveAlertAction(launchApp.Permissions)
			return
		}
	}
	// No launchApp in this flow — leave alertAction at "" (no auto-handling).
}

// EnsureSession creates a WDA session if one doesn't exist.
// Called by the flow runner before execution starts when the flow has no launchApp step.
// If launchApp runs later, it will replace this session.
func (d *Driver) EnsureSession(appID string) error {
	if d.client.HasSession() {
		return nil
	}
	if err := d.client.CreateSession(appID, d.alertAction); err != nil {
		return fmt.Errorf("failed to create WDA session: %w", err)
	}
	// Disable quiescence to prevent XCTest crashes
	_ = d.client.UpdateSettings(map[string]interface{}{
		"shouldWaitForQuiescence": false,
		"waitForIdleTimeout":      0,
	})
	return nil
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
func (d *Driver) SetFindTimeout(ms int) {
	d.findTimeout = ms
}

// SetOptionalFindTimeout sets the timeout for finding optional elements.
func (d *Driver) SetOptionalFindTimeout(ms int) {
	d.optionalFindTimeout = ms
}

// SetAppFile sets the app file path used for clearState (uninstall+reinstall).
func (d *Driver) SetAppFile(path string) {
	d.appFile = path
}

// SetWaitForIdleTimeout sets the wait for idle timeout.
// Quiescence is disabled by default on iOS because it can cause XCTest crashes
// on apps with continuous animations. It is only enabled when the user explicitly
// sets a timeout > 200ms (the CLI default), indicating they want idle waiting.
// Negative values and 0 disable quiescence. Values 1-200 are a no-op (keep session default).
// Values > 200 enable quiescence — minimum effective value is 200ms.
func (d *Driver) SetWaitForIdleTimeout(ms int) error {
	if ms > 200 {
		return d.client.UpdateSettings(map[string]interface{}{
			"shouldWaitForQuiescence": true,
			"waitForIdleTimeout":      ms,
		})
	}
	if ms <= 0 {
		return d.client.DisableQuiescence()
	}
	// ms 1-200 (default range): keep quiescence disabled (session default)
	return nil
}

// SetTypingFrequency sets the WDA typing speed in keys/sec.
// The value is stored and passed per-request via the frequency parameter
// on SendKeys/ElementSendKeys calls. 0 means use WDA default (60 keys/sec).
func (d *Driver) SetTypingFrequency(freq int) error {
	d.typingFrequency = freq
	return nil
}

// Element finding timeouts (milliseconds).
const (
	DefaultFindTimeout  = 12000 // 12 seconds for required elements
	OptionalFindTimeout = 7000  // 7 seconds for optional elements
	QuickFindTimeout    = 1000  // 1 second for quick checks
)

// Execute runs a single step and returns the result.
func (d *Driver) Execute(step flow.Step) *core.CommandResult {
	start := time.Now()

	// If we've already detected a crash-loop on this driver, every
	// subsequent step short-circuits with the same actionable error.
	// Avoids spamming the user with the same diagnosis on every step.
	if d.crashAbortReason != "" {
		return &core.CommandResult{
			Success:  false,
			Error:    fmt.Errorf("%s", d.crashAbortReason),
			Message:  d.crashAbortReason,
			Duration: time.Since(start),
		}
	}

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
	case *flow.AcceptAlertStep:
		result = d.acceptAlert(s)
	case *flow.DismissAlertStep:
		result = d.dismissAlert(s)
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
	case *flow.SetLocationStep:
		result = d.setLocation(s)
	case *flow.OpenLinkStep:
		result = d.openLink(s)
	case *flow.OpenBrowserStep:
		result = d.openBrowser(s)

	// Wait commands
	case *flow.WaitUntilStep:
		result = d.waitUntil(s)
	case *flow.WaitForAnimationToEndStep:
		result = d.waitForAnimationToEnd(s)

	// Media
	case *flow.TakeScreenshotStep:
		result = d.takeScreenshot(s)

	// Airplane mode
	case *flow.SetAirplaneModeStep:
		result = d.setAirplaneMode(s)
	case *flow.ToggleAirplaneModeStep:
		result = d.toggleAirplaneMode(s)

	// Permissions
	case *flow.SetPermissionsStep:
		result = d.setPermissions(s)

	// Keychain
	case *flow.ClearKeychainStep:
		result = d.clearKeychain(s)

	default:
		result = &core.CommandResult{
			Success: false,
			Error:   fmt.Errorf("unknown step type: %T", step),
			Message: fmt.Sprintf("Step type '%T' is not supported on iOS", step),
		}
	}

	result.Duration = time.Since(start)
	d.trackCrashLoop(result)
	return result
}

// trackCrashLoop counts consecutive "app died on launch" failures and trips a
// circuit-breaker after several within a short window. The follow-up Execute
// calls then short-circuit with a clear error mentioning the most likely
// causes — saves the user from waiting out a flow-level timeout staring at
// "session lost / app not running" errors that all stem from the same root.
func (d *Driver) trackCrashLoop(result *core.CommandResult) {
	if d.crashAbortReason != "" {
		return // already aborted
	}
	if result.Success {
		// Any success resets the counter — the app is alive again.
		d.appDeathCount = 0
		return
	}
	if !isAppDeathError(result) {
		return
	}

	now := time.Now()
	if d.appDeathCount == 0 || now.Sub(d.appDeathFirstAt) > crashLoopTimeWindow {
		d.appDeathFirstAt = now
		d.appDeathCount = 1
		return
	}
	d.appDeathCount++
	if d.appDeathCount >= crashLoopThreshold {
		d.crashAbortReason = "Aborting: the app under test appears to be crashing on launch (" +
			fmt.Sprintf("%d 'app died' / 'session lost' errors in %.1fs).\n",
				d.appDeathCount, now.Sub(d.appDeathFirstAt).Seconds()) +
			"Common causes on iOS:\n" +
			"  • Flutter debug build — rebuild with `flutter build ios --release` or `--profile`.\n" +
			"  • Code-signing / provisioning mismatch — re-sign with the team ID passed via --team-id.\n" +
			"  • App crashes immediately on startup — check device logs with `idevicesyslog` (real device)\n" +
			"    or `xcrun simctl spawn booted log stream` (simulator).\n"
		log.Printf("[wda] %s", d.crashAbortReason)
	}
}

// isAppDeathError matches result messages / error texts that indicate the
// app under test is no longer running. Patterns drawn from real WDA failure
// modes observed in #38 and similar repros.
func isAppDeathError(result *core.CommandResult) bool {
	if result == nil {
		return false
	}
	combined := result.Message
	if result.Error != nil {
		combined += " " + result.Error.Error()
	}
	combined = strings.ToLower(combined)

	signals := []string{
		"application is not in foreground",
		"application is not running",
		"app is not running",
		"application died",
		"session does not exist",
		"session is not started",
		"invalid session id",
		"could not start app",
		"failed to launch",
		"no such session",
		"connection reset",
		"connection refused",
	}
	for _, s := range signals {
		if strings.Contains(combined, s) {
			return true
		}
	}
	return false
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

	return state
}

// readableFields are the selector fields wda matches; its source carries no
// checked, and focused only on tvOS.
var readableFields = flow.SelectorFieldSet(
	"text", "id", "width", "height", "tolerance", "enabled", "selected", "index",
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

// findElement finds an element using a selector with polling.
func (d *Driver) findElement(sel flow.Selector, optional bool, stepTimeoutMs int) (*core.ElementInfo, error) {
	timeout := d.calculateTimeout(optional, stepTimeoutMs)
	ctx, cancel := context.WithTimeout(d.parentContext(), timeout)
	defer cancel()

	return d.findElementWithContext(ctx, sel)
}

// wdaMissFlipThreshold is the number of WDA-strategy misses rescued by the
// page source before the session flips to page-source-first ordering.
const wdaMissFlipThreshold = 3

// pageSourceFirst reports whether finds should consult the page source
// before the WDA server-side query strategies (see Driver.wdaRescues).
func (d *Driver) pageSourceFirst() bool {
	return d.wdaRescues >= wdaMissFlipThreshold
}

// noteWDARescue records that the WDA strategies missed an element the page
// source then found. Logs once at the moment the ordering flips.
func (d *Driver) noteWDARescue() {
	d.wdaRescues++
	if d.wdaRescues == wdaMissFlipThreshold {
		logger.Info("[wda] page source rescued %d WDA-query misses — switching to page-source-first element finding for this session", d.wdaRescues)
	}
}

// findElementWithContext finds an element using context for deadline management.
func (d *Driver) findElementWithContext(ctx context.Context, sel flow.Selector) (*core.ElementInfo, error) {
	// WDA strategies + page source, adaptively ordered
	wda := wdaReads(sel)
	return d.poll(ctx, 50*time.Millisecond, func() (*core.ElementInfo, error) {
		psFirst := d.pageSourceFirst() || !wda

		var psErr error
		if psFirst {
			info, err := d.findElementByPageSourceOnce(sel)
			if err == nil {
				return info, nil
			}
			psErr = err
		}

		if wda {
			if info, err := d.findElementByWDA(sel); err == nil {
				return info, nil
			}
		}

		if !psFirst {
			info, err := d.findElementByPageSourceOnce(sel)
			if err == nil {
				d.noteWDARescue()
				return info, nil
			}
			psErr = err
		}
		return nil, psErr
	})
}

// lateReadCap is how long past its timeout a wait may still run for a read to
// complete: time for the read in flight and for the one after it.
var lateReadCap = 120 * time.Second

// errNoRead marks a wait that ended with no completed read to judge by.
var errNoRead = errors.New("no read of the screen completed")

// poll calls read until it returns an element, or ctx's deadline passes. It is
// the one place a wait gives up, and it holds the rule: a wait fails as unmet
// only on a completed read: one that matched nothing (flow.ErrNoMatch) or found
// what waitGone wants gone (errStillVisible). A read in flight at the deadline is judged by its answer;
// if it failed, one more is made. Every request ends by lateReadCap past the
// deadline, and a wait still without a completed read then fails with errNoRead.
func (d *Driver) poll(ctx context.Context, pause time.Duration, read func() (*core.ElementInfo, error)) (*core.ElementInfo, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return nil, fmt.Errorf("a wait needs a deadline")
	}
	d.client.endBy = deadline.Add(lateReadCap)
	defer func() { d.client.endBy = time.Time{} }()

	for {
		if err := d.parentContext().Err(); err != nil {
			return nil, err
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, ctx.Err()
		}
		last := !time.Now().Before(deadline)
		info, err := read()
		if err == nil {
			return info, nil
		}
		if !time.Now().Before(deadline) {
			if errors.Is(err, flow.ErrNoMatch) || errors.Is(err, errStillVisible) {
				return nil, fmt.Errorf("%w: %w", context.DeadlineExceeded, err)
			}
			if last {
				return nil, fmt.Errorf("%w: %w", errNoRead, err)
			}
			logger.Warn("[wda] the read in flight at the deadline failed (%v), reading once more", err)
		}
		time.Sleep(pause)
	}
}

// wdaReads reports whether findElementByWDA reads every field sel sets; any other selector goes to the page source.
func wdaReads(sel flow.Selector) bool {
	return flow.OnlyFields(sel, "id", "text", "enabled", "selected")
}

// findElementForTap finds an element using a strategy optimized for tap actions.
// For text selectors, it tries interactive element types first (TextField, SecureTextField, Button),
// then falls back to generic text matching with clickable parent lookup via page source.
func (d *Driver) findElementForTap(sel flow.Selector, optional bool, stepTimeoutMs int) (*core.ElementInfo, error) {
	// Text and states alone take the smart strategy, whose queries match text alone; the rest route as every find does.
	if sel.Text != "" && flow.OnlyFields(sel, "text", "enabled", "selected") {
		timeout := d.calculateTimeout(optional, stepTimeoutMs)
		ctx, cancel := context.WithTimeout(d.parentContext(), timeout)
		defer cancel()
		return d.findElementForTapWithContext(ctx, sel)
	}
	return d.findElement(sel, optional, stepTimeoutMs)
}

// stabilizeFrame re-resolves sel until two consecutive resolutions agree on
// the element's frame, then returns the settled resolution. XCUITest reports
// an element's CURRENT on-screen frame, so a tree captured while a screen
// transition is mid-flight yields coordinates that are stale by the time the
// synthesized touch lands — the touch hits whatever settles INTO that point
// instead of the target. When the squatter is inert the tap is silently
// lost; when it's interactive the tap performs a different action entirely
// (2026-08-02: a bottom sheet's mid-slide-up segmented-control frame put the
// tap on the date picker's year wheel two rows up — the "tap" re-anchored a
// recurring series two years into the past).
//
// Bounded and fail-open: on timeout or repeated resolution errors it returns
// the best resolution it has rather than failing the step — the guard must
// never make a previously-passing tap fail.
func (d *Driver) stabilizeFrame(sel flow.Selector, info *core.ElementInfo) *core.ElementInfo {
	if sel.IsEmpty() || info == nil || info.Bounds.Width <= 0 {
		return info
	}
	resolve := d.findElementByPageSourceOnce
	byID := false
	deadline := time.Now().Add(2500 * time.Millisecond)
	prev := info
	errStreak := 0
	for time.Now().Before(deadline) {
		next, err := resolve(sel)
		if err != nil {
			// A selector resolvable only via WDA predicate queries (not page
			// source) would never converge here — after two consecutive
			// misses settle on the found element's own rect, and bail if
			// that cannot be read either.
			errStreak++
			if errStreak >= 2 {
				if byID || prev.ID == "" {
					return prev
				}
				byID, errStreak = true, 0
				found := *prev
				resolve = func(flow.Selector) (*core.ElementInfo, error) {
					x, y, w, h, err := d.client.ElementRect(found.ID)
					if err != nil {
						return nil, err
					}
					next := found
					next.Bounds = core.Bounds{X: x, Y: y, Width: w, Height: h}
					return &next, nil
				}
				continue
			}
			time.Sleep(60 * time.Millisecond)
			continue
		}
		errStreak = 0
		if next.Bounds == prev.Bounds {
			return next
		}
		logger.Debug("stabilizeFrame: %s moved (%d,%d %dx%d)->(%d,%d %dx%d), waiting for settle",
			sel.Describe(), prev.Bounds.X, prev.Bounds.Y, prev.Bounds.Width, prev.Bounds.Height,
			next.Bounds.X, next.Bounds.Y, next.Bounds.Width, next.Bounds.Height)
		prev = next
		time.Sleep(60 * time.Millisecond)
	}
	logger.Debug("stabilizeFrame: %s did not settle within window; using last frame", sel.Describe())
	return prev
}

// findElementForTapWithContext implements the smart tap element finding strategy.
// Tries interactive WDA queries first (TextField, SecureTextField, Button), then falls back
// to generic predicate to check if text exists, and finally page source with clickable parent lookup.
func (d *Driver) findElementForTapWithContext(ctx context.Context, sel flow.Selector) (*core.ElementInfo, error) {
	stateFilter := buildStateFilter(sel)

	return d.poll(ctx, 0, func() (*core.ElementInfo, error) {
		// Adaptive ordering (see findElementWithContext): once the
		// session has flipped to page-source-first, consult it before
		// the WDA query strategies — its clickable-parent lookup is the
		// strategy that ends up matching on RN trees anyway.
		if d.pageSourceFirst() {
			if info, err := d.findElementByPageSourceOnce(sel); err == nil {
				return info, nil
			}
		}

		// Step 1: Try interactive element types first (TextField, SecureTextField, Button)
		if info, err := d.findInteractiveElementByWDA(sel, stateFilter); err == nil {
			return info, nil
		}

		// Step 2a: Try exact-match predicate first.
		// This prevents "Password" from matching "Forgot Password?" etc.
		exactPredicate := fmt.Sprintf("(label == '%s' OR name == '%s' OR value == '%s')%s",
			sel.Text, sel.Text, sel.Text, stateFilter)
		exactElemID, _ := d.client.FindElement("predicate string", exactPredicate)

		// If exact predicate found element, try getElementInfo directly — avoids
		// a full page source fetch when the element is already identified.
		if exactElemID != "" {
			if info, err := d.getElementInfo(exactElemID); err == nil {
				return info, nil
			}
		}

		// Step 2b: Check if text exists via substring WDA predicate
		predicateBase := fmt.Sprintf("label CONTAINS[c] '%s' OR name CONTAINS[c] '%s' OR value CONTAINS[c] '%s'",
			sel.Text, sel.Text, sel.Text)
		predicate := "(" + predicateBase + ")" + stateFilter
		containsElemID, _ := d.client.FindElement("predicate string", predicate)

		// Step 3: page source with parent lookup, whether or not the text was found
		info, psErr := d.findElementByPageSourceOnce(sel)
		if psErr == nil {
			return info, nil
		}

		// Step 4: Page source failed (e.g. quiescence error) — use the contains predicate element.
		if containsElemID != "" {
			if info, err := d.getElementInfo(containsElemID); err == nil {
				return info, nil
			}
		}
		return nil, psErr
	})
}

// findInteractiveElementByWDA tries WDA queries for interactive element types in parallel.
func (d *Driver) findInteractiveElementByWDA(sel flow.Selector, stateFilter string) (*core.ElementInfo, error) {
	type queryResult struct {
		elemID string
		err    error
		prio   int // lower = higher priority (TextField > SecureTextField > Button > fallback predicate)
	}

	textFieldChain := fmt.Sprintf("**/XCUIElementTypeTextField[`(label CONTAINS[c] '%s' OR value CONTAINS[c] '%s' OR placeholderValue CONTAINS[c] '%s')%s`]", sel.Text, sel.Text, sel.Text, stateFilter)
	secureFieldChain := fmt.Sprintf("**/XCUIElementTypeSecureTextField[`(label CONTAINS[c] '%s' OR value CONTAINS[c] '%s' OR placeholderValue CONTAINS[c] '%s')%s`]", sel.Text, sel.Text, sel.Text, stateFilter)
	buttonChain := fmt.Sprintf("**/XCUIElementTypeButton[`(label ==[c] '%s' OR name ==[c] '%s')%s`]", sel.Text, sel.Text, stateFilter)

	// Fallback: combined predicate for all interactive types.
	// Class chain can fail due to quiescence while predicate queries may succeed.
	fallbackPred := fmt.Sprintf(
		"((type == 'XCUIElementTypeTextField' OR type == 'XCUIElementTypeSecureTextField' OR type == 'XCUIElementTypeSearchField') AND (label CONTAINS[c] '%s' OR value CONTAINS[c] '%s')) OR (type == 'XCUIElementTypeButton' AND (label ==[c] '%s' OR name ==[c] '%s'))",
		sel.Text, sel.Text, sel.Text, sel.Text,
	)
	if stateFilter != "" {
		fallbackPred = fmt.Sprintf("(%s)%s", fallbackPred, stateFilter)
	}

	queries := []struct {
		strategy string
		value    string
		prio     int
	}{
		{"class chain", textFieldChain, 0},
		{"class chain", secureFieldChain, 1},
		{"class chain", buttonChain, 2},
		{"predicate string", fallbackPred, 3},
	}

	ch := make(chan queryResult, len(queries))
	for _, q := range queries {
		go func(strategy, value string, prio int) {
			elemID, err := d.client.FindElement(strategy, value)
			if err != nil || elemID == "" {
				ch <- queryResult{"", err, prio}
				return
			}
			ch <- queryResult{elemID, nil, prio}
		}(q.strategy, q.value, q.prio)
	}

	var bestID string
	bestPrio := len(queries) // higher than any valid prio
	for i := 0; i < len(queries); i++ {
		r := <-ch
		if r.err == nil && r.elemID != "" && r.prio < bestPrio {
			bestID = r.elemID
			bestPrio = r.prio
		}
	}

	if bestID != "" {
		return d.getElementInfo(bestID)
	}

	return nil, fmt.Errorf("no interactive element found via WDA")
}

// calculateTimeout returns the appropriate timeout duration.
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

// findElementOnce finds an element with a single attempt (no polling).
// Used by waitUntil which has its own polling loop with context.
func (d *Driver) findElementOnce(sel flow.Selector) (*core.ElementInfo, error) {
	if !wdaReads(sel) {
		return d.findElementByPageSourceOnce(sel)
	}

	// Adaptive ordering (see findElementWithContext): on RN-like trees the
	// page source is both faster and more truthful than the WDA queries.
	// The WDA query stays as fallback either way — system alerts
	// (springboard) are visible to it but absent from the app's /source.
	if d.pageSourceFirst() {
		info, psErr := d.findElementByPageSourceOnce(sel)
		if psErr == nil {
			return info, nil
		}
		info, err := d.findElementByWDA(sel)
		if err != nil {
			if !errors.Is(psErr, flow.ErrNoMatch) {
				return nil, psErr // the page source did not answer, so a WDA miss is not absence
			}
			return nil, err
		}
		if info.MatchNote != "" {
			// Bounds-override match that the page source does not back up:
			// almost certainly a stale frame for a dismissed-but-mounted
			// view (see corroboration rationale below).
			return nil, staleOverrideError(psErr)
		}
		return info, nil
	}

	// Single attempt with WDA
	if info, err := d.findElementByWDA(sel); err == nil {
		if info.MatchNote == "" {
			return info, nil
		}
		// The match was rescued by the bounds-override (XCUITest reported
		// displayed=false but the frame looked in-viewport). XCUITest query
		// snapshots can serve STALE frames for dismissed-but-still-mounted
		// views — e.g. RN bottom sheets keep their tree mounted when
		// toggled closed — so an override-rescued match may be a view the
		// user can no longer see. That breaks negative assertions
		// (assertNotVisible / waitUntil notVisible), which poll this
		// function and then report a dismissed element as forever-visible.
		// The page source is authoritative for those views (dismissed
		// sheets drop out of /source entirely): corroborate before
		// reporting the element visible.
		psInfo, psErr := d.findElementByPageSourceOnce(sel)
		if psErr == nil {
			return psInfo, nil
		}
		return nil, staleOverrideError(psErr)
	}

	if info, err := d.findElementByPageSourceOnce(sel); err == nil {
		d.noteWDARescue()
		return info, nil
	} else {
		return nil, err
	}
}

// staleOverrideError is the answer for a stale-bounds override match: absent only when the page source found no match.
func staleOverrideError(psErr error) error {
	if errors.Is(psErr, flow.ErrNoMatch) {
		return fmt.Errorf("element matched only via stale-bounds override and is absent from page source: %w", psErr)
	}
	return psErr
}

// rescueNote returns a non-empty match note when elem was accepted only
// because it hosts visible descendants (XCUITest marked the container itself
// visible="false"). Empty for normal matches.
func rescueNote(elem *ParsedElement) string {
	if elem.Displayed {
		return ""
	}
	return "XCUITest reported visible=false but bounds within screen viewport — accepted"
}

// selectorLog returns a compact string describing a selector for log lines.
func selectorLog(sel flow.Selector) string {
	if sel.ID != "" {
		return fmt.Sprintf("id=%q", sel.ID)
	}
	if sel.Text != "" {
		return fmt.Sprintf("text=%q", sel.Text)
	}
	return sel.Describe()
}

// buildStateFilter builds WDA predicate conditions for state filters.
// Returns empty string if no state filters are set.
func buildStateFilter(sel flow.Selector) string {
	var conditions []string
	if sel.Enabled != nil {
		if *sel.Enabled {
			conditions = append(conditions, "enabled == true")
		} else {
			conditions = append(conditions, "enabled == false")
		}
	}
	if sel.Selected != nil {
		if *sel.Selected {
			conditions = append(conditions, "selected == true")
		} else {
			conditions = append(conditions, "selected == false")
		}
	}
	if len(conditions) == 0 {
		return ""
	}
	return " AND " + strings.Join(conditions, " AND ")
}

// findElementByWDA attempts to find an element using WDA strategies (single attempt).
// Used primarily by assertions — tries generic predicate first since most asserts
// target StaticText/labels, not TextFields. Tap actions use findElementForTap instead.
func (d *Driver) findElementByWDA(sel flow.Selector) (*core.ElementInfo, error) {
	if findTiming {
		t0 := time.Now()
		defer func() {
			logger.Info("[timing] wda query=%dms sel=%s", time.Since(t0).Milliseconds(), selectorLog(sel))
		}()
	}
	stateFilter := buildStateFilter(sel)

	// Combined id + text: BOTH must match the same element (AND semantics,
	// matching upstream Maestro and this driver's own page-source path in
	// matchesSelector). Falling back to single-field queries here would
	// silently change which element matches: an id-only query returns the
	// first id match regardless of text (wrong row in lists), and a
	// text-only fallback matches elements the id was meant to exclude
	// (breaking negative assertions like assertNotVisible id+text).
	if sel.ID != "" && sel.Text != "" {
		idOp := "CONTAINS"
		if flow.LooksLikeRegex(sel.ID) {
			idOp = "MATCHES"
		}
		query := fmt.Sprintf("**/XCUIElementTypeAny[`name %s '%s' AND (label CONTAINS[c] '%s' OR value CONTAINS[c] '%s')%s`]",
			idOp, sel.ID, sel.Text, sel.Text, stateFilter)
		elemID, err := d.client.FindElement("class chain", query)
		if err != nil {
			// No single-field fallback: the page-source path (which ANDs
			// correctly and handles regex text) is the caller's next step.
			return nil, err
		}
		return d.getElementInfo(elemID)
	}

	// Try class chain for accessibility ID
	if sel.ID != "" {
		// Use CONTAINS for literal IDs, MATCHES for regex patterns
		op := "CONTAINS"
		if flow.LooksLikeRegex(sel.ID) {
			op = "MATCHES"
		}
		query := fmt.Sprintf("**/XCUIElementTypeAny[`name %s '%s'%s`]", op, sel.ID, stateFilter)
		elemID, err := d.client.FindElement("class chain", query)
		if err == nil {
			return d.getElementInfo(elemID)
		}
		if !errors.Is(err, flow.ErrNoMatch) {
			return nil, err
		}
	}

	if sel.Text != "" {
		// Try generic predicate first — most assertions target StaticText/labels,
		// so this avoids 3 wasted type-specific queries (TextField, SecureTextField, Button)
		predicateBase := fmt.Sprintf("label CONTAINS[c] '%s' OR name CONTAINS[c] '%s' OR value CONTAINS[c] '%s'",
			sel.Text, sel.Text, sel.Text)
		predicate := "(" + predicateBase + ")" + stateFilter
		elemID, err := d.client.FindElement("predicate string", predicate)
		if err != nil {
			return nil, err
		}
		return d.getElementInfo(elemID)
	}

	return nil, fmt.Errorf("element not found via WDA: %w", flow.ErrNoMatch)
}

// getElementInfo gets element info from WDA element ID.
// Fetches text, rect, displayed status, and element name in parallel for speed.
//
// Visibility policy: XCUITest's `displayed` flag is unreliable on React Native
// testID-bearing wrappers — it returns false even when the visible content
// paints at the same bounds via a sibling node. Rather than trust the flag,
// we apply a single bounds-based rule that works for tap / type / assertVisible
// alike:
//   - displayed=true → accept (XCUITest agrees, no override needed)
//   - displayed=false AND bounds are within the screen viewport (>=10% visible)
//     → accept, set MatchNote noting we overrode XCUITest's opinion based on bounds
//   - displayed=false AND bounds are off-screen → reject (genuinely not visible)
func (d *Driver) getElementInfo(elemID string) (*core.ElementInfo, error) {
	info := &core.ElementInfo{
		ID:      elemID,
		Enabled: true, // WDA doesn't have separate enabled check
	}

	var (
		text                               string
		elemName                           string
		x, y, w, h                         int
		displayed                          bool
		textErr, rectErr, dispErr, nameErr error
		wg                                 sync.WaitGroup
	)

	wg.Add(4)
	go func() {
		defer wg.Done()
		text, textErr = d.client.ElementText(elemID)
	}()
	go func() {
		defer wg.Done()
		x, y, w, h, rectErr = d.client.ElementRect(elemID)
	}()
	go func() {
		defer wg.Done()
		displayed, dispErr = d.client.ElementDisplayed(elemID)
	}()
	go func() {
		defer wg.Done()
		elemName, nameErr = d.client.ElementName(elemID)
	}()
	wg.Wait()

	// An element any read says is gone is not found: it left the tree after
	// the query matched it (a sheet closing mid-poll). Reporting it found
	// made `notVisible` wait out its deadline on a vanished element.
	for _, err := range []error{dispErr, rectErr, textErr, nameErr} {
		if errors.Is(err, flow.ErrNoMatch) {
			return nil, fmt.Errorf("element left the tree after it matched: %w", err)
		}
		// A request that got no answer read nothing, so it finds nothing.
		if unanswered := (*url.Error)(nil); errors.As(err, &unanswered) {
			return nil, err
		}
	}
	if textErr == nil {
		info.Text = text
	}
	if rectErr == nil {
		info.Bounds = core.Bounds{X: x, Y: y, Width: w, Height: h}
	}
	if nameErr == nil {
		info.Class = elemName
	}
	info.Visible = dispErr == nil && displayed

	if dispErr == nil && !displayed {
		// XCUITest says off-screen. Check bounds geometrically — if they're
		// inside the viewport, override XCUITest and accept the element with
		// a MatchNote so the report records the override.
		// Not displayed and no bounds to override that is absent; a failed screen-size read is a real error.
		if rectErr != nil {
			return nil, fmt.Errorf("element exists but is not visible on screen (no bounds: %v): %w", rectErr, flow.ErrNoMatch)
		}
		screenW, screenH, sErr := d.screenSize()
		if sErr != nil {
			return nil, fmt.Errorf("element is not displayed and the screen size is unavailable: %w", sErr)
		}
		if info.Bounds.VisiblePercentage(screenW, screenH) < 0.1 {
			return nil, fmt.Errorf("element exists but is not visible on screen (bounds outside viewport): %w", flow.ErrNoMatch)
		}
		info.MatchNote = fmt.Sprintf(
			"XCUITest displayed=false but bounds (%d,%d %dx%d) within viewport %dx%d — proceeding",
			info.Bounds.X, info.Bounds.Y, info.Bounds.Width, info.Bounds.Height, screenW, screenH,
		)
		logger.Info("[wda] elemID=%s — %s", elemID, info.MatchNote)
	}

	return info, nil
}

// findElementByPageSourceOnce performs a single page source search.
var findTiming = os.Getenv("MR_FIND_TIMING") == "1"

// existsInFullTree reports whether any element in the FULL accessibility
// tree matches sel — including off-screen elements (no FilterOutOfBounds).
// One /source fetch, one in-memory scan, no scrolling or polling. This is
// the right primitive for "does this element exist at all" existence
// checks (e.g. assertNotVisible of a list row that may be scrolled below
// the fold), where the on-screen-only bounds filter would otherwise miss
// it and report a false absence.
func (d *Driver) existsInFullTree(sel flow.Selector) (bool, error) {
	pageSource, err := d.client.Source()
	if err != nil {
		return false, err
	}
	allElements, err := ParsePageSource(pageSource)
	if err != nil {
		return false, err
	}
	// NB: no FilterOutOfBounds — we want the whole tree.
	_, err = flow.Resolve(pageTree(allElements), sel)
	if errors.Is(err, flow.ErrNoMatch) {
		return false, nil
	}
	return err == nil, err
}

func (d *Driver) findElementByPageSourceOnce(sel flow.Selector) (*core.ElementInfo, error) {
	t0 := time.Now()
	pageSource, err := d.client.Source()
	tFetch := time.Since(t0)
	if err != nil {
		if findTiming {
			logger.Info("[timing] source fetch FAILED after %dms: %v", tFetch.Milliseconds(), err)
		}
		return nil, err
	}

	t1 := time.Now()
	allElements, err := ParsePageSource(pageSource)
	tParse := time.Since(t1)
	if findTiming {
		logger.Info("[timing] source fetch=%dms (%dKB) parse=%dms elements=%d sel=%s",
			tFetch.Milliseconds(), len(pageSource)/1024, tParse.Milliseconds(), len(allElements), selectorLog(sel))
	}
	if err != nil {
		return nil, err
	}

	// Filter out off-screen elements — page source XML includes elements
	// from the full accessibility tree, not just the visible viewport.
	if w, h, err := d.screenSize(); err == nil {
		allElements = FilterOutOfBounds(allElements, w, h)
	}

	// XCUITest's `visible="false"` is unreliable on React Native testID-bearing
	// wrappers — it can return false even when bounds host visible sibling
	// content. We rely on bounds (already enforced by FilterOutOfBounds above)
	// rather than XCUITest's opinion. When accepting a visible="false" element
	// we tag a MatchNote so the report records the override (see rescueNote).
	selected, err := flow.Resolve(pageTree(allElements), sel)
	if err != nil {
		return nil, err
	}

	// If the matched element has no usable bounds of its own (some RN text
	// nodes report 0x0), walk up to a clickable parent for tap coordinates.
	// When the match HAS valid bounds, tap its own center: it matched the
	// selector for a reason, and its center already lies inside any
	// clickable ancestor. Unconditional promotion retargets taps — e.g. a
	// 27x27 checkbox labeled "Complete X" promoted to its row Button taps
	// the row center and opens the row's edit screen instead of toggling.
	clickableElem := selected
	if selected.Bounds.Width <= 0 || selected.Bounds.Height <= 0 {
		clickableElem = GetClickableElement(selected)
	}

	info := &core.ElementInfo{
		Text:    selected.Label,
		Bounds:  clickableElem.Bounds,
		Enabled: selected.Enabled,
		Visible: selected.Displayed,
	}
	if note := rescueNote(selected); note != "" {
		info.MatchNote = note
		logger.Info("[wda] %s: %s", selectorLog(sel), note)
	}
	return info, nil
}

// successResult creates a success result.
func successResult(msg string, elem *core.ElementInfo) *core.CommandResult {
	return core.SuccessResult(msg, elem)
}

func errorResult(err error, msg string) *core.CommandResult {
	if errors.Is(err, errNoRead) {
		msg = "No read completed, so this is unknown: " + msg
	}
	return core.ErrorResult(err, msg)
}
