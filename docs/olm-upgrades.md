# OLM upgrade and catalog strategy

## Tech-preview to stable upgrade

The upgrade strategy is in-place. An existing tech-preview subscription can move
to the `stable` channel and keep its custom resources. OLM does not move a
subscription between channels automatically.

Each generated bundle carries an `olm.skipRange` annotation. For `1.0.0`, the
Makefile starts the range at the known tech-preview version, producing
`>=0.1.1-0 <1.0.0`; this includes the CSV version `0.1.1-techpreview`. For
later versions, it finds the latest `vX.Y.Z` tag below `VERSION` and generates
a range from that release (including its prereleases) up to the new version.
This avoids updating an exact `replaces` edge for every release. The same
generation rule applies to both the Kubernetes and OpenShift bundles. If a
release must support versions older than the previous release tag, set
`BUNDLE_SKIP_RANGE` to a wider range.

The tech-preview CSV's `metadata.name` is
`model-validation-operator.v0.1.1`; its `spec.version` is `0.1.1-techpreview`.
The generated skip range includes that installed version when it falls between
the previous release tag and the new stable version.

Build and publish the stable bundle and FBC catalog, then update the CatalogSource
used by the Subscription to serve that catalog. Wait for the CatalogSource to be
ready, then patch the Subscription in its namespace:

```sh
oc patch subscription <subscription-name> -n <namespace> --type merge \
  -p '{"spec":{"channel":"stable"}}'
```

OLM then installs the stable CSV over the existing operator. Do not uninstall the
operator or delete its resources during this channel change.

Verify that the GA CSV reaches `Succeeded` and that the ModelValidation and
TelemetryConfig resources present before the update are still present afterward:

```sh
oc get csv model-validation-operator.v1.0.0 -n <operator-namespace> \
  -o jsonpath='{.status.phase}'
oc get modelvalidations.ml.sigstore.dev,telemetryconfigs.ml.sigstore.dev -A
```

The automated OLM upgrade test covers stable-to-stable upgrades using the FBC
catalog images built in CI. It checks the target CSV's `olm.skipRange` annotation
and verifies that the existing custom resources remain after the upgrade.

## Upstream version scheme

The current upstream `VERSION` is `1.0.0`; the GA CSV name and its `spec.version`
also use `1.0.0`. The operator version controls the bundle and catalog image tags.
The previous tech-preview release used CSV name
`model-validation-operator.v0.1.1` and `spec.version` `0.1.1-techpreview`.

This upstream repository does not define an RHTAS `release-version`. Downstream
release pipelines may track an RHTAS product version independently, but that value
does not change the upstream operator, CSV, bundle, or catalog versions.

## FBC catalog

`catalog/template.yaml` defines the package, channel, bundle image, and upgrade
range. `make catalog-build` renders and validates the template with `opm`,
generates the catalog Dockerfile, and builds
`ghcr.io/sigstore/model-validation-operator-catalog:v$(VERSION)`. The referenced
bundle must already be published and pullable from GHCR. The range defaults to
the range derived from the previous release tag and can be overridden with
`CATALOG_SKIP_RANGE` when needed. `PREVIOUS_RELEASE_VERSION` can also be set to
override tag discovery, for example in CI when building a synthetic next
version. `make catalog-push` builds and pushes the catalog image.
