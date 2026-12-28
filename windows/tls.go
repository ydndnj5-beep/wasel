package main

// TLS identity for the phone<->PC link (v1.2).
//
// The PC generates one self-signed ECDSA certificate on first run and
// persists cert+key next to settings.json (AppData\Wasel), so the identity
// survives restarts and self-updates. The certificate's SHA-256 fingerprint
// travels inside the pairing QR code; the phone pins it and refuses to talk
// to any other certificate, so a stranger on the LAN cannot impersonate the
// PC or read the traffic. The private key never leaves the PC: it is not in
// the QR code, the dashboard, or any deliverable.
//
// Rotating the QR code from the dashboard regenerates BOTH the pairing
// token and this certificate, which revokes the old pairing completely:
// the phone then sees a fingerprint mismatch and asks for a fresh scan.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

type tlsIdentity struct {
	certificate tls.Certificate
	fingerprint string // SHA-256 of the DER certificate, lowercase hex
}

func certFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

func identityPaths() (certPath, keyPath string) {
	dir := filepath.Dir(settingsPath())
	return filepath.Join(dir, "tls-cert.pem"), filepath.Join(dir, "tls-key.pem")
}

// loadOrCreateIdentity returns the persisted identity, generating and
// saving a fresh one on first run (or if the saved one is corrupt/expired,
// in which case the fingerprint changes and the phone must rescan once).
func loadOrCreateIdentity() (*tlsIdentity, error) {
	certPath, keyPath := identityPaths()
	if id, err := loadIdentity(certPath, keyPath); err == nil {
		return id, nil
	}
	id, certPEM, keyPEM, err := generateIdentity()
	if err != nil {
		return nil, err
	}
	if err := saveIdentity(certPath, keyPath, certPEM, keyPEM); err != nil {
		return nil, err
	}
	return id, nil
}

// rotateIdentity generates a brand-new identity and persists it. Used when
// the user asks for a new QR code: old token + old fingerprint both die.
func rotateIdentity() (*tlsIdentity, error) {
	certPath, keyPath := identityPaths()
	id, certPEM, keyPEM, err := generateIdentity()
	if err != nil {
		return nil, err
	}
	if err := saveIdentity(certPath, keyPath, certPEM, keyPEM); err != nil {
		return nil, err
	}
	return id, nil
}

func loadIdentity(certPath, keyPath string) (*tlsIdentity, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, err
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, err
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return nil, fmt.Errorf("saved certificate expired")
	}
	pair.Leaf = leaf
	return &tlsIdentity{certificate: pair, fingerprint: certFingerprint(leaf.Raw)}, nil
}

func generateIdentity() (id *tlsIdentity, certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, nil, err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, nil, nil, err
	}
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	for _, host := range lanHosts() {
		if ip := net.ParseIP(host); ip != nil {
			ips = append(ips, ip)
		}
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Wasel", Organization: []string{"Wasel"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(10, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"wasel.local", "localhost"},
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, nil, nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, nil, err
	}
	pair.Leaf = leaf
	return &tlsIdentity{certificate: pair, fingerprint: certFingerprint(der)}, certPEM, keyPEM, nil
}

func saveIdentity(certPath, keyPath string, certPEM, keyPEM []byte) error {
	if err := os.MkdirAll(filepath.Dir(certPath), 0o755); err != nil {
		return err
	}
	// Private key first with owner-only permissions, then the certificate.
	if err := writeFileAtomic(keyPath, keyPEM, 0o600); err != nil {
		return err
	}
	return writeFileAtomic(certPath, certPEM, 0o644)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	_ = os.Chmod(tmp, perm)
	return os.Rename(tmp, path)
}

// tlsConfig builds the phone-facing TLS configuration. GetCertificate
// always serves the server's current identity, so rotating the QR code
// swaps the certificate live without restarting the listener.
func (s *server) tlsConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		NextProtos: []string{"http/1.1"},
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			cert := s.identity.certificate
			return &cert, nil
		},
	}
}

func (s *server) fingerprint() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.identity.fingerprint
}
