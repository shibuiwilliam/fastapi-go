# Test keys

Everything in this directory is a throw-away key or certificate that exists
only for the tests in `uvicorn/tls_key_test.go`. The keys are public (they are
in the repository) and the password of the encrypted ones is `secret-pw`.
**Never use them for anything real.**

They were made with OpenSSL (`openssl pkcs8 -topk8 -v2 ...`, `openssl genrsa
-des3 -traditional`) and Python's `cryptography` package
(`BestAvailableEncryption`), so that the decoder is checked against files it did
not write itself. `plain.cert.pem` is the certificate of `plain.ec.pem`.
