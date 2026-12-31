package core

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func imageChainTestCert(t *testing.T, cn string, ca bool, ip string, aia string, parent *tls.Certificate) *tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: ca, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature,
	}
	if ca {
		tmpl.KeyUsage |= x509.KeyUsageCertSign
	} else {
		tmpl.IPAddresses = []net.IP{net.ParseIP(ip)}
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		tmpl.IssuingCertificateURL = []string{aia}
	}
	signer, signKey := tmpl, any(key)
	if parent != nil {
		signer, signKey = parent.Leaf, parent.PrivateKey
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signer, &key.PublicKey, signKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

// An image server whose TLS chain leaves out the intermediate certificate is
// retried after the missing issuer is fetched, as plugin requests already are.
func TestImageChainTransportCompletesMissingIntermediate(t *testing.T) {
	root := imageChainTestCert(t, "image-root", true, "", "", nil)
	inter := imageChainTestCert(t, "image-inter", true, "", "", root)
	leaf := imageChainTestCert(t, "127.0.0.1", false, "127.0.0.1", "http://ca.example/inter.crt", inter)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{*leaf}}
	srv.StartTLS()
	defer srv.Close()

	roots := x509.NewCertPool()
	roots.AddCert(root.Leaf)
	oldRoots, oldFetch := imageChainRoots, imageChainIssuerFetcher
	imageChainRoots = roots
	imageChainIssuerFetcher = func(context.Context, *x509.Certificate) (*x509.Certificate, error) {
		return inter.Leaf, nil
	}
	defer func() {
		imageChainRoots, imageChainIssuerFetcher = oldRoots, oldFetch
	}()

	base := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}
	tr := newImageChainTransport(base)
	defer tr.CloseIdleConnections()
	resp, err := (&http.Client{Timeout: 5 * time.Second, Transport: tr}).Get(srv.URL)
	if err != nil {
		t.Fatalf("GET through imageChainTransport: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}
