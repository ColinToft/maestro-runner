package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
	"github.com/devicelab-dev/maestro-runner/pkg/jsengine"
)

// envVarPattern matches ALL_CAPS identifiers that look like env variables
var envVarPattern = regexp.MustCompile(`\b([A-Z][A-Z0-9_]{2,})\b`)

// ScriptEngine handles JavaScript execution and variable management.
type ScriptEngine struct {
	js        *jsengine.Engine
	variables map[string]string
	flowDir   string // Directory of current flow (for resolving relative paths)
}

// NewScriptEngine creates a new script engine.
func NewScriptEngine() *ScriptEngine {
	return &ScriptEngine{
		js:        jsengine.New(),
		variables: make(map[string]string),
	}
}

// Close cleans up the script engine.
func (se *ScriptEngine) Close() {
	if se.js != nil {
		se.js.Close()
	}
}

// SetFlowDir sets the current flow directory for relative path resolution.
func (se *ScriptEngine) SetFlowDir(dir string) {
	se.flowDir = dir
}

// SetVariable sets a variable in both Go map and JS engine.
func (se *ScriptEngine) SetVariable(name, value string) {
	se.variables[name] = value
	se.js.SetVariable(name, value)
}

// SetVariables sets multiple variables.
func (se *ScriptEngine) SetVariables(vars map[string]string) {
	for k, v := range vars {
		se.SetVariable(k, v)
	}
}

// ImportSystemEnv imports system environment variables into the script engine.
// Only imports variables matching the pattern (uppercase with underscores).
func (se *ScriptEngine) ImportSystemEnv() {
	for _, env := range os.Environ() {
		parts := strings.SplitN(env, "=", 2)
		if len(parts) == 2 {
			name := parts[0]
			value := parts[1]
			// Import if it matches env var pattern (uppercase like THING, MY_VAR)
			if envVarPattern.MatchString(name) {
				se.SetVariable(name, value)
			}
		}
	}
}

// GetVariable returns a variable value.
func (se *ScriptEngine) GetVariable(name string) string {
	return se.variables[name]
}

// SetPlatform sets the platform in the JS engine.
func (se *ScriptEngine) SetPlatform(platform string) {
	se.js.SetPlatform(platform)
}

// SetCopiedText sets the copied text in the JS engine.
func (se *ScriptEngine) SetCopiedText(text string) {
	se.js.SetCopiedText(text)
}

// GetCopiedText returns the stored copied text.
func (se *ScriptEngine) GetCopiedText() string {
	return se.js.GetCopiedText()
}

// GetOutput returns the JS output variables.
func (se *ScriptEngine) GetOutput() map[string]interface{} {
	return se.js.GetOutput()
}

// SyncOutputToVariables copies JS output back to variables.
func (se *ScriptEngine) SyncOutputToVariables() {
	for k, v := range se.js.GetOutput() {
		se.SetVariable(k, fmt.Sprintf("%v", v))
	}
}

// ExpandVariables expands ${expr} and $VAR syntax in text.
func (se *ScriptEngine) ExpandVariables(text string) string {
	// First pass: JS engine for ${expression} syntax
	result, err := se.js.ExpandVariables(text)
	if err == nil {
		text = result
	}

	// Second pass: expand $VAR syntax (without braces)
	// Sort by length (longest first) to avoid partial matches
	names := make([]string, 0, len(se.variables))
	for name := range se.variables {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		return len(names[i]) > len(names[j])
	})

	for _, name := range names {
		value := se.variables[name]
		text = expandDollarVar(text, name, value)
	}

	return text
}

// expandDollarVar replaces $VAR with value, checking word boundaries.
func expandDollarVar(text, name, value string) string {
	pattern := "$" + name
	idx := 0
	for {
		pos := strings.Index(text[idx:], pattern)
		if pos == -1 {
			break
		}
		pos += idx

		// Check if followed by alphanumeric (would be different variable)
		endPos := pos + len(pattern)
		if endPos < len(text) {
			next := text[endPos]
			if (next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') ||
				(next >= '0' && next <= '9') || next == '_' {
				idx = endPos
				continue
			}
		}

		// Replace
		text = text[:pos] + value + text[endPos:]
		idx = pos + len(value)
	}
	return text
}

// RunScript executes a JavaScript script.
//
// The user's script body runs inside an IIFE so that top-level `const`/`let`/
// `var`/`function` declarations are function-scoped to this invocation. This
// matches Maestro CLI semantics (each runScript gets a fresh scope) and
// avoids the `SyntaxError: Identifier 'foo' has already been declared`
// collision that hits any flow that runs the same script — or two scripts
// declaring the same name — more than once (issue #70). State that should
// outlive a single runScript call still goes through the global `output`
// bag, exactly as documented.
func (se *ScriptEngine) RunScript(script string, env map[string]string) error {
	// Expand variables in script
	script = se.ExpandVariables(script)

	// Apply env variables
	for k, v := range env {
		se.SetVariable(k, v)
	}

	// Pre-define potential env variables as undefined to avoid ReferenceError.
	// This matches Maestro's behavior where undefined variables are falsy rather than errors.
	matches := envVarPattern.FindAllString(script, -1)
	for _, name := range matches {
		se.js.DefineUndefinedIfMissing(name)
	}

	// Execute the user script inside an IIFE for fresh-scope semantics.
	// The leading newline preserves source-line numbers in error messages.
	wrapped := "(function(){\n" + script + "\n})()"
	if err := se.js.RunScript(wrapped); err != nil {
		return err
	}

	// Sync output back to variables
	se.SyncOutputToVariables()
	return nil
}

// EvalCondition evaluates a script condition and returns true/false.
func (se *ScriptEngine) EvalCondition(script string) (bool, error) {
	// A script that is one whole ${...} is that expression; one that
	// interpolates ${...} among other text is evaluated as interpolated.
	if body := extractJS(script); strings.Contains(body, "${") {
		script = se.ExpandVariables(script)
	} else {
		script = body
	}
	// Expand any remaining $VAR style variables
	script = se.expandDollarVars(script)

	// Pre-define potential env variables as undefined to avoid ReferenceError
	matches := envVarPattern.FindAllString(script, -1)
	for _, name := range matches {
		se.js.DefineUndefinedIfMissing(name)
	}

	value, err := se.js.EvalToJSString(script)
	if err != nil {
		return false, err
	}
	return conditionHolds(value), nil
}

// conditionHolds is Maestro's truthiness for a condition script's value as a
// string (Orchestra.evaluateCondition): blank, "false" in any case, exactly
// "undefined" or "null", and any number equal to 0 are false; all else true.
func conditionHolds(value string) bool {
	if strings.TrimSpace(value) == "" || strings.EqualFold(value, "false") || value == "undefined" || value == "null" {
		return false
	}
	if n, err := strconv.ParseFloat(value, 64); err == nil && n == 0 {
		return false
	}
	return true
}

// ResolvePath resolves a relative path against the flow directory.
func (se *ScriptEngine) ResolvePath(path string) string {
	return resolveFlowPath(se.flowDir, path)
}

// resolveFlowPath resolves path against dir, the directory of the flow that names it.
func resolveFlowPath(dir, path string) string {
	if filepath.IsAbs(path) || dir == "" {
		return path
	}
	return filepath.Join(dir, path)
}

// ============================================
// Step Execution Helpers
// ============================================

// ExecuteDefineVariables handles defineVariables step.
func (se *ScriptEngine) ExecuteDefineVariables(step *flow.DefineVariablesStep) *core.CommandResult {
	for k, v := range step.Env {
		se.SetVariable(k, se.ExpandVariables(v))
	}
	return &core.CommandResult{
		Success: true,
		Message: fmt.Sprintf("Defined %d variable(s)", len(step.Env)),
	}
}

// ExecuteRunScript handles runScript step.
func (se *ScriptEngine) ExecuteRunScript(step *flow.RunScriptStep) *core.CommandResult {
	script := step.ScriptPath()

	// Check if it's a file path (ends with .js)
	if strings.HasSuffix(script, ".js") {
		filePath := se.ResolvePath(script)
		content, err := os.ReadFile(filePath)
		if err != nil {
			return &core.CommandResult{
				Success: false,
				Error:   err,
				Message: fmt.Sprintf("Cannot read script file: %s", filePath),
			}
		}
		script = string(content)
	}

	if err := se.RunScript(script, step.Env); err != nil {
		return &core.CommandResult{
			Success: false,
			Error:   err,
			Message: fmt.Sprintf("Script execution failed: %v", err),
		}
	}

	return &core.CommandResult{
		Success: true,
		Message: "Script executed successfully",
	}
}

// ExecuteEvalScript handles evalScript step.
func (se *ScriptEngine) ExecuteEvalScript(step *flow.EvalScriptStep) *core.CommandResult {
	script := extractJS(step.Script)
	if err := se.js.RunScript(script); err != nil {
		return &core.CommandResult{
			Success: false,
			Error:   err,
			Message: fmt.Sprintf("Eval failed: %v", err),
		}
	}

	// Sync output back to variables
	se.SyncOutputToVariables()

	return &core.CommandResult{
		Success: true,
		Message: "Eval completed",
	}
}

// extractJS extracts JavaScript from ${...} wrapper if present.
// Maestro uses ${...} syntax to indicate JavaScript expressions.
func extractJS(script string) string {
	script = strings.TrimSpace(script)
	if strings.HasPrefix(script, "${") && strings.HasSuffix(script, "}") {
		return script[2 : len(script)-1]
	}
	return script
}

// expandDollarVars expands $VAR syntax (without braces) using stored variables.
func (se *ScriptEngine) expandDollarVars(text string) string {
	// Sort by length (longest first) to avoid partial matches
	names := make([]string, 0, len(se.variables))
	for name := range se.variables {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		return len(names[i]) > len(names[j])
	})

	for _, name := range names {
		value := se.variables[name]
		text = expandDollarVar(text, name, value)
	}

	return text
}

// ExecuteAssertTrue handles assertTrue step.
func (se *ScriptEngine) ExecuteAssertTrue(step *flow.AssertTrueStep) *core.CommandResult {
	result, err := se.EvalCondition(step.Script)
	if err != nil {
		return &core.CommandResult{
			Success: false,
			Error:   err,
			Message: fmt.Sprintf("Assertion evaluation failed: %v", err),
		}
	}

	if !result {
		return &core.CommandResult{
			Success: false,
			Error:   fmt.Errorf("assertion failed"),
			Message: fmt.Sprintf("assertTrue failed: %s", step.Script),
		}
	}

	return &core.CommandResult{
		Success: true,
		Message: "Assertion passed",
	}
}

// ExecuteAssertCondition handles assertCondition step.
func (se *ScriptEngine) ExecuteAssertCondition(ctx context.Context, step *flow.AssertConditionStep, driver core.Driver) *core.CommandResult {
	cond := se.expandCondition(step.Condition)

	// Skip on wrong platform (not a failure)
	if se.conditionRuledOut(cond, driver) {
		return &core.CommandResult{
			Success: true,
			Message: fmt.Sprintf("Skipped on platform %s", driver.GetPlatformInfo().Platform),
		}
	}

	// Check visible condition
	if cond.Visible != nil {
		visibleStep := &flow.AssertVisibleStep{Selector: *cond.Visible}
		visibleStep.TimeoutMs = conditionTimeout(cond, cond.Visible)
		result := driver.Execute(visibleStep)
		if !result.Success {
			return result
		}
	}

	// Check notVisible condition
	if cond.NotVisible != nil {
		notVisibleStep := &flow.AssertNotVisibleStep{Selector: *cond.NotVisible}
		notVisibleStep.TimeoutMs = conditionTimeout(cond, cond.NotVisible)
		result := driver.Execute(notVisibleStep)
		if !result.Success {
			return result
		}
	}

	// Check script condition
	if cond.Script != "" {
		result, err := se.EvalCondition(cond.Script)
		if err != nil {
			return &core.CommandResult{
				Success: false,
				Error:   err,
				Message: fmt.Sprintf("Script condition evaluation failed: %v", err),
			}
		}
		if !result {
			return &core.CommandResult{
				Success: false,
				Error:   fmt.Errorf("script condition returned false"),
				Message: fmt.Sprintf("assertCondition: %s returned false", cond.Script),
			}
		}
	}

	return &core.CommandResult{
		Success: true,
		Message: "Condition passed",
	}
}

// conditionRuledOut reports whether a condition's platform: key, expanded,
// names a platform other than the driver's; such a condition reads nothing else.
func (se *ScriptEngine) conditionRuledOut(cond flow.Condition, driver core.Driver) bool {
	if cond.Platform == "" {
		return false
	}
	info := driver.GetPlatformInfo()
	return info != nil && !strings.EqualFold(se.ExpandVariables(cond.Platform), info.Platform)
}

// CheckCondition evaluates a flow.Condition and returns true if met. It errs
// when the driver completed no read, since the condition is then unknown.
func (se *ScriptEngine) CheckCondition(ctx context.Context, cond flow.Condition, driver core.Driver) (bool, error) {
	cond = se.expandCondition(cond)

	// Check platform (first — no device call needed)
	if se.conditionRuledOut(cond, driver) {
		return false, nil
	}

	// Check visible
	if cond.Visible != nil {
		visibleStep := &flow.AssertVisibleStep{Selector: *cond.Visible}
		visibleStep.TimeoutMs = conditionTimeout(cond, cond.Visible)
		visibleStep.Optional = true
		result := driver.Execute(visibleStep)
		if !result.Success {
			return false, unknownCondition(result)
		}
	}

	// Check notVisible
	if cond.NotVisible != nil {
		notVisibleStep := &flow.AssertNotVisibleStep{Selector: *cond.NotVisible}
		notVisibleStep.TimeoutMs = conditionTimeout(cond, cond.NotVisible)
		notVisibleStep.Optional = true
		result := driver.Execute(notVisibleStep)
		if !result.Success {
			return false, unknownCondition(result)
		}
	}

	// Check script condition
	if cond.Script != "" {
		result, err := se.EvalCondition(cond.Script)
		if err != nil || !result {
			return false, nil
		}
	}

	return true, nil
}

// unknownCondition is the failed result's error when it leaves the condition
// unknown, nil when it says the condition is unmet.
func unknownCondition(result *core.CommandResult) error {
	if errors.Is(result.Error, core.ErrNoRead) {
		return result.Error
	}
	return nil
}

// defaultConditionTimeoutMs is the default budget for evaluating a
// `when:`/`while:` condition when no explicit timeout is given.
//
// A condition is a point-in-time question ("is X on screen right now?"),
// not an assertion that something will appear — Maestro evaluates these
// against the current hierarchy without waiting. Falling through to the
// drivers' OptionalFindTimeout (7s on iOS/WDA) made every false guard in
// a guard-dense suite cost 7s: a `repeat` retry loop with a `when visible`
// guard pays the full timeout on every iteration after the action
// succeeds. One second is enough for a hierarchy round-trip while keeping
// false guards cheap; explicit `timeout:` on the condition or selector
// still overrides.
const defaultConditionTimeoutMs = 500

// conditionTimeout returns the timeout to use for a condition check.
// Priority: 1) Condition.Timeout, 2) Selector.Timeout, 3) defaultConditionTimeoutMs
func conditionTimeout(cond flow.Condition, sel *flow.Selector) int {
	if cond.Timeout > 0 {
		return cond.Timeout
	}
	if sel != nil && sel.Timeout > 0 {
		return sel.Timeout
	}
	return defaultConditionTimeoutMs
}

// withEnvVars applies environment variables and returns a restore function.
// Values are expanded through ExpandVariables to support ${VAR || "default"} syntax.
func (se *ScriptEngine) withEnvVars(env map[string]string) func() {
	oldVars := make(map[string]string)
	for k, v := range env {
		oldVars[k] = se.GetVariable(k)
		se.SetVariable(k, se.ExpandVariables(v))
	}
	return func() {
		for k, v := range oldVars {
			se.SetVariable(k, v)
		}
	}
}

// parseBoolExpr converts the resolved value of an `enabled:` argument into a
// boolean. Accepts "true"/"false", "enabled"/"disabled", "on"/"off",
// "yes"/"no", "1"/"0" (case-insensitive); anything else is treated as false.
func parseBoolExpr(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "enabled", "on", "yes", "1":
		return true
	}
	return false
}

// ParseInt parses an integer from string, supporting variable expansion.
func (se *ScriptEngine) ParseInt(s string, defaultVal int) int {
	s = se.ExpandVariables(s)
	s = strings.ReplaceAll(s, "_", "") // Support 10_000 format
	if val, err := strconv.Atoi(s); err == nil {
		return val
	}
	return defaultVal
}

// ExpandStep returns a copy of step with its variables expanded; step itself
// is never changed, so a step run again reads the variables as they are then.
// A condition is expanded only where it is evaluated: its selectors by
// expandCondition, its platform by conditionRuledOut, its script by EvalCondition.
func (se *ScriptEngine) ExpandStep(step flow.Step) flow.Step {
	step = flow.CopyStep(step)
	flow.ReplaceSelectors(step, se.expandSelector)
	switch s := step.(type) {
	case *flow.InputTextStep:
		s.Text = se.ExpandVariables(s.Text)
	case *flow.ScrollUntilVisibleStep:
		s.Direction = se.ExpandVariables(s.Direction)
	case *flow.SwipeStep:
		s.Direction = se.ExpandVariables(s.Direction)
		s.Start = se.ExpandVariables(s.Start)
		s.End = se.ExpandVariables(s.End)
	case *flow.SetAirplaneModeStep:
		if str, ok := s.EnabledRaw.(string); ok {
			s.Enabled = parseBoolExpr(se.ExpandVariables(str))
		}
	case *flow.LaunchAppStep:
		s.AppID = se.ExpandVariables(s.AppID)
		if s.Arguments != nil {
			args := make(map[string]any, len(s.Arguments))
			for k, v := range s.Arguments {
				if str, ok := v.(string); ok {
					v = se.ExpandVariables(str)
				}
				args[k] = v
			}
			s.Arguments = args
		}
		s.Environment = se.expandMap(s.Environment)
	case *flow.StopAppStep:
		s.AppID = se.ExpandVariables(s.AppID)
	case *flow.KillAppStep:
		s.AppID = se.ExpandVariables(s.AppID)
	case *flow.ClearStateStep:
		s.AppID = se.ExpandVariables(s.AppID)
	case *flow.OpenLinkStep:
		s.Link = se.ExpandVariables(s.Link)
	case *flow.PressKeyStep:
		s.Key = se.ExpandVariables(s.Key)
	case *flow.RunFlowStep:
		s.File = se.ExpandVariables(s.File)
		s.ElseFile = se.ExpandVariables(s.ElseFile)
		s.Env = se.expandMap(s.Env)
	case *flow.RetryStep:
		s.File = se.ExpandVariables(s.File)
	}
	return step
}

// expandMap returns a copy of m with its values expanded; nil stays nil.
func (se *ScriptEngine) expandMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = se.ExpandVariables(v)
	}
	return out
}

// expandCondition returns a copy of cond whose selectors read the variables as they are now.
func (se *ScriptEngine) expandCondition(cond flow.Condition) flow.Condition {
	cond.Visible = se.expandSelector(cond.Visible)
	cond.NotVisible = se.expandSelector(cond.NotVisible)
	return cond
}

// expandSelector expands variables in selector fields and returns a copy.
func (se *ScriptEngine) expandSelector(sel *flow.Selector) *flow.Selector {
	if sel == nil {
		return nil
	}
	// Create a copy to avoid modifying the original
	expanded := *sel
	expanded.Text = se.ExpandVariables(expanded.Text)
	expanded.ID = se.ExpandVariables(expanded.ID)
	expanded.CSS = se.ExpandVariables(expanded.CSS)
	expanded.Index = se.ExpandVariables(expanded.Index)
	expanded.Traits = se.ExpandVariables(expanded.Traits)
	expanded.Point = se.ExpandVariables(expanded.Point)
	expanded.Start = se.ExpandVariables(expanded.Start)
	expanded.End = se.ExpandVariables(expanded.End)
	expanded.Label = se.ExpandVariables(expanded.Label)

	// Expand relative selectors recursively
	expanded.ChildOf = se.expandSelector(sel.ChildOf)
	expanded.Below = se.expandSelector(sel.Below)
	expanded.Above = se.expandSelector(sel.Above)
	expanded.LeftOf = se.expandSelector(sel.LeftOf)
	expanded.RightOf = se.expandSelector(sel.RightOf)
	expanded.ContainsChild = se.expandSelector(sel.ContainsChild)
	expanded.InsideOf = se.expandSelector(sel.InsideOf)
	if len(sel.ContainsDescendants) > 0 {
		expanded.ContainsDescendants = make([]*flow.Selector, len(sel.ContainsDescendants))
		for i, child := range sel.ContainsDescendants {
			expanded.ContainsDescendants[i] = se.expandSelector(child)
		}
	}
	return &expanded
}
