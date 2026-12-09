package executor

import (
	"context"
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
	runner := New(driver, RunnerConfig{OutputDir: t.TempDir(), Artifacts: ArtifactNever, Device: report.Device{ID: "test", Platform: "ios"}})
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
		{"repeat while: ruled out by platform", []flow.Step{repeat(*onAndroid, unread()), back()}, nil, nil, false},
		{"assertCondition ruled out by platform", []flow.Step{assertCond(checkedOn("Android")), back()}, nil, nil, false},
		{"runFlow when: on its platform", []flow.Step{back(), runFlow(checkedOn("iOS"), back())}, nil, nil, true},
		{"runFlow when: platform is a variable", []flow.Step{back(), runFlow(checkedOn("${P}"), back())}, nil, nil, true},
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

// The refusal names the field.
func TestRefusalNamesTheField(t *testing.T) {
	yes := true
	fr := &FlowRunner{driver: &mockDriver{readable: flow.SelectorFieldSet("id")}}
	err := fr.checkReadable([]flow.Step{&flow.TapOnStep{Selector: flow.Selector{ID: "a", Focused: &yes}}}, "", map[string]bool{})
	if err == nil || !strings.Contains(err.Error(), "focused") {
		t.Fatalf("refusal = %v, want one naming focused", err)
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
	runFile := func(path string) flow.Step {
		return &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, File: path}
	}
	retryFile := func(path string) flow.Step {
		return &flow.RetryStep{BaseStep: flow.BaseStep{StepType: flow.StepRetry}, MaxRetries: "3", File: path}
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
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var ran []string
			r := runRefusalFlow(t, refusalDriver(&ran), flow.Flow{
				SourcePath: filepath.Join(dir, "main.yaml"),
				Config:     flow.Config{Name: c.name, Env: map[string]string{"SUB": "unread.yaml"}},
				Steps:      []flow.Step{back, c.step},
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
