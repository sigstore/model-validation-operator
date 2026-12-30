# Installing the Model Validation Operator in a disconnected environment

The Model Validation Operator (MVO) verifies signed artificial intelligence (AI) and machine learning (ML) models at pod admission time on Red Hat OpenShift. A mutating admission webhook injects a short-lived validation container into pods that carry the `validation.ml.sigstore.dev/ml` label, and the validation agent checks the model signature against your trust configuration. If the validation succeeds, the pod proceeds; if it fails, pod admission is denied.

In a disconnected, or air-gapped, environment the cluster has no direct access to public image registries such as `ghcr.io`. This guide describes how to mirror the operator images into a mirror registry that the cluster can reach, install the operator from a mirrored Operator Lifecycle Manager (OLM) catalog, and configure the agent to verify models against a private Sigstore instance, such as Red Hat Trusted Artifact Signer (RHTAS), that is reachable inside the cluster network.

The operator supports all container images it needs being discovered automatically during mirroring: the ClusterServiceVersion (CSV) declares the validation agent image in a `RELATED_IMAGE_MODEL_VALIDATION_AGENT` environment variable and in its `spec.relatedImages` section, so `oc adm catalog mirror` can find and rewrite every image the operator needs.

> **Important**
> This procedure has not yet been validated end to end in a disconnected environment. It follows the same mirroring workflow that Red Hat documents for OLM operators, but verify each step in your own environment before relying on it in production, and report any issues to the project.

## Before you begin

* A running Red Hat OpenShift Container Platform 4.16 or later cluster.
* Access to the OpenShift web console with the `cluster-admin` role.
* A workstation with unrestricted network access, with the `oc` and `podman` binaries installed. The catalog-less alternative path additionally requires the `skopeo` binary.
* A mirror registry that supports Docker v2-2, such as a mirror registry for Red Hat OpenShift or Red Hat Quay, that is reachable from both the workstation and the cluster. The OpenShift image registry cannot be used as the target registry because it does not support pushing without a tag, which is required during the mirroring process.
* If your mirror registry requires authentication, a credentials file on the workstation, for example `${XDG_RUNTIME_DIR}/containers/auth.json`.
* RHTAS, or another private Sigstore instance, running inside the cluster network, if you want to verify models that were signed by a private certificate authority (CA), transparency log, or timestamp authority.

## Procedure — mirror the images

The operator ships three container images, which the Makefile derives from `IMAGE_TAG_BASE ?= ghcr.io/sigstore/model-validation-operator`:

| Component | Image |
|---|---|
| Operator (controller and webhook) | `ghcr.io/sigstore/model-validation-operator:v1.0.0` |
| Validation agent (injected into workload pods) | `ghcr.io/sigstore/model-validation-operator-agent:v1.0.0` |
| OLM bundle | `ghcr.io/sigstore/model-validation-operator-bundle:v1.0.0` |

The OpenShift variant of the bundle is generated from `config/overlays/olm-openshift-community` and published to the `stable` channel of the `model-validation-operator` package.

OLM discovers the images the operator needs through the CSV: the deployment references the operator image and sets a `RELATED_IMAGE_MODEL_VALIDATION_AGENT` environment variable, and the `spec.relatedImages` section lists the validation agent image. When you mirror the catalog, these references are rewritten to the mirror registry, and `oc adm catalog mirror` also generates a `CatalogSource` manifest and an `ImageContentSourcePolicy` manifest that point the cluster at the mirror registry.

> **Note**
> Upstream does not currently publish a public file-based catalog (FBC) image for this operator, and the operator is not part of the community OperatorHub catalog. Build and publish your own catalog image as described in the following steps. The resulting catalog image is the index image that `oc adm catalog mirror` consumes.

### Building and publishing the catalog image

1. On your workstation with unrestricted network access, clone the repository and check out the revision that publishes the operator images you are mirroring. The examples in this guide use version `1.0.0`, the current `VERSION` value in the Makefile:

   ```sh
   git clone https://github.com/sigstore/model-validation-operator.git
   cd model-validation-operator
   ```

2. Build and push the bundle and catalog images to a registry that your mirroring workstation can reach. The following example pushes them to a repository that you control. The `BUNDLE_VARIANT=openshift` variable selects the OpenShift bundle variant in `bundle/openshift/`, which is the variant that serves the `stable` channel:

   ```sh
   make bundle-build bundle-push \
     BUNDLE_VARIANT=openshift \
     BUNDLE_IMG=YOUR_REGISTRY/MVO_BUNDLE_REPOSITORY:v1.0.0

   make catalog-build catalog-push \
     CATALOG_BUNDLE_IMG=YOUR_REGISTRY/MVO_BUNDLE_REPOSITORY:v1.0.0 \
     CATALOG_IMG=YOUR_REGISTRY/MVO_CATALOG_REPOSITORY:v1.0.0
   ```

   The catalog build renders `catalog/template.yaml` with `opm`, validates it, and produces an FBC catalog image for the `stable` channel.

   > **Note**
   > If the upstream bundle image `ghcr.io/sigstore/model-validation-operator-bundle:v1.0.0` is pullable from your workstation, you can build the catalog directly from it by omitting the `CATALOG_BUNDLE_IMG` override. Confirm that the published bundle image is the OpenShift bundle variant before doing so.

3. Record the catalog image reference, `YOUR_REGISTRY/MVO_CATALOG_REPOSITORY:v1.0.0` in this example. It is the index image used in the next step.

### Mirroring the catalog

1. If your mirror registry requires authentication, log in to the registry from the workstation:

   ```sh
   podman login MIRROR_REGISTRY_FQDN:MIRROR_REGISTRY_PORT
   ```

2. Run the `oc adm catalog mirror` command to extract the catalog, mirror all referenced images, and generate the required manifests:

   ```sh
   oc adm catalog mirror \
       YOUR_REGISTRY/MVO_CATALOG_REPOSITORY:v1.0.0 \
       MIRROR_REGISTRY_FQDN:MIRROR_REGISTRY_PORT/MIRROR_REPOSITORY \
       [-a REGISTRY_CREDENTIALS_FILE] \
       [--insecure]
   ```

   Replace `MIRROR_REGISTRY_FQDN:MIRROR_REGISTRY_PORT` with the fully qualified domain name and port of your mirror registry, and `MIRROR_REPOSITORY` with the repository, or namespace, that stores the mirrored operator content, for example `olm-mirror`.

3. Record the name of the generated manifests directory. The command writes output similar to the following:

   ```sh
   ...
   wrote mirroring manifests to manifests-MVO_CATALOG_REPOSITORY-<random_number>
   ```

   The manifests directory contains the following files:

   * `catalogSource.yaml`: a basic `CatalogSource` object that is pre-populated with your mirrored catalog image.
   * `imageContentSourcePolicy.yaml`: an `ImageContentSourcePolicy` object that configures the cluster nodes to translate between the image references in the operator manifests and the mirror registry.
   * `mapping.txt`: the complete list of source images and their mirror locations.

   > **Note**
   > If your mirror registry is on a completely air-gapped host, mirror to local files first with `file:///local/index` as the target, transfer the generated `v2/` directory on removable media, upload it with `oc adm catalog mirror`, and re-run the command with `--manifests-only` against the mirrored index image. For the full procedure, see [Mirroring Operator catalogs for use with disconnected clusters](https://docs.redhat.com/en/documentation/openshift_container_platform/4.16/html/disconnected_installation_mirroring/index) in the OpenShift Container Platform documentation.

   > **Note**
   > Using an `ImageContentSourcePolicy` (ICSP) object to configure repository mirroring is deprecated. If you prefer `ImageDigestMirrorSet` (IDMS) objects, convert the generated file with `oc adm migrate icsp manifests-MVO_CATALOG_REPOSITORY-<random_number>/imageContentSourcePolicy.yaml --dest-dir IDMS_OUTPUT_DIRECTORY` and apply the IDMS manifest instead.

### Alternative: mirroring the images without a catalog

For catalog-less installations, mirror the three operator images directly with `skopeo` and apply the bundle manifests from the mirrored bundle image.

1. Mirror the operator, validation agent, and bundle images, including all architectures:

   ```sh
   skopeo copy --all \
       docker://ghcr.io/sigstore/model-validation-operator:v1.0.0 \
       docker://MIRROR_REGISTRY_FQDN:MIRROR_REGISTRY_PORT/MIRROR_REPOSITORY/model-validation-operator:v1.0.0

   skopeo copy --all \
       docker://ghcr.io/sigstore/model-validation-operator-agent:v1.0.0 \
       docker://MIRROR_REGISTRY_FQDN:MIRROR_REGISTRY_PORT/MIRROR_REPOSITORY/model-validation-operator-agent:v1.0.0

   skopeo copy --all \
       docker://ghcr.io/sigstore/model-validation-operator-bundle:v1.0.0 \
       docker://MIRROR_REGISTRY_FQDN:MIRROR_REGISTRY_PORT/MIRROR_REPOSITORY/model-validation-operator-bundle:v1.0.0
   ```

2. Create a mirroring configuration so that the cluster resolves the original `ghcr.io` references to the mirror registry. Because the bundle manifests reference the images by tag, use an `ImageTagMirrorSet` object:

   ```yaml
   apiVersion: config.openshift.io/v1
   kind: ImageTagMirrorSet
   metadata:
     name: mvo-mirror
   spec:
     imageTagMirrors:
     - source: ghcr.io/sigstore
       mirrors:
       - MIRROR_REGISTRY_FQDN:MIRROR_REGISTRY_PORT/MIRROR_REPOSITORY
   ```

3. Create the operator namespace and an OperatorGroup, so that Operator Lifecycle Manager (OLM) resolves the ClusterServiceVersion (CSV) after you apply it. The bundle's namespaced objects, including the CSV, belong to `model-validation-operator-system`:

   ```sh
   oc create namespace model-validation-operator-system
   ```

   ```yaml
   apiVersion: operators.coreos.com/v1
   kind: OperatorGroup
   metadata:
     name: model-validation-operator-system
     namespace: model-validation-operator-system
   spec: {}
   ```

   ```sh
   oc apply -f operatorgroup.yaml
   ```

   An OperatorGroup with an empty `spec` selects all namespaces, which matches the CSV's **All namespaces** install mode.

   > **Important**
   > Do not skip this step. OLM only creates the operator Deployment for a directly applied CSV if a matching OperatorGroup exists in its namespace. Without the OperatorGroup, the CRDs and RBAC still apply, so no error is visible, but the webhook never runs and labeled pods are admitted without validation.

4. Extract the bundle manifests from the mirrored bundle image and apply them into the operator namespace:

   ```sh
   podman create --name mvo-bundle MIRROR_REGISTRY_FQDN:MIRROR_REGISTRY_PORT/MIRROR_REPOSITORY/model-validation-operator-bundle:v1.0.0
   podman cp mvo-bundle:/manifests ./mvo-bundle-manifests
   podman rm mvo-bundle
   oc apply -n model-validation-operator-system -f ./mvo-bundle-manifests
   ```

5. Verify that OLM adopted the CSV and that the operator is running:

   ```sh
   oc get csv model-validation-operator.v1.0.0 -n model-validation-operator-system -o jsonpath='{.status.phase}'
   oc get deployment model-validation-controller-manager -n model-validation-operator-system
   ```

   The CSV must report `Succeeded`. If it remains in a pending phase, the OperatorGroup from step 3 is missing or the namespace does not exist.

   Because the mirroring configuration from step 2 redirects the image references, the operator, webhook, and validation agent are pulled from the mirror registry.

## Procedure — install the operator offline

1. Disable the default remote OperatorHub catalog sources, which are unreachable in a disconnected environment:

   ```sh
   oc patch OperatorHub cluster --type json \
     -p '[{"op": "add", "path": "/spec/disableAllDefaultSources", "value": true}]'
   ```

2. Apply the generated `ImageContentSourcePolicy` manifest, or the converted IDMS manifest from the note in the mirroring procedure, so that the cluster nodes pull from the mirror registry:

   ```sh
   oc apply -f manifests-MVO_CATALOG_REPOSITORY-<random_number>/imageContentSourcePolicy.yaml
   ```

3. Apply the generated `CatalogSource` manifest:

   ```sh
   oc apply -f manifests-MVO_CATALOG_REPOSITORY-<random_number>/catalogSource.yaml
   ```

4. Verify that the catalog source is ready and that the operator package is available:

   ```sh
   oc get catalogsource -n openshift-marketplace
   oc get packagemanifest model-validation-operator -n openshift-marketplace
   ```

   The CatalogSource must report `READY True` (its catalog pod `1/1` in `openshift-marketplace`) before the package manifest appears.

   > **Note**
   > If your mirror registry requires authentication, the catalog source pod pulls the catalog image with the global pull secret. If the pod reports an image pull error, add the mirror registry credentials to the global pull secret as described in [Updating the global pull secret](https://docs.redhat.com/en/documentation/openshift_container_platform/4.16/html-single/images/index) in the OpenShift Container Platform documentation.

5. Install the operator from the OpenShift web console:

   1. Log in to the OpenShift web console with a user that has the `cluster-admin` role.
   2. From the **Administrator** perspective, expand the **Operators** navigation menu, and click **OperatorHub**.
   3. In the search field, type **Model Validation Operator**, and click the tile that is displayed.
   4. Click the **Install** button to show the operator details.
   5. Accept the default values on the *Install Operator* page, and click **Install**. The operator only supports the **All namespaces** install mode and the `stable` channel.
   6. Wait for the installation to finish, and click **View Operator**.

   The equivalent `oc` workflow is a `Subscription` object. The `source` value must match the `metadata.name` of the `CatalogSource` from the manifests directory:

   ```yaml
   apiVersion: operators.coreos.com/v1alpha1
   kind: Subscription
   metadata:
     name: model-validation-operator
     namespace: openshift-operators
   spec:
     channel: stable
     installPlanApproval: Automatic
     name: model-validation-operator
     source: CATALOG_SOURCE_NAME
     sourceNamespace: openshift-marketplace
   ```

   ```sh
   oc apply -f subscription.yaml
   ```

6. Verify that the operator installed successfully:

   ```sh
   oc get csv model-validation-operator.v1.0.0 -n openshift-operators -o jsonpath='{.status.phase}'
   ```

   The command must report `Succeeded`.

7. Continue with creating the `ModelValidation` custom resource (CR) and labeling your workload pods for validation, as described in [Install and configure the Model Validation Operator](https://docs.redhat.com/en/documentation/red_hat_trusted_artifact_signer/1.5/secure-installing_and_configuring_the_model_validation_operator) in the Red Hat Trusted Artifact Signer (RHTAS) documentation. Configure the webhook by adding the `validation.ml.sigstore.dev/ml` label to each workload pod, with the value set to the name of the `ModelValidation` CR surrounded by double quotes.

## Configuring private Sigstore via ClientTrustConfig

The `spec.config.clientTrustConfig.trustConfigPath` field of the `ModelValidation` CR points to a trust configuration file inside the workload pod. The validation agent, which verifies with sigstore-go `v1.2.1`, loads the file and uses it instead of fetching Sigstore's public trust root from the internet.

> **Important**
> Without `clientTrustConfig`, the validation agent downloads Sigstore's public The Update Framework (TUF) trust root from `tuf-repo-cdn.sigstore.dev`, which is unreachable from a disconnected cluster. When you use `sigstoreConfig` to verify models in a disconnected environment, always set `clientTrustConfig` to a trust configuration that describes your private Fulcio, Rekor, and timestamp authorities.

### About the client trust configuration file

The file conforms to the `ClientTrustConfig` message of the sigstore protobuf specifications. It is a JSON wrapper with the following top-level fields:

* `mediaType`: must be `application/vnd.dev.sigstore.clienttrustconfig.v0.1+json`.
* `trustedRoot`: the root of trust, which must be present. Its `mediaType` must be `application/vnd.dev.sigstore.trustedroot+json;version=0.1`, and it contains the certificate authorities (`certificateAuthorities`), certificate transparency logs (`ctlogs`), Rekor transparency logs (`tlogs`), and timestamp authorities (`timestampAuthorities`).
* `signingConfig`: service URLs for signing clients. The validation agent only reads `trustedRoot` for verification, but if you include `signingConfig`, its entries must use the `Service` message schema with `url`, `majorApiVersion`, `validFor`, and `operator` fields.

The agent also accepts a bare trusted root file without the wrapper. If you run RHTAS, you can use the signed `trusted_root.json` target file that your TUF server distributes as the trusted root, or fetch it from the TUF server pod as described in [Build a client trust configuration for Model Validation](https://docs.redhat.com/en/documentation/red_hat_trusted_artifact_signer/1.5/secure-building_a_client_trust_configuration_for_model_validation) in the RHTAS documentation.

### Creating the client trust configuration

1. Create the trust configuration file on your workstation. The following example describes a private Sigstore instance with one Fulcio certificate authority, one Rekor transparency log, and one timestamp authority:

   ```json
   {
     "mediaType": "application/vnd.dev.sigstore.clienttrustconfig.v0.1+json",
     "trustedRoot": {
       "mediaType": "application/vnd.dev.sigstore.trustedroot+json;version=0.1",
       "certificateAuthorities": [
         {
           "uri": "https://fulcio.FULCIO_HOSTNAME",
           "certChain": {
             "certificates": [
               { "rawBytes": "BASE64_ENCODED_DER_CERTIFICATE" }
             ]
           },
           "validFor": { "start": "VALIDITY_START_TIMESTAMP" }
         }
       ],
       "ctlogs": [
         {
           "baseUrl": "https://CTLOG_HOSTNAME",
           "hashAlgorithm": "SHA2_256",
           "logId": { "keyId": "BASE64_ENCODED_CTLOG_KEY_ID" },
           "publicKey": {
             "rawBytes": "BASE64_ENCODED_DER_PUBLIC_KEY",
             "keyDetails": "PKIX_ECDSA_P256_SHA_256",
             "validFor": { "start": "VALIDITY_START_TIMESTAMP" }
           }
         }
       ],
       "tlogs": [
         {
           "baseUrl": "https://rekor.REKOR_HOSTNAME",
           "hashAlgorithm": "SHA2_256",
           "logId": { "keyId": "BASE64_ENCODED_REKOR_KEY_ID" },
           "publicKey": {
             "rawBytes": "BASE64_ENCODED_DER_PUBLIC_KEY",
             "keyDetails": "PKIX_ECDSA_P256_SHA_256",
             "validFor": { "start": "VALIDITY_START_TIMESTAMP" }
           }
         }
       ],
       "timestampAuthorities": [
         {
           "uri": "https://tsa.TSA_HOSTNAME",
           "certChain": {
             "certificates": [
               { "rawBytes": "BASE64_ENCODED_DER_CERTIFICATE" }
             ]
           },
           "validFor": { "start": "VALIDITY_START_TIMESTAMP" }
         }
       ]
     },
     "signingConfig": {
       "mediaType": "application/vnd.dev.sigstore.signingconfig.v0.2+json",
       "caUrls": [
         {
           "url": "https://fulcio.FULCIO_HOSTNAME",
           "majorApiVersion": 1,
           "validFor": { "start": "VALIDITY_START_TIMESTAMP" },
           "operator": "OPERATOR_NAME"
         }
       ],
       "oidcUrls": [
         {
           "url": "OIDC_ISSUER_URL",
           "majorApiVersion": 1,
           "validFor": { "start": "VALIDITY_START_TIMESTAMP" },
           "operator": "OPERATOR_NAME"
         }
       ],
       "rekorTlogUrls": [
         {
           "url": "https://rekor.REKOR_HOSTNAME",
           "majorApiVersion": 1,
           "validFor": { "start": "VALIDITY_START_TIMESTAMP" },
           "operator": "OPERATOR_NAME"
         }
       ],
       "tsaUrls": [
         {
           "url": "https://tsa.TSA_HOSTNAME",
           "majorApiVersion": 1,
           "validFor": { "start": "VALIDITY_START_TIMESTAMP" },
           "operator": "OPERATOR_NAME"
         }
       ]
     }
   }
   ```

   Replace the placeholders as follows:

   * `FULCIO_HOSTNAME`, `REKOR_HOSTNAME`, `TSA_HOSTNAME`, and `CTLOG_HOSTNAME` with the hostnames of your private Sigstore services as they resolve inside the cluster network.
   * `BASE64_ENCODED_DER_CERTIFICATE` with the base64-encoded DER bytes of each certificate chain, ordered from intermediate to root.
   * `BASE64_ENCODED_DER_PUBLIC_KEY` with the base64-encoded DER bytes of each transparency log public key.
   * `BASE64_ENCODED_REKOR_KEY_ID` and `BASE64_ENCODED_CTLOG_KEY_ID` with the base64-encoded key IDs of the transparency logs.
   * `VALIDITY_START_TIMESTAMP` with an RFC 3339 timestamp, for example `2026-01-01T00:00:00Z`.
   * `OIDC_ISSUER_URL` with your OIDC provider's issuer URL, and `OPERATOR_NAME` with your organization name.

   > **Note**
   > The `keyDetails` value must match the key type of your transparency log public key, for example `PKIX_RSA_PKCS1V15_4096_SHA256` for RSA keys. The hash algorithm must be `SHA2_256`.

   > **Note**
   > The validation agent only reads the `trustedRoot` section, so you can omit the `signingConfig` section entirely. If you keep it, its entries must use the `Service` schema shown above; a `signingConfig` with flat fields such as `caUrl` does not conform to the schema and makes the file fail to load.

2. Transfer the file to the disconnected environment, for example on removable media, and create a `ConfigMap` from it in the namespace where validation happens:

   ```sh
   oc create configmap TRUST_CONFIG_CONFIGMAP_NAME \
     --from-file=trust-config.json=/PATH/TO/TRUST_CONFIG_FILE \
     -n NAMESPACE
   ```

### Making the trust configuration available to the pod

The `trustConfigPath` value is a path inside the workload pod. The webhook copies the matching volume mounts from the workload pod's regular containers into the injected validation container, read-only. The workload pod must therefore mount the trust configuration file itself, at a path whose parent directory is the mount path.

The following example pod mounts the model and signature from a persistent volume claim (PVC) and the trust configuration from the `ConfigMap`:

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: WORKLOAD_POD_NAME
  namespace: NAMESPACE
  labels:
    validation.ml.sigstore.dev/ml: "MODEL_VALIDATION_NAME"
spec:
  containers:
  - name: app
    image: MIRROR_REGISTRY_FQDN:MIRROR_REGISTRY_PORT/WORKLOAD_IMAGE:TAG
    volumeMounts:
    - name: model-storage
      mountPath: /data
    - name: trust-config
      mountPath: /trust
  volumes:
  - name: model-storage
    persistentVolumeClaim:
      claimName: PVC_NAME
  - name: trust-config
    configMap:
      name: TRUST_CONFIG_CONFIGMAP_NAME
```

The ConfigMap key `trust-config.json` becomes the file `/trust/trust-config.json` inside the pod, so the `ModelValidation` CR references `/trust/trust-config.json`.

### Creating the ModelValidation custom resource

Create a `ModelValidation` CR that combines the `sigstoreConfig` validation method with the `clientTrustConfig`:

```yaml
apiVersion: ml.sigstore.dev/v1alpha1
kind: ModelValidation
metadata:
  name: MODEL_VALIDATION_NAME
  namespace: NAMESPACE
spec:
  config:
    sigstoreConfig:
      certificateIdentity: "IDENTITY"
      certificateOidcIssuer: "OIDC_ISSUER_URL"
    clientTrustConfig:
      trustConfigPath: /trust/trust-config.json
  model:
    path: /data/MODEL_FILE
    signaturePath: /data/MODEL_SIGNATURE_FILE
```

Replace `IDENTITY` with the signer's identity, for example `email:jane.doe@example.com`, and `OIDC_ISSUER_URL` with your OIDC provider's issuer URL. The `ValidationConfig` admits exactly one of `sigstoreConfig`, `pkiConfig`, or `publicKeyConfig`, with an optional `clientTrustConfig` alongside.

Verify that the validation succeeds when the labeled pod is created:

```sh
oc get pod WORKLOAD_POD_NAME -n NAMESPACE
oc logs WORKLOAD_POD_NAME -c model-validation -n NAMESPACE
```

The validation container must report a successful verification message and the pod must proceed to `Running`.

## Troubleshooting

**The validation agent reports `ImagePullBackOff`**

The mirrored catalog did not include the validation agent image, or the mirroring configuration is not applied. Check that the agent image appears in the `mapping.txt` file of the manifests directory, verify that the `ImageContentSourcePolicy`, `ImageDigestMirrorSet`, or `ImageTagMirrorSet` object is applied with `oc get imagecontentsourcepolicy,imageDigestMirrorSet,imageTagMirrorSet`, and check the events of the affected pod with `oc describe pod WORKLOAD_POD_NAME -n NAMESPACE`. The agent image reference in the injected `model-validation` container must resolve to `MIRROR_REGISTRY_FQDN:MIRROR_REGISTRY_PORT`.

**The catalog source pod cannot pull the catalog image**

If the catalog source pod in `openshift-marketplace` reports an image pull error, the mirror registry requires authentication. Add the mirror registry credentials to the global pull secret. When repository mirroring is configured with an `ImageContentSourcePolicy` or `ImageDigestMirrorSet` object, only global pull secrets can be used for the mirrored registry; you cannot add a pull secret to a project.

**The validation agent cannot reach the private Sigstore endpoints**

Check the logs of the injected container with `oc logs WORKLOAD_POD_NAME -c model-validation -n NAMESPACE`. Connection errors to Fulcio, Rekor, or the timestamp authority indicate that the endpoints are not reachable from the cluster network. Verify that DNS resolves the hostnames in the trust configuration inside the cluster, and that egress proxy configuration or `NetworkPolicy` objects allow the workload pods to reach the private Sigstore services. An error indicating a failed TUF or trust root fetch means that `clientTrustConfig` is not set, so the agent attempted to download Sigstore's public trust root from the internet.

**The validation agent cannot find the trust configuration file**

The `trustConfigPath` file must exist inside the workload pod. The webhook only propagates volume mounts from the workload pod's regular containers, not from its init containers, and only mounts whose mount path is a parent directory of `trustConfigPath`; mounts at `/` are excluded. Verify that a container in the workload pod mounts the `ConfigMap` or PVC that contains the file at the referenced path, and that the ConfigMap key matches the file name.

## Additional resources

* [Red Hat Trusted Artifact Signer 1.5 documentation](https://docs.redhat.com/en/documentation/red_hat_trusted_artifact_signer/1.5)
* [Install and configure the Model Validation Operator](https://docs.redhat.com/en/documentation/red_hat_trusted_artifact_signer/1.5/secure-installing_and_configuring_the_model_validation_operator)
* [Build a client trust configuration for Model Validation](https://docs.redhat.com/en/documentation/red_hat_trusted_artifact_signer/1.5/secure-building_a_client_trust_configuration_for_model_validation)
* [Verify signed artifacts in an offline environment](https://docs.redhat.com/en/documentation/red_hat_trusted_artifact_signer/1.5/secure-verifying_signed_artifacts_in_an_offline_environment)
* [Installing Trusted Artifact Signer by using the Operator Lifecycle Manager](https://docs.redhat.com/en/documentation/red_hat_trusted_artifact_signer/1.5/install-installing_trusted_artifact_signer_by_using_the_operator_lifecycle_manager)
* [Mirroring images for a disconnected installation](https://docs.redhat.com/en/documentation/openshift_container_platform/4.16/html/disconnected_installation_mirroring/index) and [Using Operator Lifecycle Manager on restricted networks](https://docs.redhat.com/en/documentation/openshift_container_platform/4.16/html/operators/index) in the OpenShift Container Platform documentation
* [OLM upgrade and catalog strategy](olm-upgrades.md)
