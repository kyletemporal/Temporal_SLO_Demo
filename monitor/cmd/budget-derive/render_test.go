package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/temporal-slo-demo/monitor/internal/config"
	"github.com/temporal-slo-demo/monitor/internal/visibility"
)

func rowFor(name string) row {
	return row{name: name, total: 500, results: []visibility.PercentileResult{
		{P: 0.50, Duration: time.Second, Converged: true},
		{P: 0.99, Duration: 2 * time.Second, Converged: true},
	}}
}

// The generated file must decode to exactly what was rendered: no value may
// add, remove or rename a key.
func TestRenderValuesCannotInjectKeys(t *testing.T) {
	dep := config.Deployment{
		Kind:      config.SelfHosted,
		Namespace: "default\nowner: attacker",
		Address:   "host:7233 # comment",
	}
	out := render([]row{rowFor("io.temporal.Order/v2")}, nil, dep, time.Hour, 3, time.Unix(0, 0))

	var c config.Config
	if err := yaml.Unmarshal([]byte(out), &c); err != nil {
		t.Fatalf("generated YAML does not parse: %v\n%s", err, out)
	}
	if c.Deployment.Namespace != dep.Namespace || c.Deployment.Address != dep.Address {
		t.Fatalf("values changed in round trip: ns=%q addr=%q", c.Deployment.Namespace, c.Deployment.Address)
	}
	if len(c.WorkflowTypes) != 1 || c.WorkflowTypes[0].Name != "io.temporal.Order/v2" {
		t.Fatalf("workflow types = %+v", c.WorkflowTypes)
	}
}

func TestRenderCarriesTransportSettings(t *testing.T) {
	dep := config.Deployment{Kind: config.Cloud, Namespace: "ns.acct", Address: "temporal.example.com:7233",
		TLS: config.TLS{Enabled: true}, APIKeyEnv: "TEMPORAL_API_KEY"}
	out := render([]row{rowFor("OrderWorkflow")}, nil, dep, time.Hour, 3, time.Unix(0, 0))
	var c config.Config
	if err := yaml.Unmarshal([]byte(out), &c); err != nil {
		t.Fatal(err)
	}
	if !c.Deployment.TLS.Enabled || c.Deployment.APIKeyEnv != "TEMPORAL_API_KEY" {
		t.Fatalf("transport settings lost: %+v\n%s", c.Deployment, out)
	}
	if err := c.Deployment.ValidateTransport(); err != nil {
		t.Fatalf("generated cloud deployment would not load: %v", err)
	}
}

func TestMonitorableDropsUnloadableNames(t *testing.T) {
	var warn bytes.Buffer
	got := monitorable([]string{"OrderWorkflow", "Evil\nowner: x", "a'b", "Ship/v2"}, &warn)
	if strings.Join(got, ",") != "OrderWorkflow,Ship/v2" {
		t.Fatalf("got %q", got)
	}
	if !strings.Contains(warn.String(), "skipping workflow type") {
		t.Fatalf("a dropped type must be reported: %q", warn.String())
	}
}
