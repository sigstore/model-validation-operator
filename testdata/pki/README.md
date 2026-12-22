# PKI E2E fixtures

Public test fixtures for the PKI (X.509 certificate chain) E2E tests. No
private keys are stored here.

| File | Source |
|------|--------|
| `model/` | `scripts/tests/v1.1.0-certificate/` |
| `root-ca.pem` | `scripts/tests/keys/certificate/ca-cert.pem` |
| `intermediate-ca.pem` | `scripts/tests/keys/certificate/int-ca-cert.pem` |
| `leaf.pem` | `scripts/tests/keys/certificate/signing-key-cert.pem` |
| `untrusted-ca.pem` | Generated for these tests (see below) |

All files except `untrusted-ca.pem` are copied unmodified from
`github.com/sampras343/model-transparency-go@v0.0.0-20260226135740-d987ec6b59e6`,
the `github.com/sigstore/model-signing` replacement pinned in `go.mod`. That
module is licensed under the Apache License 2.0.

`model/model.sig` is a Sigstore bundle signed by `leaf.pem`; its certificate
chain contains `leaf.pem` and `intermediate-ca.pem`, which chain to
`root-ca.pem`. `model/ignore-me` is excluded from verification via
`--ignore-paths`.

`untrusted-ca.pem` is an unrelated self-signed CA used for the negative test.
Its private key was discarded after generation:

```sh
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
  -keyout /dev/null -out untrusted-ca.pem -days 36500 -sha256 \
  -subj "/CN=MVO E2E untrusted test CA" \
  -addext "basicConstraints=critical,CA:TRUE" \
  -addext "keyUsage=critical,keyCertSign"
```
