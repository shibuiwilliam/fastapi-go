package uvicorn

import (
	"crypto/tls"
	"fmt"
	"strings"
)

// cipherSuite is a TLS 1.2 (and older) cipher suite that crypto/tls can serve,
// described with the attributes that OpenSSL's cipher aliases select on
// (ssl_ciph.c).
type cipherSuite struct {
	name   string // OpenSSL name, as in `openssl ciphers -v`
	id     uint16
	kx     kxAlg
	auth   authAlg
	enc    encAlg
	mac    macAlg
	minTLS uint16 // the OpenSSL "protocol" column: the lowest version the suite is defined for
}

type (
	kxAlg   uint8
	authAlg uint8
	encAlg  uint8
	macAlg  uint8
)

const (
	kxRSA kxAlg = iota + 1
	kxECDHE
)

const (
	authRSA authAlg = iota + 1
	authECDSA
)

const (
	encAES128 encAlg = iota + 1
	encAES256
	encAES128GCM
	encAES256GCM
	encChaCha20
)

const (
	macSHA1 macAlg = iota + 1
	macSHA256
	macAEAD
)

const (
	verSSL3  = 0x0300
	verTLS10 = tls.VersionTLS10
	verTLS12 = tls.VersionTLS12
)

// cipherUniverse is every suite that --ssl-ciphers can select: the suites that
// crypto/tls implements for TLS 1.2 and below, minus RC4 and 3DES (OpenSSL 3
// does not offer them by default either, so Python's ssl module cannot select
// them). DHE, CCM, ARIA, Camellia, PSK and the other suites that OpenSSL knows
// are not implemented by crypto/tls, so no name selects them. The order is the
// order in which OpenSSL ranks the suites, which Go ignores.
var cipherUniverse = []cipherSuite{
	{"ECDHE-ECDSA-AES256-GCM-SHA384", tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384, kxECDHE, authECDSA, encAES256GCM, macAEAD, verTLS12},
	{"ECDHE-RSA-AES256-GCM-SHA384", tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384, kxECDHE, authRSA, encAES256GCM, macAEAD, verTLS12},
	{"ECDHE-ECDSA-CHACHA20-POLY1305", tls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256, kxECDHE, authECDSA, encChaCha20, macAEAD, verTLS12},
	{"ECDHE-RSA-CHACHA20-POLY1305", tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256, kxECDHE, authRSA, encChaCha20, macAEAD, verTLS12},
	{"ECDHE-ECDSA-AES128-GCM-SHA256", tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256, kxECDHE, authECDSA, encAES128GCM, macAEAD, verTLS12},
	{"ECDHE-RSA-AES128-GCM-SHA256", tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256, kxECDHE, authRSA, encAES128GCM, macAEAD, verTLS12},
	{"ECDHE-ECDSA-AES128-SHA256", tls.TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA256, kxECDHE, authECDSA, encAES128, macSHA256, verTLS12},
	{"ECDHE-RSA-AES128-SHA256", tls.TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA256, kxECDHE, authRSA, encAES128, macSHA256, verTLS12},
	{"ECDHE-ECDSA-AES256-SHA", tls.TLS_ECDHE_ECDSA_WITH_AES_256_CBC_SHA, kxECDHE, authECDSA, encAES256, macSHA1, verTLS10},
	{"ECDHE-RSA-AES256-SHA", tls.TLS_ECDHE_RSA_WITH_AES_256_CBC_SHA, kxECDHE, authRSA, encAES256, macSHA1, verTLS10},
	{"ECDHE-ECDSA-AES128-SHA", tls.TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA, kxECDHE, authECDSA, encAES128, macSHA1, verTLS10},
	{"ECDHE-RSA-AES128-SHA", tls.TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA, kxECDHE, authRSA, encAES128, macSHA1, verTLS10},
	{"AES256-GCM-SHA384", tls.TLS_RSA_WITH_AES_256_GCM_SHA384, kxRSA, authRSA, encAES256GCM, macAEAD, verTLS12},
	{"AES128-GCM-SHA256", tls.TLS_RSA_WITH_AES_128_GCM_SHA256, kxRSA, authRSA, encAES128GCM, macAEAD, verTLS12},
	{"AES128-SHA256", tls.TLS_RSA_WITH_AES_128_CBC_SHA256, kxRSA, authRSA, encAES128, macSHA256, verTLS12},
	{"AES256-SHA", tls.TLS_RSA_WITH_AES_256_CBC_SHA, kxRSA, authRSA, encAES256, macSHA1, verSSL3},
	{"AES128-SHA", tls.TLS_RSA_WITH_AES_128_CBC_SHA, kxRSA, authRSA, encAES128, macSHA1, verSSL3},
}

// opensslCipherName returns the OpenSSL name of a suite of cipherUniverse, or
// the id in hex for any other.
func opensslCipherName(id uint16) string {
	for i := range cipherUniverse {
		if cipherUniverse[i].id == id {
			return cipherUniverse[i].name
		}
	}
	return fmt.Sprintf("%#04x", id)
}

func (s *cipherSuite) isAES() bool {
	return s.enc == encAES128 || s.enc == encAES256 || s.enc == encAES128GCM || s.enc == encAES256GCM
}

func (s *cipherSuite) isGCM() bool { return s.enc == encAES128GCM || s.enc == encAES256GCM }

// cipherAliases are the OpenSSL cipher strings that name a group of suites
// (ciphers(1), "CIPHER STRINGS"), restricted to the attributes of the suites of
// cipherUniverse. An alias that no suite of the universe has is not listed: it
// selects nothing here, as it would not for any suite Go can serve.
//
// "RSA" selects the suites that use RSA both for key exchange and
// authentication (kRSA+aRSA), as OpenSSL does, so "ECDHE+RSA" is empty.
// "DEFAULT" is handled by parseCipherList: it is only an alias at the start of
// the string.
var cipherAliases = map[string]func(*cipherSuite) bool{
	"ALL":  func(*cipherSuite) bool { return true },
	"HIGH": func(*cipherSuite) bool { return true }, // every suite of the universe has at least 128 bits and OpenSSL 3 ranks them HIGH

	"kRSA":     func(s *cipherSuite) bool { return s.kx == kxRSA },
	"RSA":      func(s *cipherSuite) bool { return s.kx == kxRSA && s.auth == authRSA },
	"kECDHE":   func(s *cipherSuite) bool { return s.kx == kxECDHE },
	"kEECDH":   func(s *cipherSuite) bool { return s.kx == kxECDHE },
	"ECDHE":    func(s *cipherSuite) bool { return s.kx == kxECDHE },
	"EECDH":    func(s *cipherSuite) bool { return s.kx == kxECDHE },
	"ECDH":     func(s *cipherSuite) bool { return s.kx == kxECDHE },
	"aRSA":     func(s *cipherSuite) bool { return s.auth == authRSA },
	"aECDSA":   func(s *cipherSuite) bool { return s.auth == authECDSA },
	"ECDSA":    func(s *cipherSuite) bool { return s.auth == authECDSA },
	"AES":      (*cipherSuite).isAES,
	"AES128":   func(s *cipherSuite) bool { return s.enc == encAES128 || s.enc == encAES128GCM },
	"AES256":   func(s *cipherSuite) bool { return s.enc == encAES256 || s.enc == encAES256GCM },
	"AESGCM":   (*cipherSuite).isGCM,
	"CHACHA20": func(s *cipherSuite) bool { return s.enc == encChaCha20 },
	"SHA":      func(s *cipherSuite) bool { return s.mac == macSHA1 },
	"SHA1":     func(s *cipherSuite) bool { return s.mac == macSHA1 },
	"SHA256":   func(s *cipherSuite) bool { return s.mac == macSHA256 },
	"SSLv3":    func(s *cipherSuite) bool { return s.minTLS == verSSL3 },
	"TLSv1":    func(s *cipherSuite) bool { return s.minTLS == verTLS10 },
	"TLSv1.0":  func(s *cipherSuite) bool { return s.minTLS == verTLS10 },
	"TLSv1.2":  func(s *cipherSuite) bool { return s.minTLS == verTLS12 },
	"FIPS":     func(s *cipherSuite) bool { return s.enc != encChaCha20 },

	"SUITEB128": func(s *cipherSuite) bool { return s.kx == kxECDHE && s.auth == authECDSA && s.isGCM() },
	"SUITEB192": func(s *cipherSuite) bool {
		return s.kx == kxECDHE && s.auth == authECDSA && s.enc == encAES256GCM
	},
	"SUITEB128ONLY": func(s *cipherSuite) bool {
		return s.kx == kxECDHE && s.auth == authECDSA && s.enc == encAES128GCM
	},
}

// isCipherSep is OpenSSL's ITEM_SEP: what separates the rules of a cipher string.
func isCipherSep(c byte) bool { return c == ':' || c == ' ' || c == ';' || c == ',' }

// isCipherNameChar is the set of characters of an alias or a cipher name. A
// rule that continues with anything else (an underscore, a tab, "#") is an
// error in OpenSSL, and so here.
func isCipherNameChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '='
}

type cipherRule uint8

const (
	ruleAdd     cipherRule = iota // CIPHER_ADD: no prefix
	ruleDel                       // "-": remove, may be added again later
	ruleKill                      // "!": remove for good
	ruleOrd                       // "+": move to the end of the list; no effect on a set
	ruleSpecial                   // "@": @STRENGTH and @SECLEVEL=n
)

// errCipherNoSelection is what parseCipherList returns when the rules leave no
// suite; it is wrapped with the explanation.
type cipherListError struct{ msg string }

func (e *cipherListError) Error() string { return e.msg }

// lookupCipher resolves one component of a rule: an alias or the exact OpenSSL
// name of a suite (OpenSSL's names are case-sensitive).
func lookupCipher(tok string) (func(*cipherSuite) bool, bool) {
	if p, ok := cipherAliases[tok]; ok {
		return p, true
	}
	for i := range cipherUniverse {
		if cipherUniverse[i].name == tok {
			name := tok
			return func(s *cipherSuite) bool { return s.name == name }, true
		}
	}
	return nil, false
}

// parseCipherList evaluates an OpenSSL cipher list string (uvicorn:
// --ssl-ciphers, passed to SSLContext.set_ciphers) and returns the TLS 1.2 and
// older suites of crypto/tls that it selects, as tls.Config.CipherSuites values.
//
// The grammar is that of ciphers(1): rules separated by ":", " ", ";" or ",";
// a rule is an alias or cipher name optionally prefixed with "!" (delete for
// good), "-" (delete) or "+" (move to the end: no effect here, Go ignores the
// order), and components joined with "+" must all match ("ECDHE+AESGCM").
// "@STRENGTH" and "@SECLEVEL=n" are accepted and have no effect. "DEFAULT" at
// the start means "ALL". Like OpenSSL, an unknown name is ignored; the
// returned ignored lists the rules that add no suite (unknown names, and
// suites that Go cannot serve such as DHE-*, TLS 1.3 names, CAMELLIA), so that
// the caller can warn. A character that no rule can start with, or an
// unknown "@" command, is an error, as is a list that selects nothing.
func parseCipherList(s string) (ids []uint16, ignored []string, err error) {
	selected := make([]bool, len(cipherUniverse))
	killed := make([]bool, len(cipherUniverse))
	rest := s
	if strings.HasPrefix(rest, "DEFAULT") {
		for i := range selected {
			selected[i] = true
		}
		rest = strings.TrimPrefix(rest[len("DEFAULT"):], ":")
	}
	i := 0
	for i < len(rest) {
		if isCipherSep(rest[i]) {
			i++
			continue
		}
		start := i
		rule := ruleAdd
		switch rest[i] {
		case '-':
			rule = ruleDel
			i++
		case '+':
			rule = ruleOrd
			i++
		case '!':
			rule = ruleKill
			i++
		case '@':
			rule = ruleSpecial
			i++
		}
		var (
			preds []func(*cipherSuite) bool
			found = true
		)
		for {
			tokStart := i
			for i < len(rest) && isCipherNameChar(rest[i]) {
				i++
			}
			if i == tokStart {
				return nil, nil, &cipherListError{fmt.Sprintf("invalid cipher list %q: unexpected %s at offset %d", s, describeByte(rest, i), i)}
			}
			tok := rest[tokStart:i]
			if rule == ruleSpecial {
				if err := checkSpecialCipherRule(s, tok); err != nil {
					return nil, nil, err
				}
				found = false // nothing to apply
				break
			}
			pred, ok := lookupCipher(tok)
			if !ok {
				found = false
				break
			}
			preds = append(preds, pred)
			if i < len(rest) && rest[i] == '+' {
				i++
				continue
			}
			break
		}
		if rule == ruleSpecial {
			continue
		}
		if !found {
			// An unknown name: OpenSSL skips to the next separator.
			for i < len(rest) && !isCipherSep(rest[i]) {
				i++
			}
			if rule == ruleAdd {
				ignored = append(ignored, rest[start:i])
			}
			continue
		}
		matched := 0
		for k := range cipherUniverse {
			ok := true
			for _, p := range preds {
				if !p(&cipherUniverse[k]) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			matched++
			switch rule {
			case ruleAdd:
				if !killed[k] {
					selected[k] = true
				}
			case ruleDel:
				selected[k] = false
			case ruleKill:
				selected[k] = false
				killed[k] = true
			case ruleOrd, ruleSpecial:
			}
		}
		if rule == ruleAdd && matched == 0 {
			ignored = append(ignored, rest[start:i])
		}
	}
	for k := range cipherUniverse {
		if selected[k] {
			ids = append(ids, cipherUniverse[k].id)
		}
	}
	if len(ids) == 0 {
		return nil, nil, noCipherError(s, ignored)
	}
	return ids, ignored, nil
}

func describeByte(s string, i int) string {
	if i >= len(s) {
		return "end of string"
	}
	return fmt.Sprintf("character %q", s[i])
}

// checkSpecialCipherRule validates what follows "@": STRENGTH, or SECLEVEL=n
// with n a single digit from 0 to 5. Neither changes the set of suites that
// Go serves (Go has no security levels and ignores the order).
func checkSpecialCipherRule(list, tok string) error {
	switch {
	case tok == "STRENGTH":
		return nil
	case strings.HasPrefix(tok, "SECLEVEL=") && len(tok) == len("SECLEVEL=")+1 && tok[len(tok)-1] >= '0' && tok[len(tok)-1] <= '5':
		return nil
	case strings.HasPrefix(tok, "SECLEVEL="):
		return &cipherListError{fmt.Sprintf("invalid cipher list %q: @%s: SECLEVEL must be a digit from 0 to 5", list, tok)}
	}
	return &cipherListError{fmt.Sprintf("invalid cipher list %q: unknown command @%s", list, tok)}
}

func noCipherError(list string, ignored []string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "no cipher can be selected from %q", list)
	for _, ig := range ignored {
		if isTLS13Name(ig) {
			b.WriteString(": TLS 1.3 cipher suites cannot be configured in Go")
			break
		}
	}
	b.WriteString("; Go can serve these TLS 1.2 suites: ")
	for i, s := range cipherUniverse {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(s.name)
	}
	return &cipherListError{b.String()}
}

// isTLS13Name reports whether tok is the name of a TLS 1.3 cipher suite, which
// OpenSSL's set_ciphers skips (they are set with set_ciphersuites) and which Go
// does not let a program choose.
func isTLS13Name(tok string) bool {
	return strings.HasPrefix(tok, "TLS_AES_") || strings.HasPrefix(tok, "TLS_CHACHA20_")
}
