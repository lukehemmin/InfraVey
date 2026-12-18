package api_test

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
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"

	"infra.local/infravey/core/internal/api"
	"infra.local/infravey/core/internal/auth"
	"infra.local/infravey/core/internal/ca"
	"infra.local/infravey/core/internal/ingest"
	"infra.local/infravey/core/internal/store"
	agentv1 "infra.local/infravey/proto/agentv1"
)

func TestPhase1Integration(t *testing.T) {
	dbURL := os.Getenv("INFRAVEY_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set INFRAVEY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	setupFile := filepath.Join(dir, "setup-token")
	_ = os.WriteFile(setupFile, []byte("test-setup-secret-123\n"), 0o600)
	authority, err := ca.LoadOrCreate(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatalf("ca: %v", err)
	}
	srv, err := api.New(db, authority, api.Config{
		PublicOrigin: "https://infravey.test", SetupTokenFile: setupFile, OfflineAfter: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	ts := httptest.NewTLSServer(srv.Router())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := ts.Client()
	client.Jar = jar
	post := func(path string, body any, withOrigin bool) *http.Response {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", ts.URL+path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		if withOrigin {
			req.Header.Set("Origin", "https://infravey.test")
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		return res
	}

	// Setup rejects missing origin and wrong token, then succeeds once.
	if res := post("/api/v1/setup", map[string]string{"email": "admin@example.com", "password": "correct-horse-battery", "setup_token": "test-setup-secret-123"}, false); res.StatusCode != 403 {
		t.Fatalf("expected 403 without Origin, got %d", res.StatusCode)
	}
	if res := post("/api/v1/setup", map[string]string{"email": "admin@example.com", "password": "correct-horse-battery", "setup_token": "wrong"}, true); res.StatusCode != 403 {
		t.Fatalf("expected 403 with wrong token, got %d", res.StatusCode)
	}
	if res := post("/api/v1/setup", map[string]string{"email": "admin@example.com", "password": "correct-horse-battery", "setup_token": "test-setup-secret-123"}, true); res.StatusCode != 204 {
		t.Fatalf("expected 204 on setup, got %d", res.StatusCode)
	}
	if res := post("/api/v1/setup", map[string]string{"email": "other@example.com", "password": "correct-horse-battery", "setup_token": "test-setup-secret-123"}, true); res.StatusCode != 409 {
		t.Fatalf("expected 409 on second setup, got %d", res.StatusCode)
	}

	// Login and create enrollment token.
	if res := post("/api/v1/auth/login", map[string]string{"email": "admin@example.com", "password": "correct-horse-battery"}, true); res.StatusCode != 204 {
		t.Fatalf("expected 204 on login, got %d", res.StatusCode)
	}
	res := post("/api/v1/agents/enrollment-tokens", map[string]string{"name": "node-1"}, true)
	if res.StatusCode != 201 {
		t.Fatalf("expected 201 token, got %d", res.StatusCode)
	}
	var tokResp struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(res.Body).Decode(&tokResp)
	res.Body.Close()

	// Viewer role cannot mint enrollment tokens.
	var orgID, viewerID string
	_ = db.QueryRow(ctx, `SELECT organization_id FROM installation`).Scan(&orgID)
	vHash, _ := auth.HashPassword("viewer-horse-battery")
	_ = db.QueryRow(ctx, `INSERT INTO users(email,password_hash) VALUES ('viewer@example.com',$1) RETURNING id`, vHash).Scan(&viewerID)
	_, _ = db.Exec(ctx, `INSERT INTO organization_members(organization_id,user_id,role) VALUES ($1,$2,'viewer')`, orgID, viewerID)
	vJar, _ := cookiejar.New(nil)
	vClient := *ts.Client()
	vClient.Jar = vJar
	vLoginBody, _ := json.Marshal(map[string]string{"email": "viewer@example.com", "password": "viewer-horse-battery"})
	vReq, _ := http.NewRequest("POST", ts.URL+"/api/v1/auth/login", bytes.NewReader(vLoginBody))
	vReq.Header.Set("Origin", "https://infravey.test")
	if vr, _ := vClient.Do(vReq); vr.StatusCode != 204 {
		t.Fatalf("viewer login: %d", vr.StatusCode)
	}
	vTokReq, _ := http.NewRequest("POST", ts.URL+"/api/v1/agents/enrollment-tokens", bytes.NewReader([]byte(`{"name":"denied"}`)))
	vTokReq.Header.Set("Origin", "https://infravey.test")
	if vr, _ := vClient.Do(vTokReq); vr.StatusCode != 403 {
		t.Fatalf("expected 403 for viewer, got %d", vr.StatusCode)
	}

	// Enroll agent once; replay must fail.
	agentKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	csrDER, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "node-1"}}, agentKey)
	csrPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER}))
	eRes := post("/api/v1/agents/enroll", map[string]string{"token": tokResp.Token, "csr_pem": csrPEM}, false)
	if eRes.StatusCode != 200 {
		t.Fatalf("enroll status %d", eRes.StatusCode)
	}
	var raw map[string]string
	_ = json.NewDecoder(eRes.Body).Decode(&raw)
	eRes.Body.Close()
	agentCertPEM := raw["certificate_pem"]
	if replay := post("/api/v1/agents/enroll", map[string]string{"token": tokResp.Token, "csr_pem": csrPEM}, false); replay.StatusCode != 401 {
		t.Fatalf("expected 401 on replayed token, got %d", replay.StatusCode)
	}

	// Start gRPC ingest server with mTLS and report metrics.
	srvCert, srvPool := selfSignedServer(t)
	reports := ingest.New(db, ingest.Config{CA: authority})
	gSrv := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{srvCert}, ClientCAs: authority.Pool(), ClientAuth: tls.RequireAndVerifyClientCert, MinVersion: tls.VersionTLS13,
		VerifyConnection: reports.VerifyConnection,
	})))
	agentv1.RegisterAgentServiceServer(gSrv, reports)
	lis, _ := net.Listen("tcp", "127.0.0.1:0")
	go gSrv.Serve(lis)
	defer gSrv.Stop()

	dial := func(certPEM string, key *ecdsa.PrivateKey) agentv1.AgentServiceClient {
		t.Helper()
		keyDER, _ := x509.MarshalECPrivateKey(key)
		keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
		clientCert, err := tls.X509KeyPair([]byte(certPEM), keyPEM)
		if err != nil {
			t.Fatalf("client pair: %v", err)
		}
		conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			Certificates: []tls.Certificate{clientCert}, RootCAs: srvPool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS13,
		})))
		if err != nil {
			t.Fatalf("grpc dial: %v", err)
		}
		t.Cleanup(func() { conn.Close() })
		return agentv1.NewAgentServiceClient(conn)
	}
	heartbeat := &agentv1.ReportRequest{ProtocolVersion: "1", Hostname: "host-1", Os: "linux", Arch: "amd64", Heartbeat: true}
	gClient := dial(agentCertPEM, agentKey)
	cpu := 42.5
	memTotal, memUsed := uint64(8192), uint64(4096)
	rxDelta, txDelta, deltaMs := uint64(10_000), uint64(2_500), uint32(5000)
	if _, err := gClient.Report(ctx, &agentv1.ReportRequest{
		ProtocolVersion: "1", Hostname: "host-1", Os: "linux", Arch: "amd64",
		Sample: &agentv1.Sample{NetworkRxDeltaBytes: &rxDelta, NetworkDeltaMs: &deltaMs},
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for an incomplete network delta, got %v", err)
	}
	if _, err = gClient.Report(ctx, &agentv1.ReportRequest{
		ProtocolVersion: "1", Hostname: "host-1", Os: "linux", Arch: "amd64",
		Sample: &agentv1.Sample{CpuPercent: &cpu, MemoryTotalBytes: &memTotal, MemoryUsedBytes: &memUsed,
			NetworkRxDeltaBytes: &rxDelta, NetworkTxDeltaBytes: &txDelta, NetworkDeltaMs: &deltaMs},
	}); err != nil {
		t.Fatalf("Report failed: %v", err)
	}

	// Verify node online and metric stored.
	nRes, _ := client.Get(ts.URL + "/api/v1/nodes")
	var nodes struct {
		Items []struct {
			ID     string
			Online bool
		}
	}
	_ = json.NewDecoder(nRes.Body).Decode(&nodes)
	nRes.Body.Close()
	if len(nodes.Items) != 1 || !nodes.Items[0].Online {
		t.Fatalf("expected 1 online node, got %+v", nodes.Items)
	}
	mRes, _ := client.Get(ts.URL + "/api/v1/nodes/" + nodes.Items[0].ID + "/metrics?minutes=5")
	var metrics struct {
		Items      []map[string]any
		Resolution string
	}
	_ = json.NewDecoder(mRes.Body).Decode(&metrics)
	mRes.Body.Close()
	if len(metrics.Items) != 1 || metrics.Items[0]["cpu_percent"] != 42.5 ||
		metrics.Items[0]["network_rx_bytes_per_second"] != 2000.0 || metrics.Items[0]["network_tx_bytes_per_second"] != 500.0 ||
		metrics.Items[0]["network_rx_bytes"] != nil || metrics.Resolution != "raw" {
		t.Fatalf("unexpected metrics: %+v", metrics)
	}
	for _, q := range []string{"minutes=1440", "minutes=43200", "minutes=999999"} {
		res, err := client.Get(ts.URL + "/api/v1/nodes/" + nodes.Items[0].ID + "/metrics?" + q)
		if err != nil {
			t.Fatal(err)
		}
		var series struct {
			Resolution  string `json:"resolution"`
			StepSeconds int    `json:"step_seconds"`
		}
		_ = json.NewDecoder(res.Body).Decode(&series)
		res.Body.Close()
		if res.StatusCode != 200 || (q == "minutes=1440" && series.StepSeconds != 60) || (q != "minutes=1440" && series.StepSeconds != 3600) {
			t.Fatalf("%s: status %d series %+v", q, res.StatusCode, series)
		}
	}

	// The same token hash is rejected after expiry even when never used.
	if _, err := db.Exec(ctx, `INSERT INTO agent_enrollment_tokens(token_hash,organization_id,name,expires_at) VALUES ($1,$2,'expired',now()-interval '1 second')`, auth.TokenHash("expired-test"), orgID); err != nil {
		t.Fatal(err)
	}
	if expired := post("/api/v1/agents/enroll", map[string]string{"token": "expired-test", "csr_pem": csrPEM}, false); expired.StatusCode != 401 {
		t.Fatalf("expected 401 for expired token, got %d", expired.StatusCode)
	}

	// An owner cannot read a node outside their session's organization.
	var otherOrg, otherNode string
	if err := db.QueryRow(ctx, `INSERT INTO organizations(name) VALUES ('Other') RETURNING id`).Scan(&otherOrg); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO nodes(organization_id,name) VALUES ($1,'other') RETURNING id`, otherOrg).Scan(&otherNode); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "/metrics"} {
		res, err := client.Get(ts.URL + "/api/v1/nodes/" + otherNode + suffix)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 404 {
			t.Fatalf("expected 404 across organization, got %d", res.StatusCode)
		}
	}

	// Opening a new Core pool runs migrations idempotently and preserves data.
	reopened, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var count int
	if err := reopened.QueryRow(ctx, `SELECT count(*) FROM metrics_raw WHERE node_id=$1`, nodes.Items[0].ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("metrics did not persist: count=%d err=%v", count, err)
	}

	// Certificate renewal over the authenticated channel.
	newCSR := func(key *ecdsa.PrivateKey) string {
		der, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "renew"}}, key)
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}))
	}
	renewKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if _, err := gClient.Renew(ctx, &agentv1.RenewRequest{ProtocolVersion: "1", CsrPem: newCSR(renewKey)}); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected ResourceExhausted right after enrollment, got %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE agent_certificates SET created_at = now() - interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	if _, err := gClient.Renew(ctx, &agentv1.RenewRequest{ProtocolVersion: "1", CsrPem: newCSR(agentKey)}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument when reusing the current key, got %v", err)
	}
	renewed, err := gClient.Renew(ctx, &agentv1.RenewRequest{ProtocolVersion: "1", CsrPem: newCSR(renewKey)})
	if err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	// Until the new certificate is used, the old one keeps working.
	if _, err := gClient.Report(ctx, heartbeat); err != nil {
		t.Fatalf("old certificate should stay valid before the renewed one is used: %v", err)
	}
	renewedClient := dial(renewed.GetCertificatePem(), renewKey)
	if _, err := renewedClient.Report(ctx, heartbeat); err != nil {
		t.Fatalf("Report with renewed certificate failed: %v", err)
	}
	if _, err := gClient.Report(ctx, heartbeat); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expected old certificate to be superseded after first use of the renewed one, got %v", err)
	}
	var nodeAgent struct {
		Agent *struct {
			Revoked              bool    `json:"revoked"`
			CertificateExpiresAt *string `json:"certificate_expires_at"`
		} `json:"agent"`
	}
	nr, _ := client.Get(ts.URL + "/api/v1/nodes/" + nodes.Items[0].ID)
	_ = json.NewDecoder(nr.Body).Decode(&nodeAgent)
	nr.Body.Close()
	if nodeAgent.Agent == nil || nodeAgent.Agent.Revoked || nodeAgent.Agent.CertificateExpiresAt == nil {
		t.Fatalf("expected active agent certificate expiry on node, got %+v", nodeAgent.Agent)
	}
	for _, bad := range []string{"/api/v1/nodes/not-a-uuid", "/api/v1/nodes/not-a-uuid/metrics", "/api/v1/nodes?cursor=bad"} {
		res, err := client.Get(ts.URL + bad)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 404 && res.StatusCode != 400 {
			t.Fatalf("%s: expected 400/404 for malformed id, got %d", bad, res.StatusCode)
		}
	}

	// An enrollment certificate used for the first time after its renewal was
	// already issued must not supersede that newer replacement.
	tok2 := post("/api/v1/agents/enrollment-tokens", map[string]string{"name": "node-2"}, true)
	var tok2Resp struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(tok2.Body).Decode(&tok2Resp)
	tok2.Body.Close()
	lateKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	late := post("/api/v1/agents/enroll", map[string]string{"token": tok2Resp.Token, "csr_pem": newCSR(lateKey)}, false)
	var lateRaw map[string]string
	_ = json.NewDecoder(late.Body).Decode(&lateRaw)
	late.Body.Close()
	if late.StatusCode != 200 {
		t.Fatalf("second enroll status %d", late.StatusCode)
	}
	if _, err := db.Exec(ctx, `UPDATE agent_certificates SET created_at = created_at - interval '1 hour' WHERE agent_id = $1`, lateRaw["agent_id"]); err != nil {
		t.Fatal(err)
	}
	lateClient := dial(lateRaw["certificate_pem"], lateKey)
	lateRenewKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	lateRenewed, err := lateClient.Renew(ctx, &agentv1.RenewRequest{ProtocolVersion: "1", CsrPem: newCSR(lateRenewKey)})
	if err != nil {
		t.Fatalf("Renew before first report failed: %v", err)
	}
	if _, err := lateClient.Report(ctx, heartbeat); err != nil {
		t.Fatalf("first report with the enrollment certificate failed: %v", err)
	}
	lateRenewedClient := dial(lateRenewed.GetCertificatePem(), lateRenewKey)
	if _, err := lateRenewedClient.Report(ctx, heartbeat); err != nil {
		t.Fatalf("renewed certificate was superseded by the older certificate's first use: %v", err)
	}
	if _, err := lateClient.Report(ctx, heartbeat); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expected enrollment certificate to be superseded by its renewal, got %v", err)
	}

	// Revoke agent and verify every certificate of it is rejected.
	if rev := post("/api/v1/agents/"+nodes.Items[0].ID+"/revoke", map[string]string{}, true); rev.StatusCode != 204 {
		t.Fatalf("expected 204 on revoke, got %d", rev.StatusCode)
	}
	if _, err = renewedClient.Report(ctx, heartbeat); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expected Unauthenticated after revoke, got %v", err)
	}
	if _, err = renewedClient.Renew(ctx, &agentv1.RenewRequest{ProtocolVersion: "1", CsrPem: newCSR(agentKey)}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expected revoked agent to be unable to renew, got %v", err)
	}
}

func selfSignedServer(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:    x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	kd, _ := x509.MarshalECPrivateKey(key)
	cPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	kPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd})
	pair, _ := tls.X509KeyPair(cPEM, kPEM)
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(cPEM)
	return pair, pool
}
