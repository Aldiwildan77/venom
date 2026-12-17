package venom

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
)

// TraceIDVar is the name of the variable holding the W3C trace id of a testsuite.
// To use a given trace id, set this variable (for instance --var venom.traceid=<id>).
const TraceIDVar = "venom.traceid"

var traceIDRegexp = regexp.MustCompile("^[0-9a-f]{32}$")

// randomHexID returns size random bytes hex encoded, never all zeros (an invalid W3C id)
func randomHexID(size int) string {
	b := make([]byte, size)
	for {
		if _, err := rand.Read(b); err != nil {
			panic(err) // crypto/rand.Read does not fail since go 1.24
		}
		if !bytes.Equal(b, make([]byte, size)) {
			return hex.EncodeToString(b)
		}
	}
}

// traceIDFromVars returns the trace id set in the variables, or a new one.
func traceIDFromVars(vars H) (string, error) {
	value, ok := vars[TraceIDVar]
	if !ok {
		return randomHexID(16), nil
	}
	traceID := fmt.Sprint(value)
	if !traceIDRegexp.MatchString(traceID) || traceID == "00000000000000000000000000000000" {
		return "", fmt.Errorf("invalid trace id %q in variable %q: it must be 32 lowercase hexadecimal characters, not all zeros", traceID, TraceIDVar)
	}
	return traceID, nil
}

// TraceParentFromCtx returns the value of a W3C traceparent header for a new span of the trace of the running testsuite.
// It returns an empty string when there is no trace id in the context.
func TraceParentFromCtx(ctx context.Context) string {
	traceID := StringVarFromCtx(ctx, TraceIDVar)
	if traceID == "" {
		return ""
	}
	return "00-" + traceID + "-" + randomHexID(8) + "-01"
}
