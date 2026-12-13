package config

import (
	"strings"
	"testing"
)

// edit returns the minimal config with one substitution, failing the test if
// the substitution did not apply (a no-op edit would make a rejection test
// pass for the wrong reason).
func edit(t *testing.T, old, new string) []byte {
	t.Helper()
	if !strings.Contains(minimal, old) {
		t.Fatalf("fixture does not contain %q", old)
	}
	return []byte(strings.Replace(minimal, old, new, 1))
}

func wantReject(t *testing.T, data []byte, sub string) {
	t.Helper()
	_, err := Parse(data)
	if err == nil {
		t.Fatalf("config accepted; want an error containing %q", sub)
	}
	if !strings.Contains(err.Error(), sub) {
		t.Fatalf("error %q does not mention %q", err, sub)
	}
}

func TestValidate_UpperBounds(t *testing.T) {
	cases := []struct{ name, old, new, want string }{
		{"too many buckets", "buckets: [1, 2, 5]", "buckets: [1, 2, 3, 4, 5, 6, 7, 8, 9]", "at most 8"},
		{"bucket value", "buckets: [1, 2, 5]", "buckets: [1, 2, 1000000]", "[1, 100]"},
		{"budget over a year", "budget: 4h", "budget: 400d", "budget must be in"},
		// Before: 99999999999w converted to a negative int64 and was reported
		// as "must be positive" at best, or wrapped to a plausible value.
		{"budget overflows int64", "budget: 4h", "budget: 99999999999w", "out of range"},
		{"bare-number overflow", "budget: 4h", "budget: 1e300", "out of range"},
		{"window over a year", "slo_window: 28d", "slo_window: 400d", "slo_window must be in"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { wantReject(t, edit(t, c.old, c.new), c.want) })
	}
}

func TestValidate_BoundsAcceptTheEdges(t *testing.T) {
	ok := [][2]string{
		{"buckets: [1, 2, 5]", "buckets: [1, 2, 3, 4, 5, 10, 50, 100]"},
		{"budget: 4h", "budget: 366d"},
		{"slo_window: 28d", "slo_window: 366d"},
	}
	for _, e := range ok {
		if _, err := Parse(edit(t, e[0], e[1])); err != nil {
			t.Errorf("%s rejected: %v", e[1], err)
		}
	}
}

func TestValidate_NamePattern(t *testing.T) {
	for _, bad := range []string{`"Order'Workflow"`, `"Order\\"`, `"a b"`, `"x' OR WorkflowType != '"`} {
		wantReject(t, edit(t, "name: OrderWorkflow", "name: "+bad), "must match")
	}
	wantReject(t, edit(t, "task_queue: orders", `task_queue: "orders'"`), "must match")
	for _, good := range []string{"io.temporal.Order/v2", "order-workflow_1", "ns:Order"} {
		if _, err := Parse(edit(t, "name: OrderWorkflow", "name: "+good)); err != nil {
			t.Errorf("%s rejected: %v", good, err)
		}
	}
	// Empty task_queue means "any queue" and must keep loading.
	if _, err := Parse(edit(t, "task_queue: orders", `task_queue: ""`)); err != nil {
		t.Errorf("empty task_queue rejected: %v", err)
	}
}

func TestValidate_Transport(t *testing.T) {
	dep := "  address: temporal:7233\n"
	cases := []struct {
		name, add, want string
	}{
		{"ca without tls", "  tls:\n    ca_file: /ca.pem\n", "need tls.enabled"},
		{"cert without key", "  tls:\n    enabled: true\n    cert_file: /c.pem\n", "set together"},
		{"api key over plaintext", "  api_key_env: TEMPORAL_API_KEY\n", "cleartext"},
		{"api key literal instead of a name", "  tls:\n    enabled: true\n  api_key_env: \"eyJhbGciOi.x\"\n", "variable NAME"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { wantReject(t, edit(t, dep, dep+c.add), c.want) })
	}

	cloud := func(add string) []byte {
		b := edit(t, dep, dep+add)
		return []byte(strings.Replace(string(b), "kind: self-hosted", "kind: cloud", 1))
	}
	wantReject(t, cloud(""), "requires tls.enabled")
	wantReject(t, cloud("  tls:\n    enabled: true\n"), "requires credentials")
	for _, good := range []string{
		"  tls:\n    enabled: true\n  api_key_env: TEMPORAL_API_KEY\n",
		"  tls:\n    enabled: true\n    cert_file: /c.pem\n    key_file: /k.pem\n",
	} {
		if _, err := Parse(cloud(good)); err != nil {
			t.Errorf("valid cloud config rejected: %v\n%s", err, good)
		}
	}
	// Plaintext self-hosted stays the default: the demo depends on it.
	if _, err := Parse([]byte(minimal)); err != nil {
		t.Errorf("plaintext self-hosted rejected: %v", err)
	}
}
