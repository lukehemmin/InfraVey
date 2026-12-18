//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"infra.local/infravey/proto/agentv1"
)

type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pem  string
}

func newTestCA(t *testing.T, cn string) testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		IsCA:     true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return testCA{cert: cert, key: key, pem: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}
}

func (ca testCA) issueServer(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:   time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, key.Public(), ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func (ca testCA) signClientCSR(t *testing.T, csrPEM string) string {
	t.Helper()
	block, _ := pem.Decode([]byte(csrPEM))
	if block == nil {
		t.Fatal("invalid CSR PEM")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		t.Fatalf("invalid CSR: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(3), Subject: csr.Subject,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, csr.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEnrollAndTrustBoundaries(t *testing.T) {
	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	serverCA := newTestCA(t, "server-ca")
	agentCA := newTestCA(t, "agent-ca")
	caFile := writeFile(t, filepath.Join(dir, "server-ca.pem"), serverCA.pem, 0644)
	tokenFile := writeFile(t, filepath.Join(dir, "token"), "secret-enroll-token\n", 0600)

	var seenToken string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/agents/enroll" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Token string `json:"token"`
			CSR   string `json:"csr_pem"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		seenToken = req.Token
		_ = json.NewEncoder(w).Encode(map[string]string{
			"agent_id": "agent-1", "certificate_pem": agentCA.signClientCSR(t, req.CSR), "ca_pem": agentCA.pem,
		})
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{serverCA.issueServer(t)}}
	srv.StartTLS()
	defer srv.Close()

	// Reject a world-readable token file without leaking its contents.
	badToken := writeFile(t, filepath.Join(dir, "bad-token"), "do-not-leak-token", 0644)
	if err := cli(context.Background(), []string{
		"enroll", "--server", srv.URL, "--ca", caFile, "--state-dir", stateDir, "--token-file", badToken,
	}, &bytes.Buffer{}, log.New(&bytes.Buffer{}, "", 0)); err == nil || strings.Contains(err.Error(), "do-not-leak-token") {
		t.Fatalf("expected clean rejection for loose token file, got %v", err)
	}
	// Enrollment succeeds with an owner-only token file and strict state permissions.
	if err := cli(context.Background(), []string{
		"enroll", "--server", srv.URL, "--ca", caFile, "--state-dir", stateDir, "--token-file", tokenFile,
	}, &bytes.Buffer{}, log.New(&bytes.Buffer{}, "", 0)); err != nil {
		t.Fatalf("enroll failed: %v", err)
	}
	if seenToken != "secret-enroll-token" {
		t.Fatalf("unexpected token sent: %q", seenToken)
	}
	if info, err := os.Stat(stateDir); err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("state dir mode = %v (%v), want 0700", info.Mode().Perm(), err)
	}
	if info, err := os.Stat(filepath.Join(stateDir, stateName)); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("state file mode = %v (%v), want 0600", info.Mode().Perm(), err)
	}

	// Start a gRPC server signed by the returned agent CA; run without --ca must not trust it.
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lis.Close()
	clientPool := x509.NewCertPool()
	clientPool.AppendCertsFromPEM([]byte(agentCA.pem))
	grpcSrv := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{agentCA.issueServer(t)},
		ClientAuth:   tls.RequireAndVerifyClientCert, ClientCAs: clientPool,
	})))
	svc := &captureServer{}
	agentv1.RegisterAgentServiceServer(grpcSrv, svc)
	go func() { _ = grpcSrv.Serve(lis) }()
	defer grpcSrv.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	var logs bytes.Buffer
	_ = run(ctx, lis.Addr().String(), "", stateDir, log.New(&logs, "", 0).Printf)
	if svc.count() != 0 {
		t.Fatal("agent must not trust the enrollment CA to authenticate arbitrary gRPC servers")
	}

	// With explicit --ca, the agent authenticates both sides and sends telemetry.
	explicitCA := writeFile(t, filepath.Join(dir, "grpc-ca.pem"), agentCA.pem, 0644)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel2()
	_ = run(ctx2, lis.Addr().String(), explicitCA, stateDir, log.New(&logs, "", 0).Printf)
	if svc.count() == 0 {
		t.Fatal("expected authenticated report when server CA is explicitly configured")
	}
}

type captureServer struct {
	agentv1.UnimplementedAgentServiceServer
	mu       sync.Mutex
	requests []*agentv1.ReportRequest
}

func (s *captureServer) Report(_ context.Context, req *agentv1.ReportRequest) (*agentv1.ReportResponse, error) {
	s.mu.Lock()
	s.requests = append(s.requests, req)
	s.mu.Unlock()
	return &agentv1.ReportResponse{}, nil
}

func (s *captureServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

func TestReportLoopReconnectsAndDiscardsStaleQueue(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var attempts, heartbeats, samples int
	err := reportLoop(ctx, loopConfig{
		heartbeatEvery: 20 * time.Millisecond, sampleEvery: 10 * time.Millisecond, timeout: time.Second,
		retryMin: 5 * time.Millisecond, retryMax: 20 * time.Millisecond, jitter: func() float64 { return 0 },
		hostname: "host-a", os: "linux", arch: "amd64", logf: func(string, ...any) {},
		sample: func(context.Context) *agentv1.Sample { return &agentv1.Sample{} },
		report: func(_ context.Context, req *agentv1.ReportRequest) error {
			if req.ProtocolVersion != "1" || req.Hostname != "host-a" {
				t.Fatalf("unexpected request metadata: %+v", req)
			}
			attempts++
			if attempts <= 2 {
				return errors.New("temporary outage")
			}
			if req.Heartbeat {
				heartbeats++
			} else {
				samples++
			}
			if heartbeats >= 1 && samples >= 2 {
				cancel()
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("reportLoop returned error: %v", err)
	}
	if heartbeats < 1 || samples < 2 {
		t.Fatalf("expected recovery with heartbeats and samples, got %d/%d", heartbeats, samples)
	}
}
