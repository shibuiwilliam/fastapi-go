package uvicorn

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// tlsEnabled reports whether the server speaks TLS (uvicorn: Config.is_ssl,
// which is also true for an ssl_context_factory).
func (c Config) tlsEnabled() bool {
	return c.SSLCertfile != "" || c.SSLKeyfile != "" || c.TLSConfigFactory != nil
}

// buildTLS is uvicorn's Config.load for the ssl_* options: it returns the
// *tls.Config to serve with, or nil when TLS is off. Every problem is a
// *ConfigError that names the option, so that a bad file stops the server
// before it listens (CLAUDE.md section 3: fail fast). Warnings (names of
// --ssl-ciphers that Go cannot serve) are logged on lg, which may be nil.
//
// c is the resolved Config (see prepare).
func (c Config) buildTLS(lg *logger) (*tls.Config, error) {
	if !c.tlsEnabled() {
		return nil, nil
	}
	if c.TLSConfigFactory == nil {
		return c.defaultTLSConfig(lg)
	}
	def := func() (*tls.Config, error) {
		if c.SSLCertfile == "" {
			return nil, &ConfigError{Option: "--ssl-certfile", Msg: "the default TLS configuration requires ssl_certfile to be set on Config: " +
				"either set SSLCertfile (and optionally SSLKeyfile) or build the *tls.Config in TLSConfigFactory without calling the default"}
		}
		return c.defaultTLSConfig(lg)
	}
	cfg, err := c.TLSConfigFactory(&c, def)
	if err != nil {
		var ce *ConfigError
		if errors.As(err, &ce) {
			return nil, err
		}
		return nil, &ConfigError{Msg: fmt.Sprintf("TLSConfigFactory failed: %v", err)}
	}
	if cfg == nil {
		return nil, &ConfigError{Msg: "TLSConfigFactory returned a nil *tls.Config"}
	}
	return cfg, nil
}

// defaultTLSConfig is uvicorn's create_ssl_context: the certificate chain and
// key, the client certificate policy and CA, the protocol version and the
// ciphers, from the ssl_* options.
func (c Config) defaultTLSConfig(lg *logger) (*tls.Config, error) {
	cert, err := loadCertificate(c.SSLCertfile, c.SSLKeyfile, c.SSLKeyfilePassword)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}}
	cfg.MinVersion, cfg.MaxVersion = sslVersionRange(c.SSLVersion)
	if lg != nil && cfg.MaxVersion != 0 && cfg.MaxVersion < tls.VersionTLS12 {
		lg.warnf("--ssl-version %d allows only %s, which is deprecated and insecure (Go's own minimum is TLS 1.2)",
			c.SSLVersion, tls.VersionName(cfg.MaxVersion))
	}

	switch c.SSLCertReqs {
	case 0: // ssl.CERT_NONE
		cfg.ClientAuth = tls.NoClientCert
	case 1: // ssl.CERT_OPTIONAL
		cfg.ClientAuth = tls.VerifyClientCertIfGiven
	case 2: // ssl.CERT_REQUIRED
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	}
	if c.SSLVersion == 16 {
		// ssl.SSLContext(PROTOCOL_TLS_CLIENT) has check_hostname on. Python refuses
		// CERT_NONE under it, and with CERT_OPTIONAL or CERT_REQUIRED the server
		// starts but fails every handshake ("check_hostname requires
		// server_hostname"; checked with Python 3.13). Failing at startup says so.
		return nil, &ConfigError{Option: "--ssl-version", Msg: "PROTOCOL_TLS_CLIENT (16) is a client context and cannot serve: " +
			"Python refuses it with CERT_NONE and fails every handshake with the other CERT_* modes; use 17 (PROTOCOL_TLS_SERVER) or 2 (PROTOCOL_TLS)"}
	}
	switch {
	case c.SSLCACerts != "":
		pool, err := loadCAFile(c.SSLCACerts)
		if err != nil {
			return nil, err
		}
		cfg.ClientCAs = pool
	case c.SSLCertReqs != 0:
		// A Python server context that loaded no CA trusts nothing. Go would
		// otherwise verify against the system roots.
		cfg.ClientCAs = x509.NewCertPool()
	}
	if c.SSLCiphers != "" {
		ids, ignored, err := parseCipherList(c.SSLCiphers)
		if err != nil {
			return nil, &ConfigError{Option: "--ssl-ciphers", Msg: err.Error()}
		}
		if lg != nil {
			for _, tok := range ignored {
				if isTLS13Name(tok) {
					lg.warnf("--ssl-ciphers: %q is a TLS 1.3 suite, which cannot be configured; ignored", tok)
				} else {
					lg.warnf("--ssl-ciphers: %q selects no cipher suite that Go can serve; ignored", tok)
				}
			}
		}
		cfg.CipherSuites = ids
		if lg != nil {
			if weak := weakCipherSuites(ids); len(weak) > 0 {
				lg.warnf("--ssl-ciphers selects cipher suites that crypto/tls disables by default (no forward secrecy, "+
					"or CBC with SHA-256): %s", strings.Join(weak, ", "))
			}
		}
	}
	return cfg, nil
}

// weakCipherSuites returns the OpenSSL names of the suites among ids that
// crypto/tls leaves out of its default list: the ones it reports in
// tls.InsecureCipherSuites (CBC with SHA-256), and the static-RSA key exchange
// suites, which have no forward secrecy (crypto/tls disables them by default
// since Go 1.22). "ALL", "HIGH" and "DEFAULT" select them.
func weakCipherSuites(ids []uint16) []string {
	insecure := map[uint16]bool{}
	for _, s := range tls.InsecureCipherSuites() {
		insecure[s.ID] = true
	}
	var weak []string
	for _, id := range ids {
		for i := range cipherUniverse {
			if cipherUniverse[i].id == id && (insecure[id] || cipherUniverse[i].kx == kxRSA) {
				weak = append(weak, cipherUniverse[i].name)
			}
		}
	}
	return weak
}

// sslVersionRange maps ssl.PROTOCOL_* (uvicorn: --ssl-version) to the TLS
// versions of the server. PROTOCOL_TLS (2), PROTOCOL_TLS_CLIENT (16) and
// PROTOCOL_TLS_SERVER (17, the default) negotiate the highest version both
// sides have, from TLS 1.2 up (the minimum of Python's default context).
// PROTOCOL_TLSv1 (3), PROTOCOL_TLSv1_1 (4) and PROTOCOL_TLSv1_2 (5) are the
// version-specific methods of OpenSSL: exactly that version.
func sslVersionRange(v int) (minV, maxV uint16) {
	switch v {
	case 3:
		return tls.VersionTLS10, tls.VersionTLS10
	case 4:
		return tls.VersionTLS11, tls.VersionTLS11
	case 5:
		return tls.VersionTLS12, tls.VersionTLS12
	}
	return tls.VersionTLS12, 0
}

func readFileOption(option, what, path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &ConfigError{Option: option, Msg: fmt.Sprintf("cannot read the %s: %v", what, err)}
	}
	return data, nil
}

// loadCertificate is SSLContext.load_cert_chain(certfile, keyfile, password):
// the certificate chain from certfile, and the private key from keyfile or, when
// that is empty, from certfile too. An encrypted key needs the password.
func loadCertificate(certfile, keyfile, password string) (tls.Certificate, error) {
	certPEM, err := readFileOption("--ssl-certfile", "certificate file", certfile)
	if err != nil {
		return tls.Certificate{}, err
	}
	var chain int
	for rest := certPEM; ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		if b.Type != "CERTIFICATE" {
			continue
		}
		if chain == 0 {
			if _, err := x509.ParseCertificate(b.Bytes); err != nil {
				return tls.Certificate{}, &ConfigError{Option: "--ssl-certfile", Msg: fmt.Sprintf("invalid certificate in %s: %v", certfile, err)}
			}
		}
		chain++
	}
	if chain == 0 {
		return tls.Certificate{}, &ConfigError{Option: "--ssl-certfile", Msg: fmt.Sprintf("no certificate found in %s (expected PEM)", certfile)}
	}

	keyPEM, keyPath := certPEM, certfile
	if keyfile != "" {
		if keyPEM, err = readFileOption("--ssl-keyfile", "key file", keyfile); err != nil {
			return tls.Certificate{}, err
		}
		keyPath = keyfile
	}
	key, err := decryptPrivateKey(keyPEM, password)
	switch {
	case errors.Is(err, errNoPrivateKey):
		return tls.Certificate{}, &ConfigError{Option: "--ssl-keyfile", Msg: fmt.Sprintf("no private key found in %s (expected PEM; "+
			"the key is read from --ssl-keyfile, or from the certificate file when that is not given)", keyPath)}
	case err != nil:
		return tls.Certificate{}, &ConfigError{Option: "--ssl-keyfile", Msg: fmt.Sprintf("%s: %v", keyPath, err)}
	}
	cert, err := tls.X509KeyPair(certPEM, key)
	if err != nil {
		msg := fmt.Sprintf("invalid private key in %s: %v", keyPath, err)
		if strings.Contains(err.Error(), "does not match") {
			msg = fmt.Sprintf("the private key in %s does not match the certificate in %s", keyPath, certfile)
		}
		return tls.Certificate{}, &ConfigError{Option: "--ssl-keyfile", Msg: msg}
	}
	return cert, nil
}

// loadCAFile is SSLContext.load_verify_locations(cafile).
func loadCAFile(path string) (*x509.CertPool, error) {
	data, err := readFileOption("--ssl-ca-certs", "CA certificates file", path)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		return nil, &ConfigError{Option: "--ssl-ca-certs", Msg: fmt.Sprintf("no certificate found in %s (expected PEM)", path)}
	}
	return pool, nil
}

// http2TLSProblem returns why cfg cannot serve HTTP/2, or "" when it can.
// net/http would otherwise fail in ServeTLS (a cipher list without the suite
// that RFC 9113 requires) or answer INADEQUATE_SECURITY (TLS below 1.2).
func http2TLSProblem(cfg *tls.Config) string {
	if cfg.MaxVersion != 0 && cfg.MaxVersion < tls.VersionTLS12 {
		return "HTTP/2 needs TLS 1.2 or later (--ssl-version allows only " + tls.VersionName(cfg.MaxVersion) + ")"
	}
	if cfg.CipherSuites != nil && cfg.MinVersion < tls.VersionTLS13 &&
		!slices.Contains(cfg.CipherSuites, tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256) &&
		!slices.Contains(cfg.CipherSuites, tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256) {
		return "HTTP/2 needs ECDHE-RSA-AES128-GCM-SHA256 or ECDHE-ECDSA-AES128-GCM-SHA256 (RFC 9113 section 9.2.2), " +
			"which --ssl-ciphers leaves out"
	}
	return ""
}
