package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"infra.local/infravey/core/internal/api"
	"infra.local/infravey/core/internal/ca"
	"infra.local/infravey/core/internal/ingest"
	"infra.local/infravey/core/internal/metrics"
	"infra.local/infravey/core/internal/store"
	agentv1 "infra.local/infravey/proto/agentv1"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	dbURL := mustEnv("INFRAVEY_DATABASE_URL", log)
	origin := mustEnv("INFRAVEY_PUBLIC_ORIGIN", log)
	tlsCert := mustEnv("INFRAVEY_TLS_CERT_FILE", log)
	tlsKey := mustEnv("INFRAVEY_TLS_KEY_FILE", log)
	caCert := mustEnv("INFRAVEY_AGENT_CA_CERT_FILE", log)
	caKey := mustEnv("INFRAVEY_AGENT_CA_KEY_FILE", log)
	setupFile := os.Getenv("INFRAVEY_SETUP_TOKEN_FILE")
	httpAddr := envOr("INFRAVEY_HTTP_ADDR", ":8080")
	grpcAddr := envOr("INFRAVEY_GRPC_ADDR", ":9443")
	certTTL := 365 * 24 * time.Hour
	if v := os.Getenv("INFRAVEY_AGENT_CERT_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 2*time.Minute || d > 825*24*time.Hour {
			log.Error("INFRAVEY_AGENT_CERT_TTL must be a Go duration between 2m and 19800h (825 days)")
			os.Exit(1)
		}
		certTTL = d
	}
	inviteTTL := 72 * time.Hour
	if v := os.Getenv("INFRAVEY_INVITE_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 15*time.Minute || d > 30*24*time.Hour {
			log.Error("INFRAVEY_INVITE_TTL must be a Go duration between 15m and 720h (30 days)")
			os.Exit(1)
		}
		inviteTTL = d
	}

	startupCtx, startupCancel := context.WithTimeout(ctx, 15*time.Second)
	db, err := store.Open(startupCtx, dbURL)
	startupCancel()
	if err != nil {
		log.Error("database init failed; verify connection settings and migration permissions")
		os.Exit(1)
	}
	defer db.Close()
	authority, err := ca.Load(caCert, caKey)
	if err != nil {
		log.Error("agent CA init failed", "err", err)
		os.Exit(1)
	}
	srvCert, err := tls.LoadX509KeyPair(tlsCert, tlsKey)
	if err != nil {
		log.Error("server TLS load failed", "err", err)
		os.Exit(1)
	}

	restSrv, err := api.New(db, authority, api.Config{PublicOrigin: origin, SetupTokenFile: setupFile, AgentCertTTL: certTTL, InviteTTL: inviteTTL, Log: log})
	if err != nil {
		log.Error("API init failed", "err", err)
		os.Exit(1)
	}
	httpSrv := &http.Server{Addr: httpAddr, Handler: restSrv.Router(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}

	reports := ingest.New(db, ingest.Config{CA: authority, CertTTL: certTTL})
	tlsCfg := &tls.Config{
		VerifyConnection: reports.VerifyConnection,
		Certificates:     []tls.Certificate{srvCert},
		ClientCAs:        authority.Pool(),
		ClientAuth:       tls.RequireAndVerifyClientCert,
		MinVersion:       tls.VersionTLS13,
	}
	grpcSrv := grpc.NewServer(grpc.Creds(credentials.NewTLS(tlsCfg)), grpc.MaxRecvMsgSize(16<<10), grpc.MaxConcurrentStreams(4), grpc.ConnectionTimeout(5*time.Second))
	agentv1.RegisterAgentServiceServer(grpcSrv, reports)
	lis, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		log.Error("gRPC listen failed", "err", err)
		os.Exit(1)
	}

	errCh := make(chan error, 2)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	go func() {
		if err := grpcSrv.Serve(lis); err != nil {
			errCh <- err
		}
	}()
	go func() {
		// Keeps 1-minute buckets at most ~30 s behind raw samples.
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			if err := metrics.Rollup(ctx, db); err != nil && ctx.Err() == nil {
				log.Warn("metric rollup failed")
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	go func() {
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := store.Prune(ctx, db); err != nil && ctx.Err() == nil {
					log.Warn("retention cleanup failed")
				}
			}
		}
	}()
	log.Info("infravey core listening", "http", httpAddr, "grpc", grpcAddr)
	failed := false
	select {
	case <-ctx.Done():
	case err := <-errCh:
		failed = true
		log.Error("server stopped", "err", err)
	}
	stop()
	shCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	defer context.AfterFunc(shCtx, grpcSrv.Stop)()
	if err := httpSrv.Shutdown(shCtx); err != nil {
		_ = httpSrv.Close()
	}
	grpcSrv.GracefulStop()
	if failed {
		db.Close()
		os.Exit(1)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func mustEnv(k string, log *slog.Logger) string {
	v := os.Getenv(k)
	if v == "" {
		log.Error("missing environment variable", "key", k)
		os.Exit(1)
	}
	return v
}
