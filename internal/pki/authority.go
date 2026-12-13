// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Package pki is Aiyori's internal certificate authority. It gives every
// workload (web, api, migrate, postgres, redis) its own short-lived
// certificate, so every internal connection is mutual TLS with one identity
// per workload (docs/adr/0004-internal-mtls.md).
package pki

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// CALifetime is how long an internal CA certificate is valid. The CA
// rolls over by itself well before it ends (RolloverBefore); replacing it
// by hand is only for a leaked key (deploy/OPERATIONS.md).
const CALifetime = 5 * 365 * 24 * time.Hour

// The rollover of the CA: RolloverBefore its end the next CA is created
// and every workload trusts it too; PromoteBefore its end the next one
// signs, every leaf is reissued, and the previous one stays trusted until
// it ends. Between the two every workload renews its leaf at least once
// (LeafLifetime − RenewBefore), and every client reads the bundle again
// as it changes (the api's and the work role's PostgreSQL pool through
// pgx Config.RootCAs), so each trusts the next CA before any peer
// presents a leaf of it; after PromoteBefore every leaf of the old CA
// has ended before it does.
const (
	RolloverBefore = 120 * 24 * time.Hour
	PromoteBefore  = 60 * 24 * time.Hour
)

const (
	caCertFile       = "ca.crt"
	caKeyFile        = "ca.key"
	nextCertFile     = "next.crt"
	nextKeyFile      = "next.key"
	previousCertFile = "previous.crt"
)

// Authority signs workload certificates.
type Authority struct {
	cert    *x509.Certificate
	certPEM []byte
	key     crypto.Signer
	// bundle is what every workload trusts: this CA, the next one during
	// a rollover and the previous one until it ends.
	bundle []byte
}

// LoadOrCreateAuthority reads the CA from dir, or creates a new one there
// when dir holds none, and rolls it over when its end nears. It refuses a
// CA whose key is not its certificate's, or that ended without a next
// one. The CA keys never leave dir.
func LoadOrCreateAuthority(dir, trustDomain string, now time.Time) (*Authority, error) {
	current, next, err := loadCAs(dir, trustDomain, now)
	if err != nil {
		return nil, err
	}
	ends := current.cert.NotAfter
	// An ended CA without a next one is refused, not replaced: a clock that
	// ran ahead would otherwise make a CA whose leaves fail once it is right.
	if !now.Before(ends) && next == nil {
		return nil, fmt.Errorf("the internal CA ended on %s: replace it (deploy/OPERATIONS.md, Certificates and their rotation)", ends.Format(time.DateOnly))
	}
	if next == nil && now.After(ends.Add(-RolloverBefore)) {
		if next, err = createCA(dir, nextCertFile, nextKeyFile, trustDomain, now); err != nil {
			return nil, err
		}
	}
	if next != nil && (bytes.Equal(current.certPEM, next.certPEM) || now.After(ends.Add(-PromoteBefore))) {
		if current, err = promote(dir, current, next); err != nil {
			return nil, err
		}
		next = nil
	}
	previous, err := loadPrevious(dir, now)
	if err != nil {
		return nil, err
	}
	bundle := slices.Clone(current.certPEM)
	if next != nil {
		bundle = append(bundle, next.certPEM...)
	}
	current.bundle = append(bundle, previous...)
	return current, nil
}

// loadCAs reads the current CA, created when there is none, and the next
// one if a rollover started.
func loadCAs(dir, trustDomain string, now time.Time) (current, next *Authority, err error) {
	current, err = loadCA(dir, caCertFile, caKeyFile)
	if errors.Is(err, fs.ErrNotExist) {
		if current, err = createCA(dir, caCertFile, caKeyFile, trustDomain, now); err != nil {
			return nil, nil, err
		}
	}
	next, nextErr := loadCA(dir, nextCertFile, nextKeyFile)
	if nextErr != nil && !errors.Is(nextErr, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("next CA: %w", nextErr)
	}
	// A promotion that stopped after the certificate leaves the next CA's
	// certificate as the current one, with the old key or the new one;
	// LoadOrCreateAuthority finishes it.
	if errors.Is(err, errKeyMismatch) && next != nil && bytes.Equal(current.certPEM, next.certPEM) {
		current, err = next, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("CA: %w", err)
	}
	return current, next, nil
}

var errKeyMismatch = errors.New("the key is not the certificate's")

// loadCA reads a CA's certificate and key and checks that they belong
// together; fs.ErrNotExist when there is no certificate.
func loadCA(dir, certFile, keyFile string) (*Authority, error) {
	files := os.DirFS(dir)
	certPEM, err := fs.ReadFile(files, certFile)
	if err != nil {
		return nil, err
	}
	keyPEM, err := fs.ReadFile(files, keyFile)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", keyFile, err)
	}
	cert, err := parseCertificate(certPEM)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", certFile, err)
	}
	key, err := parseKey(keyPEM)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", keyFile, err)
	}
	if pub, ok := key.Public().(interface{ Equal(crypto.PublicKey) bool }); !ok || !pub.Equal(cert.PublicKey) {
		return &Authority{cert: cert, certPEM: certPEM}, fmt.Errorf("%s: %w", keyFile, errKeyMismatch)
	}
	return &Authority{cert: cert, certPEM: certPEM, key: key}, nil
}

// promote makes next the signing CA and keeps the current one's
// certificate as the previous; its key is deleted. The certificate is
// written before the key, which LoadOrCreateAuthority recovers from, and
// the next CA's certificate is deleted before its key, as createCA
// writes the key first: a next certificate always has its key.
func promote(dir string, current, next *Authority) (*Authority, error) {
	keyPEM, err := encodeKey(next.key)
	if err != nil {
		return nil, err
	}
	steps := []func() error{
		func() error { return writeFileAtomic(filepath.Join(dir, previousCertFile), current.certPEM, 0o644, -1) },
		func() error { return writeFileAtomic(filepath.Join(dir, caCertFile), next.certPEM, 0o644, -1) },
		func() error { return writeFileAtomic(filepath.Join(dir, caKeyFile), keyPEM, 0o600, -1) },
		func() error { return os.Remove(filepath.Join(dir, nextCertFile)) },
		func() error { return os.Remove(filepath.Join(dir, nextKeyFile)) },
	}
	if bytes.Equal(current.certPEM, next.certPEM) { // the stopped promotion: the previous CA is already kept
		steps = steps[1:]
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, fmt.Errorf("promote the next CA: %w", err)
		}
	}
	return next, nil
}

// loadPrevious is the previous CA's certificate while it lasts; it is
// deleted once it ended.
func loadPrevious(dir string, now time.Time) ([]byte, error) {
	certPEM, err := fs.ReadFile(os.DirFS(dir), previousCertFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read previous CA: %w", err)
	}
	cert, err := parseCertificate(certPEM)
	if err != nil {
		return nil, fmt.Errorf("previous CA: %w", err)
	}
	if now.Before(cert.NotAfter) {
		return certPEM, nil
	}
	if err := os.Remove(filepath.Join(dir, previousCertFile)); err != nil {
		return nil, fmt.Errorf("delete the ended previous CA: %w", err)
	}
	return nil, nil
}

func createCA(dir, certFile, keyFile, trustDomain string, now time.Time) (*Authority, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate CA key: %w", err)
	}
	serial, err := newSerial()
	if err != nil {
		return nil, err
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: trustDomain + " internal CA", SerialNumber: serial.Text(16)},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(CALifetime),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return nil, fmt.Errorf("create CA certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("parse CA certificate: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM, err := encodeKey(key)
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(dir, keyFile), keyPEM, 0o600, -1); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(dir, certFile), certPEM, 0o644, -1); err != nil {
		return nil, err
	}
	return &Authority{cert: cert, certPEM: certPEM, key: key}, nil
}

// CertificatePEM returns the CAs every workload trusts, the signing one
// first.
func (a *Authority) CertificatePEM() []byte { return a.bundle }

func newSerial() (*big.Int, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("generate serial number: %w", err)
	}
	return serial, nil
}

func parseCertificate(certPEM []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("no PEM certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

func parseKey(keyPEM []byte) (crypto.Signer, error) {
	block, _ := pem.Decode(keyPEM)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errors.New("no PEM private key")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, errors.New("private key cannot sign")
	}
	return signer, nil
}

func encodeKey(key crypto.Signer) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("encode private key: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}
