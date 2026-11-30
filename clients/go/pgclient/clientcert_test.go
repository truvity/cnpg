package pgclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writePair writes a self-signed ECDSA P-256 certificate with the given common
// name and its key (SEC1 PEM, as cert-manager writes tls.key) to dir.
func writePair(t *testing.T, dir, cn, name string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	kder, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, name+".crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, name+".key"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder}), 0o600))
}

func leafCN(t *testing.T, c *tls.Certificate) string {
	t.Helper()
	require.NotNil(t, c)
	require.NotEmpty(t, c.Certificate)
	x, err := x509.ParseCertificate(c.Certificate[0])
	require.NoError(t, err)
	return x.Subject.CommonName
}

// TestClientCertificateSurvivesBeforeConnect: the TLSConfig BeforeConnect gives
// each new connection carries the client certificate, read from its files at
// the handshake. On pgx 5.13 a replaced TLSConfig used to carry none (the
// file-backed loader is keyed by the parsed *tls.Config), so the server saw no
// certificate. A rotated Secret is used by the next handshake.
func TestClientCertificateSurvivesBeforeConnect(t *testing.T) {
	dir := t.TempDir()
	writePair(t, dir, "server-ca", "ca")
	writePair(t, dir, "app_owner", "tls")

	c := DefaultConfig()
	c.Host, c.Database, c.User = "db.example", "app", "app_owner"
	c.SSLRootCert = filepath.Join(dir, "ca.crt")
	c.SSLCert = filepath.Join(dir, "tls.crt")
	c.SSLKey = filepath.Join(dir, "tls.key")

	pc, err := buildPoolConfig(c)
	require.NoError(t, err)
	require.NotNil(t, pc.BeforeConnect)

	conn := pc.ConnConfig.Copy()
	require.NoError(t, pc.BeforeConnect(context.Background(), conn))
	tc := conn.TLSConfig
	require.NotNil(t, tc)
	assert.Empty(t, tc.Certificates, "the certificate is read at the handshake, never held")
	require.NotNil(t, tc.GetClientCertificate, "a replaced TLSConfig must still present the client certificate")

	// Whatever acceptable-CA list the server names, the certificate is sent.
	got, err := tc.GetClientCertificate(&tls.CertificateRequestInfo{AcceptableCAs: [][]byte{[]byte("some other CA")}})
	require.NoError(t, err)
	assert.Equal(t, "app_owner", leafCN(t, got))

	// The Secret is renewed in place: the next handshake reads the new pair.
	writePair(t, dir, "app_owner_renewed", "tls")
	got, err = tc.GetClientCertificate(&tls.CertificateRequestInfo{})
	require.NoError(t, err)
	assert.Equal(t, "app_owner_renewed", leafCN(t, got))
}

// TestNoClientCertificateWithoutFiles: a password client sets no loader.
func TestNoClientCertificateWithoutFiles(t *testing.T) {
	dir := t.TempDir()
	writePair(t, dir, "server-ca", "ca")

	c := DefaultConfig()
	c.Host, c.Database, c.User = "db.example", "app", "app_app"
	c.SSLRootCert = filepath.Join(dir, "ca.crt")
	c.Password = "secret"

	cc, err := connConfig(c)
	require.NoError(t, err)
	assert.Nil(t, cc.TLSConfig.GetClientCertificate)
}
