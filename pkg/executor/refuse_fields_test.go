package executor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
	"github.com/devicelab-dev/maestro-runner/pkg/report"
)

// refusalDriver reads text, id and below; it records every step it is given.
func refusalDriver(ran *[]string) *mockDriver {
	return &mockDriver{
		readable: flow.SelectorFieldSet("text", "id", "below"),
		executeFunc: func(step flow.Step) *core.CommandResult {
			*ran = append(*ran, step.Describe())
			for _, sel := range flow.ExtractSelectors(step) {
				if sel.ID == "gate" {
					return &core.CommandResult{Success: false}
				}
			}
			return &core.CommandResult{Success: true}
		},
		platformFunc: func() *core.PlatformInfo { return &core.PlatformInfo{Platform: "ios", DeviceID: "test"} },
	}
}

// runRefusalFlow runs f on driver and returns its result.
func runRefusalFlow(t *testing.T, driver core.Driver, f flow.Flow) FlowResult {
	t.Helper()
	return runRefusalFlowIn(t, t.TempDir(), driver, f)
}

// runRefusalFlowIn runs f on driver, reporting to outDir, and returns its result.
func runRefusalFlowIn(t *testing.T, outDir string, driver core.Driver, f flow.Flow) FlowResult {
	t.Helper()
	runner := New(driver, RunnerConfig{OutputDir: outDir, Artifacts: ArtifactNever, Device: report.Device{ID: "test", Platform: "ios"}})
	result, err := runner.Run(context.Background(), []flow.Flow{f})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	return result.FlowResults[0]
}

// A selector, or a when:/while: condition, that sets a field the driver cannot
// read fails the flow before any step or hook runs, wherever it sits in the
// tree; a subtree whose condition's platform: rules out the device is not read.
func TestRefusalFailsTheFlowBeforeAnyStepRuns(t *testing.T) {
	yes := true
	tap := func(sel flow.Selector) *flow.TapOnStep {
		return &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: sel}
	}
	optional := func(s *flow.TapOnStep) *flow.TapOnStep { s.Optional = true; return s }
	unread := func() *flow.TapOnStep { return tap(flow.Selector{ID: "a", Checked: &yes}) }
	back := func() flow.Step { return &flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}} }
	runFlow := func(when *flow.Condition, steps ...flow.Step) *flow.RunFlowStep {
		return &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, When: when, Steps: steps}
	}
	repeat := func(while flow.Condition, steps ...flow.Step) *flow.RepeatStep {
		return &flow.RepeatStep{BaseStep: flow.BaseStep{StepType: flow.StepRepeat}, Times: "1", While: while, Steps: steps}
	}
	retry := func(max string, steps ...flow.Step) *flow.RetryStep {
		return &flow.RetryStep{BaseStep: flow.BaseStep{StepType: flow.StepRetry}, MaxRetries: max, Steps: steps}
	}
	assertCond := func(c *flow.Condition) flow.Step {
		return &flow.AssertConditionStep{BaseStep: flow.BaseStep{StepType: flow.StepAssertCondition}, Condition: *c}
	}
	checkedOn := func(platform string) *flow.Condition {
		return &flow.Condition{Platform: platform, Visible: &flow.Selector{ID: "a", Checked: &yes}}
	}
	onAndroid := &flow.Condition{Platform: "Android"}
	// gate reads false, so a runFlow on it takes its else branch.
	gate := &flow.Condition{NotVisible: &flow.Selector{ID: "gate"}}
	withElse := func(when *flow.Condition, elseSteps ...flow.Step) *flow.RunFlowStep {
		r := runFlow(when, back())
		r.ElseSteps = elseSteps
		return r
	}
	optionalRun := runFlow(nil, unread())
	optionalRun.Optional = true
	optionalRetry := retry("1", unread())
	optionalRetry.Optional = true

	cases := []struct {
		name       string
		steps      []flow.Step
		onStart    []flow.Step
		onComplete []flow.Step
		refused    bool
	}{
		{"readable selector runs", []flow.Step{tap(flow.Selector{ID: "a", Below: &flow.Selector{Text: "b"}})}, nil, nil, false},
		{"top level, after a step", []flow.Step{back(), unread()}, nil, nil, true},
		{"inside a relative selector", []flow.Step{back(), tap(flow.Selector{ID: "a", Below: &flow.Selector{ID: "b", Focused: &yes}})}, nil, nil, true},
		{"runFlow when:", []flow.Step{back(), runFlow(&flow.Condition{Visible: &flow.Selector{ID: "a", Focused: &yes}}, back())}, nil, nil, true},
		{"repeat while:", []flow.Step{back(), repeat(flow.Condition{NotVisible: &flow.Selector{ID: "a", Checked: &yes}}, back())}, nil, nil, true},
		{"repeat body", []flow.Step{back(), repeat(flow.Condition{}, back(), unread())}, nil, nil, true},
		{"retry of 3, after a step in its body", []flow.Step{retry("3", back(), unread())}, nil, nil, true},
		{"inline runFlow", []flow.Step{back(), runFlow(nil, back(), unread())}, nil, nil, true},
		{"else branch", []flow.Step{back(), withElse(gate, unread())}, nil, nil, true},
		{"else branch of a when: ruled out", []flow.Step{back(), withElse(onAndroid, unread())}, nil, nil, true},
		{"runFlow when: ruled out by platform", []flow.Step{runFlow(checkedOn("Android"), unread()), back()}, nil, nil, false},
		{"assertCondition ruled out by platform", []flow.Step{assertCond(checkedOn("Android")), back()}, nil, nil, false},
		{"runFlow when: on its platform", []flow.Step{back(), runFlow(checkedOn("iOS"), back())}, nil, nil, true},
		{"runFlow when: platform an unresolved variable", []flow.Step{back(), runFlow(checkedOn("${P}"), back())}, nil, nil, true},
		{"assertCondition on its platform", []flow.Step{back(), assertCond(checkedOn("ios"))}, nil, nil, true},
		{"optional: true", []flow.Step{back(), optional(unread())}, nil, nil, true},
		{"inside an optional runFlow", []flow.Step{back(), optionalRun}, nil, nil, true},
		{"inside an optional retry", []flow.Step{back(), optionalRetry}, nil, nil, true},
		{"selector field that is a variable", []flow.Step{back(), tap(flow.Selector{ID: "a", Placeholder: "${P}"})}, nil, nil, true},
		{"onFlowStart, optional", []flow.Step{back()}, []flow.Step{optional(unread())}, nil, true},
		{"onFlowComplete", []flow.Step{back()}, nil, []flow.Step{back(), unread()}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var ran []string
			r := runRefusalFlow(t, refusalDriver(&ran), flow.Flow{
				SourcePath: "f.yaml",
				Config:     flow.Config{Name: c.name, OnFlowStart: c.onStart, OnFlowComplete: c.onComplete},
				Steps:      c.steps,
			})
			if !c.refused {
				if r.Status != report.StatusPassed {
					t.Errorf("Status = %v (%s), want passed", r.Status, r.Error)
				}
				return
			}
			if r.Status != report.StatusFailed || !strings.Contains(r.Error, "cannot read") {
				t.Errorf("flow = %v %q, want a refusal", r.Status, r.Error)
			}
			if len(ran) > 0 {
				t.Errorf("steps ran before the refusal: %v", ran)
			}
		})
	}
}

// The refusal names the file the step is written in, the step and the field.
func TestRefusalNamesTheFileStepAndField(t *testing.T) {
	yes := true
	fr := &FlowRunner{driver: &mockDriver{readable: flow.SelectorFieldSet("id")}, walked: map[string]bool{}}
	step := &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: flow.Selector{ID: "a", Focused: &yes}}
	err := fr.checkReadable([]flow.Step{step}, "flows/f.yaml")
	if want := "flows/f.yaml: " + step.Describe() + ": "; err == nil || !strings.HasPrefix(err.Error(), want) || !strings.Contains(err.Error(), "focused") {
		t.Fatalf("refusal = %v, want one starting %q and naming focused", err, want)
	}
}

// A repeat's while: that states only a platform: is a gate, not a loop
// condition: on another platform its body neither is checked nor runs; on its
// own platform the body is checked and runs times: times, once with no times:.
func TestPlatformOnlyWhileGatesTheBody(t *testing.T) {
	yes := true
	repeat := func(platform, times string, body flow.Step) flow.Step {
		return &flow.RepeatStep{BaseStep: flow.BaseStep{StepType: flow.StepRepeat}, Times: times, While: flow.Condition{Platform: platform}, Steps: []flow.Step{body}}
	}
	back := &flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}}
	unread := &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: flow.Selector{ID: "a", Checked: &yes}}
	cases := []struct {
		name     string
		platform string
		times    string
		body     flow.Step
		wantRan  []string
		refused  bool
	}{
		{"another platform: unreadable body neither checked nor run", "Android", "2", unread, nil, false},
		{"another platform: body does not run", "Android", "2", back, nil, false},
		{"another platform, no times: body does not run", "Android", "", back, nil, false},
		{"its platform: unreadable body refused", "iOS", "2", unread, nil, true},
		{"its platform: body runs every iteration", "iOS", "2", back, []string{"back", "back"}, false},
		{"its platform, no times: body runs once", "iOS", "", back, []string{"back"}, false},
		{"its platform as a variable, no times: body runs once", "${PLATFORM}", "", back, []string{"back"}, false},
		{"another platform as a variable: body does not run", "${OTHER}", "", back, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var ran []string
			r := runRefusalFlow(t, refusalDriver(&ran), flow.Flow{
				SourcePath: "f.yaml",
				Config:     flow.Config{Name: c.name, Env: map[string]string{"PLATFORM": "ios", "OTHER": "android"}},
				Steps:      []flow.Step{repeat(c.platform, c.times, c.body)},
			})
			if c.refused != (r.Status == report.StatusFailed && strings.Contains(r.Error, "cannot read")) || (!c.refused && r.Status != report.StatusPassed) {
				t.Errorf("flow = %v %q, want refused=%v", r.Status, r.Error, c.refused)
			}
			if strings.Join(ran, ",") != strings.Join(c.wantRan, ",") {
				t.Errorf("ran %v, want %v", ran, c.wantRan)
			}
		})
	}
}

// A refusal before any step runs fails the refused main command with the
// refusal and skips every other one, in the report and in the flow's counts,
// where a compound step counts only its nested steps; a refused hook fails no
// main command.
func TestRefusalFailsTheRefusedCommandAndSkipsTheRest(t *testing.T) {
	yes := true
	back := func() flow.Step { return &flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}} }
	unread := func() flow.Step {
		return &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: flow.Selector{ID: "a", Checked: &yes}}
	}
	runFlow := func(steps ...flow.Step) flow.Step {
		return &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, Steps: steps}
	}
	cases := []struct {
		name           string
		onStart, steps []flow.Step
		failed         int // the main command that fails; -1 for none
		wantFailed     int
		wantSkipped    int
	}{
		{"a main step", nil, []flow.Step{back(), unread(), back()}, 1, 1, 2},
		{"the first step", nil, []flow.Step{unread(), back()}, 0, 1, 1},
		{"inside a runFlow", nil, []flow.Step{back(), runFlow(unread()), runFlow(back()), back()}, 1, 0, 2},
		{"an onFlowStart hook", []flow.Step{unread()}, []flow.Step{back(), runFlow(back()), back()}, -1, 0, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			outDir := t.TempDir()
			var ran []string
			r := runRefusalFlowIn(t, outDir, refusalDriver(&ran), flow.Flow{
				SourcePath: "f.yaml",
				Config:     flow.Config{Name: c.name, OnFlowStart: c.onStart},
				Steps:      c.steps,
			})
			if r.Status != report.StatusFailed || !strings.Contains(r.Error, "cannot read") {
				t.Fatalf("flow = %v %q, want a refusal", r.Status, r.Error)
			}
			if r.StepsPassed != 0 || r.StepsFailed != c.wantFailed || r.StepsSkipped != c.wantSkipped || r.StepsTotal != c.wantFailed+c.wantSkipped {
				t.Errorf("counts total/passed/failed/skipped = %d/%d/%d/%d, want %d/0/%d/%d",
					r.StepsTotal, r.StepsPassed, r.StepsFailed, r.StepsSkipped, c.wantFailed+c.wantSkipped, c.wantFailed, c.wantSkipped)
			}
			_, details, err := report.ReadReport(outDir)
			if err != nil {
				t.Fatalf("ReadReport() error = %v", err)
			}
			if len(details) != 1 || len(details[0].Commands) != len(c.steps) {
				t.Fatalf("want 1 flow with %d commands, got %+v", len(c.steps), details)
			}
			for i, cmd := range details[0].Commands {
				if i != c.failed {
					if cmd.Status != report.StatusSkipped {
						t.Errorf("command %d (%s) status = %v, want skipped", i, cmd.YAML, cmd.Status)
					}
					continue
				}
				if cmd.Status != report.StatusFailed || cmd.Error == nil || cmd.Error.Message != r.Error {
					t.Errorf("command %d (%s) = %v %+v, want failed with %q", i, cmd.YAML, cmd.Status, cmd.Error, r.Error)
				}
			}
		})
	}
}

// A platform: written as a variable rules nothing out before any step runs,
// whatever it holds then: steps can reassign it before the branch is reached.
func TestPlatformWrittenAsAVariableRulesNothingOut(t *testing.T) {
	yes := true
	back := func() flow.Step { return &flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}} }
	redefine := &flow.DefineVariablesStep{BaseStep: flow.BaseStep{StepType: flow.StepDefineVariables}, Env: map[string]string{"OTHER": "iOS"}}
	env := map[string]string{"OTHER": "Android", "SAME": "iOS"}
	for _, platform := range []string{"${OTHER}", "$OTHER", "${MISSING || 'Android'}", "${SAME}", "${MISSING}", "$MISSING"} {
		t.Run(platform, func(t *testing.T) {
			var ran []string
			when := &flow.Condition{Platform: platform, Visible: &flow.Selector{ID: "a", Checked: &yes}}
			r := runRefusalFlow(t, refusalDriver(&ran), flow.Flow{
				SourcePath: "f.yaml",
				Config:     flow.Config{Name: platform, Env: env},
				Steps:      []flow.Step{redefine, &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, When: when, Steps: []flow.Step{back()}}},
			})
			if r.Status != report.StatusFailed || !strings.Contains(r.Error, "cannot read") {
				t.Errorf("flow = %v %q, want refused before any step", r.Status, r.Error)
			}
			if len(ran) > 0 {
				t.Errorf("steps ran before the refusal: %v", ran)
			}
		})
	}
}

// Cleanup steps neither fail the flow nor count in its step totals.
func TestOnFlowCompleteStepsDoNotCount(t *testing.T) {
	failing := &mockDriver{executeFunc: func(step flow.Step) *core.CommandResult {
		if _, isBack := step.(*flow.BackStep); isBack {
			return &core.CommandResult{Success: false, Error: errors.New("cleanup failed")}
		}
		return &core.CommandResult{Success: true}
	}}
	tap := &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: flow.Selector{ID: "a"}}
	r := runRefusalFlow(t, failing, flow.Flow{
		SourcePath: "f.yaml",
		Config:     flow.Config{Name: "cleanup", OnFlowComplete: []flow.Step{&flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}}}},
		Steps:      []flow.Step{tap},
	})
	if r.Status != report.StatusPassed || r.StepsTotal != 1 || r.StepsPassed != 1 || r.StepsFailed != 0 {
		t.Errorf("result = %v total=%d passed=%d failed=%d, want passed 1/1/0", r.Status, r.StepsTotal, r.StepsPassed, r.StepsFailed)
	}
}

// countingDriver counts, by selector id, the selectors it is asked to judge.
type countingDriver struct {
	*mockDriver
	judged map[string]int
}

func (d *countingDriver) UnreadableFields(sel flow.Selector) []string {
	d.judged[sel.ID]++
	return d.mockDriver.UnreadableFields(sel)
}

// A flow file is checked once per flow, however its path is written and however
// often it is loaded: one whose path is written out before the flow starts, one
// whose path is a variable when it is first loaded.
func TestFlowFileIsCheckedOncePerFlow(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sub.yaml"), []byte("appId: x\n---\n- tapOn: {id: counted}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		path string
		want int
	}{
		{"written path", "sub.yaml", 1},
		{"variable path", "${SUB}", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var ran []string
			driver := &countingDriver{mockDriver: refusalDriver(&ran), judged: map[string]int{}}
			run := &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, File: c.path}
			r := runRefusalFlow(t, driver, flow.Flow{
				SourcePath: filepath.Join(dir, "main.yaml"),
				Config:     flow.Config{Name: c.name, Env: map[string]string{"SUB": "sub.yaml"}},
				Steps:      []flow.Step{&flow.RepeatStep{BaseStep: flow.BaseStep{StepType: flow.StepRepeat}, Times: "3", Steps: []flow.Step{run}}},
			})
			if r.Status != report.StatusPassed {
				t.Fatalf("flow = %v %q, want passed", r.Status, r.Error)
			}
			if len(ran) != 3 {
				t.Errorf("ran %v, want the file's tap three times", ran)
			}
			if got := driver.judged["counted"]; got != c.want {
				t.Errorf("file checked %d times, want %d", got, c.want)
			}
		})
	}
}

// A runFlow or retry file is checked before any of its steps run: one whose
// path is written out before the flow starts, one whose path is a variable
// when it is loaded.
func TestRefusalInsideAFlowFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("appId: x\n---\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("unread.yaml", "- back\n- tapOn: {id: a, checked: true}\n")
	write("outer.yaml", "- back\n- runFlow: unread.yaml\n")
	write("loop.yaml", "- back\n- runFlow: {when: {platform: Android}, file: loop.yaml}\n")
	write("optional.yaml", "- back\n- runFlow: {file: \"${SUB}\", optional: true}\n- back\n")
	runFile := func(path string) flow.Step {
		return &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, File: path}
	}
	retryFile := func(path string) flow.Step {
		return &flow.RetryStep{BaseStep: flow.BaseStep{StepType: flow.StepRetry}, MaxRetries: "3", File: path}
	}
	optional := func(s flow.Step) flow.Step {
		switch s := s.(type) {
		case *flow.RunFlowStep:
			s.Optional = true
		case *flow.RetryStep:
			s.Optional = true
		}
		return s
	}
	inline := func(steps ...flow.Step) flow.Step {
		return &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, Steps: steps}
	}
	retryInline := func(steps ...flow.Step) flow.Step {
		return &flow.RetryStep{BaseStep: flow.BaseStep{StepType: flow.StepRetry}, MaxRetries: "3", Steps: steps}
	}
	repeat := func(steps ...flow.Step) flow.Step {
		return &flow.RepeatStep{BaseStep: flow.BaseStep{StepType: flow.StepRepeat}, Times: "3", Steps: steps}
	}
	back := &flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}}
	cases := []struct {
		name    string
		step    flow.Step
		wantRan []string // steps run before the refusal
		refused bool
	}{
		{"named runFlow file", runFile("unread.yaml"), nil, true},
		{"named file inside a named file", runFile("outer.yaml"), nil, true},
		{"named retry file", retryFile("unread.yaml"), nil, true},
		{"file that names itself is walked once", runFile("loop.yaml"), nil, false},
		{"runFlow file whose path is a variable", runFile("${SUB}"), []string{"back"}, true},
		{"retry file whose path is a variable", retryFile("${SUB}"), []string{"back"}, true},
		{"optional runFlow file whose path is a variable", optional(runFile("${SUB}")), []string{"back"}, true},
		{"optional retry file whose path is a variable", optional(retryFile("${SUB}")), []string{"back"}, true},
		{"optional variable-path runFlow inside an inline runFlow", inline(optional(runFile("${SUB}")), back), []string{"back"}, true},
		{"optional variable-path runFlow inside an inline retry, not retried", retryInline(back, optional(runFile("${SUB}"))), []string{"back", "back"}, true},
		{"optional variable-path runFlow inside a repeat", repeat(optional(runFile("${SUB}")), back), []string{"back"}, true},
		{"optional variable-path runFlow inside a retry file", retryFile("optional.yaml"), []string{"back", "back"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var ran []string
			r := runRefusalFlow(t, refusalDriver(&ran), flow.Flow{
				SourcePath: filepath.Join(dir, "main.yaml"),
				Config:     flow.Config{Name: c.name, Env: map[string]string{"SUB": "unread.yaml"}},
				Steps:      []flow.Step{back, c.step, back},
			})
			if !c.refused {
				if r.Status != report.StatusPassed {
					t.Errorf("Status = %v (%s), want passed", r.Status, r.Error)
				}
				return
			}
			want := filepath.Join(dir, "unread.yaml") + ": tapOn: "
			if r.Status != report.StatusFailed || !strings.Contains(r.Error, want) || !strings.Contains(r.Error, "cannot read") {
				t.Errorf("flow = %v %q, want a refusal naming %q", r.Status, r.Error, want)
			}
			if strings.Join(ran, ",") != strings.Join(c.wantRan, ",") {
				t.Errorf("ran %v before the refusal, want %v", ran, c.wantRan)
			}
		})
	}
}

// onFlowComplete runs even when a step panics.
func TestOnFlowCompleteRunsWhenAStepPanics(t *testing.T) {
	boom := &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: flow.Selector{ID: "boom"}}
	cleanup := &flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}}
	cleaned := false
	driver := &mockDriver{executeFunc: func(step flow.Step) *core.CommandResult {
		if _, ok := step.(*flow.TapOnStep); ok {
			panic("step panicked")
		}
		cleaned = true
		return &core.CommandResult{Success: true}
	}}
	func() {
		defer func() {
			if recover() == nil {
				t.Errorf("the panic did not reach the caller")
			}
		}()
		runRefusalFlow(t, driver, flow.Flow{
			SourcePath: "f.yaml",
			Config:     flow.Config{Name: "panic", OnFlowComplete: []flow.Step{cleanup}},
			Steps:      []flow.Step{boom},
		})
	}()
	if !cleaned {
		t.Errorf("onFlowComplete did not run")
	}
}

// A variable-path flow file refused inside onFlowComplete fails the flow too.
func TestRefusalInsideOnFlowCompleteFailsTheFlow(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "unread.yaml"), []byte("appId: x\n---\n- tapOn: {id: a, checked: true}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	back := &flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}}
	cleanup := &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow, Optional: true}, File: "${SUB}"}
	var ran []string
	r := runRefusalFlow(t, refusalDriver(&ran), flow.Flow{
		SourcePath: filepath.Join(dir, "main.yaml"),
		Config:     flow.Config{Name: "cleanup", Env: map[string]string{"SUB": "unread.yaml"}, OnFlowComplete: []flow.Step{cleanup}},
		Steps:      []flow.Step{back},
	})
	if r.Status != report.StatusFailed || !strings.Contains(r.Error, "cannot read") {
		t.Errorf("flow = %v %q, want the refusal", r.Status, r.Error)
	}
	if strings.Join(ran, ",") != "back" {
		t.Errorf("ran %v, want only the main step", ran)
	}
}

// onFlowComplete runs before the flow ends, whether onFlowStart fails or the steps run.
func TestOnFlowCompleteRunsBeforeTheFlowEnds(t *testing.T) {
	for _, startFails := range []bool{false, true} {
		var order []string
		driver := &mockDriver{executeFunc: func(step flow.Step) *core.CommandResult {
			order = append(order, step.Describe())
			_, isTap := step.(*flow.TapOnStep)
			return &core.CommandResult{Success: !(isTap && startFails)}
		}}
		start := &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: flow.Selector{ID: "start"}}
		cleanup := &flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}}
		runner := New(driver, RunnerConfig{
			OutputDir: t.TempDir(), Artifacts: ArtifactNever, Device: report.Device{ID: "test", Platform: "ios"},
			OnFlowEnd: func(string, bool, int64, string) { order = append(order, "end") },
		})
		if _, err := runner.Run(context.Background(), []flow.Flow{{
			SourcePath: "f.yaml",
			Config:     flow.Config{Name: "order", OnFlowStart: []flow.Step{start}, OnFlowComplete: []flow.Step{cleanup}},
		}}); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if got := order[len(order)-2:]; got[0] != cleanup.Describe() || got[1] != "end" {
			t.Errorf("onFlowStart fails=%v: order %v, want onFlowComplete then end", startFails, order)
		}
	}
}

// A malformed index fails its step at the one gate every expanded step passes, before the driver sees it, condition selectors included.
func TestAMalformedIndexFailsItsStep(t *testing.T) {
	tap := func(sel flow.Selector) flow.Step {
		return &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: sel}
	}
	cases := []struct {
		name string
		step flow.Step
	}{
		{"a literal index", tap(flow.Selector{Text: "Save", Index: "first"})},
		{"an expanded index", tap(flow.Selector{Text: "Save", Index: "${WHICH}"})},
		{"an anchor's index", tap(flow.Selector{Text: "Save", Below: &flow.Selector{Text: "Header", Index: "last"}})},
		{"an assertNotVisible", &flow.AssertNotVisibleStep{BaseStep: flow.BaseStep{StepType: flow.StepAssertNotVisible}, Selector: flow.Selector{Text: "Save", Index: "first"}}},
		{"a condition's selector", &flow.AssertConditionStep{BaseStep: flow.BaseStep{StepType: flow.StepAssertCondition}, Condition: flow.Condition{NotVisible: &flow.Selector{Text: "Save", Index: "first"}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var ran []string
			driver := refusalDriver(&ran)
			driver.readable = flow.SelectorFieldSet("text", "below", "index")
			r := runRefusalFlow(t, driver, flow.Flow{
				SourcePath: "f.yaml",
				Config:     flow.Config{Name: c.name, Env: map[string]string{"WHICH": "first"}},
				Steps:      []flow.Step{c.step},
			})
			if r.Status != report.StatusFailed || !strings.Contains(r.Error, "is not an integer") {
				t.Errorf("flow = %v %q, want failed on the index", r.Status, r.Error)
			}
			if len(ran) != 0 {
				t.Errorf("driver ran %v, want nothing", ran)
			}
		})
	}
}
