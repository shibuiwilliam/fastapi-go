package uvicorn

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixturePassword = "secret-pw"

func fixture(name string) string { return filepath.Join("testdata", "tls", name) }

// TestLoadCertificateEncryptedKeys loads private keys that OpenSSL and the
// Python cryptography package encrypted (testdata/tls, all with the same EC key
// and the certificate plain.cert.pem), the cases that ssl.SSLContext.load_cert_chain
// handles with ssl_keyfile_password.
func TestLoadCertificateEncryptedKeys(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		file string
		desc string
	}{
		{"plain.ec.pem", "SEC1 EC PRIVATE KEY, not encrypted"},
		{"plain.pkcs8.pem", "PKCS#8, not encrypted"},
		{"pbes2-aes256-sha256.pem", "PBES2 PBKDF2-HMAC-SHA256 AES-256-CBC (openssl pkcs8 default)"},
		{"pbes2-aes128-sha1.pem", "PBES2 PBKDF2-HMAC-SHA1 AES-128-CBC"},
		{"pbes2-des3-sha512.pem", "PBES2 PBKDF2-HMAC-SHA512 DES-EDE3-CBC"},
		{"cryptography-best.pem", "cryptography BestAvailableEncryption (the uvicorn test suite's key)"},
		{"legacy-aes256.pem", "Proc-Type: 4,ENCRYPTED AES-256-CBC (traditional OpenSSL)"},
	} {
		t.Run(tt.file, func(t *testing.T) {
			t.Parallel()
			cert, err := loadCertificate(fixture("plain.cert.pem"), fixture(tt.file), fixturePassword)
			if err != nil {
				t.Fatalf("%s: %v", tt.desc, err)
			}
			if len(cert.Certificate) != 1 || cert.PrivateKey == nil {
				t.Errorf("incomplete certificate: %+v", cert)
			}
		})
	}
}

func TestLoadCertificatePasswordProblems(t *testing.T) {
	t.Parallel()
	enc := fixture("pbes2-aes256-sha256.pem")
	legacy := fixture("legacy-aes256.pem")
	for _, tt := range []struct {
		name, key, password, want string
	}{
		{"wrong password pbes2", enc, "nope", "password"},
		{"wrong password legacy", legacy, "nope", "password"},
		{"no password pbes2", enc, "", "--ssl-keyfile-password"},
		{"no password legacy", legacy, "", "--ssl-keyfile-password"},
		{"scrypt is not supported", fixture("pbes2-scrypt.pem"), fixturePassword, "scrypt"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := loadCertificate(fixture("plain.cert.pem"), tt.key, tt.password)
			var ce *ConfigError
			if !errors.As(err, &ce) {
				t.Fatalf("err = %v (%T), want a *ConfigError", err, err)
			}
			if ce.Option != "--ssl-keyfile" || !strings.Contains(ce.Msg, tt.want) {
				t.Errorf("err = %v, want option --ssl-keyfile mentioning %q", err, tt.want)
			}
		})
	}
	// A password for a key that is not encrypted is not an error: OpenSSL does
	// not call the password callback.
	if _, err := loadCertificate(fixture("plain.cert.pem"), fixture("plain.ec.pem"), "unused"); err != nil {
		t.Errorf("password with a plain key: %v", err)
	}
}

// TestDecryptPBES2Parameters round-trips the decoder over parameter combinations
// of RFC 8018 that real tools write.
func TestDecryptPBES2Parameters(t *testing.T) {
	t.Parallel()
	pki := newTestPKI(t)
	for _, tt := range []struct {
		name string
		p    pbes2Params
	}{
		{"aes128 default prf (sha1)", pbes2Params{cipherOID: oidAES128CBC}},
		{"aes192 sha224", pbes2Params{cipherOID: oidAES192CBC, prfOID: oidHMACSHA22}},
		{"aes256 sha256", pbes2Params{cipherOID: oidAES256CBC, prfOID: oidHMACSHA25}},
		{"aes256 sha384", pbes2Params{cipherOID: oidAES256CBC, prfOID: oidHMACSHA38}},
		{"aes256 sha512", pbes2Params{cipherOID: oidAES256CBC, prfOID: oidHMACSHA51}},
		{"des3 sha1", pbes2Params{cipherOID: oidDESEDE3, prfOID: oidHMACSHA1}},
		{"explicit key length", pbes2Params{cipherOID: oidAES256CBC, prfOID: oidHMACSHA25, keyLength: 32}},
		{"many iterations", pbes2Params{cipherOID: oidAES256CBC, prfOID: oidHMACSHA25, iter: 50000}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := pki.pbes2Key("pässword ✓", tt.p)
			if _, err := loadCertificate(pki.CertFile, path, "pässword ✓"); err != nil {
				t.Fatal(err)
			}
			if _, err := loadCertificate(pki.CertFile, path, "pässword"); err == nil {
				t.Error("a wrong password was accepted")
			}
		})
	}
}

func TestDecryptPBES2Unsupported(t *testing.T) {
	t.Parallel()
	pki := newTestPKI(t)
	der, err := x509.MarshalPKCS8PrivateKey(pki.serverKey)
	if err != nil {
		t.Fatal(err)
	}
	good := encryptPBES2(t, der, "pw", pbes2Params{})
	// Replace the cipher OID by one that is not a CBC cipher we know (aes-256-gcm).
	bad := strings.Replace(string(good), string([]byte{0x60, 0x86, 0x48, 0x01, 0x65, 0x03, 0x04, 0x01, 0x2a}),
		string([]byte{0x60, 0x86, 0x48, 0x01, 0x65, 0x03, 0x04, 0x01, 0x2e}), 1)
	if bad == string(good) {
		t.Fatal("cipher OID not found in the test encoding")
	}
	path := filepath.Join(t.TempDir(), "k.pem")
	writePEM(t, path, "ENCRYPTED PRIVATE KEY", []byte(bad))
	_, err = loadCertificate(pki.CertFile, path, "pw")
	if err == nil || !strings.Contains(err.Error(), "cipher") {
		t.Errorf("err = %v, want a message about the unsupported cipher", err)
	}

	// Garbage that is not an EncryptedPrivateKeyInfo.
	writePEM(t, path, "ENCRYPTED PRIVATE KEY", []byte("not asn.1"))
	if _, err = loadCertificate(pki.CertFile, path, "pw"); err == nil {
		t.Error("garbage accepted")
	}
	// A PBES1 algorithm (pbeWithSHA1And3-KeyTripleDES-CBC, the PKCS#12 one).
	pbes1, _ := asn1.Marshal(struct {
		Alg struct {
			OID    asn1.ObjectIdentifier
			Params asn1.RawValue
		}
		Data []byte
	}{struct {
		OID    asn1.ObjectIdentifier
		Params asn1.RawValue
	}{asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 1, 3}, asn1.NullRawValue}, []byte{1, 2, 3}})
	writePEM(t, path, "ENCRYPTED PRIVATE KEY", pbes1)
	if _, err = loadCertificate(pki.CertFile, path, "pw"); err == nil || !strings.Contains(err.Error(), "PBES2") {
		t.Errorf("PBES1: err = %v, want a message naming PBES2", err)
	}
}

func TestLoadCertificateFiles(t *testing.T) {
	t.Parallel()
	pki := newTestPKI(t)
	dir := t.TempDir()
	cert, _ := os.ReadFile(pki.CertFile)
	key, _ := os.ReadFile(pki.KeyFile)
	other := newTestPKI(t)
	otherKey, _ := os.ReadFile(other.KeyFile)

	write := func(name string, data ...[]byte) string {
		p := filepath.Join(dir, name)
		writeBytes(t, p, []byte(strings.Join(func() []string {
			s := make([]string, len(data))
			for i, d := range data {
				s[i] = string(d)
			}
			return s
		}(), "")))
		return p
	}
	// The key may be in the certificate file (uvicorn's test_run_chain), also
	// when it is encrypted, and the chain may follow the key.
	if _, err := loadCertificate(pki.CombinedFile, "", ""); err != nil {
		t.Errorf("combined file: %v", err)
	}
	keyFirst := write("keyfirst.pem", key, cert)
	if _, err := loadCertificate(keyFirst, "", ""); err != nil {
		t.Errorf("key before the certificate: %v", err)
	}
	encPath := pki.legacyEncryptedKey("pw")
	encKey, _ := os.ReadFile(encPath)
	combinedEnc := write("combined-enc.pem", cert, encKey)
	if _, err := loadCertificate(combinedEnc, "", "pw"); err != nil {
		t.Errorf("encrypted key in the certificate file: %v", err)
	}
	if _, err := loadCertificate(combinedEnc, "", ""); err == nil || !strings.Contains(err.Error(), "--ssl-keyfile-password") {
		t.Errorf("encrypted key in the certificate file without password: %v", err)
	}
	// A chain: two certificates before the key.
	chain := write("chain.pem", cert, cert, key)
	c, err := loadCertificate(chain, "", "")
	if err != nil || len(c.Certificate) != 2 {
		t.Errorf("chain: err = %v, %d certificates", err, len(c.Certificate))
	}

	for _, tt := range []struct {
		name         string
		cert, key    string
		wantOpt, msg string
	}{
		{"missing certfile", filepath.Join(dir, "nope.pem"), pki.KeyFile, "--ssl-certfile", "nope.pem"},
		{"missing keyfile", pki.CertFile, filepath.Join(dir, "nope.key"), "--ssl-keyfile", "nope.key"},
		{"certfile is a directory", dir, pki.KeyFile, "--ssl-certfile", dir},
		{"empty certfile", write("empty.pem"), pki.KeyFile, "--ssl-certfile", "no certificate"},
		{"garbage certfile", write("garbage.pem", []byte("hello\n")), pki.KeyFile, "--ssl-certfile", "no certificate"},
		{"bad certificate", write("badcert.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("junk")}), key), "", "--ssl-certfile", "certificate"},
		{"no key anywhere", pki.CertFile, "", "--ssl-keyfile", "no private key"},
		{"keyfile without a key", pki.CertFile, pki.CertFile, "--ssl-keyfile", "no private key"},
		{"bad key", pki.CertFile, write("badkey.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("junk")})), "--ssl-keyfile", "private key"},
		{"key of another certificate", pki.CertFile, write("otherkey.pem", otherKey), "--ssl-keyfile", "does not match"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := loadCertificate(tt.cert, tt.key, "")
			var ce *ConfigError
			if !errors.As(err, &ce) {
				t.Fatalf("err = %v (%T), want a *ConfigError", err, err)
			}
			if ce.Option != tt.wantOpt || !strings.Contains(ce.Msg, tt.msg) {
				t.Errorf("err = %q (option %q), want option %q mentioning %q", ce.Msg, ce.Option, tt.wantOpt, tt.msg)
			}
		})
	}
}

// TestDecryptPrivateKeyLegacyRSA covers the PEM encryption that OpenSSL's
// "genrsa -des3 -traditional" writes (DES-EDE3-CBC), which has no certificate to
// pair with here.
func TestDecryptPrivateKeyLegacyRSA(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(fixture("legacy-rsa-des3.pem"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := decryptPrivateKey(data, fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := pem.Decode(out)
	if b == nil || b.Type != "RSA PRIVATE KEY" || len(b.Headers) != 0 {
		t.Fatalf("decrypted block = %+v", b)
	}
	if _, err := x509.ParsePKCS1PrivateKey(b.Bytes); err != nil {
		t.Errorf("decrypted key does not parse: %v", err)
	}
}

func FuzzDecryptPrivateKey(f *testing.F) {
	// The limit is above the iteration counts of the seeds (2000 and 2048 in the
	// OpenSSL / cryptography fixtures, 1000 in the generated one), so that the
	// mutations still reach the key derivation, CBC, padding and PKCS#8 checks,
	// while a crafted count cannot stall the fuzzer.
	const limit = 4096
	for _, name := range []string{"pbes2-aes256-sha256.pem", "pbes2-aes128-sha1.pem", "pbes2-des3-sha512.pem", "pbes2-scrypt.pem",
		"legacy-aes256.pem", "plain.ec.pem", "cryptography-best.pem"} {
		b, err := os.ReadFile(fixture(name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b, fixturePassword)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		f.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: encryptPBES2(f, der, "pw", pbes2Params{prfOID: oidHMACSHA25})}), "pw")
	f.Add([]byte("-----BEGIN ENCRYPTED PRIVATE KEY-----\nAAAA\n-----END ENCRYPTED PRIVATE KEY-----\n"), "x")
	f.Add([]byte{}, "")
	f.Fuzz(func(t *testing.T, data []byte, password string) {
		out, err := decryptPrivateKeyLimit(data, password, limit)
		if err != nil && out != nil {
			t.Fatal("a key and an error")
		}
		if err == nil {
			if b, _ := pem.Decode(out); b == nil || len(b.Headers) != 0 {
				t.Fatalf("not a plain PEM block: %q", out)
			}
		}
	})
}

// TestFuzzSeedsReachTheKDF: the seeds of FuzzDecryptPrivateKey are accepted by
// the limit that the fuzz function uses, which is what lets the mutations get
// past the iteration check.
func TestFuzzSeedsReachTheKDF(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"pbes2-aes256-sha256.pem", "pbes2-aes128-sha1.pem", "pbes2-des3-sha512.pem", "cryptography-best.pem"} {
		b, err := os.ReadFile(fixture(name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decryptPrivateKeyLimit(b, fixturePassword, 4096); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestPBKDF2IterationBounds: the iteration count is checked before the key is
// derived.
func TestPBKDF2IterationBounds(t *testing.T) {
	t.Parallel()
	pki := newTestPKI(t)
	der, err := x509.MarshalPKCS8PrivateKey(pki.serverKey)
	if err != nil {
		t.Fatal(err)
	}
	const limit = 1000
	for _, tt := range []struct {
		name string
		iter int
		ok   bool
	}{
		{"zero", 0, false},
		{"negative", -1, false},
		{"one", 1, true},
		{"limit", limit, true},
		{"limit plus one", limit + 1, false},
		{"maxPBKDF2Iterations plus one", maxPBKDF2Iterations + 1, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := pbes2Params{prfOID: oidHMACSHA25, iterRaw: &tt.iter}
			if tt.ok {
				// Encrypt for real: the count is used by the KDF on both sides.
				p = pbes2Params{prfOID: oidHMACSHA25, iter: tt.iter}
			}
			blob := encryptPBES2(t, der, "pw", p)
			data := pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: blob})
			_, err := decryptPrivateKeyLimit(data, "pw", limit)
			switch {
			case tt.ok && err != nil:
				t.Errorf("iteration count %d refused: %v", tt.iter, err)
			case !tt.ok && (err == nil || !strings.Contains(err.Error(), "iteration count")):
				t.Errorf("iteration count %d: err = %v, want an out-of-range error", tt.iter, err)
			}
		})
	}
}
