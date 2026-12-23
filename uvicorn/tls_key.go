package uvicorn

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"crypto/x509"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"hash"
	"strings"
)

// Errors of decryptPrivateKey that loadCertificate words for the user.
var (
	errNoPrivateKey        = errors.New("no private key")
	errKeyPasswordRequired = errors.New("the private key is encrypted and --ssl-keyfile-password was not given")
	errKeyWrongPassword    = errors.New("incorrect password, or the encrypted private key is corrupt")
)

// decryptPrivateKey returns the first private key of the PEM data, decrypted,
// as an unencrypted PEM block. It is what OpenSSL does for load_cert_chain
// (uvicorn: ssl_keyfile_password), for the two encodings that OpenSSL writes:
//
//   - "-----BEGIN ENCRYPTED PRIVATE KEY-----": PKCS#8 with PBES2 (RFC 8018):
//     PBKDF2 with HMAC-SHA1/224/256/384/512 and AES-128/192/256-CBC or
//     3DES-EDE-CBC. This is what "openssl pkcs8 -topk8", Python's cryptography
//     package (BestAvailableEncryption) and most tools write.
//   - "Proc-Type: 4,ENCRYPTED" headers (the traditional OpenSSL PEM
//     encryption), through crypto/x509.
//
// A key that is not encrypted is returned as it is, and the password is not
// used (OpenSSL does not ask for it either). Not supported, with an error
// that says so: scrypt as the PBES2 key derivation function and the PKCS#12
// PBES1 algorithms.
func decryptPrivateKey(data []byte, password string) ([]byte, error) {
	return decryptPrivateKeyLimit(data, password, maxPBKDF2Iterations)
}

// decryptPrivateKeyLimit is decryptPrivateKey with the largest PBKDF2 iteration
// count it accepts spelled out, so that tests can bound the work.
func decryptPrivateKeyLimit(data []byte, password string, maxIterations int) ([]byte, error) {
	for {
		var b *pem.Block
		b, data = pem.Decode(data)
		if b == nil {
			return nil, errNoPrivateKey
		}
		if !strings.HasSuffix(b.Type, "PRIVATE KEY") {
			continue
		}
		switch {
		case b.Type == "ENCRYPTED PRIVATE KEY":
			if password == "" {
				return nil, errKeyPasswordRequired
			}
			der, err := decryptPKCS8(b.Bytes, password, maxIterations)
			if err != nil {
				return nil, err
			}
			return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
		case x509.IsEncryptedPEMBlock(b): //nolint:staticcheck // SA1019: the legacy encryption is what traditional OpenSSL keys use; there is no other stdlib decoder
			if password == "" {
				return nil, errKeyPasswordRequired
			}
			der, err := x509.DecryptPEMBlock(b, []byte(password)) //nolint:staticcheck // SA1019: as above
			if err != nil {
				if errors.Is(err, x509.IncorrectPasswordError) {
					return nil, errKeyWrongPassword
				}
				return nil, err
			}
			return pem.EncodeToMemory(&pem.Block{Type: b.Type, Bytes: der}), nil
		}
		return pem.EncodeToMemory(&pem.Block{Type: b.Type, Bytes: b.Bytes}), nil
	}
}

type algorithmIdentifier struct {
	Algorithm  asn1.ObjectIdentifier
	Parameters asn1.RawValue `asn1:"optional"`
}

type encryptedPrivateKeyInfo struct {
	Algorithm     algorithmIdentifier
	EncryptedData []byte
}

type pbes2Parameters struct {
	KeyDerivationFunc algorithmIdentifier
	EncryptionScheme  algorithmIdentifier
}

type pbkdf2Parameters struct {
	Salt           asn1.RawValue
	IterationCount int
	KeyLength      int                 `asn1:"optional"`
	PRF            algorithmIdentifier `asn1:"optional"`
}

var (
	oidPBES2  = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}
	oidPBKDF2 = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 12}
	oidScrypt = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 11591, 4, 11}

	pbkdf2PRFs = map[string]func() hash.Hash{
		"1.2.840.113549.2.7":  sha1.New,      // hmacWithSHA1, the default
		"1.2.840.113549.2.8":  sha256.New224, // hmacWithSHA224
		"1.2.840.113549.2.9":  sha256.New,    // hmacWithSHA256
		"1.2.840.113549.2.10": sha512.New384, // hmacWithSHA384
		"1.2.840.113549.2.11": sha512.New,    // hmacWithSHA512
	}

	pbes2Ciphers = map[string]struct {
		keyLen int
		block  func([]byte) (cipher.Block, error)
	}{
		"2.16.840.1.101.3.4.1.2":  {16, aes.NewCipher},          // aes128-CBC-PAD
		"2.16.840.1.101.3.4.1.22": {24, aes.NewCipher},          // aes192-CBC-PAD
		"2.16.840.1.101.3.4.1.42": {32, aes.NewCipher},          // aes256-CBC-PAD
		"1.2.840.113549.3.7":      {24, des.NewTripleDESCipher}, // des-EDE3-CBC-PAD
	}
)

// maxPBKDF2Iterations bounds the work a key file can ask for. OpenSSL's own
// defaults are in the hundreds of thousands.
const maxPBKDF2Iterations = 10_000_000

// decryptPKCS8 decrypts an EncryptedPrivateKeyInfo (RFC 5958) and returns the
// DER of the PrivateKeyInfo. A PBKDF2 iteration count outside 1..maxIterations
// is refused before any key derivation.
func decryptPKCS8(der []byte, password string, maxIterations int) ([]byte, error) {
	var epki encryptedPrivateKeyInfo
	if rest, err := asn1.Unmarshal(der, &epki); err != nil || len(rest) != 0 {
		return nil, errors.New("the ENCRYPTED PRIVATE KEY is not a valid EncryptedPrivateKeyInfo")
	}
	if !epki.Algorithm.Algorithm.Equal(oidPBES2) {
		return nil, fmt.Errorf("unsupported password-based encryption %v: only PBES2 with PBKDF2 is supported "+
			"(re-encrypt the key with \"openssl pkcs8 -topk8 -v2 aes-256-cbc\", or decrypt it with \"openssl pkcs8 -nocrypt\")",
			epki.Algorithm.Algorithm)
	}
	var params pbes2Parameters
	if rest, err := asn1.Unmarshal(epki.Algorithm.Parameters.FullBytes, &params); err != nil || len(rest) != 0 {
		return nil, errors.New("the PBES2 parameters of the private key are not valid")
	}
	if params.KeyDerivationFunc.Algorithm.Equal(oidScrypt) {
		return nil, errors.New("unsupported key derivation function scrypt: only PBKDF2 is supported " +
			"(re-encrypt the key with \"openssl pkcs8 -topk8 -v2 aes-256-cbc\", or decrypt it with \"openssl pkcs8 -nocrypt\")")
	}
	if !params.KeyDerivationFunc.Algorithm.Equal(oidPBKDF2) {
		return nil, fmt.Errorf("unsupported key derivation function %v: only PBKDF2 is supported", params.KeyDerivationFunc.Algorithm)
	}
	var kdf pbkdf2Parameters
	if rest, err := asn1.Unmarshal(params.KeyDerivationFunc.Parameters.FullBytes, &kdf); err != nil || len(rest) != 0 {
		return nil, errors.New("the PBKDF2 parameters of the private key are not valid")
	}
	if kdf.Salt.Tag != asn1.TagOctetString || kdf.Salt.Class != asn1.ClassUniversal {
		return nil, errors.New("unsupported PBKDF2 salt: only a specified salt is supported")
	}
	if kdf.IterationCount < 1 || kdf.IterationCount > maxIterations {
		return nil, fmt.Errorf("the PBKDF2 iteration count %d is out of range", kdf.IterationCount)
	}
	newHash := sha1.New
	if len(kdf.PRF.Algorithm) > 0 {
		h, ok := pbkdf2PRFs[kdf.PRF.Algorithm.String()]
		if !ok {
			return nil, fmt.Errorf("unsupported PBKDF2 pseudo-random function %v", kdf.PRF.Algorithm)
		}
		newHash = h
	}
	suite, ok := pbes2Ciphers[params.EncryptionScheme.Algorithm.String()]
	if !ok {
		return nil, fmt.Errorf("unsupported encryption cipher %v: only AES-128/192/256-CBC and 3DES-CBC are supported",
			params.EncryptionScheme.Algorithm)
	}
	if kdf.KeyLength != 0 && kdf.KeyLength != suite.keyLen {
		return nil, fmt.Errorf("the PBKDF2 key length %d does not match the cipher (%d)", kdf.KeyLength, suite.keyLen)
	}
	var iv []byte
	if rest, err := asn1.Unmarshal(params.EncryptionScheme.Parameters.FullBytes, &iv); err != nil || len(rest) != 0 {
		return nil, errors.New("the initialization vector of the private key is not valid")
	}
	key, err := pbkdf2.Key(newHash, password, kdf.Salt.Bytes, kdf.IterationCount, suite.keyLen)
	if err != nil {
		return nil, fmt.Errorf("deriving the key: %w", err)
	}
	block, err := suite.block(key)
	if err != nil {
		return nil, fmt.Errorf("the cipher key: %w", err)
	}
	bs := block.BlockSize()
	if len(iv) != bs || len(epki.EncryptedData) == 0 || len(epki.EncryptedData)%bs != 0 {
		return nil, errors.New("the encrypted private key has an invalid length")
	}
	plain := make([]byte, len(epki.EncryptedData))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, epki.EncryptedData)
	// PKCS#7 padding. A wrong password gives garbage, which fails here or in the
	// PrivateKeyInfo check below.
	pad := int(plain[len(plain)-1])
	if pad == 0 || pad > bs || pad > len(plain) ||
		subtle.ConstantTimeCompare(plain[len(plain)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) != 1 {
		return nil, errKeyWrongPassword
	}
	plain = plain[:len(plain)-pad]
	if _, err := x509.ParsePKCS8PrivateKey(plain); err != nil {
		return nil, errKeyWrongPassword
	}
	return plain, nil
}
