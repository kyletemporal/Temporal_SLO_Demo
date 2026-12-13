// Package config is the slo-config.yaml contract.
//
// Adding a workflow type to the SLO program must be a config edit, never a code
// change. Everything the monitor and the rule generator need comes from here.
package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Kind string

const (
	SelfHosted Kind = "self-hosted"
	Cloud      Kind = "cloud"
)

// StuckDetection selects how the monitor identifies non-progressing executions.
//
// TemporalReportedProblems needs Server 1.30+, and on self-hosted it is off
// until system.numConsecutiveWorkflowTaskProblemsToTriggerSearchAttribute is
// set. "auto" probes the cluster at startup rather than assuming.
type StuckDetection string

const (
	StuckAuto             StuckDetection = "auto"
	StuckReportedProblems StuckDetection = "reported_problems"
	StuckFallback         StuckDetection = "fallback"
)

type Deployment struct {
	Kind           Kind           `yaml:"kind"`
	Namespace      string         `yaml:"namespace"`
	Address        string         `yaml:"address"`
	StuckDetection StuckDetection `yaml:"stuck_detection"`
	TLS            TLS            `yaml:"tls"`
	// APIKeyEnv names the environment variable holding a Temporal API key.
	// The NAME, never the key: this file is committed, mounted read-only into
	// containers and pasted into tickets, so a key in it is a key in all of
	// those places (SECURITY.md P1).
	APIKeyEnv string `yaml:"api_key_env,omitempty"`
}

// TLS is optional and off by default, because the demo and most local
// self-hosted clusters are plaintext. Every field other than Enabled requires
// Enabled: a CA file on a plaintext connection is a setting that silently does
// nothing, and the operator who wrote it believes the link is verified.
type TLS struct {
	Enabled bool `yaml:"enabled"`
	// CAFile verifies the server against a private CA. Empty means the system
	// bundle, which is what Temporal Cloud needs (the image ships ca-certificates).
	CAFile string `yaml:"ca_file,omitempty"`
	// CertFile and KeyFile are the client certificate for mTLS. Both or neither.
	CertFile   string `yaml:"cert_file,omitempty"`
	KeyFile    string `yaml:"key_file,omitempty"`
	ServerName string `yaml:"server_name,omitempty"`
}

type Defaults struct {
	PollInterval       Duration `yaml:"poll_interval"`
	WindowPollInterval Duration `yaml:"window_poll_interval"`
	Buckets            []int    `yaml:"buckets"`
	SLOWindow          Duration `yaml:"slo_window"`
	// Terminal states that count as a closed execution for the SLI.
	// Terminated and Canceled belong here: if terminating a late workflow
	// removed it from the denominator, the SLO would improve as we destroyed
	// the evidence.
	ClosedOverBudgetStatuses []string `yaml:"closed_over_budget_statuses"`
}

type WorkflowType struct {
	Name           string   `yaml:"name"`
	TaskQueue      string   `yaml:"task_queue"`
	Budget         Duration `yaml:"budget"`
	Objective      float64  `yaml:"objective"`
	Owner          string   `yaml:"owner"`
	PhaseAttribute string   `yaml:"phase_attribute,omitempty"`
}

type Config struct {
	Deployment    Deployment     `yaml:"deployment"`
	Defaults      Defaults       `yaml:"defaults"`
	WorkflowTypes []WorkflowType `yaml:"workflow_types"`
}

// NamePattern is what a workflow type or task queue name may contain. The
// names are spliced into Visibility list-filter literals; quote() escapes
// them, and this is the second, independent layer — a name outside this set
// is far more likely a typo or an injection attempt than a real type. Real
// type names across the Go, Java, Python and TS SDKs fit it; widen it here,
// with a test, if one does not.
var NamePattern = regexp.MustCompile(`^[A-Za-z0-9_.:/-]{1,255}$`)

// envName is a POSIX environment variable name.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Upper bounds. Validate used to check only "> 0", so `budget: 99999999999w`
// or a thousand buckets loaded fine: the first wraps int64 nanoseconds into a
// negative cutoff, the second multiplies Visibility queries and series per
// poll. None of these limits is near a real SLO.
const (
	MaxBuckets     = 8
	MaxBucketValue = 100
	MaxBudget      = 366 * 24 * time.Hour
	MaxSLOWindow   = 366 * 24 * time.Hour
)

// MinPollInterval is enforced regardless of config. Visibility is rate-limited,
// hardest on Cloud, and a tight loop across many types is the fastest way to
// get a namespace throttled.
const MinPollInterval = 30 * time.Second

// Load reads and validates a config file.
//
// It returns an error for an unreviewed generated config on purpose — see the
// placeholder checks in Validate. The service must not start against budgets
// nobody has agreed to.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading slo-config: %w", err)
	}
	return Parse(data)
}

func Parse(data []byte) (*Config, error) {
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parsing slo-config: %w", err)
	}
	c.applyDefaults()
	return &c, c.Validate()
}

func (c *Config) applyDefaults() {
	if c.Defaults.PollInterval == 0 {
		c.Defaults.PollInterval = Duration(60 * time.Second)
	}
	if c.Defaults.WindowPollInterval == 0 {
		c.Defaults.WindowPollInterval = Duration(10 * time.Minute)
	}
	if len(c.Defaults.Buckets) == 0 {
		c.Defaults.Buckets = []int{1, 2, 5}
	}
	if c.Defaults.SLOWindow == 0 {
		c.Defaults.SLOWindow = Duration(28 * 24 * time.Hour)
	}
	if len(c.Defaults.ClosedOverBudgetStatuses) == 0 {
		c.Defaults.ClosedOverBudgetStatuses = []string{
			"Completed", "Failed", "Canceled", "Terminated", "TimedOut",
		}
	}
	if c.Deployment.StuckDetection == "" {
		c.Deployment.StuckDetection = StuckAuto
	}
}

func (c *Config) Validate() error {
	switch c.Deployment.Kind {
	case SelfHosted, Cloud:
	default:
		return fmt.Errorf("deployment.kind must be %q or %q, got %q", SelfHosted, Cloud, c.Deployment.Kind)
	}
	switch c.Deployment.StuckDetection {
	case StuckAuto, StuckReportedProblems, StuckFallback:
	default:
		return fmt.Errorf("deployment.stuck_detection must be auto|reported_problems|fallback, got %q",
			c.Deployment.StuckDetection)
	}
	if c.Deployment.Namespace == "" {
		return fmt.Errorf("deployment.namespace is required")
	}
	if err := c.Deployment.ValidateTransport(); err != nil {
		return err
	}
	if w := c.Defaults.SLOWindow.Std(); w <= 0 || w > MaxSLOWindow {
		return fmt.Errorf("defaults.slo_window must be in (0, %v], got %v", MaxSLOWindow, w)
	}
	if c.Defaults.PollInterval.Std() < MinPollInterval {
		return fmt.Errorf("defaults.poll_interval %v is below the %v floor; Visibility is rate-limited",
			c.Defaults.PollInterval.Std(), MinPollInterval)
	}
	if c.Defaults.WindowPollInterval.Std() < c.Defaults.PollInterval.Std() {
		return fmt.Errorf("defaults.window_poll_interval (%v) must be >= poll_interval (%v): the window queries span %v and are far more expensive",
			c.Defaults.WindowPollInterval.Std(), c.Defaults.PollInterval.Std(), c.Defaults.SLOWindow.Std())
	}

	// A bucket ladder without 1x cannot compute the SLI: bucket="1" is the
	// "still running past budget" term in the denominator.
	if len(c.Defaults.Buckets) > MaxBuckets {
		return fmt.Errorf("defaults.buckets has %d entries; at most %d (each one is a Visibility query per type per poll)",
			len(c.Defaults.Buckets), MaxBuckets)
	}
	hasOne := false
	seen := map[int]bool{}
	for _, b := range c.Defaults.Buckets {
		if b < 1 || b > MaxBucketValue {
			return fmt.Errorf("defaults.buckets values must be in [1, %d], got %d", MaxBucketValue, b)
		}
		if seen[b] {
			return fmt.Errorf("defaults.buckets has duplicate %d", b)
		}
		seen[b] = true
		if b == 1 {
			hasOne = true
		}
	}
	if !hasOne {
		return fmt.Errorf("defaults.buckets must include 1: bucket=\"1\" is the still-running-past-budget term in the SLI denominator")
	}

	if len(c.WorkflowTypes) == 0 {
		return fmt.Errorf("no workflow_types configured")
	}
	names := map[string]bool{}
	for i, w := range c.WorkflowTypes {
		if w.Name == "" {
			return fmt.Errorf("workflow_types[%d].name is required", i)
		}
		if !NamePattern.MatchString(w.Name) {
			return fmt.Errorf("workflow_types[%d].name %q must match %s", i, w.Name, NamePattern)
		}
		if w.TaskQueue != "" && !NamePattern.MatchString(w.TaskQueue) {
			return fmt.Errorf("workflow_types[%s].task_queue %q must match %s", w.Name, w.TaskQueue, NamePattern)
		}
		if names[w.Name] {
			return fmt.Errorf("workflow_types: duplicate name %q", w.Name)
		}
		names[w.Name] = true
		if b := w.Budget.Std(); b <= 0 || b > MaxBudget {
			return fmt.Errorf("workflow_types[%s].budget must be in (0, %v], got %v", w.Name, MaxBudget, b)
		}
		if w.Objective <= 0 || w.Objective >= 1 {
			return fmt.Errorf("workflow_types[%s].objective must be between 0 and 1 exclusive, got %v", w.Name, w.Objective)
		}
		if w.Owner == "" {
			return fmt.Errorf("workflow_types[%s].owner is required: it routes the alert", w.Name)
		}
		// budget-derive emits placeholders on purpose. Refusing to load them is
		// what makes "review before use" a guarantee rather than a comment
		// nobody read — an unreviewed config must not be able to page anyone.
		if strings.HasPrefix(strings.ToUpper(w.Owner), "TODO") {
			return fmt.Errorf("workflow_types[%s].owner is still the generated placeholder %q: set a real owner before loading this config", w.Name, w.Owner)
		}
		if strings.HasPrefix(strings.ToUpper(string(w.Budget.String())), "REPLACE_ME") {
			return fmt.Errorf("workflow_types[%s] has an unresolved budget placeholder", w.Name)
		}
	}
	return nil
}

// ValidateTransport checks the connection settings; budget-derive calls it on
// its flags so both tools refuse the same things. It never reads the API key
// itself: Validate stays a pure function of the file, and the monitor fails at
// startup if the named variable is empty (see internal/connect).
func (d Deployment) ValidateTransport() error {
	t := d.TLS
	if !t.Enabled && (t.CAFile != "" || t.CertFile != "" || t.KeyFile != "" || t.ServerName != "") {
		return fmt.Errorf("deployment.tls: ca_file, cert_file, key_file and server_name need tls.enabled: true; set without it they would be ignored and the connection would stay plaintext")
	}
	if (t.CertFile == "") != (t.KeyFile == "") {
		return fmt.Errorf("deployment.tls: cert_file and key_file must be set together")
	}
	if d.APIKeyEnv != "" {
		if !envName.MatchString(d.APIKeyEnv) {
			return fmt.Errorf("deployment.api_key_env must be an environment variable NAME, got %q (never put the key itself in this file)", d.APIKeyEnv)
		}
		// An API key is a bearer token: over plaintext, anyone on the path can
		// replay it. The SDK would turn TLS on by itself here; saying so in
		// the config keeps what the file claims and what happens the same.
		if !t.Enabled {
			return fmt.Errorf("deployment.api_key_env requires tls.enabled: true; an API key must not cross the network in cleartext")
		}
	}
	// Cloud accepts nothing else, so a cloud config without these would load,
	// then fail every poll — and a failed poll publishes nothing (by design),
	// leaving MonitorPollsStale as the only signal. Refuse it up front instead.
	if d.Kind == Cloud {
		if !t.Enabled {
			return fmt.Errorf("deployment.kind cloud requires tls.enabled: true")
		}
		if d.APIKeyEnv == "" && t.CertFile == "" {
			return fmt.Errorf("deployment.kind cloud requires credentials: api_key_env or tls.cert_file/key_file")
		}
	}
	return nil
}
