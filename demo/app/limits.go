package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
)

// Input limits for the demo API, and the reason each one exists.
//
// The API authenticates nobody (SECURITY.md D2, D6), so until something does,
// these limits ARE the access control: they bound what an anonymous caller can
// make this stack do. Every limit is enforced here at the edge, and the ones
// that cost money are enforced AGAIN where the money is spent — iterations and
// prompt size in AgentWorkflow, the model allow-list in InvokeModel — because a
// Workflow started directly against 7233 never passes through this file.
const (
	// A real order request is a few hundred bytes. Without a cap a single POST
	// could make the decoder buffer as much as the client cared to send.
	maxOrderBodyBytes = 64 << 10
	maxAgentBodyBytes = 16 << 10

	// Every agent iteration re-sends the whole conversation, so input tokens
	// grow roughly quadratically with iterations. 12 is above every value the
	// demo uses (8 by default, 6 in agent-demo.sh) and keeps the worst case
	// for one run bounded. There was no ceiling before: maxIterations: 100000
	// was accepted.
	maxAgentIterations = 12
	// Bytes, not runes. The default prompt is ~70 bytes; 8000 is generous.
	maxPromptBytes = 8000

	// 60 s covers every scenario (slot saturation uses 30000, chaos-nde
	// 45000). The audit suggested 30000, which would have broken chaos-nde.
	maxActivityDelayMs = 60000
	maxOrderAttempts   = 100
)

// Workflow IDs and Task Queue names a caller may choose. Letters, digits and
// `_.-`, at most 64. Covers every ID the repo generates (smoke-1,
// stuck-parked-1, base-3-17-1765...), and rejects the things a caller should
// not be choosing: control characters, path-ish strings, and 1 MB IDs.
var callerIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// validStuckModes are the values OrderWorkflow acts on. Any other non-empty
// value used to remove the execution timeout while running an ordinary order,
// so a typo ("parked ", "retry_storm") started a Workflow with no timeout and
// reported success.
var validStuckModes = map[string]bool{"": true, "parked": true, "retry-storm": true}

var validProviders = map[string]bool{"": true, "mock": true, "anthropic": true, "openai": true}

// Union of the Anthropic output_config.effort and OpenAI reasoning_effort
// values in the pinned SDKs (anthropic-sdk-go v1.69.0, openai-go v3.55.0).
var validEfforts = map[string]bool{
	"": true, "none": true, "minimal": true, "low": true, "medium": true,
	"high": true, "xhigh": true, "max": true,
}

// chaosEnabled gates every field that exists to break things: stuckMode,
// failureRate, a non-default taskQueue, loopForever, failToolRate and an
// unknown provider. OFF unless CHAOS_ENABLED=1, so code copied out of this
// repo does not ship a remote "make Workflows that never end" switch.
// docker-compose.yml turns it on for the demo, where breaking things is the
// point.
func chaosEnabled() bool { return os.Getenv("CHAOS_ENABLED") == "1" }

// allowedModels is the set a caller may name. The priced models are the base
// for a reason beyond cost control: a model absent from agentPricing is costed
// at $0, so an unlisted model is also one the cost panel cannot see. Extend
// with AGENT_ALLOWED_MODELS (comma-separated) after adding its price.
//
// extraEnv lets the Worker also admit the models its own environment selects
// (ANTHROPIC_MODEL, OPENAI_MODEL): defaultModelFor returns those when a request
// names no model, and refusing the Worker's own default would break every run.
func allowedModels(extraEnv ...string) map[string]bool {
	m := make(map[string]bool, len(agentPricing)+4)
	for name := range agentPricing {
		m[name] = true
	}
	for _, name := range strings.Split(os.Getenv("AGENT_ALLOWED_MODELS"), ",") {
		if name = strings.TrimSpace(name); name != "" {
			m[name] = true
		}
	}
	for _, key := range extraEnv {
		if v := os.Getenv(key); v != "" {
			m[v] = true
		}
	}
	return m
}

// errBadRequest is a caller mistake: 400, with a message that names the field
// and the limit, and nothing about the stack behind it.
type errBadRequest struct{ msg string }

func (e errBadRequest) Error() string { return e.msg }

func badRequest(format string, args ...any) error {
	return errBadRequest{fmt.Sprintf(format, args...)}
}

// errChaosDisabled is a chaos lever sent while CHAOS_ENABLED is off: 403,
// naming the field. Rejected rather than silently zeroed: a lever that quietly does
// nothing is the failure this repo keeps finding, and a load test that "ran"
// with its chaos stripped would report a healthy system for the wrong reason.
type errChaosDisabled struct{ field string }

func (e errChaosDisabled) Error() string {
	return fmt.Sprintf("%s is a chaos lever and CHAOS_ENABLED is not 1 on this API", e.field)
}

func validateOrder(req *startRequest, defaultQueue string, chaos bool) error {
	if req.OrderID != "" && !callerIDPattern.MatchString(req.OrderID) {
		return badRequest("orderId must match %s", callerIDPattern)
	}
	if req.ActivityDelayMs < 0 || req.ActivityDelayMs > maxActivityDelayMs {
		return badRequest("activityDelayMs must be 0..%d", maxActivityDelayMs)
	}
	if req.FailureRate < 0 || req.FailureRate > 1 {
		return badRequest("failureRate must be 0..1")
	}
	if req.MaxAttempts < 0 || req.MaxAttempts > maxOrderAttempts {
		return badRequest("maxAttempts must be 0..%d", maxOrderAttempts)
	}
	if !validStuckModes[req.StuckMode] {
		return badRequest(`stuckMode must be "", "parked" or "retry-storm"`)
	}
	if req.TaskQueue != "" && !callerIDPattern.MatchString(req.TaskQueue) {
		return badRequest("taskQueue must match %s", callerIDPattern)
	}
	if !chaos {
		switch {
		case req.StuckMode != "":
			return errChaosDisabled{"stuckMode"}
		case req.FailureRate > 0:
			return errChaosDisabled{"failureRate"}
		case req.TaskQueue != "" && req.TaskQueue != defaultQueue:
			return errChaosDisabled{"taskQueue"}
		}
	}
	return nil
}

func validateAgent(req *agentRequest, defaultQueue string, chaos bool) error {
	if len(req.Prompt) > maxPromptBytes {
		return badRequest("prompt must be at most %d bytes", maxPromptBytes)
	}
	if req.MaxIterations < 0 || req.MaxIterations > maxAgentIterations {
		return badRequest("maxIterations must be 0..%d (0 = default %d)", maxAgentIterations, defaultMaxIterations)
	}
	if req.FailToolRate < 0 || req.FailToolRate > 1 {
		return badRequest("failToolRate must be 0..1")
	}
	if !validEfforts[req.Effort] {
		return badRequest("effort %q is not a known value", req.Effort)
	}
	if req.Model != "" && !allowedModels()[req.Model] {
		return badRequest("model %q is not allowed; add it to agentPricing or AGENT_ALLOWED_MODELS", req.Model)
	}
	if req.RunID != "" && !callerIDPattern.MatchString(req.RunID) {
		return badRequest("runId must match %s", callerIDPattern)
	}
	if req.TaskQueue != "" && !callerIDPattern.MatchString(req.TaskQueue) {
		return badRequest("taskQueue must match %s", callerIDPattern)
	}
	if !validProviders[req.Provider] {
		// An unknown provider makes NO external call: InvokeModel fails it as
		// bad_request and records the error metric. agent-demo.sh sends one on
		// purpose so the error panel has something to show, which makes it a
		// chaos lever rather than a cost risk.
		if !chaos {
			return badRequest(`provider must be "mock", "anthropic" or "openai"`)
		}
		if !callerIDPattern.MatchString(req.Provider) {
			return badRequest("provider must match %s", callerIDPattern)
		}
	}
	if !chaos {
		switch {
		case req.LoopForever:
			return errChaosDisabled{"loopForever"}
		case req.FailToolRate > 0:
			return errChaosDisabled{"failToolRate"}
		case req.TaskQueue != "" && req.TaskQueue != defaultQueue:
			return errChaosDisabled{"taskQueue"}
		}
	}
	return nil
}

// decodeLimited reads a JSON body of at most limit bytes into v and writes
// the error response itself. Returns false when the caller should stop.
func decodeLimited(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, fmt.Sprintf("body larger than %d bytes", limit), http.StatusRequestEntityTooLarge)
			return false
		}
		// The decoder's message names the offending field or offset and
		// nothing about the server, so it is safe to return.
		http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

// writeValidationError maps a validate* error to its status code.
func writeValidationError(w http.ResponseWriter, err error) {
	var chaosOff errChaosDisabled
	if errors.As(err, &chaosOff) {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	http.Error(w, err.Error(), http.StatusBadRequest)
}
