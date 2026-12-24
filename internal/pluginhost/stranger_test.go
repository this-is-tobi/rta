package pluginhost

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	mathbig "math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/tlstrust"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The digest a person compares is the server's own certificate's, which anybody who
// connects is handed. Somebody on the path could send it beside a CA of their own, without
// the key that goes with it: the handshake failed, and rta kept everything sent, the CA
// with it. Once the digest was trusted, as it was the right one, every certificate that
// CA signed was taken for the server's renewal, and the credential went to them. Keeping
// only a chain that signs its way down to the certificate is not enough: a certificate they
// make in the issuer's name, with the issuer's own public key, did sign it, and theirs
// signed that.
func TestATrustedCertificateBringsNoStrangerWithIt(t *testing.T) {
	for _, tc := range []struct {
		version uint16
		forged  bool
	}{{tls.VersionTLS12, false}, {tls.VersionTLS13, false}, {tls.VersionTLS12, true}, {tls.VersionTLS13, true}} {
		t.Setenv("RTA_DATA_DIR", t.TempDir())
		newKey := func() *ecdsa.PrivateKey {
			key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			return key
		}
		certificate := func(name string, key *ecdsa.PublicKey, ca bool, parent *x509.Certificate, by *ecdsa.PrivateKey) *x509.Certificate {
			tmpl := &x509.Certificate{SerialNumber: mathbig.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
				IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
				ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature,
				IsCA: ca, BasicConstraintsValid: true}
			if ca {
				tmpl.KeyUsage |= x509.KeyUsageCertSign
			}
			if parent == nil {
				parent = tmpl
			}
			der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, key, by)
			if err != nil {
				t.Fatal(err)
			}
			c, err := x509.ParseCertificate(der)
			if err != nil {
				t.Fatal(err)
			}
			return c
		}
		serverKey, strangerKey, theirCAKey := newKey(), newKey(), newKey()
		own := certificate("vault", &serverKey.PublicKey, false, nil, serverKey)
		theirCA := certificate("their CA", &theirCAKey.PublicKey, true, nil, theirCAKey)
		beside := [][]byte{own.Raw, theirCA.Raw}
		if tc.forged {
			beside = [][]byte{own.Raw, certificate("vault", &serverKey.PublicKey, true, theirCA, theirCAKey).Raw, theirCA.Raw}
		}
		var presents tls.Certificate
		answered := 0
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { answered++ }))
		srv.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			return &tls.Config{MaxVersion: tc.version, Certificates: []tls.Certificate{presents}}, nil
		}}
		srv.Config.ErrorLog = log.New(io.Discard, "", 0)
		srv.StartTLS()
		server := srv.Listener.Addr().String()
		c := reaching(&serviceStub{})

		presents = tls.Certificate{Certificate: beside, PrivateKey: strangerKey}
		if _, verr := healthAt(c, srv.URL, plugin.SurfaceCLI, ""); verr == nil {
			t.Fatal("the server's certificate presented without its key was taken")
		}
		if _, verr := tlstrust.Trust("vault", server, tlstrust.Fingerprint([][]byte{own.Raw})); verr != nil {
			t.Fatal(verr)
		}
		presents = tls.Certificate{Certificate: [][]byte{certificate("vault", &strangerKey.PublicKey, false, theirCA, theirCAKey).Raw, theirCA.Raw},
			PrivateKey: strangerKey}
		if _, verr := healthAt(c, srv.URL, plugin.SurfaceCLI, ""); verr == nil || answered != 0 {
			t.Errorf("TLS %x, forged issuer %v: a certificate the stranger's CA signed was taken (%d requests reached them)",
				tc.version, tc.forged, answered)
		}
		srv.Close()
	}
}
