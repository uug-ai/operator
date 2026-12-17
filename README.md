# Operator

**A Kubernetes operator to install and manage Agent, Factory, Vault and Hub.**

The first part is built: Hub **sites** and **groups** as Kubernetes resources.
An admin writes a manifest (for example in gitops), and the operator makes sure
the site or group exists in Hub through the hub-api REST API, keeps it as the
manifest says, and deletes it when the manifest is removed.

## How it works

```
gitops ──Argo CD──▶ Site / Group resource ──operator──▶ hub-api ──▶ Hub
                         │                                  ▲
                         └── hubRef ─▶ Secret (url, token) ──┘
```

- Each `Site` or `Group` names a Secret in its namespace with the hub-api
  `url` and an access `token`. The token decides the organisation and project
  the object is created in, so one operator serves any number of accounts.
- The operator lists the project's sites (or groups) and finds its object by
  the id in the resource's status, or else by name. A Hub object that already
  has the manifest's name is taken over, not duplicated.
- It creates the object when it is missing, and updates the fields it owns
  (name, description, initials, color, address) when they differ. Devices,
  floor plans and the links between sites and groups stay as they are in Hub.
- Every 10 minutes (`--resync-period`) it compares again, so a change made
  in the Hub UI to an owned field is put back, and an object deleted in Hub is
  created again.
- Deleting the resource deletes the Hub object (a finalizer holds the
  resource until it is gone). With `deletionPolicy: Retain` the Hub object
  stays.
- One Hub object has one resource: a second resource that points at a Hub
  object another resource already manages is refused (`AlreadyManaged`),
  and deleting it leaves the object alone.
- The `Ready` condition says how it went: `Provisioned`, or
  `CredentialsUnavailable`, `HubRefused`, `HubUnavailable`, `NameTaken`,
  `AlreadyManaged`.

## Resources

```yaml
apiVersion: hub.uug.ai/v1alpha1
kind: Site            # or Group: the same fields
metadata:
  name: gent
  namespace: hub-objects
spec:
  hubRef:
    secretName: hub   # keys "url" and "token"
  name: Gent          # the name in Hub, unique within the project
  description: Head office
  initials: GE
  color: "#1f6feb"
  address:
    formattedAddress: Bijlokehof 11, 9000 Gent, Belgium
    city: Gent
    countryShort: BE
    latitude: "51.0479"
    longitude: "3.7176"
  deletionPolicy: Delete   # or Retain
```

```console
$ kubectl get sites,groups -n hub-objects
NAME                       HUB NAME   HUB ID                     READY   AGE
site.hub.uug.ai/gent       Gent       6b05a7ece451f0ebf7b2a781   True    2m
```

More in [config/samples](config/samples).

`hubRef.secretName` cannot be changed after creation: the object belongs to
the Hub and project its Secret points to. Rotate the token inside the Secret.
The `url` must use `https`; plain `http` is accepted only for a
cluster-internal service (`*.svc`) or localhost.

### The access token

Create it in Hub under **Profile → Access tokens** as an owner of the account,
with the scopes `sites.read`, `sites.create`, `sites.update`, `sites.delete`
(and the `groups.*` ones for groups), and a long expiry. Put it in the Secret
with Sealed Secrets, External Secrets or `kubectl create secret`, never in git
as plain text:

```sh
kubectl -n hub-objects create secret generic hub \
  --from-literal=url=https://api.cloud.kerberos.io \
  --from-literal=token="$HUB_ACCESS_TOKEN"
```

The operator may not read Secrets by default. Let it read this one with a
Role and RoleBinding in the same namespace
([config/samples/hub-credentials-access.yaml](config/samples/hub-credentials-access.yaml)):
`get`, limited to the Secret's name. Without it the resource reports
`CredentialsUnavailable` and says what to add.

## Install

```sh
kubectl apply -k https://github.com/uug-ai/operator/config/default?ref=v0.1.0
```

This installs the CRDs, the operator in `operator-system`, and a ClusterRole
that can read and update sites and groups. It has no access to Secrets: each
namespace with Hub objects grants `get` on its one credential Secret (see
above). The operator reads that Secret when it needs it and watches none.

## Develop

```sh
make generate manifests   # deepcopy, CRDs and RBAC from the Go markers
make test                 # unit tests and envtest controller tests
make run                  # against the cluster of your kubectl context
```

| Path | What |
| ---- | ---- |
| `api/v1alpha1` | The `Site` and `Group` types |
| `internal/controller` | The reconciler, shared by both kinds |
| `internal/hub` | The hub-api client; `hubtest` is an in-memory hub-api for tests |
| `config/` | CRDs, RBAC, the Deployment, samples (kustomize) |
| `image/` | The hardened image checks run by the release |

Releases: run the **Bump release** workflow. It publishes a signed, hardened
`ghcr.io/uug-ai/operator` image for amd64 and arm64.

## Known limits

- **Groups are replaced as a whole.** The hub-api has no partial update for
  groups, so the operator reads a group and sends it back with its own fields
  changed. A device added to the group in the Hub UI in the same instant can
  be lost.
- **Deleting a whole namespace.** Kubernetes may delete the credentials
  Secret before the operator has deleted the Hub objects, which then cannot
  be finalized. Delete the Site and Group resources first, or set
  `deletionPolicy: Retain` to release them without a Hub call.
- **A create whose status write fails.** If the operator creates a Hub
  object and fails to record its id, the next reconcile finds it by name. If
  the resource is deleted before that, the Hub object stays.

## Next

- Access tokens as resources, once the hub-api has a way for a machine to
  create them (today only an interactive sign-in can, hub-api#790).
- Installing Agent, Factory, Vault and Hub.

## License

To be decided.
