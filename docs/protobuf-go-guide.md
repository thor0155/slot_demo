# Protobuf tools for Go

English | [繁體中文](protobuf-go-guide.zh-TW.md)

This guide covers the tools that generate Go code from `.proto` files: the compiler protoc, the two Go plugins protoc-gen-go and protoc-gen-go-grpc, and buf, which brings this work together. It describes each tool's commands and options and what they produce. The outputs shown were produced with buf v1.76.0, protoc-gen-go v1.36.12 and protoc-gen-go-grpc v1.6.2.

## Contents

- [The tools](#the-tools)
- [Installing and running](#installing-and-running)
- [protoc and plugins](#protoc-and-plugins)
- [buf concepts](#buf-concepts)
- [Recommended layout](#recommended-layout)
- [buf commands](#buf-commands)
- [buf.gen.yaml and code generation](#bufgenyaml-and-code-generation)
- [Dependencies and the BSR](#dependencies-and-the-bsr)
- [This project's setup](#this-projects-setup)
- [Common errors](#common-errors)
- [References](#references)

## The tools

| Tool | Role |
|---|---|
| **protoc** | The official Protobuf compiler (C++). It parses `.proto` files and hands the result to plugins, which write code for each language. |
| **protoc-gen-go** | Go plugin that writes the message and enum types (`*.pb.go`). Part of protobuf-go. |
| **protoc-gen-go-grpc** | Go plugin that writes the gRPC client and server interfaces (`*_grpc.pb.go`). Part of grpc-go. |
| **buf** | A command-line tool that replaces protoc. It has its own compiler, runs the same plugins, and adds formatting, lint, breaking-change checks and dependency management. |
| **BSR** (Buf Schema Registry) | buf's registry. It serves `.proto` modules others publish (for example protovalidate) and can run plugins remotely (remote plugins). |

There are two ways to generate code:

```text
protoc: .proto ──protoc──▶ CodeGeneratorRequest ──▶ protoc-gen-go / protoc-gen-go-grpc ──▶ *.pb.go
buf:    .proto ──buf (built-in compiler)──▶ the same request ──▶ the same plugins ──▶ *.pb.go
```

A plugin does not know whether protoc or buf runs it. Both send a `CodeGeneratorRequest` (the parsed file descriptors) on stdin, and the plugin answers with a `CodeGeneratorResponse` (the files to write) on stdout. The same plugin with the same options therefore writes the same code either way.

## Installing and running

**protoc:** download `protoc-<version>-<platform>.zip` from the [GitHub releases](https://github.com/protocolbuffers/protobuf/releases), or use a package manager (`brew install protobuf`, `apt install protobuf-compiler`). See the [official installation guide](https://protobuf.dev/installation/).

**Go plugins:** `go install` puts them in `$GOBIN` (by default `~/go/bin`). That directory must be on `PATH` for protoc to find them:

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
```

**buf:** install it with `go install`, Homebrew, npm, or a downloaded binary; see [buf's installation guide](https://buf.build/docs/cli/installation/).

```bash
go install github.com/bufbuild/buf/cmd/buf@v1.76.0
buf --version
```

**Without installing: `go run` at a pinned version.** buf and the plugins are Go programs, so `go run <package>@<version>` runs them without installing. The first run downloads and compiles them; later runs use Go's cache. Every machine then runs the same version, and nothing depends on `PATH`:

```bash
go run github.com/bufbuild/buf/cmd/buf@v1.76.0 lint
```

buf.gen.yaml can run plugins the same way; see [buf.gen.yaml and code generation](#bufgenyaml-and-code-generation). This project does so.

## protoc and plugins

### The command line

protoc finds a plugin by the flag's name: `--<NAME>_out` runs the program `protoc-gen-<NAME>` from `PATH`, and `--<NAME>_opt` passes it options.

```bash
protoc \
  -I proto \
  --go_out=gen --go_opt=paths=source_relative \
  --go-grpc_out=gen --go-grpc_opt=paths=source_relative \
  proto/demo/v1/order.proto
```

| Flag | Effect |
|---|---|
| `-I` / `--proto_path` | A root that imports are searched from. `import "demo/v1/order.proto"` is looked up under these directories. The files to compile must be under one of them too. |
| `--go_out=DIR` | Runs `protoc-gen-go`, writing to `DIR`. |
| `--go_opt=OPT` | An option for `protoc-gen-go`; may be repeated. |
| `--go-grpc_out` / `--go-grpc_opt` | The same, for `protoc-gen-go-grpc`. |
| `--plugin=protoc-gen-NAME=PATH` | Runs the plugin from this path instead of `PATH`. |
| `--descriptor_set_out=FILE` | Writes the parsed files as a binary `FileDescriptorSet` for other tools. |

protoc's drawbacks: every machine needs the same protoc and plugin versions, the `-I` paths must be right, and third-party `.proto` files (such as `buf/validate/validate.proto`) must be downloaded by hand and added to `-I`. These are the problems buf solves.

### protoc-gen-go options

protoc-gen-go must know the Go import path of every `.proto` file. It takes it from one of two places:

1. `option go_package = "example.com/demo/gen/demo/v1;demov1";` in the `.proto` file (the package name after the semicolon is optional).
2. An `M` option on the command line: `--go_opt=Mdemo/v1/order.proto=example.com/demo/gen/demo/v1`.

With neither, the plugin refuses to generate (see [Common errors](#common-errors)). buf's managed mode can set it, so the `.proto` files need no `go_package`.

`paths` decides where the files go:

| Option | Output location | For `demo/v1/order.proto`, `go_package` `example.com/demo/gen/demo/v1`, `out` `gen` |
|---|---|---|
| `paths=import` (default) | By Go import path | `gen/example.com/demo/gen/demo/v1/order.pb.go` |
| `paths=source_relative` | By the `.proto` file's relative path | `gen/demo/v1/order.pb.go` |
| `module=example.com/demo/gen` | By import path, with this prefix removed | `gen/demo/v1/order.pb.go` |

When the output directory is a folder inside a Go module, `source_relative` and `module=` both put the files in the right place. `source_relative` requires the directory layout to match the `.proto` paths; `module=` places files by `go_package`.

### protoc-gen-go-grpc options

- `paths`, `module`, `M`: as for protoc-gen-go. Give both plugins the same settings so their files land in the same directory.
- `require_unimplemented_servers` (default `true`): the generated server interface requires implementations to embed `Unimplemented<Service>Server`. When a `.proto` file gains an RPC, servers that do not implement it yet still compile and answer `Unimplemented`. `false` drops the requirement.

The full lists are in the [protoc-gen-go-grpc README](https://github.com/grpc/grpc-go/blob/master/cmd/protoc-gen-go-grpc/README.md) and the [Go generated code guide](https://protobuf.dev/reference/go/go-generated/).

## buf concepts

| Term | Meaning |
|---|---|
| **module** | A set of `.proto` files with one root directory that imports are relative to (like one protoc `-I`). |
| **workspace** | One or more modules managed by one `buf.yaml`. A v2 file lists them under `modules:`. |
| **buf.yaml** | Module and workspace configuration: where the modules are, dependencies, lint and breaking rules. |
| **buf.gen.yaml** | Code generation configuration: plugins, output directories, managed mode, inputs. |
| **buf.lock** | The dependencies' pinned versions (commit and digest), written by `buf dep update`. Do not edit it. |
| **input** | What a command works on: a local directory, a git repository, a BSR module, an image file and so on. By default, the current directory. |
| **image** | A compiled result (a `FileDescriptorSet` plus buf's own data). It can be saved to a file for breaking checks or other tools. |

`buf.yaml`, `buf.gen.yaml` and `buf.lock` sit side by side, usually at the repository root (or a backend subdirectory). buf reads them from the current directory.

## Recommended layout

buf recommends this layout (see [Files and packages](https://buf.build/docs/reference/protobuf-files-and-packages/) and the [style guide](https://buf.build/docs/best-practices/style-guide/)):

```text
<repo>/
├── buf.yaml
├── buf.gen.yaml
├── buf.lock
├── proto/                      # the module root: .proto files only
│   └── acme/
│       ├── weather/v1/
│       │   ├── weather.proto   # package acme.weather.v1
│       │   └── forecast.proto  # same directory, same package
│       └── billing/v1/
│           └── invoice.proto   # package acme.billing.v1
└── gen/                        # generated code, kept apart from the sources
    └── acme/weather/v1/weather.pb.go
```

Most of the rules behind it are checked by lint's `MINIMAL` category:

- **The directory matches the package:** `acme.weather.v1` lives in `acme/weather/v1/` (`PACKAGE_DIRECTORY_MATCH`). Import paths, package names and Go output paths can then be derived from each other.
- **One package per directory** (`DIRECTORY_SAME_PACKAGE`), and one directory per package (`PACKAGE_SAME_DIRECTORY`).
- **Packages end in a version** (`PACKAGE_VERSION_SUFFIX`, category `STANDARD`): `v1`, `v1beta1`, `v2`. An incompatible change goes into a new version instead of changing the old one.
- **Packages start with the organization or project** (`acme`), so they do not clash with other modules.
- **Sources and generated code are apart:** the generated directory can be emptied and rebuilt (`clean: true`) without touching `.proto` files.
- **The module root is not the repository root:** under `proto/`, buf does not pick up unrelated `.proto` files (vendored or test data).

## buf commands

The examples run on a practice module with this `buf.yaml`:

```yaml
version: v2
modules:
  - path: proto
lint:
  use: [STANDARD]
breaking:
  use: [FILE]
```

### buf config: create and inspect configuration

```bash
buf config init                                  # write a buf.yaml in the current directory
buf config ls-lint-rules --configured-only       # the lint rules buf.yaml enables
buf config ls-breaking-rules --configured-only   # the breaking rules it enables
buf config ls-modules                            # the workspace's modules
buf config migrate                               # turn v1 buf.yaml / buf.gen.yaml / buf.lock into v2
```

The file `buf config init` writes (no `modules:`, so the current directory is the module root):

```yaml
# For details on buf.yaml configuration, visit https://buf.build/docs/configuration/v2/buf-yaml
version: v2
lint:
  use:
    - STANDARD
breaking:
  use:
    - FILE
```

`ls-lint-rules` shows which categories each rule belongs to:

```text
ID                                CATEGORIES                DEFAULT  PURPOSE
DIRECTORY_SAME_PACKAGE            MINIMAL, BASIC, STANDARD  *        Checks that all files in a given directory are in the same package.
PACKAGE_DEFINED                   MINIMAL, BASIC, STANDARD  *        Checks that all files have a package defined.
PACKAGE_DIRECTORY_MATCH           MINIMAL, BASIC, STANDARD  *        Checks that all files are in a directory that matches their package name.
```

### buf build: compile

```bash
buf build                      # compile only: syntax and imports, no output
buf build -o image.binpb       # write the image (the extension picks the format: binpb, json, txtpb, yaml)
buf build --as-file-descriptor-set -o fds.binpb   # a plain FileDescriptorSet, for tools from the protoc world
buf ls-files                   # list the module's .proto files
```

The other commands compile first, internally. `buf build` is the quickest way to see whether the files compile.

### buf format: formatting

```bash
buf format -d                  # show a diff, change nothing
buf format -w                  # rewrite the files
buf format -d --exit-code      # exit non-zero when something differs (for checks)
```

`buf format -d` output (one-line messages expanded):

```diff
-message GetOrderRequest { uint64 id = 1; }
-message GetOrderResponse { Order order = 1; }
+message GetOrderRequest {
+  uint64 id = 1;
+}
+message GetOrderResponse {
+  Order order = 1;
+}
```

The format is fixed and has no options, so everyone's files come out the same.

### buf lint: rule checks

```bash
buf lint                               # check against buf.yaml's lint settings
buf lint --path proto/demo/v1          # only some files
buf lint --error-format json           # output: text, json, msvs, junit, github-actions, ...
```

It prints each violation with its position and exits with **code 100**:

```text
proto/demo/v1/order.proto:14:3:Enum value name "PENDING" should be prefixed with "STATUS_".
proto/demo/v1/order.proto:14:3:Enum zero value name "PENDING" should be suffixed with "_UNSPECIFIED".
proto/demo/v1/order.proto:15:3:Enum value name "PAID" should be prefixed with "STATUS_".
```

**Categories**, from loose to strict: `MINIMAL` (file and package structure), `BASIC` (plus naming style), `STANDARD` (plus version suffixes, enum zero values, RPC request and response names and so on; buf's default). Other categories are off by default, such as `COMMENTS` (messages, fields, RPCs and so on must have comments).

**Adjusting the rules** (under `lint:` in buf.yaml):

```yaml
lint:
  use: [STANDARD]
  except: [ENUM_VALUE_PREFIX]          # drop this rule for the whole module
  ignore: [proto/legacy]               # do not check these paths
  ignore_only:
    ENUM_ZERO_VALUE_SUFFIX: [proto/legacy/v1/old.proto]   # skip this rule for these paths
  enum_zero_value_suffix: _UNSPECIFIED # some rules take parameters
```

**Syntax that matters here: ignore comments.** A `// buf:lint:ignore <rule ID>` comment above an element ignores the rule there only. v2 allows it by default; `disallow_comment_ignores: true` turns it off:

```proto
// buf:lint:ignore ENUM_VALUE_PREFIX
enum Status {
  STATUS_UNSPECIFIED = 0;
  PENDING = 1;
}
```

### buf breaking: compatibility checks

Compares the current files with a reference (`--against`) and reports changes that would break older callers or generated code.

```bash
buf breaking --against '.git#branch=main'                 # against the local git branch main
buf breaking --against '.git#ref=HEAD~1'                  # against a commit
buf breaking --against '.git#ref=main,subdir=backend'     # when buf.yaml is not at the repository root
buf breaking --against image.binpb                        # against an image saved by buf build
buf breaking --against-registry                           # against the latest version published to the BSR
```

`.git#...` clones that ref from the local `.git`, so the ref must exist locally (a shallow CI clone needs `fetch-depth: 0` or a separate fetch).

Example: delete the field `trade_no`, rename `id` to `order_id`, and change `status` from an enum to `int32`. With the `FILE` rules:

```text
proto/demo/v1/order.proto:12:1:Previously present field "2" with name "trade_no" on message "Order" was deleted.
proto/demo/v1/order.proto:13:3:Field "1" with name "order_id" on message "Order" changed option "json_name" from "id" to "orderId".
proto/demo/v1/order.proto:13:10:Field "1" on message "Order" changed name from "id" to "order_id".
proto/demo/v1/order.proto:14:3:Field "3" with name "status" on message "Order" changed type from "enum" to "int32".
```

With the `WIRE` rules, only two remain, because a rename does not change the binary format:

```text
proto/demo/v1/order.proto:12:1:Previously present field "2" with name "trade_no" on message "Order" was deleted without reserving the number "2".
proto/demo/v1/order.proto:14:3:Field "3" with name "status" on message "Order" changed type from "enum" to "int32". See https://developers.google.com/protocol-buffers/docs/proto3#updating for wire compatibility rules.
```

**Categories**, from strict to loose:

| Category | Protects | When |
|---|---|---|
| `FILE` | Generated code (per file), JSON, the binary format | The default. Generated code is imported by other code |
| `PACKAGE` | The same, but types may move between files of one package | Generated code is per package (Go, for example) |
| `WIRE_JSON` | The binary format and JSON | Only the transport matters, and JSON is used |
| `WIRE` | The binary format only | Only the transport matters |

Violations exit with code 100 here too. `except`, `ignore` and `ignore_only` work as for lint.

### Other commands

| Command | Use |
|---|---|
| `buf convert --type demo.v1.Order --from x.json --to x.binpb` | Convert one message between binary, JSON and text formats. `--validate` also applies the protovalidate rules. |
| `buf curl` | Call a gRPC or Connect endpoint, like grpcurl. |
| `buf export -o DIR` | Copy a module's `.proto` files (dependencies included) to a directory, for example for protoc. |
| `buf stats` | Count files, messages, RPCs and so on. |
| `buf dep update` / `prune` / `graph` | Dependency management; see [Dependencies and the BSR](#dependencies-and-the-bsr). |
| `buf lsp` | The language server for editors (the Buf extension for VS Code uses it). |

`buf convert --validate` with a `size` that breaks its rule:

```text
$ echo '{"page":1,"size":500}' | buf convert --type slotdemo.common.v1.PageRequest --from -#format=json --to -#format=json --validate
Failure: --from: validation error: size: must be greater than or equal to 0 and less than or equal to 100
```

## buf.gen.yaml and code generation

`buf generate` reads buf.gen.yaml, compiles the inputs, and runs each plugin in turn.

```bash
buf generate                                 # with buf.gen.yaml in the current directory
buf generate --template other.gen.yaml       # with another configuration
buf generate --path proto/demo/v1            # only some files
buf generate --clean                         # empty the output directories first (like clean: true)
buf generate -o build                        # put build/ in front of every out directory
```

### The fields

```yaml
version: v2
clean: true
managed:
  enabled: true
  override:
    - file_option: go_package_prefix
      value: example.com/demo/gen
plugins:
  - local: [go, run, google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12]
    out: gen
    opt: paths=source_relative
  - local: [go, run, google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2]
    out: gen
    opt: paths=source_relative
inputs:
  - directory: proto
```

| Field | Effect |
|---|---|
| `clean` | Deletes each plugin's `out` directory before generating, so a deleted or renamed `.proto` file leaves no stale generated file. Keep hand-written files out of `out` directories. |
| `managed` | Managed mode; see the next section. |
| `plugins[].local` | A local plugin: a name (`protoc-gen-go`, found on `PATH`), a path, or a command as a list (as above, `go run` at a pinned version). |
| `plugins[].remote` | A plugin on the BSR, such as `buf.build/protocolbuffers/go`, optionally `:v<version>`. It runs on the BSR: nothing to install, but it needs the network. |
| `plugins[].protoc_builtin` | A generator built into protoc (such as `java` or `python`); needs protoc locally. |
| `plugins[].out` | The output directory, like `--go_out`. |
| `plugins[].opt` | Plugin options, like `--go_opt`; a string or a list. |
| `plugins[].include_imports` / `include_wkt` | Also generate the imported files (and the well-known types). Go rarely needs it: each dependency ships its own generated code. |
| `plugins[].strategy` | `directory` (default: one plugin call per directory) or `all` (one call for everything). |
| `inputs` | What to generate from: a `directory`, a `git_repo`, a BSR `module` and so on. By default, the workspace in the current directory. |

### Managed mode

Managed mode sets file options while generating, so the `.proto` files need no per-language `option` lines (such as `go_package`). For Go, `go_package_prefix` is what matters:

- `go_package` = the prefix + `/` + the file's directory.
- The package name is the directory's last two elements when the last is a version: `demo/v1` gives `package demov1`.

Side by side:

**No managed mode and no `go_package` in the `.proto` file:** the plugin fails:

```text
protoc-gen-go: unable to determine Go import path for "demo/v1/order.proto"

Please specify either:
	• a "go_package" option in the .proto source file, or
	• a "M" argument on the command line.
```

**Managed mode with `paths=source_relative`:**

```text
gen/demo/v1/order.pb.go          // package demov1
gen/demo/v1/order_grpc.pb.go     // package demov1
```

**Managed mode with `paths=import`:** the files follow the import path:

```text
gen/example.com/demo/gen/demo/v1/order.pb.go
gen/example.com/demo/gen/demo/v1/order_grpc.pb.go
```

`managed.disable` leaves out some files or modules. Most often that is a BSR dependency: it already publishes generated code under its own `go_package`, which must not be pointed under your prefix:

```yaml
managed:
  enabled: true
  override:
    - file_option: go_package_prefix
      value: example.com/demo/gen
  disable:
    - file_option: go_package
      module: buf.build/bufbuild/protovalidate
```

## Dependencies and the BSR

Declare a dependency in buf.yaml; buf downloads it from the BSR and pins its version in buf.lock:

```yaml
# buf.yaml
deps:
  - buf.build/bufbuild/protovalidate
```

```bash
buf dep update      # resolve deps; write or update buf.lock
buf dep prune       # drop unused dependencies from buf.lock
buf dep graph       # print the dependency graph (DOT)
```

buf.lock after `buf dep update`:

```yaml
# Generated by buf. DO NOT EDIT.
version: v2
deps:
  - name: buf.build/bufbuild/protovalidate
    commit: 474a40234d2e4b0b8fb926d19160f307
    digest: b5:a6b4f095704eaafb025aedc5268b0f2c539a5d43a9b6474d9d7672d6bb66adfa8cdd388e274ddd84ba9c7d6ac429605deded6f629c8c5b6a883e1d38433503e1
```

- A dependency that no `.proto` file imports gets the warning `declared in your buf.yaml deps but is unused`.
- Commit buf.lock, so everyone and CI use the same commit.
- Downloaded modules live in buf's cache (`~/.cache/buf`; on Windows `%LocalAppData%\buf`), not in the repository.

**Syntax that matters here.** A dependency's files are imported by their path within that module, for example protovalidate's:

```proto
import "buf/validate/validate.proto";
```

buf finds it in the dependency. With protoc you download these files yourself and add them to `-I` (or export them with `buf export`).

protovalidate itself generates no code. Its rules are field options; `protoc-gen-go` keeps them in the generated descriptors, and a run-time library (for Go, `buf.build/go/protovalidate`) reads and checks them.

## This project's setup

This project keeps its buf configuration in the backend directory `app/backend/`, following the recommended layout:

```text
app/backend/
├── buf.yaml            # module proto/, dependency protovalidate, lint STANDARD, breaking FILE
├── buf.gen.yaml        # both plugins with go run at pinned versions, into pkg/pb
├── buf.lock
├── proto/              # the module root
│   └── slotdemo/       # package prefix = the project's name
│       ├── common/v1/page.proto                       # slotdemo.common.v1: shared by several services
│       ├── auth/v1/user.proto                         # slotdemo.auth.v1
│       ├── game/v1/{round,player,settings}.proto      # slotdemo.game.v1
│       └── payment/v1/{order,report,reconciliation}.proto
└── pkg/pb/             # generated Go code, inside the Go module slotdemo/pkg
    └── slotdemo/auth/v1/{user.pb.go,user_grpc.pb.go}  # Go package authv1
```

buf.yaml:

```yaml
version: v2
modules:
  - path: proto
deps:
  - buf.build/bufbuild/protovalidate
lint:
  use: [STANDARD]
breaking:
  use: [FILE]
```

buf.gen.yaml:

```yaml
version: v2
clean: true
managed:
  enabled: true
  override:
    - file_option: go_package_prefix
      value: slotdemo/pkg/pb
  disable:
    - file_option: go_package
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

What these settings do:

- **One package per service:** `slotdemo.<service>.v1` in `proto/slotdemo/<service>/v1/`. Shared messages are in `slotdemo.common.v1`.
- **No `go_package` in the `.proto` files:** managed mode derives it with the prefix `slotdemo/pkg/pb`. For `proto/slotdemo/auth/v1/user.proto` the import path is `slotdemo/pkg/pb/slotdemo/auth/v1` and the package name `authv1`.
- **`paths=source_relative` with `out: pkg/pb`:** the generated files follow the `.proto` directories and land under `pb/` in the Go module `slotdemo/pkg`, so the import paths and the file locations agree.
- **`clean: true`:** `pkg/pb` holds generated code only and is rebuilt each time. Hand-written helpers live in another package (`pkg/pbx`).
- **protovalidate is left out of managed mode:** its Go code comes from the `buf.build/go/protovalidate` packages, not from `pkg/pb`.
- **Plugins run with `go run` at pinned versions:** no buf, protoc or plugin to install, only Go. buf itself runs as `go run github.com/bufbuild/buf/cmd/buf@v1.76.0`.
- **The generated code is committed:** building a Go service needs no Protobuf tool.
- **Breaking checks against git:** buf.yaml is in `app/backend`, so the reference is `'../../.git#ref=main,subdir=app/backend'` (run from `app/backend`, pointing at the `.git` in the repository root).

## Common errors

| Message | Cause and fix |
|---|---|
| `unable to determine Go import path for "x.proto"` | The `.proto` file has no `go_package`, and there is no `M` option or managed mode. Turn on managed mode with `go_package_prefix`, or write `go_package` in the file. |
| `protoc-gen-go: program not found or is not executable` | protoc cannot find the plugin on `PATH`. Put `$GOBIN` on `PATH`, or use a `go run` command list in buf.gen.yaml. |
| `import "buf/validate/validate.proto": file does not exist` | The dependency is not in buf.yaml's `deps`, or not in buf.lock. Add it to `deps` and run `buf dep update`. With protoc, add it to `-I`. |
| `declared in buf.yaml deps but not present in buf.lock; run "buf dep update"` | `deps` changed but buf.lock did not. Run `buf dep update`. |
| `could not clone file://.../.git ... couldn't find remote ref main` | The ref in `buf breaking --against '.git#branch=main'` does not exist locally. `git fetch` first, or use a ref that exists (`ref=HEAD~1`, a commit SHA). |
| lint or breaking exits with code 100 | Violations, not a tool failure. Fix them as the messages say, or adjust with `except`, `ignore` or an ignore comment. |
| The two plugins write to different directories | Their `paths` / `module` options differ. Give both the same settings. |
| Wrong import paths or package names in `.pb.go` | `go_package_prefix` does not match the Go module. The prefix must be the Go module path plus the subdirectory of `out` within the module. |

## References

**protoc and the Go plugins**

- [Installing protoc](https://protobuf.dev/installation/) · [protoc releases](https://github.com/protocolbuffers/protobuf/releases)
- [Go generated code guide](https://protobuf.dev/reference/go/go-generated/) (`go_package`, `M`, `paths`, `module`) · [Go FAQ](https://protobuf.dev/reference/go/faq/)
- [protoc-gen-go](https://pkg.go.dev/google.golang.org/protobuf/cmd/protoc-gen-go) · [protobuf-go repository](https://github.com/protocolbuffers/protobuf-go)
- [protoc-gen-go-grpc](https://pkg.go.dev/google.golang.org/grpc/cmd/protoc-gen-go-grpc) · [protoc-gen-go-grpc options](https://github.com/grpc/grpc-go/blob/master/cmd/protoc-gen-go-grpc/README.md)
- [The plugin protocol: pluginpb (CodeGeneratorRequest / Response)](https://pkg.go.dev/google.golang.org/protobuf/types/pluginpb)
- [gRPC Go quickstart](https://grpc.io/docs/languages/go/quickstart/) (protoc with both plugins, end to end)

**buf: getting started and configuration**

- [Introduction](https://buf.build/docs/cli/) · [Installation](https://buf.build/docs/cli/installation/) · [Quickstart](https://buf.build/docs/generate/tutorial/)
- [Modules and workspaces](https://buf.build/docs/cli/modules-workspaces/) · [Files and packages](https://buf.build/docs/reference/protobuf-files-and-packages/) · [Style guide](https://buf.build/docs/best-practices/style-guide/)
- [buf.yaml](https://buf.build/docs/configuration/v2/buf-yaml/) · [buf.gen.yaml](https://buf.build/docs/configuration/v2/buf-gen-yaml/) · [buf.lock](https://buf.build/docs/configuration/v2/buf-lock/)
- [Inputs](https://buf.build/docs/reference/inputs/) · [Images](https://buf.build/docs/reference/images/) · [Migrating to v2 configuration](https://buf.build/docs/migration-guides/migrate-v2-config-files/)

**buf: features**

- [Generating code](https://buf.build/docs/generate/) · [Managed mode](https://buf.build/docs/generate/managed-mode/) · [Remote plugins](https://buf.build/docs/bsr/remote-plugins/) · [Plugin catalog](https://buf.build/plugins)
- [Lint](https://buf.build/docs/lint/) · [Lint quickstart](https://buf.build/docs/lint/quickstart/) · [Lint rules and categories](https://buf.build/docs/lint/rules/)
- [Breaking changes](https://buf.build/docs/breaking/) · [Breaking rules and categories](https://buf.build/docs/breaking/rules/)
- [Formatting](https://buf.build/docs/format/)
- [BSR](https://buf.build/docs/bsr/) · [Managing dependencies](https://buf.build/docs/bsr/module/dependency-management/)

**buf: command reference**

- [buf build](https://buf.build/docs/reference/cli/buf/build/) · [buf format](https://buf.build/docs/reference/cli/buf/format/) · [buf lint](https://buf.build/docs/reference/cli/buf/lint/) · [buf breaking](https://buf.build/docs/reference/cli/buf/breaking/) · [buf generate](https://buf.build/docs/reference/cli/buf/generate/)
- [buf config init](https://buf.build/docs/reference/cli/buf/config/init/) · [buf config ls-lint-rules](https://buf.build/docs/reference/cli/buf/config/ls-lint-rules/)
- [buf dep update](https://buf.build/docs/reference/cli/buf/dep/update/) · [buf dep prune](https://buf.build/docs/reference/cli/buf/dep/prune/) · [buf dep graph](https://buf.build/docs/reference/cli/buf/dep/graph/)
- [buf convert](https://buf.build/docs/reference/cli/buf/convert/) · [buf curl](https://buf.build/docs/reference/cli/buf/curl/) · [buf export](https://buf.build/docs/reference/cli/buf/export/) · [buf stats](https://buf.build/docs/reference/cli/buf/stats/)

**protovalidate (an example of a BSR dependency)**

- [protovalidate](https://protovalidate.com/) · [BSR module](https://buf.build/bufbuild/protovalidate) · [protovalidate-go](https://github.com/bufbuild/protovalidate-go)
