package devca

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"testing"
	"time"
)

func mustCA(t *testing.T) *CA {
	t.Helper()
	ca, err := NewCA("VaultWatch Dev CA", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return ca
}

func parse(t *testing.T, certPEM []byte) *x509.Certificate {
	t.Helper()
	b, _ := pem.Decode(certPEM)
	if b == nil {
		t.Fatal("no PEM block")
	}
	c, err := x509.ParseCertificate(b.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func pool(ca *CA) *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(ca.Cert)
	return p
}

func TestCAProperties(t *testing.T) {
	ca := mustCA(t)
	if !ca.Cert.IsCA || !ca.Cert.MaxPathLenZero {
		t.Fatal("CA must be a CA with MaxPathLen 0")
	}
	if ca.Cert.KeyUsage&x509.KeyUsageCertSign == 0 {
		t.Fatal("CA must have CertSign usage")
	}
}

func TestServerCertVerifiesForHostnames(t *testing.T) {
	ca := mustCA(t)
	certPEM, _, err := ca.Issue(Components()[0].Spec, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cert := parse(t, certPEM)
	for _, host := range []string{"vw-server", "localhost", "127.0.0.1"} {
		_, err := cert.Verify(x509.VerifyOptions{
			DNSName:   host,
			Roots:     pool(ca),
			KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		})
		if err != nil {
			t.Errorf("verify for %s: %v", host, err)
		}
	}
	if _, err := cert.Verify(x509.VerifyOptions{DNSName: "evil.example", Roots: pool(ca)}); err == nil {
		t.Error("server cert must not verify for an unlisted hostname")
	}
}

func TestClientCertCannotActAsServer(t *testing.T) {
	ca := mustCA(t)
	certPEM, _, err := ca.Issue(LeafSpec{CommonName: "vw-cli", Usage: clientAuth}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cert := parse(t, certPEM)
	_, err = cert.Verify(x509.VerifyOptions{Roots: pool(ca), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	if err == nil {
		t.Fatal("client-only cert must not verify for server auth")
	}
	_, err = cert.Verify(x509.VerifyOptions{Roots: pool(ca), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	if err != nil {
		t.Fatalf("client cert should verify for client auth: %v", err)
	}
}

func TestCertFromOtherCARejected(t *testing.T) {
	ca, other := mustCA(t), mustCA(t)
	certPEM, _, err := other.Issue(Components()[0].Spec, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parse(t, certPEM).Verify(x509.VerifyOptions{DNSName: "localhost", Roots: pool(ca)}); err == nil {
		t.Fatal("cert from a different CA must not verify")
	}
}

func TestLeafNeverOutlivesCA(t *testing.T) {
	ca := mustCA(t)
	certPEM, _, err := ca.Issue(LeafSpec{CommonName: "x", Usage: clientAuth, Validity: 10 * CAValidity}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if parse(t, certPEM).NotAfter.After(ca.Cert.NotAfter) {
		t.Fatal("leaf outlives CA")
	}
}

func TestIssueValidation(t *testing.T) {
	ca := mustCA(t)
	if _, _, err := ca.Issue(LeafSpec{Usage: clientAuth}, time.Now()); err == nil {
		t.Error("expected error for missing CommonName")
	}
	if _, _, err := ca.Issue(LeafSpec{CommonName: "x"}, time.Now()); err == nil {
		t.Error("expected error for missing usage")
	}
}

func TestLoadCARoundTripAndMismatch(t *testing.T) {
	ca := mustCA(t)
	keyPEM, err := ca.KeyPEM()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCA(ca.CertPEM(), keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Cert.Equal(ca.Cert) {
		t.Fatal("round-tripped cert differs")
	}

	otherKey, _ := mustCA(t).KeyPEM()
	if _, err := LoadCA(ca.CertPEM(), otherKey); err == nil {
		t.Fatal("expected error for mismatched key")
	}
	leafPEM, leafKey, _ := ca.Issue(LeafSpec{CommonName: "x", Usage: clientAuth}, time.Now())
	if _, err := LoadCA(leafPEM, leafKey); err == nil {
		t.Fatal("expected error loading a non-CA cert as CA")
	}
}

// TestMutualTLSHandshake proves the generated certs work for real mTLS:
// a client with a CA-signed client cert connects, one without is rejected.
func TestMutualTLSHandshake(t *testing.T) {
	ca := mustCA(t)
	now := time.Now()
	srvCertPEM, srvKeyPEM, err := ca.Issue(Components()[0].Spec, now)
	if err != nil {
		t.Fatal(err)
	}
	cliCertPEM, cliKeyPEM, err := ca.Issue(LeafSpec{CommonName: "vw-cli", Usage: clientAuth}, now)
	if err != nil {
		t.Fatal(err)
	}
	srvPair, err := tls.X509KeyPair(srvCertPEM, srvKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	cliPair, err := tls.X509KeyPair(cliCertPEM, cliKeyPEM)
	if err != nil {
		t.Fatal(err)
	}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{srvPair},
		ClientCAs:    pool(ca),
		ClientAuth:   tls.RequireAndVerifyClientCert,
		MinVersion:   tls.VersionTLS13,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = c.Write([]byte("ok"))
			}(c)
		}
	}()

	dial := func(certs []tls.Certificate) error {
		conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{
			RootCAs:      pool(ca),
			Certificates: certs,
			ServerName:   "localhost",
			MinVersion:   tls.VersionTLS13,
		})
		if err != nil {
			return err
		}
		defer conn.Close()
		// In TLS 1.3 the server's verdict on the client cert arrives after
		// the client handshake completes, so read to surface it.
		_, err = io.ReadAll(conn)
		return err
	}

	if err := dial([]tls.Certificate{cliPair}); err != nil {
		t.Fatalf("mTLS with valid client cert failed: %v", err)
	}
	if err := dial(nil); err == nil {
		t.Fatal("connection without client cert must be rejected")
	}
}
