package uvicorn

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testPKI is a throw-away certificate authority with a server certificate (for
// 127.0.0.1, ::1 and localhost) and a client certificate, written to a temporary
// directory as the files that the ssl_* options name.
type testPKI struct {
	t    *testing.T
	dir  string
	ca   *x509.Certificate
	caK  *ecdsa.PrivateKey
	Pool *x509.CertPool

	CAFile         string // the CA certificate
	CertFile       string // server certificate
	KeyFile        string // server key, PKCS#8 and not encrypted
	CombinedFile   string // server certificate followed by its key
	ClientCertFile string
	ClientKeyFile  string
	serverKey      *ecdsa.PrivateKey
}

func writePEM(t testing.TB, path, typ string, der []byte) {
	t.Helper()
	writeBytes(t, path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}))
}

func writeBytes(t testing.TB, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func newTestPKI(t *testing.T) *testPKI {
	t.Helper()
	p := &testPKI{t: t, dir: t.TempDir()}
	gen := func() *ecdsa.PrivateKey {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	serial := int64(1)
	issue := func(tmpl, parent *x509.Certificate, pub *ecdsa.PublicKey, signer *ecdsa.PrivateKey) (*x509.Certificate, []byte) {
		serial++
		tmpl.SerialNumber = big.NewInt(serial)
		tmpl.NotBefore = time.Now().Add(-time.Hour)
		tmpl.NotAfter = time.Now().Add(24 * time.Hour)
		if parent == nil {
			parent = tmpl
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, signer)
		if err != nil {
			t.Fatal(err)
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return c, der
	}

	p.caK = gen()
	var caDER []byte
	p.ca, caDER = issue(&x509.Certificate{
		Subject:               pkix.Name{CommonName: "uvicorn test CA"},
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}, nil, &p.caK.PublicKey, p.caK)
	p.Pool = x509.NewCertPool()
	p.Pool.AddCert(p.ca)
	p.CAFile = filepath.Join(p.dir, "ca.pem")
	writePEM(t, p.CAFile, "CERTIFICATE", caDER)

	p.serverKey = gen()
	_, srvDER := issue(&x509.Certificate{
		Subject:     pkix.Name{CommonName: "localhost"},
		DNSNames:    []string{"localhost"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, p.ca, &p.serverKey.PublicKey, p.caK)
	p.CertFile = filepath.Join(p.dir, "server.pem")
	writePEM(t, p.CertFile, "CERTIFICATE", srvDER)
	keyDER, err := x509.MarshalPKCS8PrivateKey(p.serverKey)
	if err != nil {
		t.Fatal(err)
	}
	p.KeyFile = filepath.Join(p.dir, "server.key")
	writePEM(t, p.KeyFile, "PRIVATE KEY", keyDER)
	p.CombinedFile = filepath.Join(p.dir, "combined.pem")
	writeBytes(t, p.CombinedFile, append(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})...))

	clientKey := gen()
	_, cliDER := issue(&x509.Certificate{
		Subject:     pkix.Name{CommonName: "client-1"},
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}, p.ca, &clientKey.PublicKey, p.caK)
	p.ClientCertFile = filepath.Join(p.dir, "client.pem")
	writePEM(t, p.ClientCertFile, "CERTIFICATE", cliDER)
	ckDER, err := x509.MarshalPKCS8PrivateKey(clientKey)
	if err != nil {
		t.Fatal(err)
	}
	p.ClientKeyFile = filepath.Join(p.dir, "client.key")
	writePEM(t, p.ClientKeyFile, "PRIVATE KEY", ckDER)
	return p
}

// rogueClient returns a client certificate signed by a CA that the server does
// not know.
func (p *testPKI) rogueClient() tls.Certificate {
	p.t.Helper()
	other := newTestPKI(p.t)
	return other.clientCert()
}

func (p *testPKI) clientCert() tls.Certificate {
	p.t.Helper()
	c, err := tls.LoadX509KeyPair(p.ClientCertFile, p.ClientKeyFile)
	if err != nil {
		p.t.Fatal(err)
	}
	return c
}

// config is the Config that serves with the server certificate.
func (p *testPKI) config() Config {
	return Config{SSLCertfile: p.CertFile, SSLKeyfile: p.KeyFile}
}

// legacyEncryptedKey writes the server key as a traditional OpenSSL encrypted
// PEM ("Proc-Type: 4,ENCRYPTED") and returns the path.
func (p *testPKI) legacyEncryptedKey(password string) string {
	p.t.Helper()
	der, err := x509.MarshalECPrivateKey(p.serverKey)
	if err != nil {
		p.t.Fatal(err)
	}
	b, err := x509.EncryptPEMBlock(rand.Reader, "EC PRIVATE KEY", der, []byte(password), x509.PEMCipherAES256) //nolint:staticcheck // the format under test
	if err != nil {
		p.t.Fatal(err)
	}
	path := filepath.Join(p.dir, fmt.Sprintf("legacy-%d.key", keySeq.Add(1)))
	writeBytes(p.t, path, pem.EncodeToMemory(b))
	return path
}

// pbes2Key writes the server key as an "ENCRYPTED PRIVATE KEY" (PKCS#8 PBES2)
// and returns the path.
func (p *testPKI) pbes2Key(password string, params pbes2Params) string {
	p.t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(p.serverKey)
	if err != nil {
		p.t.Fatal(err)
	}
	path := filepath.Join(p.dir, fmt.Sprintf("pbes2-%d.key", keySeq.Add(1)))
	writePEM(p.t, path, "ENCRYPTED PRIVATE KEY", encryptPBES2(p.t, der, password, params))
	return path
}

// pbes2Params selects what encryptPBES2 writes.
type pbes2Params struct {
	cipherOID asn1.ObjectIdentifier // default aes-256-cbc
	prfOID    asn1.ObjectIdentifier // nil: the PRF field is left out (hmacWithSHA1)
	keyLength int                   // 0: not written
	iter      int                   // default 1000
	iterRaw   *int                  // written as the iteration count instead of iter (the key is derived with 1)
}

var (
	oidAES128CBC = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 2}
	oidAES192CBC = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 22}
	oidAES256CBC = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 42}
	oidDESEDE3   = asn1.ObjectIdentifier{1, 2, 840, 113549, 3, 7}
	oidHMACSHA1  = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 7}
	oidHMACSHA22 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 8}
	oidHMACSHA25 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 9}
	oidHMACSHA38 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 10}
	oidHMACSHA51 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 11}
)

// encryptPBES2 is an independent encoder of PKCS#8 EncryptedPrivateKeyInfo
// (RFC 8018 PBES2 with PBKDF2), used to round-trip the decoder over parameter
// combinations that the fixtures from OpenSSL do not cover.
func encryptPBES2(t testing.TB, der []byte, password string, p pbes2Params) []byte {
	t.Helper()
	if p.cipherOID == nil {
		p.cipherOID = oidAES256CBC
	}
	if p.iter == 0 {
		p.iter = 1000
	}
	var (
		keyLen, blockLen int
		newBlock         func([]byte) (cipher.Block, error)
	)
	switch {
	case p.cipherOID.Equal(oidAES128CBC):
		keyLen, blockLen, newBlock = 16, aes.BlockSize, aes.NewCipher
	case p.cipherOID.Equal(oidAES192CBC):
		keyLen, blockLen, newBlock = 24, aes.BlockSize, aes.NewCipher
	case p.cipherOID.Equal(oidAES256CBC):
		keyLen, blockLen, newBlock = 32, aes.BlockSize, aes.NewCipher
	case p.cipherOID.Equal(oidDESEDE3):
		keyLen, blockLen, newBlock = 24, des.BlockSize, des.NewTripleDESCipher
	default:
		t.Fatalf("unknown cipher %v", p.cipherOID)
	}
	h := sha1.New
	switch {
	case p.prfOID == nil, p.prfOID.Equal(oidHMACSHA1):
	case p.prfOID.Equal(oidHMACSHA22):
		h = sha256.New224
	case p.prfOID.Equal(oidHMACSHA25):
		h = sha256.New
	case p.prfOID.Equal(oidHMACSHA38):
		h = sha512.New384
	case p.prfOID.Equal(oidHMACSHA51):
		h = sha512.New
	default:
		t.Fatalf("unknown prf %v", p.prfOID)
	}
	salt := make([]byte, 16)
	iv := make([]byte, blockLen)
	_, _ = rand.Read(salt)
	_, _ = rand.Read(iv)
	key, err := pbkdf2.Key(h, password, salt, p.iter, keyLen)
	if err != nil {
		t.Fatal(err)
	}
	blk, err := newBlock(key)
	if err != nil {
		t.Fatal(err)
	}
	pad := blockLen - len(der)%blockLen
	plain := append(append([]byte(nil), der...), make([]byte, pad)...)
	for i := len(der); i < len(plain); i++ {
		plain[i] = byte(pad)
	}
	enc := make([]byte, len(plain))
	cipher.NewCBCEncrypter(blk, iv).CryptBlocks(enc, plain)

	type algID struct {
		Algorithm  asn1.ObjectIdentifier
		Parameters asn1.RawValue `asn1:"optional"`
	}
	mustMarshal := func(v any) asn1.RawValue {
		b, err := asn1.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return asn1.RawValue{FullBytes: b}
	}
	type pbkdf2Params struct {
		Salt      []byte
		Iter      int
		KeyLength int   `asn1:"optional"`
		PRF       algID `asn1:"optional"`
	}
	kp := pbkdf2Params{Salt: salt, Iter: p.iter}
	if p.iterRaw != nil {
		kp.Iter = *p.iterRaw
	}
	if p.keyLength != 0 {
		kp.KeyLength = p.keyLength
	}
	if p.prfOID != nil {
		kp.PRF = algID{Algorithm: p.prfOID, Parameters: asn1.NullRawValue}
	}
	type pbes2 struct {
		KDF    algID
		Scheme algID
	}
	body := mustMarshal(pbes2{
		KDF:    algID{Algorithm: asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 12}, Parameters: mustMarshal(kp)},
		Scheme: algID{Algorithm: p.cipherOID, Parameters: mustMarshal(iv)},
	})
	out, err := asn1.Marshal(struct {
		Alg  algID
		Data []byte
	}{algID{Algorithm: asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}, Parameters: body}, enc})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// httpsClient returns a client that trusts pki and uses adjust to change the
// TLS configuration. h2 lets it offer HTTP/2.
func httpsClient(t *testing.T, pki *testPKI, h2 bool, adjust func(*tls.Config)) *http.Client {
	t.Helper()
	cc := &tls.Config{RootCAs: pki.Pool}
	if adjust != nil {
		adjust(cc)
	}
	tr := &http.Transport{TLSClientConfig: cc, ForceAttemptHTTP2: h2}
	if !h2 {
		tr.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	}
	t.Cleanup(tr.CloseIdleConnections)
	return trackClient(t, &http.Client{Transport: tr, Timeout: 10 * time.Second})
}

// keySeq makes the file names of the encrypted keys unique per call.
var keySeq atomic.Int64

var (
	clientsMu     sync.Mutex
	clientsByTest = map[string][]*http.Client{}
)

// trackClient remembers c so that stop can close its idle connections before it
// shuts the server down: Go's HTTP/2 server otherwise waits up to a second for
// an idle client to answer the GOAWAY.
func trackClient(t *testing.T, c *http.Client) *http.Client {
	t.Helper()
	clientsMu.Lock()
	defer clientsMu.Unlock()
	clientsByTest[t.Name()] = append(clientsByTest[t.Name()], c)
	t.Cleanup(func() {
		clientsMu.Lock()
		defer clientsMu.Unlock()
		delete(clientsByTest, t.Name())
	})
	return c
}

func closeClients(t *testing.T) {
	t.Helper()
	clientsMu.Lock()
	defer clientsMu.Unlock()
	for _, c := range clientsByTest[t.Name()] {
		c.CloseIdleConnections()
	}
}
