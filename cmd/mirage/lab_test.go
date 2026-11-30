package main

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestLabTrialDoesNotTreatFailureAsSuccess(t *testing.T) {
	got := executeLabTrial(t.TempDir(), "malicious", func(_ string, _ []string, stdout, _ io.Writer) error {
		_, _ = io.WriteString(stdout, "{}")
		return errors.New("runtime interrupted")
	}, io.Discard)
	if got.Failure != "runtime interrupted" || got.ReportLink != "" {
		t.Fatalf("trial=%#v", got)
	}
}

func TestLabTrialRejectsInvalidSummary(t *testing.T) {
	got := executeLabTrial(t.TempDir(), "benign", func(_ string, _ []string, stdout, _ io.Writer) error {
		_, _ = io.WriteString(stdout, "{}")
		return nil
	}, io.Discard)
	if got.Failure == "" || got.ReportLink != "" {
		t.Fatalf("trial=%#v", got)
	}
}

func TestLabTrialRejectsOversizedSummary(t *testing.T) {
	got := executeLabTrial(t.TempDir(), "benign", func(_ string, _ []string, stdout, _ io.Writer) error {
		_, _ = stdout.Write(make([]byte, labSummaryOutputLimit+1))
		return nil
	}, io.Discard)
	if got.Failure != "run summary exceeded the 64 KiB lab transport limit" || got.ReportLink != "" {
		t.Fatalf("trial=%#v", got)
	}
}

func TestLabReportEscapesFailure(t *testing.T) {
	var page bytes.Buffer
	report := labReport{Planned: 1, Trials: []labTrial{{Scenario: "malicious", Failure: "<script>alert(1)</script>"}}}
	if err := labTemplate.Execute(&page, report); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page.String(), "<script>") || !strings.Contains(page.String(), "&lt;script&gt;") {
		t.Fatal("unescaped failure in report")
	}
}

func TestLabOutputDirectoryMustBeNew(t *testing.T) {
	var output bytes.Buffer
	err := runLab([]string{"--output-dir", t.TempDir()}, &output, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "create new lab output directory") {
		t.Fatalf("expected existing output directory rejection, got %v", err)
	}
	if output.Len() != 0 {
		t.Fatalf("unexpected output after refusal: %q", output.String())
	}
}

func TestLabScenarioMetricsIncludePlannedAndPartialTrials(t *testing.T) {
	report := labReport{
		Scenarios: []string{"benign", "malicious"}, Planned: 10,
		Trials: []labTrial{
			{Scenario: "benign", DurationMS: 10},
			{Scenario: "malicious", DurationMS: 20},
			{Scenario: "benign", DurationMS: 30},
			{Scenario: "malicious", DurationMS: 40, Failure: "uncertain"},
			{Scenario: "benign", DurationMS: 50},
			{Scenario: "benign", DurationMS: 70},
			{Scenario: "benign", DurationMS: 90},
		},
	}
	metrics := summarizeLab(report)
	if len(metrics) != 2 || metrics[0] != (labScenarioMetric{Scenario: "benign", Planned: 5, Passed: 5, P50DurationMS: 50, P95DurationMS: 90}) || metrics[1] != (labScenarioMetric{Scenario: "malicious", Planned: 5, Passed: 1, P50DurationMS: 20, P95DurationMS: 20}) {
		t.Fatalf("metrics=%#v", metrics)
	}
}
