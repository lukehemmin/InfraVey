//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"

	"infra.local/infravey/proto/agentv1"
)

// signClient issues a client certificate for pub with explicit validity.
func (ca testCA) signClient(t *testing.T, pub any, cn string, notBefore, notAfter time.Time) string {
	t.Helper()
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: cn}, NotBefore: notBefore, NotAfter: notAfter,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, pub, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func (ca testCA) signCSR(t *testing.T, csrPEM string, notAfter time.Time) string {
	t.Helper()
	block, _ := pem.Decode([]byte(csrPEM))
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		t.Fatalf("invalid CSR: %v", err)
	}
	return ca.signClient(t, csr.PublicKey, csr.Subject.CommonName, time.Now().Add(-time.Minute), notAfter)
}

// writeState persists an identity whose certificate is valid in [notBefore, notAfter].
func writeState(t *testing.T, dir string, ca testCA, agentID string, notBefore, notAfter time.Time) enrollmentState {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	s := enrollmentState{
		AgentID: agentID, CAPEM: ca.pem,
		CertificatePEM: ca.signClient(t, key.Public(), agentID, notBefore, notAfter),
		PrivateKeyPEM:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})),
	}
	root, err := openStateDir(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := saveState(root, s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRenewDue(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	leaf := &x509.Certificate{NotBefore: start, NotAfter: start.Add(300 * 24 * time.Hour)}
	if renewDue(leaf, leaf.NotAfter.Add(-101*24*time.Hour)) {
		t.Fatal("renewal must not be due with more than a third of the lifetime left")
	}
	if !renewDue(leaf, leaf.NotAfter.Add(-99*24*time.Hour)) {
		t.Fatal("renewal must be due with less than a third of the lifetime left")
	}
}

func TestRenewLoopRetriesUntilRenewed(t *testing.T) {
	now := time.Now()
	notDue := &x509.Certificate{NotBefore: now.Add(-time.Hour), NotAfter: now.Add(10 * time.Hour)}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	calls := 0
	err := renewLoop(ctx, renewConfig{leaf: notDue, now: time.Now, checkEvery: time.Millisecond, retryEvery: time.Millisecond,
		logf: func(string, ...any) {}, renew: func(context.Context) error { calls++; return nil }})
	if err != nil || calls != 0 {
		t.Fatalf("not-due certificate: err=%v calls=%d, want nil and 0", err, calls)
	}

	due := &x509.Certificate{NotBefore: now.Add(-10 * time.Hour), NotAfter: now.Add(time.Hour)}
	var logs []string
	calls = 0
	err = renewLoop(context.Background(), renewConfig{leaf: due, now: time.Now, checkEvery: time.Hour, retryEvery: time.Millisecond,
		logf: func(f string, a ...any) { logs = append(logs, f) },
		renew: func(context.Context) error {
			calls++
			if calls < 3 {
				return errors.New("core unreachable")
			}
			return nil
		}})
	if !errors.Is(err, errRenewed) || calls != 3 || len(logs) != 2 {
		t.Fatalf("got err=%v calls=%d logs=%d, want errRenewed after 2 logged failures", err, calls, len(logs))
	}
}

func TestRenewCertificateValidatesBeforePersisting(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	agentCA := newTestCA(t, "agent-ca")
	otherCA := newTestCA(t, "other-ca")
	now := time.Now()
	current := writeState(t, dir, agentCA, "agent-1", now.Add(-50*time.Minute), now.Add(10*time.Minute))
	_, currentCert, err := loadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(dir, stateName))

	rejects := map[string]func(t *testing.T, csr string) (string, error){
		"rpc error": func(*testing.T, string) (string, error) { return "", errors.New("unavailable") },
		"foreign CA": func(t *testing.T, csr string) (string, error) {
			return otherCA.signCSR(t, csr, now.Add(2*time.Hour)), nil
		},
		"no extension": func(t *testing.T, csr string) (string, error) {
			return agentCA.signCSR(t, csr, now.Add(5*time.Minute)), nil
		},
	}
	for name, exchange := range rejects {
		err := renewCertificate(context.Background(), current, currentCert.Leaf, dir, func(_ context.Context, csr string) (string, error) {
			return exchange(t, csr)
		})
		if err == nil {
			t.Fatalf("%s: expected renewal to be rejected", name)
		}
		if after, _ := os.ReadFile(filepath.Join(dir, stateName)); !bytes.Equal(before, after) {
			t.Fatalf("%s: identity changed after a rejected renewal", name)
		}
	}

	var sentCSR string
	err = renewCertificate(context.Background(), current, currentCert.Leaf, dir, func(_ context.Context, csr string) (string, error) {
		sentCSR = csr
		return agentCA.signCSR(t, csr, now.Add(2*time.Hour)), nil
	})
	if err != nil {
		t.Fatalf("renewal failed: %v", err)
	}
	if !strings.Contains(sentCSR, "CERTIFICATE REQUEST") {
		t.Fatal("expected a PEM CSR to be sent")
	}
	next, nextCert, err := loadState(dir)
	if err != nil {
		t.Fatalf("persisted identity invalid: %v", err)
	}
	if next.AgentID != "agent-1" || next.PrivateKeyPEM == current.PrivateKeyPEM || !nextCert.Leaf.NotAfter.After(currentCert.Leaf.NotAfter) {
		t.Fatal("expected a new key and a later expiry for the same agent")
	}
	if info, err := os.Stat(filepath.Join(dir, stateName)); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("renewed state file mode = %v (%v), want 0600", info.Mode().Perm(), err)
	}
}

// renewServer signs renewals and records which certificate each report used.
type renewServer struct {
	agentv1.UnimplementedAgentServiceServer
	t        *testing.T
	ca       testCA
	mu       sync.Mutex
	renewals int
	seen     map[[32]byte]int
}

func (s *renewServer) Renew(_ context.Context, req *agentv1.RenewRequest) (*agentv1.RenewResponse, error) {
	s.mu.Lock()
	s.renewals++
	s.mu.Unlock()
	return &agentv1.RenewResponse{CertificatePem: s.ca.signCSR(s.t, req.GetCsrPem(), time.Now().Add(24*time.Hour))}, nil
}

func (s *renewServer) Report(ctx context.Context, _ *agentv1.ReportRequest) (*agentv1.ReportResponse, error) {
	p, _ := peer.FromContext(ctx)
	ti := p.AuthInfo.(credentials.TLSInfo)
	s.mu.Lock()
	s.seen[sha256.Sum256(ti.State.PeerCertificates[0].Raw)]++
	s.mu.Unlock()
	return &agentv1.ReportResponse{}, nil
}

func TestRunRenewsAndReconnects(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	agentCA := newTestCA(t, "agent-ca")
	now := time.Now()
	writeState(t, stateDir, agentCA, "agent-1", now.Add(-50*time.Minute), now.Add(10*time.Minute)) // renewal due

	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM([]byte(agentCA.pem))
	srv := &renewServer{t: t, ca: agentCA, seen: map[[32]byte]int{}}
	g := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{agentCA.issueServer(t)}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool,
	})))
	agentv1.RegisterAgentServiceServer(g, srv)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = g.Serve(lis) }()
	defer g.Stop()

	caFile := writeFile(t, filepath.Join(dir, "ca.pem"), agentCA.pem, 0644)
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	var logs bytes.Buffer
	if err := run(ctx, lis.Addr().String(), caFile, stateDir, log.New(&logs, "", 0).Printf); err != nil {
		t.Fatalf("run returned %v", err)
	}
	_, renewed, err := loadState(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.renewals != 1 {
		t.Fatalf("renewals = %d, want exactly 1 (renewed certificate is not due)", srv.renewals)
	}
	if srv.seen[sha256.Sum256(renewed.Leaf.Raw)] == 0 {
		t.Fatalf("no report used the renewed certificate; logs:\n%s", logs.String())
	}
	if !strings.Contains(logs.String(), "certificate renewed") {
		t.Fatalf("expected reconnect log, got:\n%s", logs.String())
	}
}
