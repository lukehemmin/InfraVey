//go:build linux

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"runtime"
	"strconv"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"

	"infra.local/infravey/proto/agentv1"
)

const protocolVersion = "1"

func run(ctx context.Context, address, caFile, stateDir string, logf func(string, ...any)) error {
	serverName, err := serverNameFor(address)
	if err != nil {
		return err
	}
	roots, err := serverRoots(caFile)
	if err != nil {
		return err
	}
	identity, err := loadIdentity(stateDir)
	if err != nil {
		return err
	}
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		return errors.New("could not determine hostname")
	}
	conn, err := grpc.NewClient("dns:///"+address,
		grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			Certificates: []tls.Certificate{identity}, RootCAs: roots,
			ServerName: serverName, MinVersion: tls.VersionTLS12,
		})),
		grpc.WithDisableServiceConfig(), grpc.WithDisableRetry(),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(64<<10)),
	)
	if err != nil {
		return fmt.Errorf("create gRPC client: %w", err)
	}
	defer conn.Close()
	collector := newCollector()
	client := agentv1.NewAgentServiceClient(conn)
	return reportLoop(ctx, loopConfig{
		heartbeatEvery: 10 * time.Second, sampleEvery: 5 * time.Second, timeout: 3 * time.Second,
		retryMin: time.Second, retryMax: 30 * time.Second, jitter: rand.Float64,
		hostname: hostname, os: runtime.GOOS, arch: runtime.GOARCH, logf: logf,
		sample: collector.sample,
		report: func(ctx context.Context, req *agentv1.ReportRequest) error {
			_, err := client.Report(ctx, req)
			return err
		},
	})
}

func serverNameFor(address string) (string, error) {
	badAddress := errors.New("--address must be host:port (bracket IPv6 literals)")
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || port == "" {
		return "", badAddress
	}
	for _, c := range port {
		if c < '0' || c > '9' {
			return "", badAddress
		}
	}
	if p, err := strconv.ParseUint(port, 10, 16); err != nil || p == 0 {
		return "", badAddress
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.WithZone("").String(), nil
	}
	for _, c := range host {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
			return "", badAddress
		}
	}
	return host, nil
}

type loopConfig struct {
	heartbeatEvery, sampleEvery, timeout time.Duration
	retryMin, retryMax                   time.Duration
	hostname, os, arch                   string
	sample                               func(context.Context) *agentv1.Sample
	report                               func(context.Context, *agentv1.ReportRequest) error
	logf                                 func(string, ...any)
	jitter                               func() float64
}

func reportLoop(ctx context.Context, cfg loopConfig) error {
	nextHeartbeat, nextSample := time.Now(), time.Now()
	backoff := cfg.retryMin
	inOutage := false
	send := func(heartbeat bool) error {
		callCtx, cancel := context.WithTimeout(ctx, cfg.timeout)
		defer cancel()
		req := &agentv1.ReportRequest{
			ProtocolVersion: protocolVersion, Hostname: cfg.hostname, Os: cfg.os,
			Arch: cfg.arch, Heartbeat: heartbeat,
		}
		if !heartbeat {
			req.Sample = cfg.sample(callCtx)
		}
		return cfg.report(callCtx, req)
	}
	for ctx.Err() == nil {
		if !wait(ctx, min(time.Until(nextHeartbeat), time.Until(nextSample))) {
			return nil
		}
		var err error
		if now := time.Now(); !now.Before(nextHeartbeat) && ctx.Err() == nil {
			nextHeartbeat = now.Add(cfg.heartbeatEvery)
			err = send(true)
		}
		if now := time.Now(); err == nil && !now.Before(nextSample) && ctx.Err() == nil {
			nextSample = now.Add(cfg.sampleEvery)
			err = send(false)
		}
		if ctx.Err() != nil {
			return nil
		}
		if err == nil {
			if inOutage {
				cfg.logf("reporting recovered")
				inOutage = false
			}
			backoff = cfg.retryMin
			continue
		}
		if !inOutage {
			cfg.logf("reporting failed (%s); retrying", status.Code(err))
			inOutage = true
		}
		if !wait(ctx, retryDelay(backoff, cfg.jitter())) {
			return nil
		}
		backoff = min(backoff*2, cfg.retryMax)
		// Discard stale reports; sample afresh after the outage.
		nextHeartbeat, nextSample = time.Now(), time.Now()
	}
	return nil
}

func retryDelay(base time.Duration, fraction float64) time.Duration {
	// Equal jitter bounds delays to [base/2, base] and avoids retry storms.
	return base/2 + time.Duration(float64(base/2)*fraction)
}

func wait(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
