//go:build linux

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"time"

	"google.golang.org/grpc/status"
)

// errRenewed tells run to reconnect with the newly persisted certificate.
var errRenewed = errors.New("agent certificate renewed")

// renewDue reports whether less than a third of the certificate's lifetime
// remains. For the default 365-day certificate that is about 122 days ahead
// of expiry, leaving months to retry while Core is unreachable.
func renewDue(leaf *x509.Certificate, now time.Time) bool {
	return leaf.NotAfter.Sub(now) < lifetime(leaf)/3
}

func lifetime(leaf *x509.Certificate) time.Duration {
	return max(leaf.NotAfter.Sub(leaf.NotBefore), time.Minute)
}

type renewConfig struct {
	leaf       *x509.Certificate
	now        func() time.Time
	checkEvery time.Duration // between checks while renewal is not due
	retryEvery time.Duration // after a failed renewal
	renew      func(context.Context) error
	logf       func(string, ...any)
}

// renewLoop checks immediately, then periodically, and returns errRenewed
// once a renewed certificate is persisted. It returns nil when ctx ends.
func renewLoop(ctx context.Context, cfg renewConfig) error {
	var delay time.Duration
	for {
		if !wait(ctx, delay) {
			return nil
		}
		if !renewDue(cfg.leaf, cfg.now()) {
			delay = cfg.checkEvery
			continue
		}
		err := cfg.renew(ctx)
		if err == nil {
			return errRenewed
		}
		if ctx.Err() != nil {
			return nil
		}
		cfg.logf("certificate renewal failed (%s); retrying in %s, current certificate expires %s",
			describeErr(err), cfg.retryEvery, cfg.leaf.NotAfter.UTC().Format(time.RFC3339))
		delay = cfg.retryEvery
	}
}

// renewCertificate generates a new key, exchanges a CSR for a certificate,
// validates it under the stored agent CA, and persists it atomically. The old
// identity stays on disk until the new one is fully validated.
func renewCertificate(ctx context.Context, current enrollmentState, currentLeaf *x509.Certificate, stateDir string,
	exchange func(ctx context.Context, csrPEM string) (string, error)) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate key: %w", err)
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: current.AgentID},
	}, key)
	if err != nil {
		return fmt.Errorf("create CSR: %w", err)
	}
	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	certPEM, err := exchange(callCtx, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr})))
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return fmt.Errorf("encode key: %w", err)
	}
	next := current
	next.CertificatePEM = certPEM
	next.PrivateKeyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	cert, err := next.identity()
	if err != nil {
		return fmt.Errorf("renewed certificate rejected: %w", err)
	}
	if cert.Leaf.Subject.CommonName != current.AgentID {
		return errors.New("renewed certificate is for a different agent")
	}
	if !cert.Leaf.NotAfter.After(currentLeaf.NotAfter) {
		return errors.New("renewed certificate does not extend validity; check the Core agent CA expiry")
	}
	return storeState(stateDir, next)
}

// describeErr avoids echoing remote-controlled error text into logs.
func describeErr(err error) string {
	if s, ok := status.FromError(err); ok {
		return s.Code().String()
	}
	return err.Error()
}
