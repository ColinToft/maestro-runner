package executor

import (
	"context"
	"strings"
	"testing"

	"github.com/devicelab-dev/maestro-runner/pkg/core"
	"github.com/devicelab-dev/maestro-runner/pkg/flow"
	"github.com/devicelab-dev/maestro-runner/pkg/report"
)

// A step whose selector, or the when:/while: condition it carries, sets a
// field the platform cannot read fails the flow, at any depth, before the
// driver sees it; it is never skipped as a false condition.
func TestRunnerRefusesFieldsThePlatformCannotRead(t *testing.T) {
	yes := true
	tap := func(sel flow.Selector) flow.Step {
		return &flow.TapOnStep{BaseStep: flow.BaseStep{StepType: flow.StepTapOn}, Selector: sel}
	}
	back := &flow.BackStep{BaseStep: flow.BaseStep{StepType: flow.StepBack}}
	cases := []struct {
		name     string
		platform string
		step     flow.Step
		refused  bool
	}{
		{"top-level focused on ios", "ios", tap(flow.Selector{ID: "a", Focused: &yes}), true},
		{"top-level checked on android runs", "android", tap(flow.Selector{ID: "a", Checked: &yes}), false},
		{"runFlow when: with focused on ios", "ios", &flow.RunFlowStep{
			BaseStep: flow.BaseStep{StepType: flow.StepRunFlow},
			When:     &flow.Condition{Visible: &flow.Selector{ID: "a", Focused: &yes}},
			Steps:    []flow.Step{back},
		}, true},
		{"repeat while: with checked on ios", "ios", &flow.RepeatStep{
			BaseStep: flow.BaseStep{StepType: flow.StepRepeat},
			While:    flow.Condition{NotVisible: &flow.Selector{ID: "a", Checked: &yes}},
			Steps:    []flow.Step{back},
		}, true},
		{"nested tap with checked on ios", "ios", &flow.RetryStep{
			BaseStep:   flow.BaseStep{StepType: flow.StepRetry},
			MaxRetries: "1",
			Steps:      []flow.Step{tap(flow.Selector{ID: "a", Below: &flow.Selector{ID: "b", Checked: &yes}})},
		}, true},
		{"unknown platform", "", tap(flow.Selector{ID: "a"}), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var driverSaw []string
			platform := c.platform
			driver := &mockDriver{
				executeFunc: func(step flow.Step) *core.CommandResult {
					for _, sel := range flow.ExtractSelectors(step) {
						if sel.Focused != nil || sel.Checked != nil {
							driverSaw = append(driverSaw, step.Describe())
						}
					}
					return &core.CommandResult{Success: true}
				},
				platformFunc: func() *core.PlatformInfo { return &core.PlatformInfo{Platform: platform, DeviceID: "test"} },
			}
			runner := New(driver, RunnerConfig{
				OutputDir: t.TempDir(),
				Artifacts: ArtifactNever,
				Device:    report.Device{ID: "test", Platform: platform},
			})
			result, err := runner.Run(context.Background(), []flow.Flow{{
				SourcePath: "f.yaml",
				Config:     flow.Config{Name: c.name},
				Steps:      []flow.Step{c.step},
			}})
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if c.refused {
				if result.Status != report.StatusFailed {
					t.Errorf("Status = %v, want failed", result.Status)
				}
				if c.platform == "ios" && len(driverSaw) > 0 {
					t.Errorf("driver received refused selectors: %v", driverSaw)
				}
				return
			}
			if result.Status != report.StatusPassed {
				t.Errorf("Status = %v, want passed", result.Status)
			}
		})
	}
}

// The refusal names the field and the platform.
func TestRefusalNamesFieldAndPlatform(t *testing.T) {
	yes := true
	fr := &FlowRunner{driver: &mockDriver{platformFunc: func() *core.PlatformInfo { return &core.PlatformInfo{Platform: "ios"} }}}
	got := fr.refuseUnreadableFields(&flow.TapOnStep{Selector: flow.Selector{ID: "a", Focused: &yes}})
	if got == nil || !strings.Contains(got.Error.Error(), "focused") || !strings.Contains(got.Error.Error(), "ios") {
		t.Fatalf("refusal = %+v, want one naming focused and ios", got)
	}
}
