# Install Model Validation Operator with OLM

This walkthrough installs Model Validation Operator (MVO) on OpenShift 4.14 or
later using the published File-Based Catalog (FBC). It then creates a
`ModelValidation` resource and a labeled Pod to demonstrate webhook injection.

You need an OpenShift account allowed to create resources in
`openshift-marketplace`, create namespaces and OperatorGroups, and install
cluster-scoped resources through OLM.

The CatalogSource uses the published `v1.0.0` catalog image:
`ghcr.io/sigstore/model-validation-operator-catalog:v1.0.0`. Update the tag in
`catalogsource.yaml` when using a later published release.

## 1. Create the operator namespace

Run the following commands from this directory (`examples/olm`):

```sh
export OPERATOR_NAMESPACE=model-validation-operator-system
oc create namespace "$OPERATOR_NAMESPACE"
```

## 2. Add the catalog and verify it is ready

The CatalogSource is created in `openshift-marketplace` so OLM can use it for
Subscriptions in other namespaces.

```sh
oc apply -f catalogsource.yaml
oc get catalogsource model-validation-operator-catalog -n openshift-marketplace
oc get pods -n openshift-marketplace
```

Wait for the `model-validation-operator-catalog-*` pod to become `Running` and
`Ready` before continuing.

## 3. Create the OperatorGroup

```sh
oc apply -f operatorgroup.yaml
```

The OperatorGroup is in the operator installation namespace. Its empty `spec`
selects all namespaces. MVO's current CSV supports the `AllNamespaces`
install mode only, so setting `targetNamespaces` to a single namespace would
make the installation unsupported.

## 4. Create the Subscription

The supplied `subscription.yaml` uses the `stable` channel and automatic
approval. Apply it to install MVO:

```sh
oc apply -f subscription.yaml
```

To review each InstallPlan before OLM applies it, use this Subscription instead
of `subscription.yaml` (choose one approval strategy before installing):

```yaml
apiVersion: operators.coreos.com/v1alpha1
kind: Subscription
metadata:
  name: model-validation-operator
  namespace: model-validation-operator-system
spec:
  channel: stable
  installPlanApproval: Manual
  name: model-validation-operator
  source: model-validation-operator-catalog
  sourceNamespace: openshift-marketplace
```

Save that manifest as `subscription-manual.yaml` and apply it, then find the
pending InstallPlan and approve it after reviewing it:

```sh
oc apply -f subscription-manual.yaml
oc get installplans -n "$OPERATOR_NAMESPACE"
oc describe installplan <installplan-name> -n "$OPERATOR_NAMESPACE"
oc patch installplan <installplan-name> -n "$OPERATOR_NAMESPACE" \
  --type merge -p '{"spec":{"approved":true}}'
```

## 5. Verify the operator is running

Wait for the deployment rollout, then check the CSV and Pod:

```sh
oc rollout status deployment/model-validation-controller-manager \
  -n "$OPERATOR_NAMESPACE" --timeout=5m
oc get csv -n "$OPERATOR_NAMESPACE"
oc get pods -n "$OPERATOR_NAMESPACE"
```

The CSV should report `Succeeded`, and the controller-manager Pod should be
`Running` and `Ready`.

## 6. Create a ModelValidation resource and check webhook injection

The existing examples include a signed model download and a matching
`ModelValidation` resource with a labeled test Pod. Run them in a separate
workload namespace:

```sh
export APP_NAMESPACE=model-validation-demo
oc create namespace "$APP_NAMESPACE"
oc apply -n "$APP_NAMESPACE" -f ../prepare.yaml
oc wait --for=condition=complete job/download-extract-model \
  -n "$APP_NAMESPACE" --timeout=5m
oc apply -n "$APP_NAMESPACE" -f ../verify.yaml
```

`verify.yaml` creates the first `ModelValidation` resource and then a Pod whose
label selects it. Confirm the resource exists and that the webhook added the
`model-validation` init container to the Pod:

```sh
oc get modelvalidations.ml.sigstore.dev oss-na24-slasa-workshop -n "$APP_NAMESPACE"
oc get pod whatever-workload -n "$APP_NAMESPACE" \
  -o jsonpath='{.spec.initContainers[?(@.name=="model-validation")].name}{"\n"}'
```

The last command should print `model-validation`. The example Pod mounts the
model downloaded by `prepare.yaml`, allowing the injected container to perform
the configured signature validation.
