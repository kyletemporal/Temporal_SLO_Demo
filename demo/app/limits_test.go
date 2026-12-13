package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/mocks"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

// Every limit in limits.go, from the outside: the status a caller gets, and —
// the part that matters — that a rejected request starts NOTHING. A handler
// that writes 400 and then starts the Workflow anyway would pass a status-only
// test.

// limitsClient returns a mock that accepts any start, so the accepted cases
// can be told apart from the rejected ones by whether ExecuteWorkflow ran.
func limitsClient() *mocks.Client {
	c := &mocks.Client{}
	run := &mocks.WorkflowRun{}
	run.On("GetID").Return("wf")
	run.On("GetRunID").Return("run")
	c.On("ExecuteWorkflow", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(run, nil)
	return c
}

func limitsPost(t *testing.T, c client.Client, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := newAPIHandler(c, "orders", "agents")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	return rec
}

type limitCase struct {
	name   string
	chaos  bool
	path   string
	body   string
	status int // 202 means accepted and started; anything else must start nothing
}

func runLimitCases(t *testing.T, cases []limitCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.chaos {
				t.Setenv("CHAOS_ENABLED", "1")
			} else {
				t.Setenv("CHAOS_ENABLED", "")
			}
			c := limitsClient()
			rec := limitsPost(t, c, tc.path, tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, tc.status, rec.Body)
			}
			if tc.status == http.StatusAccepted {
				c.AssertNumberOfCalls(t, "ExecuteWorkflow", 1)
			} else {
				c.AssertNotCalled(t, "ExecuteWorkflow", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
			}
		})
	}
}

func TestOrderLimits(t *testing.T) {
	big := `{"orderId":"a","pad":"` + strings.Repeat("x", maxOrderBodyBytes) + `"}`
	runLimitCases(t, []limitCase{
		{"plain order accepted", false, "/orders", `{"orderId":"base-1-2-3","activityDelayMs":50,"maxAttempts":3}`, 202},
		{"body over 64KiB", false, "/orders", big, 413},
		{"orderId with a slash", false, "/orders", `{"orderId":"a/b"}`, 400},
		{"orderId of 65 chars", false, "/orders", `{"orderId":"` + strings.Repeat("a", 65) + `"}`, 400},
		{"activityDelayMs above 60s", true, "/orders", `{"activityDelayMs":60001}`, 400},
		{"activityDelayMs negative", true, "/orders", `{"activityDelayMs":-1}`, 400},
		{"activityDelayMs 45s (chaos-nde) accepted", false, "/orders", `{"activityDelayMs":45000}`, 202},
		{"failureRate above 1", true, "/orders", `{"failureRate":1.5}`, 400},
		{"maxAttempts negative", true, "/orders", `{"maxAttempts":-1}`, 400},
		{"unknown stuckMode", true, "/orders", `{"stuckMode":"parked "}`, 400},
		{"taskQueue with a space", true, "/orders", `{"taskQueue":"a b"}`, 400},

		// Chaos levers: refused when CHAOS_ENABLED is off, accepted when on.
		{"stuckMode, chaos off", false, "/orders", `{"stuckMode":"parked"}`, 403},
		{"stuckMode, chaos on", true, "/orders", `{"stuckMode":"parked"}`, 202},
		{"failureRate, chaos off", false, "/orders", `{"failureRate":0.6}`, 403},
		{"failureRate, chaos on", true, "/orders", `{"failureRate":0.6}`, 202},
		{"orphan taskQueue, chaos off", false, "/orders", `{"taskQueue":"orders-ghost"}`, 403},
		{"orphan taskQueue, chaos on", true, "/orders", `{"taskQueue":"orders-ghost"}`, 202},
		{"default taskQueue named explicitly, chaos off", false, "/orders", `{"taskQueue":"orders"}`, 202},
	})
}

func TestAgentLimits(t *testing.T) {
	big := `{"prompt":"` + strings.Repeat("x", maxAgentBodyBytes) + `"}`
	runLimitCases(t, []limitCase{
		{"default run accepted", false, "/agent", `{"provider":"mock"}`, 202},
		{"body over 16KiB", false, "/agent", big, 413},
		{"prompt over 8000 bytes", false, "/agent", `{"prompt":"` + strings.Repeat("x", maxPromptBytes+1) + `"}`, 400},
		{"prompt of exactly 8000 bytes", false, "/agent", `{"prompt":"` + strings.Repeat("x", maxPromptBytes) + `"}`, 202},
		{"maxIterations 13", true, "/agent", `{"maxIterations":13}`, 400},
		{"maxIterations 100000", true, "/agent", `{"maxIterations":100000}`, 400},
		{"maxIterations negative", true, "/agent", `{"maxIterations":-1}`, 400},
		{"maxIterations 12 accepted", false, "/agent", `{"maxIterations":12}`, 202},
		{"unpriced model", true, "/agent", `{"provider":"anthropic","model":"some-model-nobody-priced"}`, 400},
		{"priced model accepted", false, "/agent", `{"provider":"anthropic","model":"claude-sonnet-5"}`, 202},
		{"unknown effort", true, "/agent", `{"effort":"ultra"}`, 400},
		{"runId with a newline", true, "/agent", `{"runId":"a\nb"}`, 400},
		{"failToolRate above 1", true, "/agent", `{"failToolRate":2}`, 400},

		// Unknown provider: no external call is made, so it is a chaos lever
		// (agent-demo.sh step 4) rather than a cost risk.
		{"unknown provider, chaos off", false, "/agent", `{"provider":"not-a-provider"}`, 400},
		{"unknown provider, chaos on", true, "/agent", `{"provider":"not-a-provider"}`, 202},
		{"loopForever, chaos off", false, "/agent", `{"loopForever":true}`, 403},
		{"loopForever, chaos on", true, "/agent", `{"loopForever":true,"maxIterations":8}`, 202},
		{"failToolRate, chaos off", false, "/agent", `{"failToolRate":0.4}`, 403},
		{"failToolRate, chaos on", true, "/agent", `{"failToolRate":0.4}`, 202},
		{"other taskQueue, chaos off", false, "/agent", `{"taskQueue":"agents-langchain"}`, 403},
	})
}

func TestAllowedModelsFromEnv(t *testing.T) {
	t.Setenv("CHAOS_ENABLED", "")
	t.Setenv("AGENT_ALLOWED_MODELS", " gpt-4.1-mini , ")
	c := limitsClient()
	if rec := limitsPost(t, c, "/agent", `{"provider":"openai","model":"gpt-4.1-mini"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("model listed in AGENT_ALLOWED_MODELS refused: %d %s", rec.Code, rec.Body)
	}
	if allowedModels()[""] {
		t.Fatal("a trailing comma in AGENT_ALLOWED_MODELS allowed the empty model name")
	}
}

// The Workflow enforces the cost limits itself, because a Workflow started
// directly against the Frontend never passes the API.
func TestAgentWorkflowRejectsOverLimitInput(t *testing.T) {
	cases := []struct {
		name string
		in   AgentInput
	}{
		{"maxIterations above the cap", AgentInput{Prompt: "hi", MaxIterations: maxAgentIterations + 1}},
		{"prompt above the cap", AgentInput{Prompt: strings.Repeat("x", maxPromptBytes+1)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var s testsuite.WorkflowTestSuite
			env := s.NewTestWorkflowEnvironment()
			// Registered so a regression that DOES call the model fails on the
			// assertion below rather than on a missing-Activity error.
			env.RegisterActivity(InvokeModel)
			env.RegisterActivity(ReportAgentRun)
			env.RegisterActivity(RunAgentTool)

			env.ExecuteWorkflow(AgentWorkflow, tc.in)
			if !env.IsWorkflowCompleted() {
				t.Fatal("workflow did not complete")
			}
			err := env.GetWorkflowError()
			var appErr *temporal.ApplicationError
			if !errors.As(err, &appErr) || appErr.Type() != "bad_request" || !appErr.NonRetryable() {
				t.Fatalf("want a non-retryable bad_request ApplicationError, got %v", err)
			}
			env.AssertNotCalled(t, "InvokeModel", mock.Anything, mock.Anything)
		})
	}
}

// InvokeModel refuses a model outside the allow-list BEFORE dispatching to a
// provider, and as a non-retryable error, so a refused model costs nothing and
// is not retried three times.
func TestInvokeModelRefusesUnlistedModel(t *testing.T) {
	t.Setenv("AGENT_ALLOWED_MODELS", "")
	t.Setenv("ANTHROPIC_MODEL", "")
	var s testsuite.WorkflowTestSuite
	env := s.NewTestActivityEnvironment()
	env.RegisterActivity(InvokeModel)

	// Provider "anthropic" with no key: if the allow-list were skipped this
	// would reach the real client and fail differently (auth), so the error
	// text below also proves no provider call was attempted.
	_, err := env.ExecuteActivity(InvokeModel, LLMRequest{Provider: "anthropic", Model: "unpriced-model"})
	var appErr *temporal.ApplicationError
	if !errors.As(err, &appErr) || appErr.Type() != "bad_request" || !appErr.NonRetryable() {
		t.Fatalf("want a non-retryable bad_request, got %v", err)
	}
	if !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("error does not name the allow-list: %v", err)
	}

	// The Worker's own configured default is admitted even when unpriced,
	// or every run that names no model would fail.
	t.Setenv("ANTHROPIC_MODEL", "unpriced-model")
	if !allowedModels("ANTHROPIC_MODEL")["unpriced-model"] {
		t.Fatal("the Worker's ANTHROPIC_MODEL was not admitted")
	}
}
