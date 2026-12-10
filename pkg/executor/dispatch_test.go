package executor

import (
	"context"
	"reflect"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
	"github.com/devicelab-dev/maestro-runner/pkg/report"
)

// runSteps runs steps as one flow on driver and returns its result.
func runSteps(t *testing.T, driver core.Driver, steps ...flow.Step) FlowResult {
	t.Helper()
	runner := New(driver, RunnerConfig{OutputDir: t.TempDir(), Artifacts: ArtifactNever, Device: report.Device{ID: "test", Platform: "ios"}})
	result, err := runner.Run(context.Background(), []flow.Flow{{SourcePath: "f.yaml", Config: flow.Config{Name: t.Name()}, Steps: steps}})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	return result.FlowResults[0]
}

// pasteText types the text copyTextFrom copied, at any depth.
func TestPasteTextTypesCopiedTextAtAnyDepth(t *testing.T) {
	copyStep := func() flow.Step {
		return &flow.CopyTextFromStep{BaseStep: flow.BaseStep{StepType: flow.StepCopyTextFrom}, Selector: flow.Selector{ID: "src"}}
	}
	paste := func() flow.Step { return &flow.PasteTextStep{BaseStep: flow.BaseStep{StepType: flow.StepPasteText}} }
	nest := func(steps ...flow.Step) flow.Step {
		return &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, Steps: steps}
	}
	cases := map[string][]flow.Step{
		"top level":       {copyStep(), paste()},
		"nested paste":    {copyStep(), nest(paste())},
		"nested copy":     {nest(copyStep()), paste()},
		"both nested":     {nest(copyStep(), paste())},
		"two levels down": {nest(nest(copyStep(), paste()))},
	}
	for name, steps := range cases {
		t.Run(name, func(t *testing.T) {
			var typed []string
			driver := &mockDriver{executeFunc: func(step flow.Step) *core.CommandResult {
				switch s := step.(type) {
				case *flow.CopyTextFromStep:
					return &core.CommandResult{Success: true, Data: "copied"}
				case *flow.InputTextStep:
					typed = append(typed, s.Text)
				case *flow.PasteTextStep:
					typed = append(typed, "<clipboard>")
				}
				return &core.CommandResult{Success: true}
			}}
			if r := runSteps(t, driver, steps...); r.Status != report.StatusPassed {
				t.Fatalf("Status = %v (%s), want passed", r.Status, r.Error)
			}
			if want := []string{"copied"}; !reflect.DeepEqual(typed, want) {
				t.Errorf("typed %v, want %v", typed, want)
			}
		})
	}
}

// A while: selector reads its variables afresh at every check.
func TestWhileSelectorReadsVariablesAtEachCheck(t *testing.T) {
	var checked []string
	driver := &mockDriver{executeFunc: func(step flow.Step) *core.CommandResult {
		if s, ok := step.(*flow.AssertVisibleStep); ok {
			checked = append(checked, s.Selector.ID)
			return &core.CommandResult{Success: s.Selector.ID != "item-2"}
		}
		return &core.CommandResult{Success: true}
	}}
	eval := func(script string) flow.Step {
		return &flow.EvalScriptStep{BaseStep: flow.BaseStep{StepType: flow.StepEvalScript}, Script: script}
	}
	loop := &flow.RepeatStep{
		BaseStep: flow.BaseStep{StepType: flow.StepRepeat},
		Times:    "5",
		While:    flow.Condition{Visible: &flow.Selector{ID: "item-${output.i}"}},
		Steps:    []flow.Step{eval("output.i = output.i + 1")},
	}
	if r := runSteps(t, driver, eval("output.i = 0"), loop); r.Status != report.StatusPassed {
		t.Fatalf("Status = %v (%s), want passed", r.Status, r.Error)
	}
	if want := []string{"item-0", "item-1", "item-2"}; !reflect.DeepEqual(checked, want) {
		t.Errorf("while checked %v, want %v", checked, want)
	}
	if loop.While.Visible.ID != "item-${output.i}" {
		t.Errorf("while selector rewritten to %q", loop.While.Visible.ID)
	}
}

// A step in a repeat body reads its variables afresh each iteration, and the written step keeps its variables.
func TestRepeatBodyReadsVariablesEachIteration(t *testing.T) {
	var tapped []string
	driver := &mockDriver{executeFunc: func(step flow.Step) *core.CommandResult {
		if s, ok := step.(*flow.TapOnStep); ok {
			tapped = append(tapped, s.Selector.ID, s.Selector.Below.Text)
		}
		return &core.CommandResult{Success: true}
	}}
	eval := func(script string) flow.Step {
		return &flow.EvalScriptStep{BaseStep: flow.BaseStep{StepType: flow.StepEvalScript}, Script: script}
	}
	tap := &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: flow.Selector{ID: "row-${output.i}", Below: &flow.Selector{Text: "${output.i}"}}}
	inner := &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, Steps: []flow.Step{tap}}
	loop := &flow.RepeatStep{
		BaseStep: flow.BaseStep{StepType: flow.StepRepeat},
		Times:    "3",
		Steps:    []flow.Step{eval("output.i = output.i + 1"), inner},
	}
	if r := runSteps(t, driver, eval("output.i = 0"), loop); r.Status != report.StatusPassed {
		t.Fatalf("Status = %v (%s), want passed", r.Status, r.Error)
	}
	if want := []string{"row-1", "1", "row-2", "2", "row-3", "3"}; !reflect.DeepEqual(tapped, want) {
		t.Errorf("tapped %v, want %v", tapped, want)
	}
	if tap.Selector.ID != "row-${output.i}" || tap.Selector.Below.Text != "${output.i}" {
		t.Errorf("body step rewritten to %+v", tap.Selector)
	}
}
