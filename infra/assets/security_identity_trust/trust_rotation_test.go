// Exercise: two disposable, in-memory certificate hierarchies; no TLS server,
// host trust store, network, key files, or external package is used.
package identitytrust

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"testing"
	"time"
)

type issuedCert struct {
	cert *x509.Certificate
	key  ed25519.PrivateKey
}

func issueLabCert(t *testing.T, tpl *x509.Certificate, parent *issuedCert) issuedCert {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer, signer := tpl, priv
	if parent != nil {
		issuer, signer = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, issuer, pub, signer)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return issuedCert{cert, priv}
}

type labChain struct{ root, intermediate, leaf *x509.Certificate }

func newLabChain(t *testing.T, label string, now time.Time) labChain {
	t.Helper()
	ca := func(id int64, name string) *x509.Certificate {
		return &x509.Certificate{
			SerialNumber: big.NewInt(id), Subject: pkix.Name{CommonName: name + " " + label},
			NotBefore: now.AddDate(-1, 0, 0), NotAfter: now.AddDate(1, 0, 0),
			IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
		}
	}
	root := issueLabCert(t, ca(1, "root"), nil)
	inter := issueLabCert(t, ca(2, "intermediate"), &root)
	leaf := issueLabCert(t, &x509.Certificate{
		SerialNumber: big.NewInt(3), DNSNames: []string{"documents.example.test"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, &inter)
	return labChain{root.cert, inter.cert, leaf.cert}
}

func labPool(certs ...*x509.Certificate) *x509.CertPool {
	p := x509.NewCertPool()
	for _, c := range certs {
		p.AddCert(c)
	}
	return p
}

func TestTrustRotation(t *testing.T) {
	now := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	a, b := newLabChain(t, "A", now), newLabChain(t, "B", now)
	const service = "documents.example.test"
	beforeRoots := labPool(a.root)
	both, onlyB := labPool(a.root, b.root), labPool(b.root)
	cases := []struct {
		name         string
		leaf         *x509.Certificate
		roots, inter *x509.CertPool
		dns          string
		at           time.Time
		want         string
	}{
		{"before/A", a.leaf, beforeRoots, labPool(a.intermediate), service, now, "ok"},
		{"before/B", b.leaf, beforeRoots, labPool(b.intermediate), service, now, "unknown authority"},
		{"overlap/A", a.leaf, both, labPool(a.intermediate), service, now, "ok"},
		{"overlap/B", b.leaf, both, labPool(b.intermediate), service, now, "ok"},
		{"after/A", a.leaf, onlyB, labPool(a.intermediate), service, now, "unknown authority"},
		{"after/B", b.leaf, onlyB, labPool(b.intermediate), service, now, "ok"},
		{"wrong_name", b.leaf, onlyB, labPool(b.intermediate), "billing.example.test", now, "name"},
		{"missing_intermediate", b.leaf, onlyB, labPool(), service, now, "unknown authority"},
		{"leaf_expired", b.leaf, onlyB, labPool(b.intermediate), service, now.Add(2 * time.Hour), "expired"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			chains, err := tc.leaf.Verify(x509.VerifyOptions{
				Roots: tc.roots, Intermediates: tc.inter, DNSName: tc.dns, CurrentTime: tc.at,
				KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			})
			got := "ok"
			if err != nil {
				var host x509.HostnameError
				var unknown x509.UnknownAuthorityError
				var invalid x509.CertificateInvalidError
				switch {
				case errors.As(err, &host):
					got = "name"
				case errors.As(err, &unknown):
					got = "unknown authority"
				case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
					got = "expired"
				default:
					t.Fatalf("unexpected error: %v", err)
				}
			} else if len(chains) != 1 || len(chains[0]) != 3 {
				t.Fatal("expected leaf, intermediate, root")
			}
			if got != tc.want {
				t.Fatalf("got %q; want %q", got, tc.want)
			}
		})
	}
}
