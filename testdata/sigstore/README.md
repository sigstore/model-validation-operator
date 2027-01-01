# Sigstore E2E fixtures

These public fixtures exercise keyless signing verification without requiring a
live signing service. Both sources are licensed under Apache-2.0. The files are
copied unmodified, and this directory contains no private keys.

- `model/` comes from `scripts/tests/v1.1.0-sigstore/` in the pinned
  model-signing replacement, `github.com/sampras343/model-transparency-go` at
  `d987ec6b59e6`. The E2E ignores `model/ignore-me` and modifies `signme-1` only
  in the test Pod's private copy.
- `trusted_root.json` comes from
  `pkg/tuf/repository/targets/trusted_root.json` in
  `github.com/sigstore/sigstore` at `v1.11.4`.

The signing certificate in `model/model.sig` names `stefanb@us.ibm.com` and has
OIDC issuer `https://sigstore.verify.ibm.com/oauth2`. The E2E supplies those
values and the local trust root when it asks the agent to verify the model.
