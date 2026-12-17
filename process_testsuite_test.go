package venom

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordExecutor records the "name" of each step it runs, and fails the steps that have "fail: true".
type recordExecutor struct{ ran *[]string }

func (e recordExecutor) Run(_ context.Context, step TestStep) (interface{}, error) {
	name, _ := step.StringValue("name")
	*e.ran = append(*e.ran, name)
	if fail, _ := step["fail"].(bool); fail {
		return nil, errors.New("boom " + name)
	}
	return result{Systemout: name}, nil
}

// runSuite runs a testsuite with the record executor, and returns it with the names of the steps that ran, in order.
func runSuite(t *testing.T, content string, stopOnFailure bool) (TestSuite, []string) {
	t.Helper()
	return runSuiteWithFiles(t, content, stopOnFailure, nil)
}

// runSuiteWithFiles does the same, with extra files (name -> content) next to the testsuite file.
func runSuiteWithFiles(t *testing.T, content string, stopOnFailure bool, files map[string]string) (TestSuite, []string) {
	t.Helper()
	InitTestLogger(t)

	dir := t.TempDir()
	file := filepath.Join(dir, "suite.yml")
	require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
	for name, data := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600))
	}

	var ran []string
	v := New()
	v.StopOnFailure = stopOnFailure
	v.RegisterExecutorBuiltin("record", recordExecutor{ran: &ran})
	require.NoError(t, v.Parse(context.Background(), []string{file}))
	require.NoError(t, v.Process(context.Background(), []string{file}))
	require.Len(t, v.Tests.TestSuites, 1)
	return v.Tests.TestSuites[0], ran
}

func testcaseStatuses(ts TestSuite) map[string]Status {
	statuses := map[string]Status{}
	for _, tc := range ts.TestCases {
		statuses[tc.Name] = tc.Status
	}
	return statuses
}

func stepErrors(tc TestCase) string {
	var errs string
	for _, r := range tc.TestStepResults {
		for _, f := range r.Errors {
			errs += f.Value + "\n"
		}
	}
	return errs
}

func TestHooksRunAroundTestcases(t *testing.T) {
	ts, ran := runSuite(t, `name: hooks
setup:
  - type: record
    name: setup-step-1
  - type: record
    name: setup-step-2
teardown:
  - type: record
    name: teardown-step
testcases:
  - name: first
    steps:
      - type: record
        name: first-step
  - name: second
    steps:
      - type: record
        name: second-step
`, false)

	assert.Equal(t, []string{"setup-step-1", "setup-step-2", "first-step", "second-step", "teardown-step"}, ran)
	assert.Equal(t, StatusPass, ts.Status)
	require.Len(t, ts.TestCases, 4)
	assert.Equal(t, "setup", ts.TestCases[0].Name)
	assert.Equal(t, "teardown", ts.TestCases[3].Name)
	assert.Equal(t, map[string]Status{"setup": StatusPass, "first": StatusPass, "second": StatusPass, "teardown": StatusPass}, testcaseStatuses(ts))
}

func TestNoHooksKeepsTestcasesOnly(t *testing.T) {
	ts, ran := runSuite(t, `name: no hooks
testcases:
  - name: only
    steps:
      - type: record
        name: only-step
`, false)

	assert.Equal(t, []string{"only-step"}, ran)
	assert.Equal(t, StatusPass, ts.Status)
	assert.Equal(t, map[string]Status{"only": StatusPass}, testcaseStatuses(ts))
}

func TestTeardownRunsAfterFailedStep(t *testing.T) {
	ts, ran := runSuite(t, `name: failed step
teardown:
  - type: record
    name: teardown-step
testcases:
  - name: first
    steps:
      - type: record
        name: first-step
        fail: true
  - name: second
    steps:
      - type: record
        name: second-step
`, false)

	assert.Equal(t, []string{"first-step", "second-step", "teardown-step"}, ran)
	assert.Equal(t, StatusFail, ts.Status)
	assert.Equal(t, map[string]Status{"first": StatusFail, "second": StatusPass, "teardown": StatusPass}, testcaseStatuses(ts))
}

func TestFailedSetupSkipsTestcasesAndRunsTeardown(t *testing.T) {
	ts, ran := runSuite(t, `name: failed setup
setup:
  - type: record
    name: setup-step
    fail: true
  - type: record
    name: setup-step-after-failure
teardown:
  - type: record
    name: teardown-step
testcases:
  - name: first
    steps:
      - type: record
        name: first-step
`, false)

	assert.Equal(t, []string{"setup-step", "setup-step-after-failure", "teardown-step"}, ran)
	assert.Equal(t, StatusFail, ts.Status)
	assert.Equal(t, map[string]Status{"setup": StatusFail, "first": StatusSkip, "teardown": StatusPass}, testcaseStatuses(ts))
	assert.True(t, ts.TestCases[1].IsEvaluated, "the skipped testcase must be in the report")
	require.Len(t, ts.TestCases[1].Skipped, 1)
	assert.Contains(t, ts.TestCases[1].Skipped[0].Value, "setup failed")
}

func TestTeardownFailureDoesNotHideOriginalFailure(t *testing.T) {
	ts, ran := runSuite(t, `name: both fail
teardown:
  - type: record
    name: teardown-step
    fail: true
testcases:
  - name: first
    steps:
      - type: record
        name: first-step
        fail: true
`, false)

	assert.Equal(t, []string{"first-step", "teardown-step"}, ran)
	assert.Equal(t, StatusFail, ts.Status)
	assert.Equal(t, map[string]Status{"first": StatusFail, "teardown": StatusFail}, testcaseStatuses(ts))
	assert.Contains(t, stepErrors(ts.TestCases[0]), "boom first-step")
	assert.NotContains(t, stepErrors(ts.TestCases[0]), "boom teardown-step")
	assert.Contains(t, stepErrors(ts.TestCases[1]), "boom teardown-step")
}

func TestTeardownFailureFailsOtherwisePassingSuite(t *testing.T) {
	ts, _ := runSuite(t, `name: teardown fails
teardown:
  - type: record
    name: teardown-step
    fail: true
testcases:
  - name: first
    steps:
      - type: record
        name: first-step
`, false)

	assert.Equal(t, StatusFail, ts.Status)
	assert.Equal(t, map[string]Status{"first": StatusPass, "teardown": StatusFail}, testcaseStatuses(ts))
}

func TestTeardownRunsWithStopOnFailure(t *testing.T) {
	ts, ran := runSuite(t, `name: stop on failure
teardown:
  - type: record
    name: teardown-step
testcases:
  - name: first
    steps:
      - type: record
        name: first-step
        fail: true
  - name: second
    steps:
      - type: record
        name: second-step
`, true)

	assert.Equal(t, []string{"first-step", "teardown-step"}, ran)
	assert.Equal(t, StatusFail, ts.Status)
	assert.Equal(t, map[string]Status{"first": StatusFail, "second": StatusSkip, "teardown": StatusPass}, testcaseStatuses(ts))
}

func TestSetupVariablesAreAvailableToTestcasesAndTeardown(t *testing.T) {
	_, ran := runSuite(t, `name: variables
setup:
  - type: record
    name: from-setup
    vars:
      created:
        from: result.systemout
teardown:
  - type: record
    name: "clean {{.setup.created}}"
testcases:
  - name: first
    steps:
      - type: record
        name: "use {{.setup.created}}"
`, false)

	assert.Equal(t, []string{"from-setup", "use from-setup", "clean from-setup"}, ran)
}

func TestHookWithUnknownExecutorFailsParse(t *testing.T) {
	InitTestLogger(t)
	file := filepath.Join(t.TempDir(), "suite.yml")
	require.NoError(t, os.WriteFile(file, []byte(`name: unknown
teardown:
  - type: does-not-exist
testcases:
  - name: first
    steps:
      - type: record
`), 0o600))

	var ran []string
	v := New()
	v.RegisterExecutorBuiltin("record", recordExecutor{ran: &ran})
	err := v.Parse(context.Background(), []string{file})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does-not-exist")
}

func TestSplitHooks(t *testing.T) {
	setup := TestCase{hook: hookSetup}
	teardown := TestCase{hook: hookTeardown}
	a, b := TestCase{TestCaseInput: TestCaseInput{Name: "a"}}, TestCase{TestCaseInput: TestCaseInput{Name: "b"}}

	s, c, td := splitHooks([]TestCase{setup, a, b, teardown})
	assert.Len(t, s, 1)
	assert.Len(t, c, 2)
	assert.Len(t, td, 1)

	s, c, td = splitHooks([]TestCase{a, b})
	assert.Empty(t, s)
	assert.Len(t, c, 2)
	assert.Empty(t, td)

	s, c, td = splitHooks(nil)
	assert.Empty(t, s)
	assert.Empty(t, c)
	assert.Empty(t, td)
}
