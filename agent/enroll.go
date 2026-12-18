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
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"
)

const maxEnrollmentBytes = 256 << 10
const maxTokenBytes = 16 << 10

func enroll(ctx context.Context, server, token, caFile, stateDir string) error {
	u, err := enrollmentURL(server)
	if err != nil {
		return err
	}
	if token == "" || len(token) > maxTokenBytes {
		return errors.New("invalid enrollment token length")
	}
	roots, err := serverRoots(caFile)
	if err != nil {
		return err
	}
	root, err := openStateDir(stateDir, true)
	if err != nil {
		return err
	}
	defer root.Close()

	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		return errors.New("could not determine hostname")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate enrollment key: %w", err)
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: hostname},
	}, key)
	if err != nil {
		return fmt.Errorf("create enrollment CSR: %w", err)
	}
	payload, err := json.Marshal(struct {
		Token string `json:"token"`
		CSR   string `json:"csr_pem"`
	}{token, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr}))})
	if err != nil {
		return errors.New("could not encode enrollment request")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse // Never forward the token, even to the same origin.
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return errors.New("could not build enrollment request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		// Do not echo URLs, response text, or remote-controlled TLS error details.
		return errors.New("enrollment HTTPS request failed; check connectivity and server certificate trust")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("enrollment rejected (HTTP %d)", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxEnrollmentBytes+1))
	if err != nil || len(body) > maxEnrollmentBytes {
		return errors.New("could not read enrollment response")
	}
	var issued struct {
		AgentID        string `json:"agent_id"`
		CertificatePEM string `json:"certificate_pem"`
		CAPEM          string `json:"ca_pem"`
	}
	if err := json.Unmarshal(body, &issued); err != nil {
		return errors.New("invalid enrollment response")
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return fmt.Errorf("encode enrollment key: %w", err)
	}
	s := enrollmentState{
		AgentID: issued.AgentID, CertificatePEM: issued.CertificatePEM, CAPEM: issued.CAPEM,
		PrivateKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})),
	}
	if _, err := s.identity(); err != nil {
		return err
	}
	return saveState(root, s)
}

func enrollmentURL(server string) (*url.URL, error) {
	u, err := url.Parse(server)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.ForceQuery || u.RawQuery != "" || strings.Contains(server, "#") ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return nil, errors.New("--server must be an https:// origin without credentials, path, query, or fragment")
	}
	u.Path = "/api/v1/agents/enroll"
	u.RawPath = ""
	return u, nil
}

func serverRoots(path string) (*x509.CertPool, error) {
	if path == "" {
		return nil, nil // crypto/tls uses the system trust store.
	}
	pemData, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read server CA file: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pemData) {
		return nil, errors.New("server CA file does not contain a PEM certificate")
	}
	return roots, nil
}

func readToken(path string) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", errors.New("could not open token file (must not be a symlink)")
	}
	defer f.Close()
	if err := checkPrivateFile(f); err != nil {
		return "", errors.New("token file must be an owner-only regular file owned by the agent user")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxTokenBytes+1))
	if err != nil || len(data) > maxTokenBytes {
		return "", errors.New("could not read token file or it exceeds the size limit")
	}
	return strings.TrimSpace(string(data)), nil
}
