package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"go.temporal.io/sdk/mocks"
	"go.temporal.io/sdk/temporal"
)

// The secret-shaped strings below stand in for what a real failure chain
// carries: a provider error body, the Frontend address. None may reach a caller.
const leak = "sk-ant-api03-SECRET org=acme-prod temporal.internal:7233"

func TestPublicErrorClassifiesWithoutDetail(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"application type kept", fmt.Errorf("activity: %w", temporal.NewNonRetryableApplicationError(leak, "bad_request", nil)), "workflow failed: bad_request"},
		{"untyped application error", temporal.NewApplicationError(leak, ""), "workflow failed"},
		{"timeout", temporal.NewTimeoutError(0, errors.New(leak)), "workflow timed out"},
		{"canceled", temporal.NewCanceledError(leak), "workflow canceled"},
		{"wait deadline", fmt.Errorf("%s: %w", leak, context.DeadlineExceeded), "timed out waiting for the result; the Workflow may still complete"},
		{"anything else", errors.New(leak), "workflow failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := publicError("order", "order-1", tc.err)
			if got != tc.want {
				t.Fatalf("publicError = %q, want %q", got, tc.want)
			}
			if strings.Contains(got, "SECRET") || strings.Contains(got, "7233") {
				t.Fatalf("detail leaked to the caller: %q", got)
			}
		})
	}
}

// End to end through the handler: a failed start and a failed wait both come
// back without the underlying text.
func TestAPIDoesNotReturnRawErrors(t *testing.T) {
	t.Run("start fails", func(t *testing.T) {
		c := &mocks.Client{}
		c.On("ExecuteWorkflow", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, errors.New(leak))
		for _, path := range []string{"/orders", "/agent"} {
			rec := limitsPost(t, c, path, `{}`)
			if rec.Code != 503 || strings.Contains(rec.Body.String(), "SECRET") || strings.Contains(rec.Body.String(), "7233") {
				t.Fatalf("%s: status %d body %s", path, rec.Code, rec.Body.String())
			}
		}
	})
	t.Run("wait fails", func(t *testing.T) {
		c := &mocks.Client{}
		run := &mocks.WorkflowRun{}
		run.On("GetID").Return("wf")
		run.On("GetRunID").Return("run")
		run.On("Get", mock.Anything, mock.Anything).Return(temporal.NewApplicationError(leak, "rate_limited"))
		c.On("ExecuteWorkflow", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(run, nil)
		for _, path := range []string{"/orders", "/agent"} {
			rec := limitsPost(t, c, path, `{"wait":true}`)
			body := rec.Body.String()
			if strings.Contains(body, "SECRET") || !strings.Contains(body, "workflow failed: rate_limited") {
				t.Fatalf("%s: status %d body %s", path, rec.Code, body)
			}
		}
	})
}
