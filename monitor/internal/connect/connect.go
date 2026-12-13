// Package connect turns the deployment section of slo-config.yaml into Temporal
// client options: plaintext, server-verified TLS, mTLS, and/or an API key.
//
// It exists because the monitor used to dial HostPort and Namespace only. A
// config could say `kind: cloud`, but nothing could reach Cloud or any cluster
// with frontend TLS, and the tempting workarounds are a plaintext tunnel or an
// InsecureSkipVerify patch (SECURITY.md P1). Shared by monitor and
// budget-derive so both dial the same way.
package connect

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"

	"go.temporal.io/sdk/client"

	"github.com/temporal-slo-demo/monitor/internal/config"
)

// Options builds client options. getenv is injected for tests; pass os.Getenv.
//
// It fails rather than degrading: an api_key_env naming an empty variable is
// an error, not an anonymous connection, because the anonymous attempt fails
// on every poll and a failed poll publishes nothing — the outage would show
// only as MonitorPollsStale, with the cause buried in a log line.
func Options(d config.Deployment, getenv func(string) string) (client.Options, error) {
	opts := client.Options{HostPort: d.Address, Namespace: d.Namespace}

	if d.TLS.Enabled {
		tc, err := tlsConfig(d.TLS)
		if err != nil {
			return client.Options{}, err
		}
		opts.ConnectionOptions.TLS = tc
	}
	if d.APIKeyEnv != "" {
		key := getenv(d.APIKeyEnv)
		if key == "" {
			return client.Options{}, fmt.Errorf("deployment.api_key_env names %s, which is empty or unset", d.APIKeyEnv)
		}
		// Go SDK 1.47 adds the temporal-namespace header itself; raw gRPC
		// clients and Java before 1.28.1 need it by hand (see CLAUDE.md).
		opts.Credentials = client.NewAPIKeyStaticCredentials(key)
	}
	return opts, nil
}

func tlsConfig(t config.TLS) (*tls.Config, error) {
	tc := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: t.ServerName}
	if t.CAFile != "" {
		pem, err := os.ReadFile(t.CAFile)
		if err != nil {
			return nil, fmt.Errorf("deployment.tls.ca_file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("deployment.tls.ca_file %s holds no PEM certificate", t.CAFile)
		}
		tc.RootCAs = pool
	}
	if t.CertFile != "" {
		cert, err := tls.LoadX509KeyPair(t.CertFile, t.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("deployment.tls client certificate: %w", err)
		}
		tc.Certificates = []tls.Certificate{cert}
	}
	// No InsecureSkipVerify, deliberately, and no setting to enable it. A
	// private CA goes in ca_file.
	return tc, nil
}
