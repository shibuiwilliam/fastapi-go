package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// encodeHS256 and decodeHS256 implement the subset of JWT (RFC 7519) with HS256
// that the tutorial uses: PyJWT's jwt.encode(payload, key, algorithm="HS256") and
// jwt.decode(token, key, algorithms=["HS256"]). They are deliberately minimal; use a
// maintained JWT library in real applications.
//
// The token is the same, byte for byte, as the one PyJWT makes for the same claims in
// the same order (compat/cases/security-oauth2-jwt compares them): the header is
// {"alg":"HS256","typ":"JWT"}, the claims are written in the order they are given (a Go
// map would sort them) in compact form, and the parts are base64url without padding.

var errInvalidToken = errors.New("invalid token")

var jwtHeader = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

// claim is one member of the payload. The payload is an ordered list because the order
// of the members is part of the token.
type claim struct {
	Name  string
	Value any
}

func encodeHS256(claims []claim, key string) (string, error) {
	var payload bytes.Buffer
	payload.WriteByte('{')
	for i, c := range claims {
		if i > 0 {
			payload.WriteByte(',')
		}
		name, err := json.Marshal(c.Name)
		if err != nil {
			return "", err
		}
		value, err := json.Marshal(c.Value)
		if err != nil {
			return "", err
		}
		payload.Write(name)
		payload.WriteByte(':')
		payload.Write(value)
	}
	payload.WriteByte('}')
	signingInput := jwtHeader + "." + base64.RawURLEncoding.EncodeToString(payload.Bytes())
	return signingInput + "." + sign(signingInput, key), nil
}

// decodeHS256 verifies the signature and the registered claims the way PyJWT does by
// default, and returns the claims. It takes the real clock (PyJWT reads the real
// clock too): exp must be an integer in the future, nbf and iat integers that are not in
// the future, sub and jti strings, and a token with a non-empty aud claim is refused because no
// audience is expected. The algorithm must be HS256 ("none" and the other HMAC
// algorithms are refused).
//
//docs:start decode
func decodeHS256(token, key string) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errInvalidToken
	}
	header, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[0], "="))
	if err != nil {
		return nil, errInvalidToken
	}
	var h struct {
		Alg string `json:"alg"`
	}
	if json.Unmarshal(header, &h) != nil || h.Alg != "HS256" {
		return nil, errInvalidToken
	}
	if !hmac.Equal([]byte(sign(parts[0]+"."+parts[1], key)), []byte(parts[2])) {
		return nil, errInvalidToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, errInvalidToken
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil || claims == nil {
		return nil, errInvalidToken
	}
	return claims, validateClaims(claims, time.Now())
}

//docs:end decode

func validateClaims(claims map[string]any, now time.Time) error {
	number := func(name string) (int64, bool, error) {
		v, ok := claims[name]
		if !ok {
			return 0, false, nil
		}
		f, isNumber := v.(float64)
		if !isNumber {
			return 0, true, errInvalidToken
		}
		return int64(f), true, nil
	}
	if iat, ok, err := number("iat"); err != nil || (ok && iat > now.Unix()) {
		return errInvalidToken
	}
	if nbf, ok, err := number("nbf"); err != nil || (ok && nbf > now.Unix()) {
		return errInvalidToken
	}
	if exp, ok, err := number("exp"); err != nil || (ok && exp <= now.Unix()) {
		return errInvalidToken
	}
	if aud, ok := claims["aud"]; ok && truthy(aud) {
		return errInvalidToken // an audience that nobody asked for (Python: a non-empty aud)
	}
	if sub, ok := claims["sub"]; ok {
		if _, isString := sub.(string); !isString {
			return errInvalidToken
		}
	}
	if jti, ok := claims["jti"]; ok {
		if _, isString := jti.(string); !isString {
			return errInvalidToken
		}
	}
	return nil
}

// truthy is Python's bool() of a decoded JSON value.
func truthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v != ""
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	}
	return true
}

func sign(signingInput, key string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(signingInput))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
