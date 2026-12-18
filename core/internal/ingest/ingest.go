package ingest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"infra.local/infravey/core/internal/ca"
	"infra.local/infravey/core/internal/store"
	agentv1 "infra.local/infravey/proto/agentv1"
)

const maxCSRBytes = 8 << 10

type Config struct {
	// CA signs renewed agent certificates.
	CA *ca.Authority
	// CertTTL is the lifetime of a renewed certificate (default 365 days).
	CertTTL time.Duration
	// MinRenewInterval rejects renewals within this time of the agent's newest
	// certificate, bounding how many certificates a misbehaving agent can mint.
	// Zero uses min(10 minutes, CertTTL/6).
	MinRenewInterval time.Duration
}

type Server struct {
	agentv1.UnimplementedAgentServiceServer
	db  *pgxpool.Pool
	cfg Config
}

func New(db *pgxpool.Pool, cfg Config) *Server {
	if cfg.CertTTL <= 0 {
		cfg.CertTTL = 365 * 24 * time.Hour
	}
	if cfg.MinRenewInterval <= 0 {
		cfg.MinRenewInterval = min(10*time.Minute, cfg.CertTTL/6)
	}
	return &Server{db: db, cfg: cfg}
}

// activeCertificate matches an agent certificate that may authenticate: the
// agent is not revoked and the certificate is neither superseded nor expired.
const activeCertificate = `FROM agents a JOIN agent_certificates c ON c.agent_id = a.id
 WHERE a.id = $1 AND c.fingerprint = $2 AND a.revoked_at IS NULL
   AND c.superseded_at IS NULL AND c.expires_at > now()`

// VerifyConnection runs after normal client certificate chain validation,
// including on resumed handshakes. Every RPC separately re-checks the
// certificate, so a revocation also stops channels that are already open.
func (s *Server) VerifyConnection(state tls.ConnectionState) error {
	if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 {
		return errors.New("missing verified agent certificate")
	}
	cert := state.PeerCertificates[0]
	fp := sha256.Sum256(cert.Raw)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var active bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 `+activeCertificate+`)`, cert.Subject.CommonName, fp[:]).Scan(&active); err != nil || !active {
		return errors.New("inactive agent identity")
	}
	return nil
}

func peerCertificate(ctx context.Context) (*x509.Certificate, [32]byte, error) {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return nil, [32]byte{}, status.Error(codes.Unauthenticated, "missing peer")
	}
	ti, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(ti.State.PeerCertificates) == 0 {
		return nil, [32]byte{}, status.Error(codes.Unauthenticated, "client certificate required")
	}
	cert := ti.State.PeerCertificates[0]
	return cert, sha256.Sum256(cert.Raw), nil
}

func (s *Server) Report(ctx context.Context, req *agentv1.ReportRequest) (*agentv1.ReportResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if req.GetProtocolVersion() != "1" {
		return nil, status.Error(codes.InvalidArgument, "unsupported protocol_version")
	}
	sm := req.GetSample()
	if req.GetHeartbeat() == (sm != nil) || len(req.GetHostname()) > 255 || len(req.GetOs()) > 64 || len(req.GetArch()) > 64 || !validSample(sm) {
		return nil, status.Error(codes.InvalidArgument, "invalid telemetry")
	}
	cert, fp, err := peerCertificate(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "database unavailable")
	}
	defer tx.Rollback(ctx)
	var orgID, nodeID string
	err = tx.QueryRow(ctx, `SELECT a.organization_id, a.node_id `+activeCertificate+` FOR SHARE OF a`,
		cert.Subject.CommonName, fp[:]).Scan(&orgID, &nodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.Unauthenticated, "unknown, superseded, or revoked agent certificate")
	}
	if err != nil {
		return nil, status.Error(codes.Unavailable, "database unavailable")
	}
	// The first report with a renewed certificate proves the agent persisted
	// it, so older certificates of this agent stop authenticating. Newer ones
	// stay: an enrollment certificate may be used for the first time after a
	// renewal already issued its replacement, which must remain valid.
	if _, err = tx.Exec(ctx, `WITH used AS (
	   UPDATE agent_certificates SET first_used_at = now()
	   WHERE fingerprint = $1 AND first_used_at IS NULL RETURNING agent_id, created_at)
	 UPDATE agent_certificates c SET superseded_at = now() FROM used
	 WHERE c.agent_id = used.agent_id AND c.created_at < used.created_at AND c.superseded_at IS NULL`, fp[:]); err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	if _, err = tx.Exec(ctx, `UPDATE nodes SET hostname=$2, os=$3, arch=$4, last_seen_at=now() WHERE organization_id=$1 AND id=$5`,
		orgID, req.GetHostname(), req.GetOs(), req.GetArch(), nodeID); err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	if sm != nil {
		if _, err = tx.Exec(ctx, `INSERT INTO metrics_raw(organization_id,node_id,cpu_percent,memory_total_bytes,memory_used_bytes,disk_total_bytes,disk_used_bytes,network_rx_bytes,network_tx_bytes,network_rx_delta_bytes,network_tx_delta_bytes,network_delta_ms)
   VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			orgID, nodeID, sm.CpuPercent, u64(sm.MemoryTotalBytes), u64(sm.MemoryUsedBytes),
			u64(sm.DiskTotalBytes), u64(sm.DiskUsedBytes), u64(sm.NetworkRxBytes), u64(sm.NetworkTxBytes),
			u64(sm.NetworkRxDeltaBytes), u64(sm.NetworkTxDeltaBytes), sm.NetworkDeltaMs); err != nil {
			return nil, status.Error(codes.Internal, "database error")
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	return &agentv1.ReportResponse{}, nil
}

// Renew issues a new certificate for the calling agent. The current
// certificate stays valid until the new one is first used, so an agent that
// fails to persist the new certificate keeps working and can retry.
func (s *Server) Renew(ctx context.Context, req *agentv1.RenewRequest) (*agentv1.RenewResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if req.GetProtocolVersion() != "1" {
		return nil, status.Error(codes.InvalidArgument, "unsupported protocol_version")
	}
	if s.cfg.CA == nil {
		return nil, status.Error(codes.Unimplemented, "certificate renewal is not configured")
	}
	if len(req.GetCsrPem()) == 0 || len(req.GetCsrPem()) > maxCSRBytes {
		return nil, status.Error(codes.InvalidArgument, "invalid CSR")
	}
	cert, fp, err := peerCertificate(ctx)
	if err != nil {
		return nil, err
	}
	if err := differentKey(req.GetCsrPem(), cert); err != nil {
		return nil, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "database unavailable")
	}
	defer tx.Rollback(ctx)
	agentID := cert.Subject.CommonName
	var orgID, nodeID string
	err = tx.QueryRow(ctx, `SELECT a.organization_id, a.node_id `+activeCertificate+` FOR UPDATE OF a`,
		agentID, fp[:]).Scan(&orgID, &nodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.Unauthenticated, "unknown, superseded, or revoked agent certificate")
	}
	if err != nil {
		return nil, status.Error(codes.Unavailable, "database unavailable")
	}
	var tooSoon bool
	if err = tx.QueryRow(ctx, `SELECT COALESCE(max(created_at) > now() - make_interval(secs => $2), false)
	 FROM agent_certificates WHERE agent_id = $1`, agentID, s.cfg.MinRenewInterval.Seconds()).Scan(&tooSoon); err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	if tooSoon {
		return nil, status.Error(codes.ResourceExhausted, "certificate was renewed too recently")
	}
	certPEM, newFP, exp, err := s.cfg.CA.SignAgent([]byte(req.GetCsrPem()), agentID, s.cfg.CertTTL)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid CSR")
	}
	// Drop any earlier renewal the agent never used; keep the calling certificate.
	if _, err = tx.Exec(ctx, `UPDATE agent_certificates SET superseded_at = now()
	 WHERE agent_id = $1 AND fingerprint <> $2 AND superseded_at IS NULL`, agentID, fp[:]); err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	if _, err = tx.Exec(ctx, `INSERT INTO agent_certificates(fingerprint, agent_id, expires_at) VALUES ($1, $2, $3)`,
		newFP, agentID, exp); err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	if err = store.Audit(ctx, tx, orgID, nil, "agent.certificate.renew", &nodeID); err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	return &agentv1.RenewResponse{CertificatePem: string(certPEM)}, nil
}

// differentKey requires a fresh key pair, so a leaked old private key does
// not stay usable through renewal.
func differentKey(csrPEM string, current *x509.Certificate) error {
	block, rest := pem.Decode([]byte(csrPEM))
	if block == nil || block.Type != "CERTIFICATE REQUEST" || len(bytes.TrimSpace(rest)) != 0 {
		return status.Error(codes.InvalidArgument, "invalid CSR")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		return status.Error(codes.InvalidArgument, "invalid CSR")
	}
	newKey, err := x509.MarshalPKIXPublicKey(csr.PublicKey)
	if err != nil {
		return status.Error(codes.InvalidArgument, "invalid CSR")
	}
	if bytes.Equal(newKey, current.RawSubjectPublicKeyInfo) {
		return status.Error(codes.InvalidArgument, "renewal requires a new key pair")
	}
	return nil
}

func u64(v *uint64) *int64 {
	if v == nil {
		return nil
	}
	n := int64(*v)
	return &n
}

func validSample(s *agentv1.Sample) bool {
	if s == nil {
		return true
	}
	if s.CpuPercent != nil && (math.IsNaN(*s.CpuPercent) || *s.CpuPercent < 0 || *s.CpuPercent > 100) {
		return false
	}
	for _, v := range []*uint64{s.MemoryTotalBytes, s.MemoryUsedBytes, s.DiskTotalBytes, s.DiskUsedBytes, s.NetworkRxBytes, s.NetworkTxBytes, s.NetworkRxDeltaBytes, s.NetworkTxDeltaBytes} {
		if v != nil && *v > math.MaxInt64 {
			return false
		}
	}
	if !validNetworkDelta(s) {
		return false
	}
	return (s.MemoryTotalBytes == nil || s.MemoryUsedBytes == nil || *s.MemoryUsedBytes <= *s.MemoryTotalBytes) &&
		(s.DiskTotalBytes == nil || s.DiskUsedBytes == nil || *s.DiskUsedBytes <= *s.DiskTotalBytes)
}

// maxBytesPerMs is 1 Tbit/s, well above any NIC an agent can sum; larger
// deltas indicate a broken agent, not traffic.
const maxBytesPerMs = 125_000_000

// validNetworkDelta requires the three delta fields together, an interval of
// at most 60 s (the agent drops longer gaps) and a physically possible rate.
func validNetworkDelta(s *agentv1.Sample) bool {
	rx, tx, ms := s.NetworkRxDeltaBytes, s.NetworkTxDeltaBytes, s.NetworkDeltaMs
	if rx == nil && tx == nil && ms == nil {
		return true
	}
	if rx == nil || tx == nil || ms == nil || *ms == 0 || *ms > 60_000 {
		return false
	}
	limit := uint64(*ms) * maxBytesPerMs
	return *rx <= limit && *tx <= limit
}
