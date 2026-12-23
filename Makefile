# VERSION defines the project version for the bundle.
# Update this value when you upgrade the version of your project.
# To re-generate a bundle for another specific version without changing the standard setup, you can:
# - use the VERSION as arg of the bundle target (e.g make bundle VERSION=1.0.1)
# - use environment variables to overwrite this value (e.g export VERSION=1.0.1)
VERSION ?= 1.0.0

# Select the previous release version for VERSION. The initial stable release
# keeps the tech-preview version in range; later releases use the previous tag.
PREVIOUS_RELEASE_VERSION ?= $(if $(filter 1.0.0,$(VERSION)),0.1.1,$(shell \
	{ git tag --list 'v[0-9]*' | sed -E 's/^v//'; printf '%s\n' '$(VERSION)'; } | \
	grep -E '^[0-9]+\.[0-9]+\.[0-9]+$$' | sort -Vu | \
	awk -v current='$(VERSION)' '$$0 == current { if (previous != "") print previous; exit } { previous = $$0 }'))
BUNDLE_SKIP_RANGE ?= $(if $(PREVIOUS_RELEASE_VERSION),>=$(PREVIOUS_RELEASE_VERSION)-0 <$(VERSION),)

# CHANNELS define the bundle channels used in the bundle.
# Add a new line here if you would like to change its default config. (E.g CHANNELS = "candidate,fast,stable")
# To re-generate a bundle for other specific channels without changing the standard setup, you can:
# - use the CHANNELS as arg of the bundle target (e.g make bundle CHANNELS=candidate,fast,stable)
# - use environment variables to overwrite this value (e.g export CHANNELS="candidate,fast,stable")
CHANNELS ?= stable
BUNDLE_CHANNELS := --channels=$(CHANNELS)

# DEFAULT_CHANNEL defines the default channel used in the bundle.
# Add a new line here if you would like to change its default config. (E.g DEFAULT_CHANNEL = "stable")
# To re-generate a bundle for any other default channel without changing the default setup, you can:
# - use the DEFAULT_CHANNEL as arg of the bundle target (e.g make bundle DEFAULT_CHANNEL=stable)
# - use environment variables to overwrite this value (e.g export DEFAULT_CHANNEL="stable")
DEFAULT_CHANNEL ?= stable
BUNDLE_DEFAULT_CHANNEL := --default-channel=$(DEFAULT_CHANNEL)
BUNDLE_METADATA_OPTS ?= $(BUNDLE_CHANNELS) $(BUNDLE_DEFAULT_CHANNEL)

# IMAGE_TAG_BASE defines the docker.io namespace and part of the image name for remote images.
# This variable is used to construct full image tags for bundle and catalog images.
#
# For example, running 'make bundle-build bundle-push catalog-build catalog-push' will build and push both
# ghcr.io/sigstore/model-validation-operator-bundle:$VERSION and ghcr.io/sigstore/model-validation-operator-catalog:$VERSION.
IMAGE_TAG_BASE ?= ghcr.io/sigstore/model-validation-operator

# IMG defines the image:tag used for the operator.
IMG ?= $(IMAGE_TAG_BASE):v$(VERSION)

# AGENT_IMG defines the image:tag used for the validation agent.
# This is injected into the operator binary via ldflags at build time.
AGENT_IMG ?= $(IMAGE_TAG_BASE)-agent:v$(VERSION)

# LDFLAGS to inject the agent image into the operator binary
LDFLAGS := -X github.com/sigstore/model-validation-operator/internal/constants.ModelValidationAgentImage=$(AGENT_IMG)

# BUNDLE_IMG defines the image:tag used for the bundle.
# You can use it as an arg. (E.g make bundle-build BUNDLE_IMG=<some-registry>/<project-name-bundle>:<tag>)
BUNDLE_IMG ?= $(IMAGE_TAG_BASE)-bundle:v$(VERSION)

# BUNDLE_GEN_FLAGS are the flags passed to the operator-sdk generate bundle command
BUNDLE_GEN_FLAGS ?= -q --overwrite --version $(VERSION) $(BUNDLE_METADATA_OPTS)

# BUNDLE_VARIANT selects the bundle output directory and corresponding overlay.
BUNDLE_VARIANT ?= kubernetes
BUNDLE_DIR = bundle/$(BUNDLE_VARIANT)

# Record whether the legacy BUNDLE_OVERLAY variable was supplied by the caller.
BUNDLE_OVERLAY_ORIGIN := $(origin BUNDLE_OVERLAY)

# BUNDLE_OVERLAY defines which overlay under config/overlays to use for bundle generation.
BUNDLE_OVERLAY ?= olm

# BUNDLE_MANIFEST_OVERLAY selects a platform-specific bundle kustomization under config/manifests.
# By default, use the bundle variant. An explicit BUNDLE_OVERLAY keeps using the legacy path.
ifeq ($(BUNDLE_OVERLAY_ORIGIN),undefined)
BUNDLE_MANIFEST_OVERLAY ?= $(BUNDLE_VARIANT)
else
BUNDLE_MANIFEST_OVERLAY ?=
endif

# BUNDLE_IMAGE_OVERLAY selects the overlay whose image is updated before generation.
BUNDLE_IMAGE_OVERLAY ?= $(BUNDLE_OVERLAY)

ifeq ($(strip $(BUNDLE_MANIFEST_OVERLAY)),)
BUNDLE_BUILD_KUSTOMIZATION = ../../config/overlays/$(BUNDLE_OVERLAY)
BUNDLE_IMAGE_KUSTOMIZATION = config/overlays/$(BUNDLE_IMAGE_OVERLAY)
else
BUNDLE_BUILD_KUSTOMIZATION = ../../config/manifests/$(BUNDLE_MANIFEST_OVERLAY)
BUNDLE_IMAGE_KUSTOMIZATION = config/manifests/$(BUNDLE_MANIFEST_OVERLAY)
endif

# USE_IMAGE_DIGESTS defines if images are resolved via tags or digests
# You can enable this value if you would like to use SHA Based Digests
# To enable set flag to true
USE_IMAGE_DIGESTS ?= false
ifeq ($(USE_IMAGE_DIGESTS), true)
	BUNDLE_GEN_FLAGS += --use-image-digests
endif

# Set the Operator SDK version to use. By default, what is installed on the system is used.
# This is useful for CI or a project to utilize a specific version of the operator-sdk toolkit.
OPERATOR_SDK_VERSION ?= v1.41.1

# Get the currently used golang install path (in GOPATH/bin, unless GOBIN is set)
ifeq (,$(shell go env GOBIN))
GOBIN=$(shell go env GOPATH)/bin
else
GOBIN=$(shell go env GOBIN)
endif

# CONTAINER_TOOL defines the container tool to be used for building images.
# Be aware that the target commands are only tested with Docker which is
# scaffolded by default. However, you might want to replace it to use other
# tools. (i.e. podman)
CONTAINER_TOOL ?= docker
# Dockerfile was renamed to Containerfile, presumably for podman support, however
# this makefile explicitly mentions Dockerfile, so we parameterize it
CONTAINER_FILE ?= Dockerfile

# Setting SHELL to bash allows bash commands to be executed by recipes.
# Options are set to exit when a recipe line exits non-zero or a piped command fails.
SHELL = /usr/bin/env bash -o pipefail
.SHELLFLAGS = -ec

.PHONY: all
all: build

##@ General

# The help target prints out all targets with their descriptions organized
# beneath their categories. The categories are represented by '##@' and the
# target descriptions by '##'. The awk command is responsible for reading the
# entire set of makefiles included in this invocation, looking for lines of the
# file as xyz: ## something, and then pretty-format the target and help. Then,
# if there's a line with ##@ something, that gets pretty-printed as a category.
# More info on the usage of ANSI control characters for terminal formatting:
# https://en.wikipedia.org/wiki/ANSI_escape_code#SGR_parameters
# More info on the awk command:
# http://linuxcommand.org/lc3_adv_awk.php

.PHONY: help
help: ## Display this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)

##@ Development

.PHONY: manifests
manifests: controller-gen ## Generate WebhookConfiguration, ClusterRole and CustomResourceDefinition objects.
	$(CONTROLLER_GEN) rbac:roleName=manager-role crd webhook paths="./..." output:crd:artifacts:config=config/crd/bases

.PHONY: generate
generate: controller-gen ## Generate code containing DeepCopy, DeepCopyInto, and DeepCopyObject method implementations.
	$(CONTROLLER_GEN) object:headerFile="hack/boilerplate.go.txt" paths="./..."

.PHONY: fmt
fmt: ## Run go fmt against code.
	go fmt ./...

.PHONY: vet
vet: ## Run go vet against code.
	go vet ./...

.PHONY: test
test: manifests generate fmt vet setup-envtest test-tracing ## Run tests.
	KUBEBUILDER_ASSETS="$(shell $(ENVTEST) use $(ENVTEST_K8S_VERSION) --bin-dir $(LOCALBIN) -p path)" go test $$(go list ./... | grep -v /e2e) -coverprofile cover.out

.PHONY: test-tracing
test-tracing: ## Run tracing package tests.
	cd pkg/tracing && go test ./...

.PHONY: test-alerts
test-alerts: promtool ## Validate and unit-test the PrometheusRule alert and SLO rules.
	@# promtool reads plain rule groups, not the PrometheusRule wrapper, so extract spec.groups first.
	@python3 -c "import sys,yaml; \
		d=yaml.safe_load(open('config/prometheus/alerts.yaml')); \
		yaml.safe_dump({'groups': d['spec']['groups']}, open('$(LOCALBIN)/alerts-rules.yaml','w'), sort_keys=False)"
	@cp config/prometheus/alerts_test.yaml $(LOCALBIN)/alerts_test.yaml
	$(PROMTOOL) check rules $(LOCALBIN)/alerts-rules.yaml
	cd $(LOCALBIN) && ./promtool test rules alerts_test.yaml

.PHONY: lint
lint: golangci-lint ## Run golangci-lint linter
	$(GOLANGCI_LINT) run

.PHONY: lint-fix
lint-fix: golangci-lint ## Run golangci-lint linter and perform fixes
	$(GOLANGCI_LINT) run --fix

.PHONY: lint-config
lint-config: golangci-lint ## Verify golangci-lint linter configuration
	$(GOLANGCI_LINT) config verify

##@ Build

.PHONY: build
build: manifests generate fmt vet build-operator build-agent ## Build manager and agent binaries.

.PHONY: build-operator
build-operator: ## Build manager binary.
	go build -ldflags="$(LDFLAGS)" -o bin/manager cmd/main.go

.PHONY: build-agent
build-agent: ## Build validation-agent binary.
	go build -o bin/validation-agent cmd/validation-agent/main.go

.PHONY: run
run: manifests generate fmt vet generate-local-certs ## Run a controller from your host.
	go run -ldflags="$(LDFLAGS)" ./cmd/main.go

.PHONY: generate-certs
generate-certs: ## Generate TLS certificates to specified directory (use CERT_DIR=path)
	@if [ -z "$(CERT_DIR)" ]; then \
		echo "Error: CERT_DIR must be specified. Usage: make generate-certs CERT_DIR=/path/to/certs"; \
		exit 1; \
	fi
	@echo "Generating TLS certificates in $(CERT_DIR)..."
	@if command -v cfssl &> /dev/null && [[ -f "generate-tls.sh" ]]; then \
		echo "Using cfssl-based certificate generation"; \
		./generate-tls.sh $(CERT_DIR); \
	elif [[ -f "generate-tls-openssl.sh" ]]; then \
		echo "Using OpenSSL-based certificate generation"; \
		./generate-tls-openssl.sh $(CERT_DIR); \
	else \
		echo "Error: No TLS generation script found. Either install cfssl or ensure generate-tls-openssl.sh exists."; \
		exit 1; \
	fi

.PHONY: generate-local-certs
generate-local-certs: ## Generate TLS certificates for local development
	@echo "Generating local webhook certificates..."
	@CERT_DIR=$$(mktemp -d) && \
	$(MAKE) generate-certs CERT_DIR=$$CERT_DIR && \
	mkdir -p "$$TMPDIR/k8s-webhook-server/serving-certs" && \
	cp $$CERT_DIR/tls.crt "$$TMPDIR/k8s-webhook-server/serving-certs/" && \
	cp $$CERT_DIR/tls.key "$$TMPDIR/k8s-webhook-server/serving-certs/" && \
	echo "Certificates generated and placed in $$TMPDIR/k8s-webhook-server/serving-certs/" && \
	echo "You can now run 'make run' to start the controller with webhook support"

# If you wish to build the manager image targeting other platforms you can use the --platform flag.
# (i.e. docker build --platform linux/arm64). However, you must enable docker buildKit for it.
# More info: https://docs.docker.com/develop/develop-images/build_enhancements/
.PHONY: docker-build
docker-build: test ## Build docker image with the manager.
	$(CONTAINER_TOOL) build -t ${IMG} --build-arg AGENT_IMG=${AGENT_IMG} -f ${CONTAINER_FILE} .

.PHONY: docker-push
docker-push: ## Push docker image with the manager.
	$(CONTAINER_TOOL) push ${IMG}

# PLATFORMS defines the target platforms for the manager image be built to provide support to multiple
# architectures. (i.e. make docker-buildx IMG=myregistry/mypoperator:1.0.0). To use this option you need to:
# - be able to use docker buildx. More info: https://docs.docker.com/build/buildx/
# - have enabled BuildKit. More info: https://docs.docker.com/develop/develop-images/build_enhancements/
# - be able to push the image to your registry (i.e. if you do not set a valid value via IMG=<myregistry/image:<tag>> then the export will fail)
# To adequately provide solutions that are compatible with multiple platforms, you should consider using this option.
PLATFORMS ?= linux/arm64,linux/amd64,linux/s390x,linux/ppc64le
.PHONY: docker-buildx
docker-buildx: ## Build and push docker image for the manager for cross-platform support
	# copy existing Dockerfile and insert --platform=${BUILDPLATFORM} into Dockerfile.cross, and preserve the original Dockerfile
	sed -e '1 s/\(^FROM\)/FROM --platform=\$$\{BUILDPLATFORM\}/; t' -e ' 1,// s//FROM --platform=\$$\{BUILDPLATFORM\}/' ${CONTAINER_FILE} > ${CONTAINER_FILE}.cross
	- $(CONTAINER_TOOL) buildx create --name model-validation-operator-builder
	$(CONTAINER_TOOL) buildx use model-validation-operator-builder
	- $(CONTAINER_TOOL) buildx build --push --platform=$(PLATFORMS) --build-arg AGENT_IMG=${AGENT_IMG} --tag ${IMG} -f ${CONTAINER_FILE}.cross .
	- $(CONTAINER_TOOL) buildx rm model-validation-operator-builder
	rm ${CONTAINER_FILE}.cross

.PHONY: docker-build-agent
docker-build-agent: test ## Build docker image with the validation agent.
	$(CONTAINER_TOOL) build -t ${AGENT_IMG} -f Dockerfile.agent .

.PHONY: docker-push-agent
docker-push-agent: ## Push docker image with the validation agent.
	$(CONTAINER_TOOL) push ${AGENT_IMG}

.PHONY: docker-buildx-agent
docker-buildx-agent: ## Build and push docker image for the agent for cross-platform support
	# copy existing Dockerfile.agent and insert --platform=${BUILDPLATFORM} into Dockerfile.agent.cross
	sed -e '1 s/\(^FROM\)/FROM --platform=\$$\{BUILDPLATFORM\}/; t' -e ' 1,// s//FROM --platform=\$$\{BUILDPLATFORM\}/' Dockerfile.agent > Dockerfile.agent.cross
	- $(CONTAINER_TOOL) buildx create --name model-validation-agent-builder
	$(CONTAINER_TOOL) buildx use model-validation-agent-builder
	- $(CONTAINER_TOOL) buildx build --push --platform=$(PLATFORMS) --tag ${AGENT_IMG} -f Dockerfile.agent.cross .
	- $(CONTAINER_TOOL) buildx rm model-validation-agent-builder
	rm Dockerfile.agent.cross

.PHONY: build-installer
build-installer: manifests ## Generate a consolidated YAML with CRDs and deployment.
	./scripts/generate-manifests.sh production dist
	mv dist/production.yaml dist/install.yaml

##@ Deployment

ifndef ignore-not-found
  ignore-not-found = false
endif

.PHONY: install
install: manifests kustomize ## Install CRDs into the K8s cluster specified in ~/.kube/config.
	$(KUSTOMIZE) build config/crd | $(KUBECTL) apply -f -

.PHONY: uninstall
uninstall: manifests kustomize ## Uninstall CRDs from the K8s cluster specified in ~/.kube/config. Call with ignore-not-found=true to ignore resource not found errors during deletion.
	$(KUSTOMIZE) build config/crd | $(KUBECTL) delete --ignore-not-found=$(ignore-not-found) -f -

.PHONY: deploy
deploy: manifests kustomize ## Deploy controller to the K8s cluster specified in ~/.kube/config.
	cd config/overlays/production && $(KUSTOMIZE) edit set image controller=${IMG}
	cd config/overlays/production && $(KUSTOMIZE) edit set replicas controller-manager=1
	$(KUSTOMIZE) build config/overlays/production | $(KUBECTL) apply -f -

.PHONY: undeploy
undeploy: kustomize ## Undeploy controller from the K8s cluster specified in ~/.kube/config. Call with ignore-not-found=true to ignore resource not found errors during deletion.
	$(KUSTOMIZE) build config/overlays/production | $(KUBECTL) delete --ignore-not-found=$(ignore-not-found) -f -

.PHONY: deploy-openshift
deploy-openshift: ## Deploy the operator using OpenShift service-ca and monitoring.
	$(KUBECTL) apply -k config/overlays/openshift

.PHONY: deploy-kubernetes
deploy-kubernetes: ## Deploy the operator using cert-manager and Prometheus Operator.
	$(KUBECTL) apply -k config/overlays/kubernetes

##@ Dependencies

## Location to install dependencies to
LOCALBIN ?= $(shell pwd)/bin
$(LOCALBIN):
	mkdir -p $(LOCALBIN)

## Tool Binaries
KUBECTL ?= kubectl
KIND ?= kind
KUSTOMIZE ?= $(LOCALBIN)/kustomize
CONTROLLER_GEN ?= $(LOCALBIN)/controller-gen
ENVTEST ?= $(LOCALBIN)/setup-envtest
GOLANGCI_LINT = $(LOCALBIN)/golangci-lint
PROMTOOL ?= $(LOCALBIN)/promtool

## Tool Versions
KUSTOMIZE_VERSION ?= v5.7.0
CONTROLLER_TOOLS_VERSION ?= v0.18.0
ENVTEST_VERSION ?= $(shell go list -m -f "{{ .Version }}" sigs.k8s.io/controller-runtime | awk -F'[v.]' '{printf "release-%d.%d", $$2, $$3}')
#ENVTEST_K8S_VERSION is the version of Kubernetes to use for setting up ENVTEST binaries (i.e. 1.31)
ENVTEST_K8S_VERSION ?= $(shell go list -m -f "{{ .Version }}" k8s.io/api | awk -F'[v.]' '{printf "1.%d", $$3}')
GOLANGCI_LINT_VERSION ?= v2.4.0
# promtool ships only as part of the Prometheus release archive. It cannot be
# installed with `go install` because prometheus/prometheus carries replace
# directives, so it is fetched from the release tarball instead.
PROMTOOL_VERSION ?= 2.54.1

.PHONY: promtool
promtool: $(PROMTOOL) ## Download promtool locally if necessary.
$(PROMTOOL): $(LOCALBIN)
	@[ -f "$(PROMTOOL)-$(PROMTOOL_VERSION)" ] || { \
	set -e ;\
	echo "Downloading promtool $(PROMTOOL_VERSION)" ;\
	tmp=$$(mktemp -d) ;\
	arch=$$(go env GOARCH) ; os=$$(go env GOOS) ;\
	curl -sSfL "https://github.com/prometheus/prometheus/releases/download/v$(PROMTOOL_VERSION)/prometheus-$(PROMTOOL_VERSION).$${os}-$${arch}.tar.gz" | tar xz -C $$tmp ;\
	mv "$$tmp/prometheus-$(PROMTOOL_VERSION).$${os}-$${arch}/promtool" "$(PROMTOOL)-$(PROMTOOL_VERSION)" ;\
	rm -rf $$tmp ;\
	}
	@ln -sf $(PROMTOOL)-$(PROMTOOL_VERSION) $(PROMTOOL)

.PHONY: kustomize
kustomize: $(KUSTOMIZE) ## Download kustomize locally if necessary.
$(KUSTOMIZE): $(LOCALBIN)
	$(call go-install-tool,$(KUSTOMIZE),sigs.k8s.io/kustomize/kustomize/v5,$(KUSTOMIZE_VERSION))

.PHONY: controller-gen
controller-gen: $(CONTROLLER_GEN) ## Download controller-gen locally if necessary.
$(CONTROLLER_GEN): $(LOCALBIN)
	$(call go-install-tool,$(CONTROLLER_GEN),sigs.k8s.io/controller-tools/cmd/controller-gen,$(CONTROLLER_TOOLS_VERSION))

.PHONY: setup-envtest
setup-envtest: envtest ## Download the binaries required for ENVTEST in the local bin directory.
	@echo "Setting up envtest binaries for Kubernetes version $(ENVTEST_K8S_VERSION)..."
	@$(ENVTEST) use $(ENVTEST_K8S_VERSION) --bin-dir $(LOCALBIN) -p path || { \
		echo "Error: Failed to set up envtest binaries for version $(ENVTEST_K8S_VERSION)."; \
		exit 1; \
	} ; echo

.PHONY: envtest
envtest: $(ENVTEST) ## Download setup-envtest locally if necessary.
$(ENVTEST): $(LOCALBIN)
	$(call go-install-tool,$(ENVTEST),sigs.k8s.io/controller-runtime/tools/setup-envtest,$(ENVTEST_VERSION))

.PHONY: golangci-lint
golangci-lint: $(GOLANGCI_LINT) ## Download golangci-lint locally if necessary.
$(GOLANGCI_LINT): $(LOCALBIN)
	$(call go-install-tool,$(GOLANGCI_LINT),github.com/golangci/golangci-lint/v2/cmd/golangci-lint,$(GOLANGCI_LINT_VERSION))

# go-install-tool will 'go install' any package with custom target and name of binary, if it doesn't exist
# $1 - target path with name of binary
# $2 - package url which can be installed
# $3 - specific version of package
define go-install-tool
@[ -f "$(1)-$(3)" ] || { \
set -e; \
package=$(2)@$(3) ;\
echo "Downloading $${package}" ;\
rm -f $(1) || true ;\
GOBIN=$(LOCALBIN) go install $${package} ;\
mv $(1) $(1)-$(3) ;\
} ;\
ln -sf $(1)-$(3) $(1)
endef

.PHONY: operator-sdk
OPERATOR_SDK ?= $(LOCALBIN)/operator-sdk
operator-sdk: ## Download operator-sdk locally if necessary.
ifeq (,$(wildcard $(OPERATOR_SDK)))
ifeq (, $(shell which operator-sdk 2>/dev/null))
	@{ \
	set -e ;\
	mkdir -p $(dir $(OPERATOR_SDK)) ;\
	OS=$(shell go env GOOS) && ARCH=$(shell go env GOARCH) && \
	curl -sSLo $(OPERATOR_SDK) https://github.com/operator-framework/operator-sdk/releases/download/$(OPERATOR_SDK_VERSION)/operator-sdk_$${OS}_$${ARCH} ;\
	chmod +x $(OPERATOR_SDK) ;\
	}
else
OPERATOR_SDK = $(shell which operator-sdk)
endif
endif

.PHONY: generate-bundle
generate-bundle: manifests kustomize operator-sdk ## Generate and validate one OLM bundle variant.
	@test -n "$(BUNDLE_SKIP_RANGE)" || { echo "Unable to derive BUNDLE_SKIP_RANGE; fetch release tags or set BUNDLE_SKIP_RANGE explicitly" >&2; exit 1; }
	$(OPERATOR_SDK) generate kustomize manifests -q
	cd $(BUNDLE_IMAGE_KUSTOMIZATION) && $(KUSTOMIZE) edit set image controller=$(IMG)
	mkdir -p $(BUNDLE_DIR)
	cd $(BUNDLE_DIR) && cp ../../PROJECT . && $(KUSTOMIZE) build $(BUNDLE_BUILD_KUSTOMIZATION) | $(OPERATOR_SDK) generate bundle $(BUNDLE_GEN_FLAGS) --output-dir . --kustomize-dir ../../config/manifests && rm PROJECT
	# Correct the port and service wiring of the webhook definitions Operator SDK derived from config/webhook.
	# The CSV is targeted by kind only so the patch keeps applying when VERSION changes.
	@set -eu; \
	patch_dir="$(BUNDLE_DIR)/.webhook-patch"; \
	csv="$(BUNDLE_DIR)/manifests/model-validation-operator.clusterserviceversion.yaml"; \
	mkdir -p "$$patch_dir"; \
	cp "$$csv" "$$patch_dir/csv.yaml"; \
	cp config/manifests/patches/webhook_definitions.yaml "$$patch_dir/webhook_definitions.yaml"; \
	printf '%s\n' \
		'apiVersion: kustomize.config.k8s.io/v1beta1' \
		'kind: Kustomization' \
		'resources:' \
		'- csv.yaml' \
		'patches:' \
		'- path: webhook_definitions.yaml' \
		'  target:' \
		'    group: operators.coreos.com' \
		'    version: v1alpha1' \
		'    kind: ClusterServiceVersion' \
		> "$$patch_dir/kustomization.yaml"; \
	$(KUSTOMIZE) build "$$patch_dir" > "$$csv.tmp"; \
	mv "$$csv.tmp" "$$csv"; \
	rm -rf "$$patch_dir"
	@sed -i '/^  annotations:$$/a\    olm.skipRange: "$(BUNDLE_SKIP_RANGE)"' "$(BUNDLE_DIR)/manifests/model-validation-operator.clusterserviceversion.yaml"
	$(OPERATOR_SDK) bundle validate $(BUNDLE_DIR)

.PHONY: bundle
bundle: ## Generate and validate both Kubernetes and OpenShift Community bundles.
	$(MAKE) bundle-kubernetes
	$(MAKE) bundle-openshift

.PHONY: bundle-kubernetes
bundle-kubernetes: ## Generate an OLM bundle for vanilla Kubernetes.
	$(MAKE) generate-bundle BUNDLE_VARIANT=kubernetes

.PHONY: bundle-openshift
bundle-openshift: ## Generate an OLM bundle for OpenShift Community.
	$(MAKE) generate-bundle BUNDLE_VARIANT=openshift

.PHONY: bundle-build
bundle-build: ## Build the bundle image.
	$(CONTAINER_TOOL) build --build-arg CHANNELS="$(CHANNELS)" --build-arg DEFAULT_CHANNEL="$(DEFAULT_CHANNEL)" -f $(BUNDLE_DIR)/bundle.Dockerfile -t $(BUNDLE_IMG) $(BUNDLE_DIR)

.PHONY: bundle-push
bundle-push: ## Push the bundle image.
	$(MAKE) docker-push IMG=$(BUNDLE_IMG)

.PHONY: opm
OPM = $(LOCALBIN)/opm
OPM_VERSION=v1.56.0
opm: ## Download opm locally if necessary.
ifeq (,$(shell test -x "$(OPM)" && echo yes))
ifeq (,$(shell which opm 2>/dev/null))
	@{ \
	set -e ;\
	mkdir -p "$(LOCALBIN)" ;\
	OS=$(shell go env GOOS) && ARCH=$(shell go env GOARCH) && \
	curl -sSLo "$(OPM)" https://github.com/operator-framework/operator-registry/releases/download/${OPM_VERSION}/$${OS}-$${ARCH}-opm ;\
	chmod +x "$(OPM)" ;\
	}
else
OPM = $(shell which opm)
endif
endif

# Build the catalog image alongside the upstream operator images.
CATALOG_IMG ?= $(IMAGE_TAG_BASE)-catalog:v$(VERSION)
CATALOG_BUNDLE_IMG ?= $(BUNDLE_IMG)
CATALOG_TEMPLATE ?= catalog/template.yaml
CATALOG_FBC_DIR ?= build/catalog
CATALOG_CHANNEL ?= stable
CATALOG_BUNDLE_NAME ?= model-validation-operator.v$(VERSION)
CATALOG_SKIP_RANGE ?= $(BUNDLE_SKIP_RANGE)
CATALOG_RENDER_FLAGS ?=

.PHONY: catalog-render
catalog-render: opm ## Render the FBC catalog template using the published bundle image.
	@test -n "$(CATALOG_SKIP_RANGE)" || { echo "Unable to derive CATALOG_SKIP_RANGE; fetch release tags or set CATALOG_SKIP_RANGE explicitly" >&2; exit 1; }
	mkdir -p $(CATALOG_FBC_DIR)
	sed \
		-e 's|@@BUNDLE_IMAGE@@|$(CATALOG_BUNDLE_IMG)|g' \
		-e 's|@@BUNDLE_NAME@@|$(CATALOG_BUNDLE_NAME)|g' \
		-e 's|@@CHANNEL@@|$(CATALOG_CHANNEL)|g' \
		-e 's|@@SKIP_RANGE@@|$(CATALOG_SKIP_RANGE)|g' \
		$(CATALOG_TEMPLATE) > $(CATALOG_FBC_DIR)/template.yaml
	"$(OPM)" alpha render-template basic $(CATALOG_FBC_DIR)/template.yaml -o yaml $(CATALOG_RENDER_FLAGS) > $(CATALOG_FBC_DIR)/index.yaml

.PHONY: catalog-validate
catalog-validate: catalog-render ## Validate the rendered FBC catalog.
	"$(OPM)" validate $(CATALOG_FBC_DIR)

.PHONY: catalog-build
catalog-build: catalog-validate ## Build an FBC catalog image.
	rm -f $(CATALOG_FBC_DIR).Dockerfile
	"$(OPM)" generate dockerfile $(CATALOG_FBC_DIR)
	$(CONTAINER_TOOL) build -f $(CATALOG_FBC_DIR).Dockerfile -t $(CATALOG_IMG) $(dir $(CATALOG_FBC_DIR))

.PHONY: catalog-push
catalog-push: catalog-build ## Build and push an FBC catalog image.
	$(CONTAINER_TOOL) push $(CATALOG_IMG)

.PHONY: print-bundle-skip-range
print-bundle-skip-range: ## Print the automatically derived bundle upgrade range.
	@test -n "$(BUNDLE_SKIP_RANGE)" || { echo "Unable to derive BUNDLE_SKIP_RANGE; fetch release tags or set BUNDLE_SKIP_RANGE explicitly" >&2; exit 1; }
	@printf '%s\n' '$(BUNDLE_SKIP_RANGE)'

##@ Overlay Deployment

# Define available environments
ENVIRONMENTS := testing production development olm

# Generic deployment target using generate-manifests script
define deploy-environment
.PHONY: deploy-$(1)
deploy-$(1): manifests ## Deploy to $(1) environment
	./scripts/generate-manifests.sh $(1) manifests
	kubectl apply -f manifests/$(1).yaml
endef

# Generic undeployment target
define undeploy-environment
.PHONY: undeploy-$(1)
undeploy-$(1): ## Undeploy from $(1) environment
	kubectl delete -f manifests/$(1).yaml --ignore-not-found=true
endef

# Generate targets for all environments
$(foreach env,$(ENVIRONMENTS),$(eval $(call deploy-environment,$(env))))
$(foreach env,$(ENVIRONMENTS),$(eval $(call undeploy-environment,$(env))))

# Convenience targets for all environments
.PHONY: deploy-all
deploy-all: $(addprefix deploy-,$(ENVIRONMENTS)) ## Deploy to all environments (use with caution)

.PHONY: undeploy-all
undeploy-all: $(addprefix undeploy-,$(ENVIRONMENTS)) ## Undeploy from all environments

# Generate manifests using script (replaces removed render targets)
.PHONY: generate-manifests
generate-manifests: manifests ## Generate manifests for all environments using generate-manifests script
	@for env in $(ENVIRONMENTS); do \
		echo "Generating manifests for $$env environment..."; \
		./scripts/generate-manifests.sh $$env manifests; \
	done

##@ E2E Test Infrastructure

# E2E Test Variables
E2E_OPERATOR_NAMESPACE ?= model-validation-operator-system
E2E_TEST_NAMESPACE ?= e2e-webhook-test-ns
E2E_TEST_MODEL ?= model-validation-test-model:latest
MODEL_TRANSPARENCY_IMG ?= ghcr.io/sigstore/model-transparency-cli:v1.0.1
CERTMANAGER_VERSION ?= v1.18.2
CERT_MANAGER_YAML ?= https://github.com/cert-manager/cert-manager/releases/download/$(CERTMANAGER_VERSION)/cert-manager.yaml
# Keep this in sync with the prometheus-operator monitoring API dependency in go.mod.
PROMETHEUS_OPERATOR_VERSION ?= v0.95.2
PROMETHEUS_OPERATOR_CRD_URL ?= https://raw.githubusercontent.com/prometheus-operator/prometheus-operator/$(PROMETHEUS_OPERATOR_VERSION)/example/prometheus-operator-crd
KIND_CLUSTER ?= kind

# Build and sign test model
.PHONY: e2e-generate-test-keys
e2e-generate-test-keys:
	@echo "Generating ECDSA P-256 test keys for model signing..."
	@if [ ! -f testdata/docker/test_private_key.priv ]; then \
		echo "Generating private key..."; \
		openssl ecparam -name prime256v1 -genkey -noout -out testdata/docker/test_private_key.priv; \
	fi
	@if [ ! -f testdata/docker/test_public_key.pub ]; then \
		echo "Generating public key..."; \
		openssl ec -in testdata/docker/test_private_key.priv -pubout -out testdata/docker/test_public_key.pub; \
	fi
	@if [ ! -f testdata/docker/test_invalid_private_key.priv ]; then \
		echo "Generating invalid private key for failure tests..."; \
		openssl ecparam -name prime256v1 -genkey -noout -out testdata/docker/test_invalid_private_key.priv; \
	fi
	@if [ ! -f testdata/docker/test_invalid_public_key.pub ]; then \
		echo "Generating invalid public key for failure tests..."; \
		openssl ec -in testdata/docker/test_invalid_private_key.priv -pubout -out testdata/docker/test_invalid_public_key.pub; \
	fi

.PHONY: e2e-sign-test-model
e2e-sign-test-model: e2e-generate-test-keys
	@echo "Signing test model with private key..."
	@# Remove public key from model directory before signing to avoid including it in signature
	@rm -f testdata/tensorflow_saved_model/test_public_key.pub
	$(CONTAINER_TOOL) run --rm \
		-v $(PWD)/testdata/tensorflow_saved_model:/model \
		-v $(PWD)/testdata/docker/test_private_key.priv:/test_private_key.priv \
		--entrypoint="" \
		ghcr.io/sigstore/model-transparency-cli:v1.0.1 \
		/usr/local/bin/model_signing sign key /model \
		--private_key /test_private_key.priv \
		--signature /model/model.sig

.PHONY: e2e-build-test-model
e2e-build-test-model: e2e-sign-test-model
	@echo "Building test model image..."
	cd testdata && $(CONTAINER_TOOL) build --no-cache -t $(E2E_TEST_MODEL) -f docker/test-model.Dockerfile .

# install and uninstall cert-manager for tests

.PHONY: e2e-install-certmanager
e2e-install-certmanager:
	@echo "Installing cert-manager..."
	$(KUBECTL) apply -f $(CERT_MANAGER_YAML)
	@echo "Waiting for cert-manager to be ready..."
	$(KUBECTL) wait --for=condition=Available deployment -n cert-manager --all --timeout=120s

.PHONY: e2e-uninstall-certmanager
e2e-uninstall-certmanager: ## Uninstall cert-manager
	@echo "Uninstalling cert-manager..."
	-$(KUBECTL) delete -f $(CERT_MANAGER_YAML)

# The production overlay applies these resources. E2E needs their APIs, not a running Prometheus Operator.
.PHONY: e2e-install-prometheus-operator-crds
e2e-install-prometheus-operator-crds:
	@echo "Installing Prometheus Operator CRDs required by the production overlay..."
	$(KUBECTL) apply -f $(PROMETHEUS_OPERATOR_CRD_URL)/monitoring.coreos.com_prometheusrules.yaml
	$(KUBECTL) apply -f $(PROMETHEUS_OPERATOR_CRD_URL)/monitoring.coreos.com_servicemonitors.yaml
	$(KUBECTL) wait --for=condition=Established --timeout=60s crd/prometheusrules.monitoring.coreos.com crd/servicemonitors.monitoring.coreos.com

# Load test images into the kind cluster

.PHONY: e2e-build-image
e2e-build-image:
	$(CONTAINER_TOOL) build -t $(IMG) --build-arg AGENT_IMG=${AGENT_IMG} -f $(CONTAINER_FILE) .

.PHONY: e2e-build-agent-image
e2e-build-agent-image:
	$(CONTAINER_TOOL) build -t $(AGENT_IMG) -f Dockerfile.agent .

.PHONY: e2e-load-images
e2e-load-images: e2e-build-image e2e-build-agent-image e2e-build-test-model
	@echo "Pulling model-transparency-cli image..."
	$(CONTAINER_TOOL) pull $(MODEL_TRANSPARENCY_IMG)
	@echo "Loading images into Kind cluster..."
	$(CONTAINER_TOOL) save $(IMG) -o /tmp/operator-oci.tar
	$(CONTAINER_TOOL) save $(AGENT_IMG) -o /tmp/agent-oci.tar
	$(CONTAINER_TOOL) save $(MODEL_TRANSPARENCY_IMG) -o /tmp/model-transparency-oci.tar
	$(CONTAINER_TOOL) save $(E2E_TEST_MODEL) -o /tmp/test-model-oci.tar
	$(KIND) load image-archive /tmp/operator-oci.tar -n $(KIND_CLUSTER)
	$(KIND) load image-archive /tmp/agent-oci.tar -n $(KIND_CLUSTER)
	$(KIND) load image-archive /tmp/model-transparency-oci.tar -n $(KIND_CLUSTER)
	$(KIND) load image-archive /tmp/test-model-oci.tar -n $(KIND_CLUSTER)

# Setup test environment (namespaces, local models on kind cluster, operator)

.PHONY: e2e-setup-namespaces
e2e-setup-namespaces:
	@echo "Creating operator namespace..."
	$(KUBECTL) create ns $(E2E_OPERATOR_NAMESPACE) || true
	@echo "Labeling operator namespace with restricted security policy..."
	$(KUBECTL) label --overwrite ns $(E2E_OPERATOR_NAMESPACE) pod-security.kubernetes.io/enforce=restricted
	@echo "Labeling operator namespace to be ignored by webhook..."
	$(KUBECTL) label --overwrite ns $(E2E_OPERATOR_NAMESPACE) validation.ml.sigstore.dev/ignore=true
	@echo "Creating test namespace..."
	$(KUBECTL) create ns $(E2E_TEST_NAMESPACE) || true

.PHONY: e2e-setup-model-data
e2e-setup-model-data: e2e-load-images e2e-setup-namespaces
	@echo "Cleaning up any existing model data DaemonSet..."
	-$(KUBECTL) delete daemonset model-data-setup -n $(E2E_TEST_NAMESPACE) 2>/dev/null || true
	@echo "Waiting for cleanup to complete..."
	@sleep 5
	@echo "Deploying model data setup DaemonSet..."
	$(KUBECTL) apply -f test/e2e/testdata/model-data-daemonset.yaml
	@echo "Waiting for model data to be available on all nodes..."
	$(KUBECTL) rollout status daemonset/model-data-setup -n $(E2E_TEST_NAMESPACE) --timeout=120s

.PHONY: e2e-deploy-operator
e2e-deploy-operator: e2e-setup-namespaces
	$(MAKE) e2e-install-prometheus-operator-crds
	$(MAKE) deploy
	@echo "E2E operator deployment complete"

.PHONY: e2e-wait-operator
e2e-wait-operator: ## Wait for operator pod to be ready
	@echo "Waiting for controller pod to be ready..."
	$(KUBECTL) wait --for=condition=Ready pod -l control-plane=controller-manager -n $(E2E_OPERATOR_NAMESPACE) --timeout=120s

# test environment setup and teardown - certmanager, operator and test model for testing

.PHONY: e2e-setup
e2e-setup: e2e-install-certmanager e2e-setup-model-data e2e-deploy-operator e2e-wait-operator ## Complete e2e test setup
	@echo "E2E test environment setup complete"

.PHONY: e2e-cleanup-resources
e2e-cleanup-resources: ## Clean up test resources before removing operator
	@echo "Cleaning up test resources..."
	-$(KUBECTL) delete pods --all -n $(E2E_TEST_NAMESPACE) --timeout=30s
	-$(KUBECTL) delete modelvalidations --all -n $(E2E_TEST_NAMESPACE) --timeout=30s
	-$(KUBECTL) delete daemonset model-data-setup -n $(E2E_TEST_NAMESPACE) --timeout=30s

.PHONY: e2e-teardown
e2e-teardown: e2e-cleanup-resources undeploy e2e-uninstall-certmanager
	@echo "Tearing down e2e test environment..."
	-$(KUBECTL) delete ns $(E2E_OPERATOR_NAMESPACE) --timeout=60s
	-$(KUBECTL) delete ns $(E2E_TEST_NAMESPACE) --timeout=60s

# run e2e tests

.PHONY: test-e2e
test-e2e: manifests generate fmt vet ## Run the e2e tests, no setup and teardown.  Expects the operator to be deployed.
	@echo "Running e2e tests (assumes infrastructure is already set up)..."
	go test ./test/e2e/ -v -ginkgo.v

.PHONY: test-e2e-full
test-e2e-full: manifests generate fmt vet e2e-setup ## Run e2e tests with setup and teardown
	@echo "Running e2e tests with full infrastructure setup..."
	go test ./test/e2e/ -v -ginkgo.v; \
	TEST_RESULT=$$?; \
	$(MAKE) e2e-teardown; \
	exit $$TEST_RESULT

.PHONY: test-e2e-ci
test-e2e-ci: manifests generate fmt vet e2e-setup ## Run the e2e tests, with setup.  No teardown as the CI workflow will throw away kind
	@echo "Running e2e tests with infrastructure setup for CI..."
	go test ./test/e2e/ -v -ginkgo.v

##@ OLM E2E Test Infrastructure

# OLM E2E Variables
OLM_NAMESPACE ?= $(shell $(KUBECTL) get ns openshift-operator-lifecycle-manager --no-headers >/dev/null 2>&1 && echo openshift-operator-lifecycle-manager || echo olm)
OLM_CHANNEL ?= tech-preview
OLM_PACKAGE ?= model-validation-operator

.PHONY: e2e-install-olm
e2e-install-olm: operator-sdk ## Install OLM on the cluster
	@echo "Installing OLM..."
	$(OPERATOR_SDK) olm install --timeout 5m || echo "OLM may already be installed"

.PHONY: e2e-uninstall-olm
e2e-uninstall-olm: operator-sdk ## Uninstall OLM from the cluster
	$(OPERATOR_SDK) olm uninstall

.PHONY: e2e-olm-teardown
e2e-olm-teardown: ## Tear down OLM e2e test environment
	@echo "Tearing down OLM e2e test environment..."
	-$(KUBECTL) delete subscription --all -n $(E2E_OPERATOR_NAMESPACE) --timeout=30s
	-$(KUBECTL) delete csv --all -n $(E2E_OPERATOR_NAMESPACE) --timeout=60s
	-$(KUBECTL) delete operatorgroup --all -n $(E2E_OPERATOR_NAMESPACE) --timeout=30s
	-$(KUBECTL) delete catalogsource model-validation-test-catalog -n $(OLM_NAMESPACE) --timeout=30s --ignore-not-found=true
	-$(KUBECTL) delete pods --all -n $(E2E_TEST_NAMESPACE) --timeout=30s
	-$(KUBECTL) delete modelvalidations --all -n $(E2E_TEST_NAMESPACE) --timeout=30s

.PHONY: test-e2e-olm
test-e2e-olm: manifests generate fmt vet ## Run OLM upgrade e2e tests
	@echo "Running OLM upgrade e2e tests..."
	go test ./test/e2e-olm/ -v -ginkgo.v -timeout 20m

