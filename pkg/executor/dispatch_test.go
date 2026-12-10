package executor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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

// Each retry attempt reads its variables afresh.
func TestRetryAttemptReadsVariablesEachAttempt(t *testing.T) {
	var tapped []string
	driver := &mockDriver{executeFunc: func(step flow.Step) *core.CommandResult {
		if s, ok := step.(*flow.TapOnStep); ok {
			tapped = append(tapped, s.Selector.ID)
			return &core.CommandResult{Success: s.Selector.ID == "row-2", Error: errors.New("not yet")}
		}
		return &core.CommandResult{Success: true}
	}}
	retry := &flow.RetryStep{
		BaseStep:   flow.BaseStep{StepType: flow.StepRetry},
		MaxRetries: "3",
		Steps:      []flow.Step{evalStep("output.i = output.i + 1"), tapID("row-${output.i}")},
	}
	if r := runSteps(t, driver, evalStep("output.i = 0"), retry); r.Status != report.StatusPassed {
		t.Fatalf("Status = %v (%s), want passed", r.Status, r.Error)
	}
	if want := []string{"row-1", "row-2"}; !reflect.DeepEqual(tapped, want) {
		t.Errorf("tapped %v, want %v", tapped, want)
	}
}

// A lifecycle step naming no app, and ${APP_ID}, read the innermost flow
// naming an app, at any depth; the written step keeps naming none.
func TestLifecycleStepsDefaultToTheInnermostFlowsApp(t *testing.T) {
	sub := filepath.Join(t.TempDir(), "sub.yaml")
	yaml := "appId: com.sub\n---\n- launchApp\n- repeat:\n    times: 1\n    commands:\n      - stopApp\n      - openLink: ${APP_ID}://x\n"
	if err := os.WriteFile(sub, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	var got []string
	driver := &mockDriver{executeFunc: func(step flow.Step) *core.CommandResult {
		switch s := step.(type) {
		case *flow.LaunchAppStep:
			got = append(got, "launch "+s.AppID)
		case *flow.StopAppStep:
			got = append(got, "stop "+s.AppID)
		case *flow.ClearStateStep:
			got = append(got, "clear "+s.AppID)
		case *flow.OpenLinkStep:
			got = append(got, "open "+s.Link)
		}
		return &core.CommandResult{Success: true}
	}}
	launch := &flow.LaunchAppStep{BaseStep: flow.BaseStep{StepType: flow.StepLaunchApp}}
	steps := []flow.Step{
		&flow.RepeatStep{BaseStep: flow.BaseStep{StepType: flow.StepRepeat}, Times: "2", Steps: []flow.Step{launch}},
		&flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, File: sub},
		&flow.ClearStateStep{BaseStep: flow.BaseStep{StepType: flow.StepClearState}},
		&flow.OpenLinkStep{BaseStep: flow.BaseStep{StepType: flow.StepOpenLink}, Link: "${APP_ID}://x"},
	}
	runner := New(driver, RunnerConfig{OutputDir: t.TempDir(), Artifacts: ArtifactNever, Device: report.Device{ID: "test", Platform: "ios"}, Env: map[string]string{"APP": "com.cli"}})
	result, err := runner.Run(context.Background(), []flow.Flow{{SourcePath: "f.yaml", Config: flow.Config{Name: t.Name(), AppID: "${APP}"}, Steps: steps}})
	if err != nil || result.Status != report.StatusPassed {
		t.Fatalf("Run() = %v, %v; want passed", result.Status, err)
	}
	want := []string{"launch com.cli", "launch com.cli", "launch com.sub", "stop com.sub", "open com.sub://x", "clear com.cli", "open com.cli://x"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if launch.AppID != "" {
		t.Errorf("written launchApp now names %q", launch.AppID)
	}
}

// Every condition script is evaluated once, the same way on every path: a
// whole ${...} is that expression, and ${...} among other text interpolates.
func TestConditionScriptsEvaluateAlikeOnEveryPath(t *testing.T) {
	paths := map[string]func(script string) flow.Step{
		"runFlow when": func(script string) flow.Step {
			return &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, When: &flow.Condition{Script: script}, Steps: []flow.Step{tapID("held")}}
		},
		"repeat while": func(script string) flow.Step {
			return &flow.RepeatStep{BaseStep: flow.BaseStep{StepType: flow.StepRepeat}, Times: "1", While: flow.Condition{Script: script}, Steps: []flow.Step{tapID("held")}}
		},
		"assertCondition": func(script string) flow.Step {
			return &flow.AssertConditionStep{BaseStep: flow.BaseStep{StepType: flow.StepAssertCondition}, Condition: flow.Condition{Script: script}}
		},
		"assertTrue": func(script string) flow.Step {
			return &flow.AssertTrueStep{BaseStep: flow.BaseStep{StepType: flow.StepAssertTrue}, Script: script}
		},
	}
	cases := []struct {
		script string
		holds  bool
	}{
		{"${output.a == 1}", true},
		{"${output.a == 2}", false},
		{"${output.a} == ${output.b}", true},
		{"${output.a} == 1", true},
		{"${output.a} == 2", false},
		{"output.a == 1", true},
		// A value that is itself code is a string, not run a second time.
		{"${output.code}", true},
		{"${output.zero}", false},
		{"${output.one}", true},
		{"${output.no}", false},
	}
	for name, build := range paths {
		for _, tc := range cases {
			t.Run(name+"/"+tc.script, func(t *testing.T) {
				var tapped []string
				driver := &mockDriver{executeFunc: func(step flow.Step) *core.CommandResult {
					if s, ok := step.(*flow.TapOnStep); ok {
						tapped = append(tapped, s.Selector.ID)
					}
					return &core.CommandResult{Success: true}
				}}
				runSteps(t, driver, evalStep("output.a = 1; output.b = 1; output.code = '0 || 0'; output.zero = '0'; output.one = '1'; output.no = 'FALSE'"), build(tc.script), tapID("after"))
				// A when or while holding runs its body; an assertion holding lets the flow go on.
				held := len(tapped) > 0 && (tapped[0] == "held" || name == "assertCondition" || name == "assertTrue")
				if held != tc.holds {
					t.Errorf("held = %v (tapped %v), want %v", held, tapped, tc.holds)
				}
			})
		}
	}
}

func evalStep(script string) flow.Step {
	return &flow.EvalScriptStep{BaseStep: flow.BaseStep{StepType: flow.StepEvalScript}, Script: script}
}

func tapID(id string) flow.Step {
	return &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: flow.Selector{ID: id}}
}
