//go:build linux

package main

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
)

const stateName = "identity.json"
const maxStateBytes = 2 * maxEnrollmentBytes

type enrollmentState struct {
	AgentID        string `json:"agent_id"`
	CertificatePEM string `json:"certificate_pem"`
	PrivateKeyPEM  string `json:"private_key_pem"`
	CAPEM          string `json:"ca_pem"`
}

func (s enrollmentState) identity() (tls.Certificate, error) {
	if strings.TrimSpace(s.AgentID) == "" {
		return tls.Certificate{}, errors.New("enrollment identity is missing the agent ID")
	}
	cert, err := tls.X509KeyPair([]byte(s.CertificatePEM), []byte(s.PrivateKeyPEM))
	if err != nil {
		return tls.Certificate{}, errors.New("agent identity certificate and private key are invalid or do not match")
	}
	// The enrollment CA validates only the agent's own client identity. It is not server trust.
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(s.CAPEM)) {
		return tls.Certificate{}, errors.New("enrollment identity is missing a valid agent CA")
	}
	intermediates := x509.NewCertPool()
	for _, der := range cert.Certificate[1:] {
		intermediate, err := x509.ParseCertificate(der)
		if err != nil {
			return tls.Certificate{}, errors.New("invalid agent certificate chain")
		}
		intermediates.AddCert(intermediate)
	}
	// Parse explicitly rather than depending on tls.X509KeyPair's GODEBUG-dependent Leaf field.
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return tls.Certificate{}, errors.New("invalid agent certificate")
	}
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots: roots, Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}); err != nil {
		return tls.Certificate{}, errors.New("agent certificate is not currently valid for client authentication under the enrollment CA; if it expired, revoke this agent and re-enroll")
	}
	cert.Leaf = leaf
	return cert, nil
}

func openStateDir(path string, create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, fmt.Errorf("create state directory: %w", err)
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect state directory: %w", err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 || !ownedByAgent(info) {
		return nil, errors.New("state directory must be a real directory owned by the agent user with mode 0700")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, fmt.Errorf("open state directory: %w", err)
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) || opened.Mode().Perm() != 0700 || !ownedByAgent(opened) {
		root.Close()
		return nil, errors.New("state directory changed while opening it")
	}
	return root, nil
}

func ownedByAgent(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid())
}

func checkPrivateFile(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	mode := info.Mode()
	if !mode.IsRegular() || mode.Perm()&0077 != 0 || !ownedByAgent(info) {
		return errors.New("expected an owner-only regular file owned by the agent user")
	}
	return nil
}

func saveState(root *os.Root, s enrollmentState) error {
	// A single rename publishes the certificate, key, and metadata together.
	temp := ".identity-" + rand.Text()
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("create state file: %w", err)
	}
	defer root.Remove(temp)
	defer f.Close()
	if err := f.Chmod(0600); err != nil {
		return fmt.Errorf("set state file permissions: %w", err)
	}
	if err := json.NewEncoder(f).Encode(s); err != nil {
		return fmt.Errorf("write state file: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("sync state file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close state file: %w", err)
	}
	dir, err := root.Open(".")
	if err != nil {
		return fmt.Errorf("open state directory for sync: %w", err)
	}
	defer dir.Close()
	if err := root.Rename(temp, stateName); err != nil {
		return fmt.Errorf("publish state file: %w", err)
	}
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("identity published but state directory sync failed: %w", err)
	}
	return nil
}

func loadIdentity(path string) (tls.Certificate, error) {
	_, cert, err := loadState(path)
	return cert, err
}

// loadState reads and validates the persisted identity.
func loadState(path string) (enrollmentState, tls.Certificate, error) {
	var s enrollmentState
	root, err := openStateDir(path, false)
	if err != nil {
		return s, tls.Certificate{}, err
	}
	defer root.Close()
	f, err := root.OpenFile(stateName, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return s, tls.Certificate{}, fmt.Errorf("open agent identity (enroll first): %w", err)
	}
	defer f.Close()
	if err := checkPrivateFile(f); err != nil {
		return s, tls.Certificate{}, fmt.Errorf("unsafe agent identity file: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxStateBytes+1))
	if err != nil || len(data) > maxStateBytes {
		return s, tls.Certificate{}, errors.New("could not read agent identity or it exceeds the size limit")
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, tls.Certificate{}, errors.New("invalid agent identity file")
	}
	cert, err := s.identity()
	return s, cert, err
}

// storeState atomically replaces the persisted identity.
func storeState(path string, s enrollmentState) error {
	root, err := openStateDir(path, false)
	if err != nil {
		return err
	}
	defer root.Close()
	return saveState(root, s)
}
