package ca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

type Authority struct {
	Cert *x509.Certificate
	Key  *ecdsa.PrivateKey
	PEM  []byte
}

func Load(certFile, keyFile string) (*Authority, error) {
	cb, e1 := os.ReadFile(certFile)
	kb, e2 := os.ReadFile(keyFile)
	if e1 != nil || e2 != nil {
		return nil, errors.New("unable to read agent CA")
	}
	cp, _ := pem.Decode(cb)
	kp, _ := pem.Decode(kb)
	if cp == nil || kp == nil {
		return nil, errors.New("invalid agent CA PEM")
	}
	cert, e1 := x509.ParseCertificate(cp.Bytes)
	key, e2 := x509.ParseECPrivateKey(kp.Bytes)
	now := time.Now()
	if e1 != nil || e2 != nil || !cert.IsCA || cert.KeyUsage&x509.KeyUsageCertSign == 0 || !key.PublicKey.Equal(cert.PublicKey) || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return nil, errors.New("invalid, expired, or mismatched agent CA")
	}
	return &Authority{Cert: cert, Key: key, PEM: cb}, nil
}

// LoadOrCreate is for isolated test instances. Deployed Core requires an existing CA.
func LoadOrCreate(certFile, keyFile string) (*Authority, error) {
	if _, err := os.Stat(certFile); !errors.Is(err, os.ErrNotExist) {
		return Load(certFile, keyFile)
	}
	if _, err := os.Stat(keyFile); !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("agent CA key exists without certificate or is inaccessible")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	tpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "InfraVey Agent CA"},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true, IsCA: true, MaxPathLen: 0, MaxPathLenZero: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	kd, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	cb := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	kb := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd})
	if err := writeFile(certFile, cb, 0o644); err != nil {
		return nil, err
	}
	if err := writeFile(keyFile, kb, 0o600); err != nil {
		return nil, err
	}
	return &Authority{Cert: cert, Key: key, PEM: cb}, nil
}

func (a *Authority) SignAgent(csrPEM []byte, agentID string, ttl time.Duration) ([]byte, []byte, time.Time, error) {
	block, _ := pem.Decode(csrPEM)
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return nil, nil, time.Time{}, errors.New("invalid CSR")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		return nil, nil, time.Time{}, errors.New("invalid CSR signature")
	}
	pub, ok := csr.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return nil, nil, time.Time{}, errors.New("CSR must contain an ECDSA P-256 key")
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	now := time.Now().UTC()
	exp := now.Add(ttl)
	if !exp.Before(a.Cert.NotAfter) {
		exp = a.Cert.NotAfter.Add(-time.Minute)
	}
	if !exp.After(now) {
		return nil, nil, time.Time{}, errors.New("agent CA expires too soon")
	}
	tpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: agentID},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: exp,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, a.Cert, csr.PublicKey, a.Key)
	if err != nil {
		return nil, nil, time.Time{}, err
	}
	fp := sha256.Sum256(der)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), fp[:], exp, nil
}

func (a *Authority) Pool() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(a.Cert)
	return p
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp.%d", path, time.Now().UnixNano())
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Link(tmp, path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
