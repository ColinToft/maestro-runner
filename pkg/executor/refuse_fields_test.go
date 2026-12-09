package executor

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
	"github.com/devicelab-dev/maestro-runner/pkg/report"
)

// A step whose selector, or the when:/while: condition it carries, sets a
// field the driver cannot read fails the flow, at any depth, before the driver
// sees it: never skipped as a false condition, never forgiven by optional: or
// a hook. A condition its platform: key rules out reads nothing, so it skips.
func TestRunnerRefusesFieldsTheDriverCannotRead(t *testing.T) {
	yes := true
	readable := flow.SelectorFieldSet("text", "id", "below")
	outside := func(s flow.Selector) []string { return flow.FieldsOutside(s, readable) }
	tap := func(sel flow.Selector) *flow.TapOnStep {
		return &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: sel}
	}
	optional := func(s *flow.TapOnStep) *flow.TapOnStep { s.Optional = true; return s }
	unread := func() *flow.TapOnStep { return tap(flow.Selector{ID: "a", Checked: &yes}) }
	back := func() flow.Step { return &flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}} }
	runFlow := func(when *flow.Condition, steps ...flow.Step) *flow.RunFlowStep {
		return &flow.RunFlowStep{BaseStep: flow.BaseStep{StepType: flow.StepRunFlow}, When: when, Steps: steps}
	}
	assertCond := func(c *flow.Condition) flow.Step {
		return &flow.AssertConditionStep{BaseStep: flow.BaseStep{StepType: flow.StepAssertCondition}, Condition: *c}
	}
	checkedOn := func(platform string) *flow.Condition {
		return &flow.Condition{Platform: platform, Visible: &flow.Selector{ID: "a", Checked: &yes}}
	}
	// gate reads false, so a runFlow on it takes its else branch.
	gate := &flow.Condition{NotVisible: &flow.Selector{ID: "gate"}}
	elseRun := runFlow(gate, back())
	elseRun.ElseSteps = []flow.Step{unread(), back()}
	optionalRun := runFlow(nil, unread(), back())
	optionalRun.Optional = true
	optionalRetry := &flow.RetryStep{BaseStep: flow.BaseStep{StepType: flow.StepRetry, Optional: true}, MaxRetries: "1", Steps: []flow.Step{unread(), back()}}
	optionalRepeat := &flow.RepeatStep{BaseStep: flow.BaseStep{StepType: flow.StepRepeat, Optional: true}, Times: "1", Steps: []flow.Step{unread(), back()}}

	cases := []struct {
		name       string
		steps      []flow.Step
		onStart    []flow.Step
		onComplete []flow.Step
		refused    bool
	}{
		{"readable selector runs", []flow.Step{tap(flow.Selector{ID: "a", Below: &flow.Selector{Text: "b"}})}, nil, nil, false},
		{"top-level", []flow.Step{unread(), back()}, nil, nil, true},
		{"inside a relative selector", []flow.Step{tap(flow.Selector{ID: "a", Below: &flow.Selector{ID: "b", Focused: &yes}})}, nil, nil, true},
		{"runFlow when:", []flow.Step{runFlow(&flow.Condition{Visible: &flow.Selector{ID: "a", Focused: &yes}}, back())}, nil, nil, true},
		{"repeat while:", []flow.Step{&flow.RepeatStep{
			BaseStep: flow.BaseStep{StepType: flow.StepRepeat},
			While:    flow.Condition{NotVisible: &flow.Selector{ID: "a", Checked: &yes}},
			Steps:    []flow.Step{back()},
		}}, nil, nil, true},
		{"nested in retry", []flow.Step{&flow.RetryStep{
			BaseStep:   flow.BaseStep{StepType: flow.StepRetry},
			MaxRetries: "1",
			Steps:      []flow.Step{unread()},
		}}, nil, nil, true},
		{"runFlow when: ruled out by platform", []flow.Step{runFlow(checkedOn("Android"), unread()), back()}, nil, nil, false},
		{"assertCondition ruled out by platform", []flow.Step{assertCond(checkedOn("Android")), back()}, nil, nil, false},
		{"runFlow when: on its platform", []flow.Step{runFlow(checkedOn("iOS"), back())}, nil, nil, true},
		{"assertCondition on its platform", []flow.Step{assertCond(checkedOn("ios"))}, nil, nil, true},
		{"optional: true", []flow.Step{optional(unread()), back()}, nil, nil, true},
		{"inside an optional runFlow", []flow.Step{optionalRun, back()}, nil, nil, true},
		{"inside an optional retry", []flow.Step{optionalRetry, back()}, nil, nil, true},
		{"inside an optional repeat", []flow.Step{optionalRepeat, back()}, nil, nil, true},
		{"else branch", []flow.Step{elseRun, back()}, nil, nil, true},
		{"onFlowStart, optional", []flow.Step{back()}, []flow.Step{optional(unread())}, nil, true},
		{"onFlowComplete", []flow.Step{back()}, nil, []flow.Step{unread(), back()}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var unreadSeen, backs []string
			driver := &mockDriver{
				readable: readable,
				executeFunc: func(step flow.Step) *core.CommandResult {
					if _, ok := step.(*flow.BackStep); ok {
						backs = append(backs, step.Describe())
					}
					for _, sel := range flow.ExtractSelectors(step) {
						if len(flow.CheckUnsupportedFields(sel, outside)) > 0 {
							unreadSeen = append(unreadSeen, step.Describe())
						}
						if sel.ID == "gate" {
							return &core.CommandResult{Success: false}
						}
					}
					return &core.CommandResult{Success: true}
				},
				platformFunc: func() *core.PlatformInfo { return &core.PlatformInfo{Platform: "ios", DeviceID: "test"} },
			}
			runner := New(driver, RunnerConfig{
				OutputDir: t.TempDir(),
				Artifacts: ArtifactNever,
				Device:    report.Device{ID: "test", Platform: "ios"},
			})
			result, err := runner.Run(context.Background(), []flow.Flow{{
				SourcePath: "f.yaml",
				Config:     flow.Config{Name: c.name, OnFlowStart: c.onStart, OnFlowComplete: c.onComplete},
				Steps:      c.steps,
			}})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if len(unreadSeen) > 0 {
				t.Errorf("driver received unreadable selectors: %v", unreadSeen)
			}
			want := report.StatusPassed
			if c.refused {
				want = report.StatusFailed
			}
			if result.Status != want {
				t.Errorf("Status = %v, want %v", result.Status, want)
			}
			// Nothing after a refusal runs; in these cases every back step
			// follows one, except the main steps before onFlowComplete.
			if c.refused && c.onComplete == nil && len(backs) > 0 {
				t.Errorf("steps after the refusal ran: %v", backs)
			}
			if c.onComplete != nil && len(backs) != 1 {
				t.Errorf("back steps run = %v, want only the main one", backs)
			}
		})
	}
}

// The refusal names the field.
func TestRefusalNamesTheField(t *testing.T) {
	yes := true
	fr := &FlowRunner{driver: &mockDriver{readable: flow.SelectorFieldSet("id")}}
	got := fr.refuseUnreadableFields(&flow.TapOnStep{Selector: flow.Selector{ID: "a", Focused: &yes}})
	if got == nil || !strings.Contains(got.Error.Error(), "focused") {
		t.Fatalf("refusal = %+v, want one naming focused", got)
	}
}

// A refusal reworded by a runFlow timeout is still a refusal, so an optional
// runFlow does not forgive it.
func TestRefusalSurvivesRunFlowTimeoutRewording(t *testing.T) {
	yes := true
	slow := &flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}}
	unread := &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: flow.Selector{ID: "a", Checked: &yes}}
	// repeat checks the deadline only between iterations, so the refusal meets an expired one.
	run := &flow.RunFlowStep{
		BaseStep: flow.BaseStep{StepType: flow.StepRunFlow, Optional: true, TimeoutMs: 20},
		Steps: []flow.Step{&flow.RepeatStep{
			BaseStep: flow.BaseStep{StepType: flow.StepRepeat},
			Times:    "1",
			Steps:    []flow.Step{slow, unread},
		}},
	}
	driver := &mockDriver{
		readable: flow.SelectorFieldSet("id"),
		executeFunc: func(step flow.Step) *core.CommandResult {
			if step == slow {
				time.Sleep(60 * time.Millisecond)
			}
			return &core.CommandResult{Success: true}
		},
	}
	runner := New(driver, RunnerConfig{OutputDir: t.TempDir(), Artifacts: ArtifactNever, Device: report.Device{ID: "test", Platform: "ios"}})
	result, err := runner.Run(context.Background(), []flow.Flow{{SourcePath: "f.yaml", Config: flow.Config{Name: "timeout"}, Steps: []flow.Step{run}}})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != report.StatusFailed {
		t.Fatalf("Status = %v, want failed", result.Status)
	}
	if msg := result.FlowResults[0].Error; !strings.Contains(msg, "timed out") {
		t.Errorf("flow error = %q, want the runFlow timeout wording", msg)
	}
}
