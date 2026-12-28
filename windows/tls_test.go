package main

import (
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestIdentityPersistsAndRotates(t *testing.T) {
	certPath := filepath.Join(t.TempDir(), "tls-cert.pem")
	keyPath := filepath.Join(t.TempDir(), "tls-key.pem")

	id, certPEM, keyPEM, err := generateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if len(id.fingerprint) != 64 {
		t.Fatalf("fingerprint not SHA-256 hex: %q", id.fingerprint)
	}
	if err := saveIdentity(certPath, keyPath, certPEM, keyPEM); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(keyPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("private key permissions = %v, %v; want 0600", info.Mode().Perm(), err)
	}

	loaded, err := loadIdentity(certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.fingerprint != id.fingerprint {
		t.Fatalf("fingerprint changed across reload: %s != %s", loaded.fingerprint, id.fingerprint)
	}

	other, _, _, err := generateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if other.fingerprint == id.fingerprint {
		t.Fatal("rotated identity kept the same fingerprint")
	}
}

// The phone pins the QR fingerprint: handshake with the right pin succeeds,
// with a wrong pin it is rejected before any HTTP data is sent.
func TestTLSPinningAcceptReject(t *testing.T) {
	id, _, _, err := generateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	s := &server{identity: id}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", s.tlsConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				if tc, ok := c.(*tls.Conn); ok {
					_ = tc.Handshake()
				}
			}(conn)
		}
	}()

	dial := func(pin string) error {
		cfg := &tls.Config{
			InsecureSkipVerify: true, // identity is the pinned fingerprint
			MinVersion:         tls.VersionTLS12,
			VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if len(rawCerts) == 0 ||
					subtle.ConstantTimeCompare([]byte(certFingerprint(rawCerts[0])), []byte(pin)) != 1 {
					return errFingerprintMismatch
				}
				return nil
			},
		}
		conn, err := tls.Dial("tcp", ln.Addr().String(), cfg)
		if err != nil {
			return err
		}
		return conn.Close()
	}

	if err := dial(id.fingerprint); err != nil {
		t.Fatalf("correct fingerprint rejected: %v", err)
	}
	wrong := "0000000000000000000000000000000000000000000000000000000000000000"
	if err := dial(wrong); err == nil {
		t.Fatal("wrong fingerprint accepted")
	}
}

var errFingerprintMismatch = &fingerprintError{}

type fingerprintError struct{}

func (*fingerprintError) Error() string { return "fingerprint mismatch" }
