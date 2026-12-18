package ca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadOrCreateAndSign(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key")
	a, err := LoadOrCreate(certPath, keyPath)
	if err != nil {
		t.Fatalf("create CA: %v", err)
	}
	b, err := LoadOrCreate(certPath, keyPath)
	if err != nil {
		t.Fatalf("reload CA: %v", err)
	}
	if string(a.PEM) != string(b.PEM) {
		t.Fatal("CA changed on reload")
	}

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	csrDER, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "ignored"}}, key)
	csrPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER})
	certPEM, fp, _, err := a.SignAgent(csrPEM, "agent-123", time.Hour)
	if err != nil || len(fp) != 32 {
		t.Fatalf("sign agent failed: %v", err)
	}
	blk, _ := pem.Decode(certPEM)
	cert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil || cert.Subject.CommonName != "agent-123" {
		t.Fatalf("unexpected cert CN: %v", err)
	}
	if _, err := cert.Verify(x509.VerifyOptions{Roots: a.Pool(), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatalf("cert verify failed: %v", err)
	}
}
