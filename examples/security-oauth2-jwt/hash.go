package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
)

// Password hashing stand-in.
//
// The Python tutorial uses pwdlib's Argon2 (PasswordHash.recommended()). The
// standard library has no password hashing function, and the core examples
// avoid third-party modules, so this file uses salted SHA-256 purely as a
// placeholder. Do not use it for real passwords: use golang.org/x/crypto/argon2
// or bcrypt in an application with its own go.mod.

//docs:start hash
const fakeSalt = "fastapi-go-example"

func fakeHash(password string) string {
	sum := sha256.Sum256([]byte(fakeSalt + password))
	return hex.EncodeToString(sum[:])
}

var dummyHash = fakeHash("dummypassword")

func verifyPassword(plain, hashed string) bool {
	return subtle.ConstantTimeCompare([]byte(fakeHash(plain)), []byte(hashed)) == 1
}

//docs:end hash
