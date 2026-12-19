# Protobuf 工具教學（Go）

[English](protobuf-go-guide.md) | 繁體中文

這份文件介紹從 `.proto` 檔產生 Go 程式碼的工具：編譯器 protoc、Go 的兩個外掛 protoc-gen-go 與 protoc-gen-go-grpc，以及整合這些工作的 buf。內容是每個工具的指令、選項，以及它們產生的結果。文中的輸出都是以 buf v1.76.0、protoc-gen-go v1.36.12、protoc-gen-go-grpc v1.6.2 實際執行所得。

## 目錄

- [工具一覽](#工具一覽)
- [安裝與執行](#安裝與執行)
- [protoc 與外掛](#protoc-與外掛)
- [buf 的基本概念](#buf-的基本概念)
- [建議的目錄結構](#建議的目錄結構)
- [buf 指令](#buf-指令)
- [buf.gen.yaml 與程式碼產生](#bufgenyaml-與程式碼產生)
- [依賴與 BSR](#依賴與-bsr)
- [本專案的配置](#本專案的配置)
- [常見錯誤](#常見錯誤)
- [參考資料](#參考資料)

## 工具一覽

| 工具 | 角色 |
|---|---|
| **protoc** | 官方的 Protobuf 編譯器（C++）。解析 `.proto` 檔，再把結果交給外掛產生各語言的程式碼。 |
| **protoc-gen-go** | 產生 message 與 enum 型別的 Go 外掛（`*.pb.go`），屬於 protobuf-go。 |
| **protoc-gen-go-grpc** | 產生 gRPC client 與 server 介面的 Go 外掛（`*_grpc.pb.go`），屬於 grpc-go。 |
| **buf** | 取代 protoc 的命令列工具。它有自己的編譯器，可以執行同樣的外掛，並提供格式化、lint、breaking change 檢查、依賴管理。 |
| **BSR**（Buf Schema Registry） | buf 的套件庫。可以下載別人發布的 `.proto` module（例如 protovalidate），也可以在雲端執行外掛（remote plugin）。 |

兩條產生程式碼的路徑：

```text
protoc 路徑： .proto ──protoc──▶ CodeGeneratorRequest ──▶ protoc-gen-go / protoc-gen-go-grpc ──▶ *.pb.go
buf 路徑：    .proto ──buf（內建編譯器）──▶ 同樣的 request ──▶ 同樣的外掛 ──▶ *.pb.go
```

外掛不知道呼叫它的是 protoc 還是 buf：兩者都透過 stdin 傳 `CodeGeneratorRequest`（已解析的檔案描述），外掛從 stdout 回傳 `CodeGeneratorResponse`（要寫出的檔案）。所以同一個外掛、同樣的選項，兩條路徑產生的程式碼一樣。

## 安裝與執行

**protoc**：從 [GitHub releases](https://github.com/protocolbuffers/protobuf/releases) 下載 `protoc-<版本>-<平台>.zip`，或用套件管理器（`brew install protobuf`、`apt install protobuf-compiler`）。見[官方安裝說明](https://protobuf.dev/installation/)。

**Go 外掛**：用 `go install` 安裝到 `$GOBIN`（預設 `~/go/bin`），這個目錄要在 `PATH` 上，protoc 才找得到：

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
```

**buf**：可以用 `go install`、Homebrew、npm 或直接下載執行檔，見 [buf 安裝說明](https://buf.build/docs/cli/installation/)。

```bash
go install github.com/bufbuild/buf/cmd/buf@v1.76.0
buf --version
```

**不安裝，用 `go run` 固定版本執行。** buf 和外掛都是 Go 程式，可以不安裝，直接用 `go run <套件>@<版本>` 執行。第一次會下載並編譯，之後用 Go 的快取。好處是每台機器的版本都一樣，不依賴 `PATH`：

```bash
go run github.com/bufbuild/buf/cmd/buf@v1.76.0 lint
```

buf.gen.yaml 也可以用同樣方式執行外掛，見 [buf.gen.yaml 與程式碼產生](#bufgenyaml-與程式碼產生)。本專案就是這樣做的。

## protoc 與外掛

### 命令列的規則

protoc 依旗標名稱找外掛：`--<NAME>_out` 會執行 `PATH` 上名為 `protoc-gen-<NAME>` 的程式，`--<NAME>_opt` 傳選項給它。

```bash
protoc \
  -I proto \
  --go_out=gen --go_opt=paths=source_relative \
  --go-grpc_out=gen --go-grpc_opt=paths=source_relative \
  proto/demo/v1/order.proto
```

| 旗標 | 作用 |
|---|---|
| `-I` / `--proto_path` | import 的搜尋根目錄。`import "demo/v1/order.proto"` 會在這些目錄下找。要編譯的檔案也必須位於其中之一。 |
| `--go_out=DIR` | 執行 `protoc-gen-go`，輸出到 `DIR`。 |
| `--go_opt=OPT` | 傳給 `protoc-gen-go` 的選項，可以重複。 |
| `--go-grpc_out` / `--go-grpc_opt` | 同上，對應 `protoc-gen-go-grpc`。 |
| `--plugin=protoc-gen-NAME=PATH` | 指定外掛的路徑，不從 `PATH` 找。 |
| `--descriptor_set_out=FILE` | 把解析結果寫成 `FileDescriptorSet`（二進位），供其他工具使用。 |

protoc 的缺點是：每台機器都要有同版本的 protoc 與外掛、`-I` 要寫對、第三方 `.proto`（例如 `buf/validate/validate.proto`）要自己下載並加進 `-I`。這些就是 buf 要解決的問題。

### protoc-gen-go 的選項

protoc-gen-go 必須知道每個 `.proto` 檔對應的 Go import 路徑。來源有兩個，至少要有一個：

1. `.proto` 檔裡的 `option go_package = "example.com/demo/gen/demo/v1;demov1";`（分號後是 package 名稱，可省略）。
2. 命令列的 `M` 選項：`--go_opt=Mdemo/v1/order.proto=example.com/demo/gen/demo/v1`。

兩者都沒有時，外掛會拒絕產生（見[常見錯誤](#常見錯誤)）。buf 的 managed mode 可以代為設定，`.proto` 檔就不用寫 `go_package`。

輸出路徑由 `paths` 決定：

| 選項 | 輸出位置 | 例：`demo/v1/order.proto`，`go_package` 為 `example.com/demo/gen/demo/v1`，`out` 為 `gen` |
|---|---|---|
| `paths=import`（預設） | 依 Go import 路徑 | `gen/example.com/demo/gen/demo/v1/order.pb.go` |
| `paths=source_relative` | 依 `.proto` 檔的相對路徑 | `gen/demo/v1/order.pb.go` |
| `module=example.com/demo/gen` | 依 import 路徑，但去掉這個前綴 | `gen/demo/v1/order.pb.go` |

當輸出目錄就是某個 Go module 裡的資料夾時，`source_relative` 或 `module=` 都能讓檔案落在正確的位置。差別在於 `source_relative` 要求目錄結構和 `.proto` 的路徑一致，`module=` 則依 `go_package` 擺放。

### protoc-gen-go-grpc 的選項

- `paths`、`module`、`M`：和 protoc-gen-go 相同，兩個外掛要用同樣的設定，檔案才會在同一個目錄。
- `require_unimplemented_servers`（預設 `true`）：產生的 server 介面要求實作者嵌入 `Unimplemented<Service>Server`。好處是 `.proto` 新增 RPC 後，還沒實作它的 server 仍能編譯，呼叫時回 `Unimplemented`。設成 `false` 則不要求嵌入。

完整清單見 [protoc-gen-go-grpc README](https://github.com/grpc/grpc-go/blob/master/cmd/protoc-gen-go-grpc/README.md) 與 [Go 產生程式碼說明](https://protobuf.dev/reference/go/go-generated/)。

## buf 的基本概念

| 名詞 | 意義 |
|---|---|
| **module** | 一組 `.proto` 檔，有一個根目錄，import 路徑都相對於它（相當於 protoc 的一個 `-I`）。 |
| **workspace** | 一個 `buf.yaml` 管理的一或多個 module。v2 設定檔把 module 列在 `modules:` 下。 |
| **buf.yaml** | module 與 workspace 的設定：module 的位置、依賴、lint 與 breaking 規則。 |
| **buf.gen.yaml** | 產生程式碼的設定：外掛、輸出目錄、managed mode、輸入。 |
| **buf.lock** | 依賴的固定版本（commit 與 digest），由 `buf dep update` 寫入，不要手動修改。 |
| **input** | 指令要處理的來源：本機目錄、git repository、BSR module、image 檔等。沒有指定時是目前目錄。 |
| **image** | 編譯結果（`FileDescriptorSet` 加上 buf 的資訊），可以存成檔案，給 breaking 比較或其他工具使用。 |

`buf.yaml`、`buf.gen.yaml`、`buf.lock` 放在同一層，通常是 repository 根目錄（或後端子目錄），buf 從目前目錄讀取它們。

## 建議的目錄結構

buf 建議的結構（見 [Files and packages](https://buf.build/docs/reference/protobuf-files-and-packages/) 與 [style guide](https://buf.build/docs/best-practices/style-guide/)）：

```text
<repo>/
├── buf.yaml
├── buf.gen.yaml
├── buf.lock
├── proto/                      # module 根目錄：只放 .proto 檔
│   └── acme/
│       ├── weather/v1/
│       │   ├── weather.proto   # package acme.weather.v1
│       │   └── forecast.proto  # 同一目錄，同一 package
│       └── billing/v1/
│           └── invoice.proto   # package acme.billing.v1
└── gen/                        # 產生的程式碼，和來源分開
    └── acme/weather/v1/weather.pb.go
```

這個結構背後的規則，大多是 lint 的 `MINIMAL` 類別會檢查的：

- **目錄與 package 一致**：`acme.weather.v1` 放在 `acme/weather/v1/`（`PACKAGE_DIRECTORY_MATCH`）。import 路徑、package 名稱、Go 的輸出路徑因此都能互相推導。
- **一個目錄只放一個 package**（`DIRECTORY_SAME_PACKAGE`），一個 package 也只放在一個目錄（`PACKAGE_SAME_DIRECTORY`）。
- **package 以版本結尾**（`PACKAGE_VERSION_SUFFIX`，`STANDARD` 類別）：`v1`、`v1beta1`、`v2`。不相容的修改改用新版本，不必改舊的。
- **package 前綴用組織或專案名稱**（`acme`），避免和其他 module 撞名。
- **來源與產生的程式碼分開**：產生的目錄可以整個清空重建（`clean: true`），不會刪到 `.proto` 檔。
- **module 根目錄不要是 repository 根目錄**：放在 `proto/` 底下，buf 就不會掃到其他無關的 `.proto` 檔（例如 vendor 或測試資料）。

## buf 指令

以下範例在一個練習用 module 執行。它的 `buf.yaml` 如下：

```yaml
version: v2
modules:
  - path: proto
lint:
  use: [STANDARD]
breaking:
  use: [FILE]
```

### buf config：建立與查看設定

```bash
buf config init                                  # 在目前目錄建立 buf.yaml
buf config ls-lint-rules --configured-only       # 列出 buf.yaml 啟用的 lint 規則
buf config ls-breaking-rules --configured-only   # 列出啟用的 breaking 規則
buf config ls-modules                            # 列出 workspace 的 module
buf config migrate                               # 把 v1 的 buf.yaml / buf.gen.yaml / buf.lock 轉成 v2
```

`buf config init` 產生的檔案（沒有 `modules:`，表示目前目錄就是 module 根目錄）：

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

`ls-lint-rules` 的輸出列出每條規則屬於哪些類別：

```text
ID                                CATEGORIES                DEFAULT  PURPOSE
DIRECTORY_SAME_PACKAGE            MINIMAL, BASIC, STANDARD  *        Checks that all files in a given directory are in the same package.
PACKAGE_DEFINED                   MINIMAL, BASIC, STANDARD  *        Checks that all files have a package defined.
PACKAGE_DIRECTORY_MATCH           MINIMAL, BASIC, STANDARD  *        Checks that all files are in a directory that matches their package name.
```

### buf build：編譯

```bash
buf build                      # 只編譯、檢查語法與 import，不輸出
buf build -o image.binpb       # 把 image 寫成檔案（副檔名決定格式：binpb、json、txtpb、yaml）
buf build --as-file-descriptor-set -o fds.binpb   # 輸出標準的 FileDescriptorSet，給 protoc 生態的工具用
buf ls-files                   # 列出 module 的 .proto 檔
```

`buf build` 是其他指令的基礎：lint、breaking、generate 都先在內部編譯。只想確認檔案能不能編譯時，它最快。

### buf format：格式化

```bash
buf format -d                  # 顯示 diff，不改檔案
buf format -w                  # 直接改寫檔案
buf format -d --exit-code      # 有差異時以非 0 結束，適合放在檢查流程
```

`buf format -d` 的輸出範例（把寫在一行的 message 展開）：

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

格式是固定的，沒有選項可以調整，所以不同人改出來的檔案格式都一樣。

### buf lint：規則檢查

```bash
buf lint                               # 依 buf.yaml 的 lint 設定檢查
buf lint --path proto/demo/v1          # 只檢查部分檔案
buf lint --error-format json           # 輸出格式：text、json、msvs、junit、github-actions…
```

有違規時列出位置與說明，並以 **exit code 100** 結束：

```text
proto/demo/v1/order.proto:14:3:Enum value name "PENDING" should be prefixed with "STATUS_".
proto/demo/v1/order.proto:14:3:Enum zero value name "PENDING" should be suffixed with "_UNSPECIFIED".
proto/demo/v1/order.proto:15:3:Enum value name "PAID" should be prefixed with "STATUS_".
```

**類別**由寬到嚴：`MINIMAL`（檔案與 package 的結構）、`BASIC`（再加上命名風格）、`STANDARD`（再加上版本後綴、enum 零值、RPC request/response 命名等，buf 的預設）。另外有預設不啟用的類別，例如 `COMMENTS`（要求 message、欄位、RPC 等都要有註解）。

**調整規則**（在 buf.yaml 的 `lint:` 下）：

```yaml
lint:
  use: [STANDARD]
  except: [ENUM_VALUE_PREFIX]          # 整個 module 不用這條規則
  ignore: [proto/legacy]               # 這些路徑不檢查
  ignore_only:
    ENUM_ZERO_VALUE_SUFFIX: [proto/legacy/v1/old.proto]   # 這條規則不檢查這些路徑
  enum_zero_value_suffix: _UNSPECIFIED # 部分規則可以調參數
```

**和語法有關的部分：忽略註解。** 在元素上方寫 `// buf:lint:ignore <規則 ID>`，只忽略這一處。v2 預設允許，可以用 `disallow_comment_ignores: true` 關閉：

```proto
// buf:lint:ignore ENUM_VALUE_PREFIX
enum Status {
  STATUS_UNSPECIFIED = 0;
  PENDING = 1;
}
```

### buf breaking：相容性檢查

把目前的檔案和「比較對象」（`--against`）比較，找出會讓舊的呼叫端或產生的程式碼壞掉的修改。

```bash
buf breaking --against '.git#branch=main'                 # 和本機 git 的 main 分支比較
buf breaking --against '.git#ref=HEAD~1'                  # 和某個 commit 比較
buf breaking --against '.git#ref=main,subdir=backend'     # buf.yaml 不在 repo 根目錄時，指定子目錄
buf breaking --against image.binpb                        # 和之前 buf build 存下的 image 比較
buf breaking --against-registry                           # 和 BSR 上發布的最新版本比較
```

`.git#...` 會從本機的 `.git` clone 出那個 ref，所以 ref 必須存在於本機（CI 的淺層 clone 要 `fetch-depth: 0` 或另外 fetch）。

範例：刪掉欄位 `trade_no`、把 `id` 改名為 `order_id`、把 `status` 從 enum 改成 `int32`。在 `FILE` 規則下：

```text
proto/demo/v1/order.proto:12:1:Previously present field "2" with name "trade_no" on message "Order" was deleted.
proto/demo/v1/order.proto:13:3:Field "1" with name "order_id" on message "Order" changed option "json_name" from "id" to "orderId".
proto/demo/v1/order.proto:13:10:Field "1" on message "Order" changed name from "id" to "order_id".
proto/demo/v1/order.proto:14:3:Field "3" with name "status" on message "Order" changed type from "enum" to "int32".
```

同樣的修改在 `WIRE` 規則下只剩兩條，因為改名不影響二進位格式：

```text
proto/demo/v1/order.proto:12:1:Previously present field "2" with name "trade_no" on message "Order" was deleted without reserving the number "2".
proto/demo/v1/order.proto:14:3:Field "3" with name "status" on message "Order" changed type from "enum" to "int32". See https://developers.google.com/protocol-buffers/docs/proto3#updating for wire compatibility rules.
```

**類別**由嚴到寬：

| 類別 | 保護的對象 | 適用情境 |
|---|---|---|
| `FILE` | 產生的程式碼（以檔案為單位）、JSON、二進位格式 | 預設。產生的程式碼會被其他程式 import 時 |
| `PACKAGE` | 同上，但允許在同一 package 內的檔案之間搬移型別 | 產生的程式碼以 package 為單位（例如 Go）時 |
| `WIRE_JSON` | 二進位格式與 JSON | 只關心傳輸，而且有用 JSON |
| `WIRE` | 只有二進位格式 | 只關心傳輸 |

有違規時同樣以 exit code 100 結束。`except`、`ignore`、`ignore_only` 的用法和 lint 相同。

### 其他指令

| 指令 | 用途 |
|---|---|
| `buf convert --type demo.v1.Order --from x.json --to x.binpb` | 在二進位、JSON、text 格式之間轉換一個 message。加 `--validate` 會套用 protovalidate 規則。 |
| `buf curl` | 呼叫 gRPC / Connect 端點，類似 grpcurl。 |
| `buf export -o DIR` | 把 module（含依賴）的 `.proto` 檔複製到一個目錄，例如給 protoc 使用。 |
| `buf stats` | 統計檔案、message、RPC 數量。 |
| `buf dep update` / `prune` / `graph` | 依賴管理，見[依賴與 BSR](#依賴與-bsr)。 |
| `buf lsp` | 編輯器用的 language server（VS Code 的 Buf 擴充套件會用到）。 |

`buf convert --validate` 的範例，`size` 超出規則時：

```text
$ echo '{"page":1,"size":500}' | buf convert --type slotdemo.common.v1.PageRequest --from -#format=json --to -#format=json --validate
Failure: --from: validation error: size: must be greater than or equal to 0 and less than or equal to 100
```

## buf.gen.yaml 與程式碼產生

`buf generate` 讀取 buf.gen.yaml，編譯輸入，再依序執行每個外掛。

```bash
buf generate                                 # 用目前目錄的 buf.gen.yaml
buf generate --template other.gen.yaml       # 用另一份設定
buf generate --path proto/demo/v1            # 只產生部分檔案
buf generate --clean                         # 產生前清空輸出目錄（同設定檔的 clean: true）
buf generate -o build                        # 所有 out 目錄前面再加上 build/
```

### 設定檔欄位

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

| 欄位 | 作用 |
|---|---|
| `clean` | 產生前刪除各外掛的 `out` 目錄。刪除或改名的 `.proto` 不會留下舊的產生檔。`out` 目錄裡不要放手寫的檔案。 |
| `managed` | managed mode，見下一節。 |
| `plugins[].local` | 本機外掛。可以是名稱（`protoc-gen-go`，從 `PATH` 找）、路徑，或指令陣列（如上，用 `go run` 固定版本）。 |
| `plugins[].remote` | BSR 上的外掛，例如 `buf.build/protocolbuffers/go`，可加 `:v版本`。在 BSR 執行，本機不用安裝，但需要網路。 |
| `plugins[].protoc_builtin` | protoc 內建的產生器（例如 `java`、`python`），需要本機有 protoc。 |
| `plugins[].out` | 輸出目錄，相當於 `--go_out`。 |
| `plugins[].opt` | 外掛選項，相當於 `--go_opt`。可以是字串或清單。 |
| `plugins[].include_imports` / `include_wkt` | 連同 import 的檔案（及 well-known types）一起產生。Go 通常不需要，因為依賴的套件各自提供產生好的程式碼。 |
| `plugins[].strategy` | `directory`（預設，每個目錄呼叫一次外掛）或 `all`（全部一次）。 |
| `inputs` | 要產生的來源，可以是 `directory`、`git_repo`、`module`（BSR）等。省略時是目前目錄的 workspace。 |

### managed mode

managed mode 讓 buf 在產生時自動設定 file option，`.proto` 檔就不必寫各語言的 `option`（例如 `go_package`）。對 Go 最重要的是 `go_package_prefix`：

- `go_package` = 前綴 + `/` + 檔案所在目錄。
- package 名稱取目錄最後兩段（最後一段是版本時），例如 `demo/v1` 會產生 `package demov1`。

實際比較：

**沒有 managed mode，`.proto` 也沒寫 `go_package`**，外掛直接失敗：

```text
protoc-gen-go: unable to determine Go import path for "demo/v1/order.proto"

Please specify either:
	• a "go_package" option in the .proto source file, or
	• a "M" argument on the command line.
```

**開啟 managed mode，`paths=source_relative`**：

```text
gen/demo/v1/order.pb.go          // package demov1
gen/demo/v1/order_grpc.pb.go     // package demov1
```

**開啟 managed mode，改成 `paths=import`**，檔案依 import 路徑擺放：

```text
gen/example.com/demo/gen/demo/v1/order.pb.go
gen/example.com/demo/gen/demo/v1/order_grpc.pb.go
```

`managed.disable` 可以排除某些檔案或 module。最常見的是排除 BSR 依賴：依賴的套件已經在它自己的 `go_package` 發布了產生好的程式碼，不應該被改指到你的前綴下：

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

## 依賴與 BSR

在 buf.yaml 宣告依賴，buf 會從 BSR 下載，並把版本固定在 buf.lock：

```yaml
# buf.yaml
deps:
  - buf.build/bufbuild/protovalidate
```

```bash
buf dep update      # 解析 deps，寫入或更新 buf.lock
buf dep prune       # 從 buf.lock 移除沒用到的依賴
buf dep graph       # 印出依賴圖（DOT 格式）
```

`buf dep update` 產生的 buf.lock：

```yaml
# Generated by buf. DO NOT EDIT.
version: v2
deps:
  - name: buf.build/bufbuild/protovalidate
    commit: 474a40234d2e4b0b8fb926d19160f307
    digest: b5:a6b4f095704eaafb025aedc5268b0f2c539a5d43a9b6474d9d7672d6bb66adfa8cdd388e274ddd84ba9c7d6ac429605deded6f629c8c5b6a883e1d38433503e1
```

- 宣告了但沒有任何 `.proto` import 時，buf 會警告 `declared in your buf.yaml deps but is unused`。
- buf.lock 要 commit。其他人和 CI 會用同一個 commit，結果才會一致。
- 下載的 module 存在 buf 的快取（`~/.cache/buf`，Windows 為 `%LocalAppData%\buf`），不會放進 repository。

**和語法有關的部分。** 依賴提供的檔案用它在 module 裡的路徑 import，例如 protovalidate：

```proto
import "buf/validate/validate.proto";
```

buf 會在依賴中找到它。用 protoc 時則要自己下載這些檔案，並加進 `-I`（或用 `buf export` 匯出）。

protovalidate 本身不產生程式碼：它的規則寫成欄位 option，`protoc-gen-go` 會把它們保留在產生的描述資訊中，由執行期的函式庫（Go 是 `buf.build/go/protovalidate`）讀取並檢查。

## 本專案的配置

本專案把 buf 設定放在後端目錄 `app/backend/`，對應建議的結構：

```text
app/backend/
├── buf.yaml            # module：proto/、依賴 protovalidate、lint STANDARD、breaking FILE
├── buf.gen.yaml        # 用 go run 固定版本執行兩個外掛，輸出到 pkg/pb
├── buf.lock
├── proto/              # module 根目錄
│   └── slotdemo/       # package 前綴 = 專案名稱
│       ├── common/v1/page.proto                       # slotdemo.common.v1：多個服務共用
│       ├── auth/v1/user.proto                         # slotdemo.auth.v1
│       ├── game/v1/{round,player,settings}.proto      # slotdemo.game.v1
│       └── payment/v1/{order,report,reconciliation}.proto
└── pkg/pb/             # 產生的 Go 程式碼，位於 Go module slotdemo/pkg 中
    └── slotdemo/auth/v1/{user.pb.go,user_grpc.pb.go}  # Go package authv1
```

buf.yaml：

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

buf.gen.yaml：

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

這些設定的效果：

- **一個服務一個 package**：`slotdemo.<服務>.v1` 放在 `proto/slotdemo/<服務>/v1/`。共用的 message 放在 `slotdemo.common.v1`。
- **`.proto` 檔沒有 `go_package`**：由 managed mode 以 `slotdemo/pkg/pb` 為前綴推導。`proto/slotdemo/auth/v1/user.proto` 的 import 路徑是 `slotdemo/pkg/pb/slotdemo/auth/v1`，package 名稱是 `authv1`。
- **`paths=source_relative` 加上 `out: pkg/pb`**：產生的檔案位置和 `.proto` 的目錄一致，剛好落在 Go module `slotdemo/pkg` 的 `pb/` 底下，所以 import 路徑和檔案位置對得上。
- **`clean: true`**：`pkg/pb` 只放產生的程式碼，每次重建。手寫的輔助程式放在別的 package（`pkg/pbx`）。
- **protovalidate 排除在 managed mode 外**：它的 Go 程式碼由 `buf.build/go/protovalidate` 相關套件提供，不在 `pkg/pb`。
- **外掛用 `go run` 固定版本**：不需要安裝 buf、protoc 或外掛，只要有 Go。buf 本身也用 `go run github.com/bufbuild/buf/cmd/buf@v1.76.0` 執行。
- **產生的程式碼會 commit**：建置 Go 服務時不需要任何 Protobuf 工具。
- **breaking 和 git 比較**：buf.yaml 在 `app/backend`，所以比較對象寫成 `'../../.git#ref=main,subdir=app/backend'`（從 `app/backend` 執行，指向 repo 根目錄的 `.git`）。

## 常見錯誤

| 訊息 | 原因與解法 |
|---|---|
| `unable to determine Go import path for "x.proto"` | `.proto` 沒有 `go_package`，也沒有 `M` 選項或 managed mode。開啟 managed mode 並設定 `go_package_prefix`，或在檔案寫 `go_package`。 |
| `protoc-gen-go: program not found or is not executable` | protoc 在 `PATH` 找不到外掛。確認 `$GOBIN` 在 `PATH` 上，或在 buf.gen.yaml 改用 `go run` 指令陣列。 |
| `import "buf/validate/validate.proto": file does not exist` | 依賴不在 buf.yaml 的 `deps`，或 buf.lock 沒有它。加進 `deps` 後執行 `buf dep update`。用 protoc 時要把它加進 `-I`。 |
| `declared in buf.yaml deps but not present in buf.lock; run "buf dep update"` | 改了 `deps` 但沒有更新 buf.lock。執行 `buf dep update`。 |
| `could not clone file://.../.git ... couldn't find remote ref main` | `buf breaking --against '.git#branch=main'` 的 ref 在本機不存在。先 `git fetch`，或改用存在的 ref（`ref=HEAD~1`、commit SHA）。 |
| lint / breaking 結束碼 100 | 有違規，不是工具故障。依訊息修正，或用 `except` / `ignore` / 忽略註解調整。 |
| 兩個外掛的檔案落在不同目錄 | 兩個外掛的 `paths` / `module` 選項不一致。兩者要用同樣的設定。 |
| `.pb.go` 的 import 路徑錯誤，或 package 名稱不對 | `go_package_prefix` 和 Go module 路徑對不上。前綴要等於「Go module 路徑 + `out` 在 module 中的子目錄」。 |

## 參考資料

**protoc 與 Go 外掛**

- [protoc 安裝](https://protobuf.dev/installation/) · [protoc releases](https://github.com/protocolbuffers/protobuf/releases)
- [Go 產生程式碼說明](https://protobuf.dev/reference/go/go-generated/)（`go_package`、`M`、`paths`、`module`）· [Go FAQ](https://protobuf.dev/reference/go/faq/)
- [protoc-gen-go](https://pkg.go.dev/google.golang.org/protobuf/cmd/protoc-gen-go) · [protobuf-go repository](https://github.com/protocolbuffers/protobuf-go)
- [protoc-gen-go-grpc](https://pkg.go.dev/google.golang.org/grpc/cmd/protoc-gen-go-grpc) · [protoc-gen-go-grpc 選項](https://github.com/grpc/grpc-go/blob/master/cmd/protoc-gen-go-grpc/README.md)
- [外掛協定：pluginpb（CodeGeneratorRequest / Response）](https://pkg.go.dev/google.golang.org/protobuf/types/pluginpb)
- [gRPC Go quickstart](https://grpc.io/docs/languages/go/quickstart/)（protoc 加兩個外掛的完整範例）

**buf：入門與設定檔**

- [Introduction](https://buf.build/docs/cli/) · [安裝](https://buf.build/docs/cli/installation/) · [Quickstart](https://buf.build/docs/generate/tutorial/)
- [Modules 與 workspaces](https://buf.build/docs/cli/modules-workspaces/) · [Files and packages](https://buf.build/docs/reference/protobuf-files-and-packages/) · [Style guide](https://buf.build/docs/best-practices/style-guide/)
- [buf.yaml](https://buf.build/docs/configuration/v2/buf-yaml/) · [buf.gen.yaml](https://buf.build/docs/configuration/v2/buf-gen-yaml/) · [buf.lock](https://buf.build/docs/configuration/v2/buf-lock/)
- [Inputs](https://buf.build/docs/reference/inputs/) · [Images](https://buf.build/docs/reference/images/) · [遷移到 v2 設定檔](https://buf.build/docs/migration-guides/migrate-v2-config-files/)

**buf：功能**

- [產生程式碼](https://buf.build/docs/generate/) · [Managed mode](https://buf.build/docs/generate/managed-mode/) · [Remote plugins](https://buf.build/docs/bsr/remote-plugins/) · [外掛清單](https://buf.build/plugins)
- [Lint](https://buf.build/docs/lint/) · [Lint quickstart](https://buf.build/docs/lint/quickstart/) · [Lint 規則與類別](https://buf.build/docs/lint/rules/)
- [Breaking change](https://buf.build/docs/breaking/) · [Breaking 規則與類別](https://buf.build/docs/breaking/rules/)
- [格式化](https://buf.build/docs/format/)
- [BSR](https://buf.build/docs/bsr/) · [依賴管理](https://buf.build/docs/bsr/module/dependency-management/)

**buf：指令參考**

- [buf build](https://buf.build/docs/reference/cli/buf/build/) · [buf format](https://buf.build/docs/reference/cli/buf/format/) · [buf lint](https://buf.build/docs/reference/cli/buf/lint/) · [buf breaking](https://buf.build/docs/reference/cli/buf/breaking/) · [buf generate](https://buf.build/docs/reference/cli/buf/generate/)
- [buf config init](https://buf.build/docs/reference/cli/buf/config/init/) · [buf config ls-lint-rules](https://buf.build/docs/reference/cli/buf/config/ls-lint-rules/)
- [buf dep update](https://buf.build/docs/reference/cli/buf/dep/update/) · [buf dep prune](https://buf.build/docs/reference/cli/buf/dep/prune/) · [buf dep graph](https://buf.build/docs/reference/cli/buf/dep/graph/)
- [buf convert](https://buf.build/docs/reference/cli/buf/convert/) · [buf curl](https://buf.build/docs/reference/cli/buf/curl/) · [buf export](https://buf.build/docs/reference/cli/buf/export/) · [buf stats](https://buf.build/docs/reference/cli/buf/stats/)

**protovalidate（BSR 依賴的例子）**

- [protovalidate](https://protovalidate.com/) · [BSR module](https://buf.build/bufbuild/protovalidate) · [protovalidate-go](https://github.com/bufbuild/protovalidate-go)
