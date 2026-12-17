package venom

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRandomHexID(t *testing.T) {
	a, b := randomHexID(16), randomHexID(16)
	assert.Regexp(t, "^[0-9a-f]{32}$", a)
	assert.NotEqual(t, a, b)
	assert.Regexp(t, "^[0-9a-f]{16}$", randomHexID(8))
}

func TestTraceIDFromVars(t *testing.T) {
	generated, err := traceIDFromVars(H{"other": "value"})
	require.NoError(t, err)
	assert.Regexp(t, "^[0-9a-f]{32}$", generated)

	const given = "4bf92f3577b34da6a3ce929d0e0e4736"
	got, err := traceIDFromVars(H{TraceIDVar: given})
	require.NoError(t, err)
	assert.Equal(t, given, got)

	for _, invalid := range []interface{}{
		"",
		"4bf92f3577b34da6",                  // too short
		"4BF92F3577B34DA6A3CE929D0E0E4736",  // uppercase
		"4bf92f3577b34da6a3ce929d0e0e473z",  // not hexadecimal
		"4bf92f3577b34da6a3ce929d0e0e47360", // too long
		"00000000000000000000000000000000",  // all zeros
		12345,                               // number: --var values go through a YAML cast
	} {
		_, err := traceIDFromVars(H{TraceIDVar: invalid})
		require.Error(t, err, "%v", invalid)
		assert.Contains(t, err.Error(), TraceIDVar)
	}
}

func TestTraceParentFromCtx(t *testing.T) {
	assert.Empty(t, TraceParentFromCtx(context.Background()))

	const traceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	ctx := context.WithValue(context.Background(), ContextKey("var."+TraceIDVar), traceID)

	first, second := TraceParentFromCtx(ctx), TraceParentFromCtx(ctx)
	pattern := regexp.MustCompile("^00-" + traceID + "-([0-9a-f]{16})-01$")
	require.Regexp(t, pattern, first)
	require.Regexp(t, pattern, second)
	assert.NotEqual(t, first, second, "each call is a new span")
}

func TestOutputTraceID(t *testing.T) {
	const traceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	tests := Tests{TestSuites: []TestSuite{{
		Name:      "suite",
		TraceID:   traceID,
		TestCases: []TestCase{{TestCaseInput: TestCaseInput{Name: "tc"}}},
	}}}

	data, err := outputXMLFormat(tests, 0)
	require.NoError(t, err)
	xml := string(data)
	assert.Regexp(t, `<properties>\s*<property name="traceid" value="`+traceID+`"></property>\s*</properties>`, xml)
	assert.Less(t, strings.Index(xml, "<properties>"), strings.Index(xml, "<testcase"), "the JUnit schema wants the properties before the testcases")

	data, err = json.Marshal(tests)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"traceid":"`+traceID+`"`)

	data, err = outputHTML(&tests)
	require.NoError(t, err)
	assert.Contains(t, string(data), traceID)
	assert.Contains(t, templateHTML, ".traceid")

	// no trace id, no property
	tests.TestSuites[0].TraceID = ""
	data, err = outputXMLFormat(tests, 0)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "properties")
	data, err = json.Marshal(tests)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "traceid")
}

func TestTraceIDOfTestsuites(t *testing.T) {
	ts, ran := runSuite(t, `name: first
testcases:
  - name: tc
    steps:
      - type: record
        name: "trace {{.venom.traceid}}"
`, false)
	assert.Regexp(t, "^[0-9a-f]{32}$", ts.TraceID)
	assert.Equal(t, []string{"trace " + ts.TraceID}, ran)
	assert.Equal(t, ts.TraceID, ts.Vars[TraceIDVar])

	other, _ := runSuite(t, `name: second
testcases:
  - name: tc
    steps:
      - type: record
`, false)
	assert.NotEqual(t, ts.TraceID, other.TraceID, "one trace id per testsuite run")
}

func TestTraceIDFromVariable(t *testing.T) {
	InitTestLogger(t)
	const traceID = "4bf92f3577b34da6a3ce929d0e0e4736"

	dir := t.TempDir()
	one := writeFile(t, dir, "one.yml", "name: one\ntestcases:\n  - name: tc\n    steps:\n      - type: record\n")
	two := writeFile(t, dir, "two.yml", "name: two\ntestcases:\n  - name: tc\n    steps:\n      - type: record\n")

	var ran []string
	v := New()
	v.RegisterExecutorBuiltin("record", recordExecutor{ran: &ran})
	v.AddVariables(map[string]interface{}{TraceIDVar: traceID})
	require.NoError(t, v.Parse(context.Background(), []string{one, two}))
	require.NoError(t, v.Process(context.Background(), []string{one, two}))
	require.Len(t, v.Tests.TestSuites, 2)
	assert.Equal(t, traceID, v.Tests.TestSuites[0].TraceID)
	assert.Equal(t, traceID, v.Tests.TestSuites[1].TraceID)

	// an invalid trace id stops the run before any step
	var ranInvalid []string
	invalid := New()
	invalid.RegisterExecutorBuiltin("record", recordExecutor{ran: &ranInvalid})
	invalid.AddVariables(map[string]interface{}{TraceIDVar: "not-a-trace-id"})
	err := invalid.Parse(context.Background(), []string{one})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid trace id")
	assert.Empty(t, ranInvalid)
}
