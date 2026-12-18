# Change Log
All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](http://keepachangelog.com/)
and this project adheres to [Semantic Versioning](http://semver.org/).

## [Unreleased]

### Added
-

### Changed
- **BREAKING:** `TelemetryConfig` is now a cluster-scoped resource. This is security hardening for CVE-2026-133354 / RHSB-2026-022 (OLM v0 role aggregation): namespace tenants could previously create a namespaced `TelemetryConfig` that affected pods in other namespaces, whereas only cluster admins can create cluster-scoped resources. CRD scope is immutable, so before installing this release you must run `kubectl delete crd telemetryconfigs.ml.sigstore.dev`. This deletes all existing `TelemetryConfig` objects, so re-create them afterwards as cluster-scoped objects (remove `metadata.namespace`). On OLM installs, the CSV replace fails until the old CRD is removed, so uninstall and reinstall the operator or delete the CRD manually first. Note: the namespaced `TelemetryConfig` has not shipped in any tagged release, so these steps only apply to installs running unreleased builds from `main`.

### Fixed

## [x.x.x]

