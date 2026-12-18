package ingest

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	agentv1 "infra.local/infravey/proto/agentv1"
)

type Server struct {
	agentv1.UnimplementedAgentServiceServer
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Server { return &Server{db: db} }

// VerifyConnection runs after normal client certificate chain validation,
// including on resumed handshakes. Report separately checks active channels.
func (s *Server) VerifyConnection(state tls.ConnectionState) error {
	if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 {
		return errors.New("missing verified agent certificate")
	}
	cert := state.PeerCertificates[0]
	fp := sha256.Sum256(cert.Raw)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var active bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agents WHERE id=$1 AND fingerprint=$2 AND revoked_at IS NULL AND expires_at>now())`, cert.Subject.CommonName, fp[:]).Scan(&active); err != nil || !active {
		return errors.New("inactive agent identity")
	}
	return nil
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
	p, ok := peer.FromContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing peer")
	}
	ti, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(ti.State.PeerCertificates) == 0 {
		return nil, status.Error(codes.Unauthenticated, "client certificate required")
	}
	cert := ti.State.PeerCertificates[0]
	fp := sha256.Sum256(cert.Raw)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "database unavailable")
	}
	defer tx.Rollback(ctx)
	var orgID, nodeID string
	err = tx.QueryRow(ctx, `SELECT organization_id, node_id FROM agents
  WHERE id=$1 AND fingerprint=$2 AND revoked_at IS NULL AND expires_at>now() FOR SHARE`,
		cert.Subject.CommonName, fp[:]).Scan(&orgID, &nodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, status.Error(codes.Unauthenticated, "unknown or revoked agent")
	}
	if err != nil {
		return nil, status.Error(codes.Unavailable, "database unavailable")
	}
	if _, err = tx.Exec(ctx, `UPDATE nodes SET hostname=$2, os=$3, arch=$4, last_seen_at=now() WHERE organization_id=$1 AND id=$5`,
		orgID, req.GetHostname(), req.GetOs(), req.GetArch(), nodeID); err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	if sm != nil {
		if _, err = tx.Exec(ctx, `INSERT INTO metrics_raw(organization_id,node_id,cpu_percent,memory_total_bytes,memory_used_bytes,disk_total_bytes,disk_used_bytes,network_rx_bytes,network_tx_bytes)
   VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			orgID, nodeID, sm.CpuPercent, u64(sm.MemoryTotalBytes), u64(sm.MemoryUsedBytes),
			u64(sm.DiskTotalBytes), u64(sm.DiskUsedBytes), u64(sm.NetworkRxBytes), u64(sm.NetworkTxBytes)); err != nil {
			return nil, status.Error(codes.Internal, "database error")
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	return &agentv1.ReportResponse{}, nil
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
	for _, v := range []*uint64{s.MemoryTotalBytes, s.MemoryUsedBytes, s.DiskTotalBytes, s.DiskUsedBytes, s.NetworkRxBytes, s.NetworkTxBytes} {
		if v != nil && *v > math.MaxInt64 {
			return false
		}
	}
	return (s.MemoryTotalBytes == nil || s.MemoryUsedBytes == nil || *s.MemoryUsedBytes <= *s.MemoryTotalBytes) &&
		(s.DiskTotalBytes == nil || s.DiskUsedBytes == nil || *s.DiskUsedBytes <= *s.DiskTotalBytes)
}
