# Protobuf and gRPC code generation for Go

English | [繁體中文](protobuf-go-guide.zh-TW.md)

This guide explains how this repository turns `.proto` files into Go code. It covers the tools, what each configuration file does, and how to add or change an RPC step by step. Links to the official rules are given in each section and collected in [References](#references). The design decisions behind the internal APIs (unary calls, errors, the internal token, ports) are in [07-protocol.md](07-protocol.md#internal-grpc-apis).

## Contents

- [The pieces](#the-pieces)
- [Where things live](#where-things-live)
- [The configuration files](#the-configuration-files)
- [Tutorial: add an RPC](#tutorial-add-an-rpc)
- [Writing .proto files](#writing-proto-files)
- [The generated Go code](#the-generated-go-code)
- [Changing an API without breaking callers](#changing-an-api-without-breaking-callers)
- [What CI checks](#what-ci-checks)
- [Troubleshooting](#troubleshooting)
- [References](#references)

## The pieces

A `.proto` file is the contract: the messages and the services (RPCs). Tools read it and write code for each language. For Go, a call goes through these pieces:

```mermaid
flowchart LR
  proto[".proto files<br/>app/backend/proto"] --> buf["buf<br/>(compiler + format, lint, breaking)"]
  buf --> pgo["protoc-gen-go<br/>messages, enums"]
  buf --> pgrpc["protoc-gen-go-grpc<br/>clients, servers"]
  pgo --> pb["*.pb.go"]
  pgrpc --> grpcpb["*_grpc.pb.go"]
  pb & grpcpb --> dir["app/backend/pkg/pb<br/>(committed)"]
```

| Piece | What it does | Version here |
|---|---|---|
| [buf](https://buf.build/docs/cli/) | Compiles `.proto` files and runs the plugins. It replaces `protoc` and its long command lines, and adds formatting, lint rules and breaking-change checks. | v1.76.0 |
| [protoc-gen-go](https://pkg.go.dev/google.golang.org/protobuf/cmd/protoc-gen-go) | Plugin that writes the message and enum types (`*.pb.go`). Part of [protobuf-go](https://github.com/protocolbuffers/protobuf-go). | v1.36.12 |
| [protoc-gen-go-grpc](https://pkg.go.dev/google.golang.org/grpc/cmd/protoc-gen-go-grpc) | Plugin that writes the client and server code for each service (`*_grpc.pb.go`). Part of grpc-go. | v1.6.2 |
| [protovalidate](https://protovalidate.com/) | Field rules (lengths, ranges, enums) written in the `.proto` file, checked at run time. Not a code generator: it is a buf dependency plus a Go library. | `buf.build/go/protovalidate` v1.4.1 |
| [grpc-go](https://pkg.go.dev/google.golang.org/grpc) | The run-time library the generated code calls. go-framework's `grpcserver` and `grpcx` wrap it. | v1.86.0 |

**Why buf and not protoc.** With `protoc`, every machine needs the same `protoc` binary, the same plugins on `PATH`, and the import paths spelled out on the command line. buf reads its configuration from two YAML files, fetches dependencies such as protovalidate itself, and checks formatting, lint and breaking changes with the same tool. See [buf's quickstart](https://buf.build/docs/generate/tutorial/).

**Nothing to install.** `task backend:proto` runs buf with `go run github.com/bufbuild/buf/cmd/buf@v1.76.0`. buf.gen.yaml runs the two plugins the same way, at pinned versions. Any machine with Go generates byte-for-byte the same code. This is also how the repository runs wire and golangci-lint.

## Where things live

```text
app/backend/
├── buf.yaml            # the module: where the .proto files are, dependencies, lint and breaking rules
├── buf.gen.yaml        # code generation: plugins, output directory, managed mode
├── buf.lock            # the dependencies' pinned versions (written by buf, do not edit)
├── proto/              # the source: one buf module
│   └── slotdemo/
│       ├── common/v1/page.proto          # messages several services use
│       ├── auth/v1/user.proto            # package slotdemo.auth.v1
│       ├── game/v1/{round,player,settings}.proto
│       └── payment/v1/{order,report,reconciliation}.proto
└── pkg/pb/             # generated Go code only (committed)
    └── slotdemo/auth/v1/
        ├── user.pb.go        # messages and enums  (protoc-gen-go)
        └── user_grpc.pb.go   # UserServiceClient / UserServiceServer  (protoc-gen-go-grpc)
```

- A service's API is the package `slotdemo.<service>.v1`, in the directory `proto/slotdemo/<service>/v1/`. The directory must match the package (lint rule `PACKAGE_DIRECTORY_MATCH`).
- The Go import path is `slotdemo/pkg/pb/slotdemo/<service>/v1` and the Go package name is `<service>v1`, for example `authv1`. buf's managed mode derives both, so the `.proto` files contain no `option go_package`.
- **The generated code is committed.** A `go build` or a Docker build then needs no buf, and a review shows how a `.proto` change changes the Go API. CI fails when `pkg/pb` is not what `proto/` generates.
- Helpers that convert between generated messages and the services' own types (pages, times) are in `pkg/pbx`, not in `pkg/pb`, because generation empties `pkg/pb` first.

## The configuration files

### buf.yaml: the module

```yaml
version: v2
modules:
  - path: proto                          # the .proto files; imports are relative to it
deps:
  - buf.build/bufbuild/protovalidate     # buf/validate/validate.proto, from the Buf Schema Registry
lint:
  use: [STANDARD]                        # buf's recommended rule set
breaking:
  use: [FILE]                            # the strictest set: also catches changes that break generated Go code
```

- `modules[].path`: the root of the import paths. `import "slotdemo/common/v1/page.proto";` resolves to `proto/slotdemo/common/v1/page.proto`.
- `deps`: modules from the [Buf Schema Registry](https://buf.build/bufbuild/protovalidate). buf downloads them and pins their versions in `buf.lock`. Run `buf dep update` to move to a newer version. Well-known types such as `google/protobuf/timestamp.proto` are built in and need no dependency.
- `lint.use`: the rule set. `STANDARD` contains `MINIMAL` and `BASIC` plus naming rules. Rules can be added with `except` or `ignore`, but this repository uses the set as it is.
- `breaking.use`: `FILE` catches everything that breaks callers at the wire, JSON or generated-code level, including moving a message to another file. Lighter sets are `PACKAGE`, `WIRE_JSON` and `WIRE`.

Official rules: [buf.yaml reference](https://buf.build/docs/configuration/v2/buf-yaml/), [lint rules and categories](https://buf.build/docs/lint/rules/), [breaking rules and categories](https://buf.build/docs/breaking/rules/), [managing dependencies](https://buf.build/docs/bsr/module/dependency-management/), [buf.lock](https://buf.build/docs/configuration/v2/buf-lock/).

### buf.gen.yaml: code generation

```yaml
version: v2
clean: true                              # empty the output directories before generating
managed:
  enabled: true
  override:
    - file_option: go_package_prefix
      value: slotdemo/pkg/pb             # go_package = slotdemo/pkg/pb/<directory>;<name>v1
  disable:
    - file_option: go_package            # keep protovalidate's own go_package
      module: buf.build/bufbuild/protovalidate
plugins:
  - local: [go, run, google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12]
    out: pkg/pb
    opt: paths=source_relative
  - local: [go, run, google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2]
    out: pkg/pb
    opt: paths=source_relative
inputs:
  - directory: proto
```

- `clean: true`: a deleted or renamed `.proto` file leaves no stale `.pb.go` behind.
- **Managed mode** sets file options that would otherwise be repeated in every `.proto` file. Here it sets only `go_package`, from `go_package_prefix` plus the file's directory. The `disable` entry keeps protovalidate's own Go package (`buf.build/gen/go/...`, which the Go library imports); otherwise managed mode would point it into `pkg/pb`.
- `local`: the command that runs the plugin. A `go run ...@version` command pins the version without installing anything. Remote plugins (`remote: buf.build/protocolbuffers/go`) are the alternative; they run on the Buf Schema Registry.
- `opt: paths=source_relative`: an output file goes where its `.proto` file is, relative to `out`. `proto/slotdemo/auth/v1/user.proto` becomes `pkg/pb/slotdemo/auth/v1/user.pb.go`. The default (`paths=import`) would place it by its Go import path instead.
- protoc-gen-go-grpc's default `require_unimplemented_servers=true` is kept. A server must then embed `Unimplemented<Service>Server`, so adding an RPC to the `.proto` file does not break the build of servers that do not implement it yet.

Official rules: [buf.gen.yaml reference](https://buf.build/docs/configuration/v2/buf-gen-yaml/), [managed mode](https://buf.build/docs/generate/managed-mode/), [inputs](https://buf.build/docs/reference/inputs/), [Go generated code guide (`paths`, `go_package`)](https://protobuf.dev/reference/go/go-generated/), [protoc-gen-go-grpc options](https://github.com/grpc/grpc-go/blob/master/cmd/protoc-gen-go-grpc/README.md).

### The tasks

| Task | Runs |
|---|---|
| `task backend:proto` | `buf format -w` (rewrite the files in buf's style), `buf lint`, `buf generate` |
| `task backend:proto:breaking` | `buf breaking --against '../../.git#ref=main,subdir=app/backend'`; `AGAINST=<ref>` compares with another branch or commit |

`backend:proto` always runs, even when no `.proto` file changed, so it also repairs a `pkg/pb` that was edited by hand or merged wrongly. CLI references: [buf format](https://buf.build/docs/reference/cli/buf/format/), [buf lint](https://buf.build/docs/reference/cli/buf/lint/), [buf generate](https://buf.build/docs/reference/cli/buf/generate/), [buf breaking](https://buf.build/docs/reference/cli/buf/breaking/).

## Tutorial: add an RPC

The example adds `CountUsers` to auth's `UserService`. It counts the members with a given status. It is only an example; the repository does not have this RPC.

### 1. Write the contract

In `app/backend/proto/slotdemo/auth/v1/user.proto`:

```proto
service UserService {
  // ...
  // CountUsers counts the members with a status; UNSPECIFIED counts them all.
  rpc CountUsers(CountUsersRequest) returns (CountUsersResponse);
}

message CountUsersRequest {
  UserStatus status = 1 [(buf.validate.field).enum.defined_only = true];
}

message CountUsersResponse {
  int64 count = 1;
}
```

- Every RPC has its own `<Rpc>Request` and `<Rpc>Response`, even a tiny one. Lint requires this (`RPC_REQUEST_STANDARD_NAME`, `RPC_RESPONSE_STANDARD_NAME`, `RPC_REQUEST_RESPONSE_UNIQUE`), so a field can be added later without touching other RPCs.
- The field rule is checked by the server before the handler runs; see [Validation](#validation).
- The comments become the Go doc comments of the generated code. Write them, in English, for the caller: what the RPC does and which codes it refuses with.

### 2. Generate

```bash
task backend:proto
git status app/backend/pkg/pb      # user.pb.go and user_grpc.pb.go changed
```

`UserServiceClient` now has `CountUsers`. `UnimplementedUserServiceServer` answers it with `Unimplemented`, so auth still builds before the handler exists.

### 3. Implement the server

auth's handler is in `app/backend/auth/internal/handler/users_grpc.go`. It embeds the generated base and registers itself:

```go
type usersServer struct {
	authv1.UnimplementedUserServiceServer // by value: answers RPCs not implemented yet
	members *members.Service
}

func (s *usersServer) Register(r grpc.ServiceRegistrar) { authv1.RegisterUserServiceServer(r, s) }

func (s *usersServer) CountUsers(ctx context.Context, req *authv1.CountUsersRequest) (*authv1.CountUsersResponse, error) {
	n, err := s.members.Count(ctx, statusName(req.GetStatus()))
	if err != nil {
		return nil, err // an errorx error; grpcx turns it into a gRPC status
	}
	return &authv1.CountUsersResponse{Count: n}, nil
}
```

- `Register` satisfies go-framework's `grpcserver.ServiceRegistry`. The service's `handler/wire.go` lists the servers in `ProvideGrpcServices`, so a new RPC on an existing service needs no wiring.
- Return errors as an HTTP handler does (`errorx`). go-framework maps the codes to gRPC codes; see [07-protocol.md](07-protocol.md#internal-grpc-apis).
- Read fields with the getters (`req.GetStatus()`). They return the zero value on a nil message, so a missing nested message cannot panic.

### 4. Call it

admin's clients are built in `app/backend/admin/internal/service/upstream/upstream.go` from one connection per service:

```go
cc, err := grpcx.Dial("auth", cfg.AuthGrpcAddr, cfg.UpstreamTimeout, grpcx.WithInternalToken(token))
users := authv1.NewUserServiceClient(cc)

res, err := users.CountUsers(ctx, &authv1.CountUsersRequest{Status: authv1.UserStatus_USER_STATUS_ACTIVE})
if r, ok := grpcx.AsRefused(err); ok {
	// the server refused the call: r.Status, r.ErrorCode, r.Message
}
```

A new RPC on a service admin already calls only needs the method call. A new service also needs an address in admin's config and a client in `upstream.Services`.

### 5. Test

- **Handler test:** start the server on an in-memory listener ([`bufconn`](https://pkg.go.dev/google.golang.org/grpc/test/bufconn)), dial `passthrough:///bufnet`, and call through the generated client, as `auth/internal/handler/users_grpc_test.go` does. The call then goes through the real interceptors: the internal token, protovalidate and error mapping.
- **By hand:** compose serves [reflection](https://grpc.io/docs/guides/reflection/) on 127.0.0.1, so [grpcurl](https://github.com/fullstorydev/grpcurl) needs no `.proto` files:

  ```bash
  grpcurl -plaintext 127.0.0.1:9081 list slotdemo.auth.v1.UserService
  grpcurl -plaintext -H "authorization: Bearer $(cat .secrets/internal.token)" \
    -d '{"status":"USER_STATUS_ACTIVE"}' 127.0.0.1:9081 slotdemo.auth.v1.UserService/CountUsers
  ```

- **End to end:** the service's `e2e` suite calls it through `e2ekit` (`e2ekit.AuthUsers(t)`, `e2ekit.Payment(t)` and the like).

### 6. Check and commit

```bash
task backend:proto:breaking        # adding an RPC or a field is not breaking
git add app/backend/proto app/backend/pkg/pb
```

Commit the `.proto` change and the generated code together, in the same commit as the handler.

## Writing .proto files

### Naming and layout (lint `STANDARD`)

| Rule | Example here |
|---|---|
| The package ends in a version, and the directory matches it | `slotdemo.payment.v1` in `proto/slotdemo/payment/v1/` |
| A service name ends in `Service` | `ReconciliationService` |
| Requests and responses are named after the RPC, one pair per RPC | `StartRunRequest` / `StartRunResponse` |
| Messages and enums use `PascalCase`, fields use `lower_snake_case` | `message ReconItem { string ours_json = 9; }` |
| Enum values use `UPPER_SNAKE_CASE`, prefixed by the enum's name | `RECON_KIND_PROVIDER` |
| An enum's zero value is `<ENUM>_UNSPECIFIED` | `ORDER_STATUS_UNSPECIFIED = 0;` |

`buf format -w` fixes indentation and spacing, so the style does not need checking by eye. Official rules: [protobuf style guide](https://protobuf.dev/programming-guides/style/), [buf lint rules](https://buf.build/docs/lint/rules/), [buf format](https://buf.build/docs/format/).

### Fields and numbers

- A field's **number** identifies it on the wire. Its name does not. Never reuse or change a number. To remove a field, mark the number and name `reserved`.
- Numbers 1–15 take one byte on the wire. Give them to the fields set most often.
- proto3 has three kinds of scalar fields. A plain scalar field (`string`, `int64`, `bool`) has no "unset": `0`, `""` and `false` are not sent and read back as the zero value. Mark it `optional` when "not set" must differ from zero. Go then generates a pointer and a `Has` method. A message field always has presence (nil or not). This repository uses `UNSPECIFIED` enums and the zero value ("0 means the first page") instead of `optional` where it can.
- **Times** are `google.protobuf.Timestamp`, not strings. In Go use `timestamppb.New(t)` and `ts.AsTime()`; `pbx.Time` makes the zero time an unset field. Plain dates (`2026-12-01`) stay strings with a rule on their format, as the reports do.
- **Money and credits** are integers in the smallest unit (`int64`), never `float` or `double`.
- **IDs** are `uint64`. JSON (grpcurl, ProtoJSON) prints 64-bit integers as strings, which is why admin's web API sends IDs as strings too.

Official rules: [proto3 language guide](https://protobuf.dev/programming-guides/proto3/), [field presence](https://protobuf.dev/programming-guides/field_presence/), [enum behavior](https://protobuf.dev/programming-guides/enum/), [well-known types](https://protobuf.dev/reference/protobuf/google.protobuf/), [ProtoJSON mapping](https://protobuf.dev/programming-guides/json/), [proto best practices (dos and don'ts)](https://protobuf.dev/best-practices/dos-donts/).

### Validation

Field rules come from `buf/validate/validate.proto` (the `deps` entry in buf.yaml). go-framework's `grpcserver` runs the [protovalidate interceptor](https://github.com/grpc-ecosystem/go-grpc-middleware) on every call. A request that breaks a rule gets `InvalidArgument` with the field's path, and the handler never runs. Examples from this repository:

```proto
string keyword = 2 [(buf.validate.field).string.max_len = 254];
UserStatus status = 3 [(buf.validate.field).enum.defined_only = true];   // no number outside the enum
int32 size = 2 [(buf.validate.field).int32 = {gte: 0, lte: 100}];
uint64 id = 1 [(buf.validate.field).uint64.gt = 0];
repeated uint64 ids = 4 [(buf.validate.field).repeated = {
  max_items: 100
  items: {uint64: {gt: 0}}
}];
ReconKind kind = 2 [(buf.validate.field).enum = {in: [1, 2]}];           // a value is required
```

- Put the rules that describe the shape of a value (lengths, ranges, a required enum) in the `.proto` file, so every caller sees them. Rules that need data, such as "the order exists", stay in the service and return its own codes.
- When a rule cannot be written with the standard rules, protovalidate also accepts [CEL expressions](https://protovalidate.com/schemas/custom-rules/).

Official rules: [standard rules](https://protovalidate.com/schemas/standard-rules/), [rules reference](https://protovalidate.com/reference/rules/), [protovalidate with grpc-go](https://protovalidate.com/quickstart/grpc-go/), [protovalidate-go](https://github.com/bufbuild/protovalidate-go).

## The generated Go code

For `message User` and `service UserService` in package `slotdemo.auth.v1`:

| Generated | Use |
|---|---|
| `type User struct { Id uint64; Email string; ... }` | Build with a literal: `&authv1.User{Id: 1}`. Always use it as a pointer. |
| `func (x *User) GetEmail() string` | Read through getters: they are nil-safe. |
| `type UserStatus int32` with constants such as `UserStatus_USER_STATUS_ACTIVE` | `.String()` gives the name. An unknown number from a newer server is kept as is (proto3 enums are open). |
| `UserServiceClient`, `NewUserServiceClient(cc)` | The client interface and its constructor. Tests can fake the interface. |
| `UserServiceServer`, `UnimplementedUserServiceServer`, `RegisterUserServiceServer` | What a server implements, the base it embeds, and how it registers. |
| `UserService_ListUsers_FullMethodName` | The method's full name, e.g. for interceptors and logs. |

Rules for working with messages:

- **Do not copy a message by value**, and do not compare messages with `==` or `reflect.DeepEqual`. Messages hold internal state; `go vet` warns about copies. Use `proto.Clone`, `proto.Equal`, and in tests `protocmp.Transform()` with go-cmp, or compare the getters.
- **Never edit `pkg/pb` by hand.** The next `task backend:proto` overwrites it, and CI rejects the difference.
- Put conversions between messages and the services' own types in the service (`userMessage(u)`, `orderOf(o)`) or in `pkg/pbx`, not in the generated packages.
- protobuf-go also offers an "opaque" API that hides the struct fields behind getters and setters (`api_level`). This repository uses the default open structs.

Official rules: [Go generated code guide](https://protobuf.dev/reference/go/go-generated/), [Go FAQ](https://protobuf.dev/reference/go/faq/), [opaque API](https://protobuf.dev/reference/go/go-generated-opaque/), [gRPC Go basics](https://grpc.io/docs/languages/go/basics/).

## Changing an API without breaking callers

Callers and servers are deployed separately, so for a while an older caller talks to a newer server or the reverse. `buf breaking` with the `FILE` rules catches what would break them.

| Safe | Breaking |
|---|---|
| Add a field with a new number | Change a field's number or type |
| Add an RPC, a message or an enum value | Remove a field, an RPC, a message or an enum value (a removed field's number and name become `reserved`) |
| Relax a validation rule | Rename anything, even a field that keeps its number: the wire is unaffected, but the Go code and JSON change |
| | Move a message to another file or package (`FILE` rules), or reuse a reserved number |

To remove a field:

```proto
message Order {
  reserved 8;
  reserved "provider_trade_no";
  // ...
}
```

When a change really must break, add a new version (`slotdemo.payment.v2`) next to `v1`, move the callers, then remove `v1`. Tightening a validation rule is not detected by `buf breaking`, but it can refuse requests that worked before: treat it as a breaking change.

Official rules: [breaking rules and categories](https://buf.build/docs/breaking/rules/), [updating a message type](https://protobuf.dev/programming-guides/proto3/#updating), [Google AIP-180: backwards compatibility](https://google.aip.dev/180).

## What CI checks

When `app/backend/proto/`, the buf files or `pkg/pb` change, CI's `proto` job runs:

1. `buf format --diff --exit-code`: the files are formatted.
2. `buf lint`: the `STANDARD` rules.
3. `buf generate`, then `git status pkg/pb`: the committed code is what the `.proto` files generate.
4. `buf breaking` against the pull request's base commit (on a push, the commit before).

`task backend:proto` and `task backend:proto:breaking` run the same checks locally. See [github-actions-guide.md](github-actions-guide.md) for the workflow itself.

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| CI: `pkg/pb is not what proto/ generates` | The `.proto` file changed without regenerating, or `pkg/pb` was edited. Run `task backend:proto` and commit `pkg/pb`. |
| `buf lint`: `Enum zero value name "..." should be suffixed with "_UNSPECIFIED"` and similar | Follow the rule's message. The [rules page](https://buf.build/docs/lint/rules/) explains each rule ID. |
| `buf breaking`: `Previously present field "8" ... was deleted` | Mark the number and name `reserved`, or bring the field back. |
| `import "buf/validate/validate.proto": file does not exist` | The dependency is not in the cache yet: buf fetches it on the next `buf generate` (needs network). After editing `deps`, run `buf dep update`. |
| VS Code / gopls in the go.work: `ambiguous import: found package google.golang.org/genproto/googleapis/rpc/status in multiple modules` | cockroachdb/errors still requires the old, monolithic `google.golang.org/genproto`. In a workspace, both it and the split `googleapis/rpc` module provide the package. Copy the `replace` in `go.work.example` into your `go.work`; see [08-infrastructure.md](08-infrastructure.md#go-workspace). Modules built alone (CI, Docker) are not affected. |
| A call answers `Unimplemented` | The server runs an older build that does not have the RPC yet: its embedded `Unimplemented...Server` answers. Rebuild and restart the service. |
| A call answers `Unauthenticated` | The `authorization: Bearer <internal token>` metadata is missing or wrong (`.secrets/internal.token`). |
| A call answers `InvalidArgument` and the handler never ran | A protovalidate rule refused the request. The status message names the field and the rule. |

## References

**Protocol Buffers (language and Go)**

- [proto3 language guide](https://protobuf.dev/programming-guides/proto3/)
- [Editions overview](https://protobuf.dev/programming-guides/editions/) (the successor of `syntax = "proto3"`; this repository stays on proto3)
- [Style guide](https://protobuf.dev/programming-guides/style/)
- [Dos and don'ts](https://protobuf.dev/best-practices/dos-donts/)
- [Field presence](https://protobuf.dev/programming-guides/field_presence/) · [Enum behavior](https://protobuf.dev/programming-guides/enum/)
- [Well-known types](https://protobuf.dev/reference/protobuf/google.protobuf/) · [ProtoJSON mapping](https://protobuf.dev/programming-guides/json/)
- [Go tutorial](https://protobuf.dev/getting-started/gotutorial/) · [Go generated code guide](https://protobuf.dev/reference/go/go-generated/) · [Go FAQ](https://protobuf.dev/reference/go/faq/) · [Opaque API](https://protobuf.dev/reference/go/go-generated-opaque/)
- [protobuf-go repository](https://github.com/protocolbuffers/protobuf-go) · [protoc-gen-go](https://pkg.go.dev/google.golang.org/protobuf/cmd/protoc-gen-go) · [timestamppb](https://pkg.go.dev/google.golang.org/protobuf/types/known/timestamppb)

**gRPC**

- [Go quickstart](https://grpc.io/docs/languages/go/quickstart/) · [Go basics tutorial](https://grpc.io/docs/languages/go/basics/)
- [protoc-gen-go-grpc options](https://github.com/grpc/grpc-go/blob/master/cmd/protoc-gen-go-grpc/README.md) · [package grpc](https://pkg.go.dev/google.golang.org/grpc)
- [Status codes](https://grpc.io/docs/guides/status-codes/) · [Error handling](https://grpc.io/docs/guides/error/) · [Deadlines](https://grpc.io/docs/guides/deadlines/) · [Metadata](https://grpc.io/docs/guides/metadata/)
- [Health checking](https://grpc.io/docs/guides/health-checking/) · [Keepalive](https://grpc.io/docs/guides/keepalive/) · [Reflection](https://grpc.io/docs/guides/reflection/) ([Go tutorial](https://github.com/grpc/grpc-go/blob/master/Documentation/server-reflection-tutorial.md))
- [go-grpc-middleware](https://github.com/grpc-ecosystem/go-grpc-middleware) · [grpcurl](https://github.com/fullstorydev/grpcurl)

**buf**

- [Installation](https://buf.build/docs/cli/installation/) · [Quickstart](https://buf.build/docs/generate/tutorial/)
- [buf.yaml](https://buf.build/docs/configuration/v2/buf-yaml/) · [buf.gen.yaml](https://buf.build/docs/configuration/v2/buf-gen-yaml/) · [buf.lock](https://buf.build/docs/configuration/v2/buf-lock/) · [Inputs](https://buf.build/docs/reference/inputs/)
- [Generating code](https://buf.build/docs/generate/) · [Managed mode](https://buf.build/docs/generate/managed-mode/)
- [Linting](https://buf.build/docs/lint/) · [Lint rules](https://buf.build/docs/lint/rules/)
- [Breaking changes](https://buf.build/docs/breaking/) · [Breaking rules](https://buf.build/docs/breaking/rules/)
- [Formatting](https://buf.build/docs/format/) · [Managing dependencies](https://buf.build/docs/bsr/module/dependency-management/)
- CLI: [buf format](https://buf.build/docs/reference/cli/buf/format/) · [buf lint](https://buf.build/docs/reference/cli/buf/lint/) · [buf generate](https://buf.build/docs/reference/cli/buf/generate/) · [buf breaking](https://buf.build/docs/reference/cli/buf/breaking/)

**protovalidate**

- [Overview](https://protovalidate.com/) · [Quickstart](https://protovalidate.com/quickstart/) · [With grpc-go](https://protovalidate.com/quickstart/grpc-go/)
- [Standard rules](https://protovalidate.com/schemas/standard-rules/) · [Custom (CEL) rules](https://protovalidate.com/schemas/custom-rules/) · [Rules reference](https://protovalidate.com/reference/rules/)
- [protovalidate](https://github.com/bufbuild/protovalidate) · [protovalidate-go](https://github.com/bufbuild/protovalidate-go) · [BSR module](https://buf.build/bufbuild/protovalidate)

**API design**

- [Google AIP index](https://google.aip.dev/) · [AIP-158: pagination](https://google.aip.dev/158) · [AIP-180: backwards compatibility](https://google.aip.dev/180) · [AIP-193: errors](https://google.aip.dev/193)
- [Google Cloud API naming conventions](https://cloud.google.com/apis/design/naming_convention)
