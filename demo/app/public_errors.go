package main

import (
	"context"
	"errors"
	"log"

	"go.temporal.io/sdk/temporal"
)

// publicError turns a Temporal or Workflow error into a string that is safe to
// hand an anonymous caller, and logs the real one (audit L3).
//
// err.Error() from run.Get is the whole failure chain: provider error bodies
// (request ids, org and model names), Temporal's own addresses, stack-shaped
// Activity messages. With wait:true that went straight back over an
// unauthenticated port. What a caller can act on is the CLASS of failure and
// the Workflow ID to look it up; the detail stays in the server log, keyed by
// that ID, where Loki and the Temporal UI already put it next to the trace.
//
// An ApplicationError's Type is ours (bad_request, rate_limited, a chaos
// type), never caller or provider text, so it is returned; its Message is not.
func publicError(what, workflowID string, err error) string {
	log.Printf("ERROR %s %s: %v", what, workflowID, err)

	var appErr *temporal.ApplicationError
	var timeoutErr *temporal.TimeoutError
	var canceledErr *temporal.CanceledError
	var terminatedErr *temporal.TerminatedError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out waiting for the result; the Workflow may still complete"
	case errors.As(err, &appErr) && appErr.Type() != "":
		return "workflow failed: " + appErr.Type()
	case errors.As(err, &timeoutErr):
		return "workflow timed out"
	case errors.As(err, &canceledErr):
		return "workflow canceled"
	case errors.As(err, &terminatedErr):
		return "workflow terminated"
	default:
		return "workflow failed"
	}
}

// startFailed is the caller-facing text when ExecuteWorkflow itself fails.
// The underlying error names the Frontend address and gRPC status detail.
func startFailed(what, workflowID string, err error) string {
	log.Printf("ERROR %s %s: start: %v", what, workflowID, err)
	return "could not start the Workflow; Temporal unavailable or throttling"
}
