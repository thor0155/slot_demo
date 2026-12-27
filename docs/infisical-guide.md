# Infisical guide: where the cluster's secrets come from

English | [繁體中文](infisical-guide.zh-TW.md)

This guide explains what Infisical and External Secrets Operator (ESO) are, how slot-demo uses them to put its secrets in the Kubernetes cluster, and the flow behind each task. The design in brief is in [08's Secrets](08-infrastructure.md#secrets); this guide covers the concepts, the flows and the steps.

Only the **Kubernetes cluster's** secrets come from Infisical. docker compose and `go run` are unchanged: they still use `.secrets/` and `.env` on the developer's machine.

## Contents

- [What Infisical is](#what-infisical-is)
- [What External Secrets Operator is](#what-external-secrets-operator-is)
- [Why this pair](#why-this-pair)
- [The project's design](#the-projects-design)
- [Flow: first setup](#flow-first-setup)
- [Flow: k8s:apply](#flow-k8sapply)
- [Flow: putting the values in (secrets:upload)](#flow-putting-the-values-in-secretsupload)
- [Flow: new passwords (secrets:renew)](#flow-new-passwords-secretsrenew)
- [Flow: changing a value in Infisical](#flow-changing-a-value-in-infisical)
- [Everyday tasks](#everyday-tasks)
- [Troubleshooting](#troubleshooting)

## What Infisical is

[Infisical](https://infisical.com) is an open-source secret manager: passwords, keys and tokens in one place, stored encrypted, with every value's versions and who changed it. Its core is MIT licensed and can be self-hosted; **Infisical Cloud** is the hosted service (US `app.infisical.com`, Europe `eu.infisical.com`), and its free plan is enough for this project. The project uses Infisical Cloud, so there is no secret service of our own to run.

The concepts it uses:

| Concept | What it is | In this project |
|---|---|---|
| Organization | The account's organization; members and machine identities belong to it | yours |
| Project | A set of secrets. Its type is chosen when it is created: **Secret Management** (secrets) or KMS (encryption keys) | one Secret Management project; `INFISICAL_PROJECT_SLUG` (for ESO) and `INFISICAL_PROJECT_ID` (for the Go SDK) in `.env` |
| Environment | An environment of the project, `dev`, `staging` and `prod` by default; a secret has its own value in each | `INFISICAL_ENVIRONMENT`, default `dev` |
| Path (folder) | A folder in an environment | all at the root, `/` |
| Secret | A name and a value; each change keeps a version | 30, named like `AUTH_JWT_KEY` and `MYSQL_ROOT_PASSWORD` |
| Machine identity | An identity for a program rather than a person | two, see below |
| Universal Auth | How a machine identity signs in: a client ID and client secret for a short-lived access token | both identities |
| Roles | Two levels, the organization's and the project's. A machine identity can have the organization role **No Access**: the project role decides, **Viewer** reads only, **Member** reads and writes | Viewer for ESO, Member for the tasks |

## What External Secrets Operator is

[External Secrets Operator](https://external-secrets.io) (ESO) is a Kubernetes operator: it reads an external secret service (Infisical, Vault, AWS Secrets Manager and others) and makes ordinary Kubernetes Secrets. Pods mount them or read them with `secretKeyRef` as always, and never know about Infisical.

ESO adds two resources (CRDs):

- **SecretStore**: where to read and how to sign in. The project's `infisical` names Infisical's URL, the project's slug, the environment and the path, and the Secret holding the client ID and secret it signs in with (`infisical-auth`).
- **ExternalSecret**: the Secret to make, and the external value of each of its keys. For example, `mysql-secret`'s key `MYSQL_ROOT_PASSWORD` is Infisical's `MYSQL_ROOT_PASSWORD`.

ESO is installed from the Helm chart `external-secrets` 3.0.0 in the namespace `external-secrets`, API version `external-secrets.io/v1`.

## Why this pair

| Approach | Where the secrets are | Why not, or why |
|---|---|---|
| kustomize `secretGenerator` (before) | `.secrets/` on the developer's machine | the cluster's secrets live on one machine, copied by hand to another or to another person; `kubectl apply` also leaves them in plain text in an annotation |
| Sealed Secrets | encrypted, in git | the secrets are still ours to keep and rotate, with no web UI or version history |
| HashiCorp Vault | a Vault of our own | the most complete, but ours to run, unseal and maintain; and its license is no longer open source |
| **Infisical Cloud + ESO** | hosted by Infisical | open source, a free plan that is enough, nothing to run; a web UI, version history and access control; ESO is Kubernetes's usual way to read external secrets, so another secret service later means another SecretStore |

## The project's design

```mermaid
flowchart LR
    subgraph dev["Your machine"]
        ENV[".env<br/>project, environment,<br/>two client IDs and secrets"]
        TASK["task k8s:secrets:upload<br/>task k8s:secrets:renew<br/>(cmd/k8ssecrets)"]
    end
    subgraph cloud["Infisical Cloud"]
        PRJ["project · environment dev · path /<br/>30 secrets"]
    end
    subgraph k8s["Kubernetes cluster"]
        subgraph eso["namespace external-secrets"]
            CTRL["External Secrets Operator"]
        end
        subgraph ns["namespace slot-demo"]
            AUTH["Secret infisical-auth<br/>(the Viewer's credentials)"]
            SS["SecretStore infisical"]
            ES["6 ExternalSecrets"]
            SEC["Secrets<br/>app-secrets, nats-auth, nack-nkey,<br/>mysql-secret, redis-secret, admin-bootstrap"]
            POD["MySQL, Redis, NATS,<br/>the services, migration"]
        end
    end
    ENV --> TASK
    TASK -- "Member: read and write" --> PRJ
    ENV -- "k8s:infisical:auth" --> AUTH
    SS -. "signs in with" .-> AUTH
    CTRL -- "Viewer: read only" --> PRJ
    CTRL -- "by the SecretStore and ExternalSecrets" --> SEC
    SS --- CTRL
    ES --- CTRL
    SEC --> POD
```

### Two machine identities

| Identity | Project role | Used by | Credentials |
|---|---|---|---|
| ESO's | Viewer (read only; a write is refused with 403) | ESO in the cluster | `INFISICAL_CLIENT_ID` and `INFISICAL_CLIENT_SECRET` in `.env`; `k8s:apply` stores them in the cluster as the Secret `infisical-auth` |
| the tasks' | Member (may write) | `k8s:secrets:upload` and `k8s:secrets:renew`, on your machine only | `INFISICAL_ADMIN_CLIENT_ID` and `INFISICAL_ADMIN_CLIENT_SECRET` in `.env`, never in the cluster |

There are two because the cluster only reads: should `infisical-auth` leak from the cluster, Infisical's values still cannot be changed with it. `infisical-auth` is the one secret not in Infisical, since it is what reads Infisical.

### The Secrets from Infisical

The ExternalSecrets are in `deploy/bootstrap/overlays/local/secrets/external-secrets.yaml`, which is also where `cmd/k8ssecrets` learns which value goes where. Infisical's names are all at the root, in capitals:

| Secret | Holds | Infisical's names (e.g.) | Changed while the cluster runs |
|---|---|---|---|
| `app-secrets` | 13 files, the JWT key pairs, TOTP keys, the internal token and others, mounted at `/secrets` | `AUTH_JWT_KEY`, `TOTP_KEY` | no: some of the keys encrypt data in MySQL |
| `nats-auth` | the NATS users' passwords and NACK's public key | `NATS_GAME_PASSWORD`, `NATS_NACK_PUBLIC_KEY` | no: NATS reads them when it is installed only |
| `nack-nkey` | NACK's NKEY seed | `NATS_NACK_NKEY` | no |
| `mysql-secret` | the root password and each service's | `MYSQL_ROOT_PASSWORD`, `AUTH_DB_PASSWORD` | yes (`secrets:renew`) |
| `redis-secret` | each service's Redis password | `AUTH_REDIS_PASSWORD` | yes |
| `admin-bootstrap` | the first super admin's password | `ADMIN_BOOTSTRAP_PASSWORD` | yes |

Each ExternalSecret has:

- `refreshPolicy: OnChange`: it syncs when the ExternalSecret changes, without polling. A value changed in Infisical reaches the cluster at the next `k8s:apply` (or `secrets:renew`), so the tasks decide when it applies and in which order the pods restart.
- `creationPolicy: Owner`: the Secret belongs to the ExternalSecret; ESO also adopts a Secret of the same name with no owner (made by a release before Infisical).
- `deletionPolicy: Retain`: should a value go from Infisical, the cluster's Secret stays, so no service suddenly loses a password.

### Pods restart with new values

Kubernetes does not restart a pod because a Secret changed. Each workload carries the annotation `slot-demo/secrets`, a checksum of the Secrets it reads (`resources/scripts/k8s-secrets.sh stamp`): a changed Secret changes the checksum, so the pod template, and Kubernetes rolls the pods. With the values unchanged the checksum is too, so a repeated `k8s:apply` restarts no pod.

## Flow: first setup

```mermaid
flowchart TD
    A["Sign up to Infisical Cloud, create an organization"] --> B["Create a project<br/>of the type Secret Management"]
    B --> C["From Project Settings:<br/>the project's slug and ID"]
    C --> D["Organization → Access Control → Identities:<br/>two machine identities,<br/>organization role No Access"]
    D --> E["For each, a client secret<br/>under Universal Auth"]
    E --> F["Add them to the project (Access Control → Machine Identities):<br/>ESO's as Viewer<br/>the tasks' as Member"]
    F --> G["Fill in .env: the 8 INFISICAL_* values<br/>(see .env.example)"]
    G --> H{"Does the cluster have Secrets already?<br/>(a release before Infisical)"}
    H -- "yes" --> I["task k8s:secrets:upload<br/>puts the cluster's values in Infisical"]
    H -- "no, a new cluster" --> J["task k8s:secrets:upload FRESH=true<br/>new values for all"]
    I --> K["task k8s:apply"]
    J --> K
```

`INFISICAL_API_URL` defaults to `https://app.infisical.com` and `INFISICAL_ENVIRONMENT` to `dev`: set them for Europe or another environment.

## Flow: k8s:apply

The bootstrap stage of `k8s:apply` makes the Secrets; the data and apps stages have MySQL, Redis and the services use them:

```mermaid
sequenceDiagram
    autonumber
    participant T as task k8s:apply
    participant H as Helm
    participant K as Kubernetes API
    participant E as ESO
    participant I as Infisical Cloud
    T->>T: checks .env: INFISICAL_PROJECT_SLUG, ESO's client ID and secret
    T->>H: installs or upgrades the external-secrets chart
    T->>K: k8s-secrets.sh auth: the Secret infisical-auth (on stdin, never on a command line)
    T->>K: k8s-secrets.sh tidy: removes the plain text from older Secrets' annotations
    T->>K: applies the bootstrap overlay (SecretStore, 6 ExternalSecrets)
    T->>K: k8s-secrets.sh sync: the annotation force-sync
    E->>I: signs in with Universal Auth (Viewer)
    E->>I: reads the 30 secrets
    E->>K: creates or updates the 6 Secrets
    T->>K: waits for each ExternalSecret to be Ready=True with a new refreshTime (a minute at most)
    Note over T,K: data stage
    T->>K: k8s-secrets.sh mysql: with MySQL running, ALTER USER to the Secret's passwords
    T->>K: checksums stamped, MySQL and Redis restart if they changed
    T->>K: k8s-secrets.sh mysql-check: signs in as each user once
    Note over T,K: apps stage
    T->>K: the services' checksums stamped, restarted if they changed
```

`sync` reads every ExternalSecret's `refreshTime`, waits a second, then asks for the sync: `refreshTime` has second precision, and this puts the new sync in a later second, so a synced ExternalSecret is told from one not synced yet.

Why `mysql-check`: MySQL's probes pass with a wrong password (`mysqladmin ping` exits 0 when refused), so signing in as each user is what shows that the Secret's passwords work.

## Flow: putting the values in (secrets:upload)

`cmd/k8ssecrets upload` signs in as the tasks' identity (Member) and reads from `external-secrets.yaml` the Infisical name of each Secret key:

```mermaid
flowchart TD
    S["task k8s:secrets:upload"] --> M["reads external-secrets.yaml:<br/>Secret key ↔ Infisical name"]
    M --> L["signs in to Infisical as Member,<br/>lists its secrets"]
    L --> F{"FRESH=true?"}
    F -- "no" --> C["kubectl reads the cluster's Secrets"]
    C --> D{"Infisical has one of the names<br/>with another value?"}
    D -- "yes" --> X["stops, changes nothing"]
    D -- "no" --> U["creates those Infisical lacks;<br/>admin-bootstrap new if the cluster lacks it"]
    F -- "yes" --> G{"Infisical has values,<br/>the cluster has app-secrets,<br/>or the PVC data-mysql-0 exists?"}
    G -- "yes" --> X
    G -- "no" --> N["new values for all<br/>(pkg/keygen and random passwords)"]
    N --> U
    U --> P["prints names and counts, never a value"]
```

It is safe to repeat: values Infisical has stay, and a second run reports "0 new".

## Flow: new passwords (secrets:renew)

`task k8s:secrets:renew NAMES="mysql-secret redis-secret admin-bootstrap"` (any of them):

```mermaid
flowchart TD
    R["task k8s:secrets:renew NAMES=..."] --> C1["renew-check: the ExternalSecrets exist;<br/>with mysql-secret, mysql-0 must be running"]
    C1 --> G["k8ssecrets renew:<br/>new random passwords in Infisical"]
    G --> S["sync NAMES: ESO syncs, the Secrets take the new values"]
    S --> M["mysql: signs in with the root password MySQL's pod started with,<br/>ALTER USER for each user (root too)"]
    M --> T1["MySQL and Redis stamped with new checksums → restart"]
    T1 --> MC["mysql-check: each user signs in with its new password"]
    MC --> T2["the services stamped with new checksums → restart"]
```

MySQL must be running first because it creates its users only when its data directory is empty: a password changes later with `ALTER USER` only, which needs a root that can sign in. A MySQL restarted with a root password it does not have no longer knows the old one.

A new `redis-secret` signs everyone out, since Redis keeps the sessions. A new `admin-bootstrap` matters only while there is no admin yet.

## Flow: changing a value in Infisical

`mysql-secret`, `redis-secret` and `admin-bootstrap` may also be changed in Infisical's web UI, followed by `task k8s:apply`: it takes the same steps as `secrets:renew` (sync, ALTER USER, restarts in order).

- **Apply it while MySQL runs.** A `mysql-secret` changed after `k8s:delete` (which keeps MySQL's data) never reaches the users, and `mysql-check` stops and says so; the old value is in Infisical's version history of the secret, to put back.
- **Leave `app-secrets`, `nats-auth` and `nack-nkey` alone.** These encrypt data or are read at install only: a change leaves existing data undecryptable.
- **Another cluster** with data of its own needs another environment (`INFISICAL_ENVIRONMENT=staging` and so on), not a shared `app-secrets`.

## Everyday tasks

| To | Run |
|---|---|
| Deploy (secrets synced) | `task k8s:apply` |
| Store ESO's credentials in the cluster again (after a new client secret) | `task k8s:infisical:auth` |
| Put the values in Infisical | `task k8s:secrets:upload` (`FRESH=true` for a new cluster) |
| New passwords | `task k8s:secrets:renew NAMES="mysql-secret redis-secret admin-bootstrap"` |
| The first super admin's sign-in | `task k8s:admin` |
| End-to-end tests against the cluster | `task k8s:secrets:export`, then `SECRETS_DIR=$PWD/.task/k8s-secrets task game:e2e` (an absolute path: the tests run in their own directory); delete `.task/k8s-secrets` afterwards |
| The sync's state | `kubectl get externalsecret -n slot-demo` (STATUS `SecretSynced`) |
| Remove everything from the cluster | `task k8s:delete:all` (ESO and its CRDs too). Infisical keeps the values, and the next `k8s:apply`'s new cluster takes them; for all new ones, empty the environment (or use another), then `task k8s:secrets:upload FRESH=true` |

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `k8s:apply` stops at bootstrap: `INFISICAL_PROJECT_SLUG is not set`, or a client ID missing | `.env` is not filled in; see `.env.example` |
| `sync` stops after a minute: `External Secrets Operator has not made <name> from Infisical in a minute`, with ESO's message the line before | Infisical lacks the values: `task k8s:secrets:upload` first. Or the SecretStore is not ready (`kubectl get secretstore -n slot-demo infisical`): check the `INFISICAL_*` values of `.env`; for a wrong or expired client secret of ESO's, create a new one in Infisical, update `.env`, then `task k8s:infisical:auth` |
| `secrets:upload` gets 403 | `INFISICAL_ADMIN_*` in `.env` is the Viewer identity, or its project role is not Member |
| `secrets:upload` says a value differs from the cluster's | Infisical has the name with another value: decide which is right, change or delete it in Infisical, then run it again |
| `mysql-check` says a user is refused | `mysql-secret` changed while MySQL was not running: follow the steps it prints, putting the old value back from Infisical's version history |
| An ExternalSecret shows `SecretSyncedError` | `kubectl describe externalsecret -n slot-demo <name>` for ESO's message, usually a name Infisical lacks or wrong credentials |
