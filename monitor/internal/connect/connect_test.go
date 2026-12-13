package connect

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/temporal-slo-demo/monitor/internal/config"
)

func noEnv(string) string { return "" }

func TestPlaintextByDefault(t *testing.T) {
	o, err := Options(config.Deployment{Address: "temporal:7233", Namespace: "default"}, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	if o.ConnectionOptions.TLS != nil || o.Credentials != nil {
		t.Fatalf("plaintext deployment got TLS or credentials: %+v", o.ConnectionOptions)
	}
}

func TestAPIKeyFromNamedEnv(t *testing.T) {
	d := config.Deployment{Namespace: "ns.acct", TLS: config.TLS{Enabled: true}, APIKeyEnv: "K"}
	if _, err := Options(d, noEnv); err == nil || !strings.Contains(err.Error(), "empty or unset") {
		t.Fatalf("empty key variable must fail startup, got %v", err)
	}
	o, err := Options(d, func(k string) string {
		if k == "K" {
			return "secret"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.Credentials == nil || o.ConnectionOptions.TLS == nil {
		t.Fatal("api key must come with TLS and credentials")
	}
	if o.ConnectionOptions.TLS.InsecureSkipVerify {
		t.Fatal("InsecureSkipVerify must never be set")
	}
}

func TestTLSFiles(t *testing.T) {
	dir := t.TempDir()
	caPEM, certPEM, keyPEM := selfSigned(t)
	write := func(n string, b []byte) string {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ca, crt, key := write("ca.pem", caPEM), write("c.pem", certPEM), write("k.pem", keyPEM)

	o, err := Options(config.Deployment{TLS: config.TLS{Enabled: true, CAFile: ca, CertFile: crt, KeyFile: key, ServerName: "frontend"}}, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	tc := o.ConnectionOptions.TLS
	if tc.RootCAs == nil || len(tc.Certificates) != 1 || tc.ServerName != "frontend" || tc.MinVersion == 0 {
		t.Fatalf("tls config incomplete: %+v", tc)
	}

	bad := write("bad.pem", []byte("not a cert"))
	if _, err := Options(config.Deployment{TLS: config.TLS{Enabled: true, CAFile: bad}}, noEnv); err == nil {
		t.Fatal("a CA file with no certificate must fail, not fall back to the system pool")
	}
}

func selfSigned(t *testing.T) (certPEM, certPEM2, keyPEM []byte) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kd, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	c := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return c, c, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd})
}
