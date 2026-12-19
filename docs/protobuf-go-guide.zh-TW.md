# Go 的 Protobuf 與 gRPC 程式碼產生

[English](protobuf-go-guide.md) | 繁體中文

這份說明介紹本 repo 如何把 `.proto` 檔轉成 Go 程式碼，內容包括使用的工具、每個設定檔的用途，以及逐步新增或修改 RPC 的方法。每一節都附上官方規則的連結，完整清單整理在[參考資料](#參考資料)。內部 API 的設計決定（只用 unary、錯誤、內部 token、連接埠）見 [07-protocol.zh-TW.md](07-protocol.zh-TW.md#內部-grpc-api)。

## 目錄

- [組成元件](#組成元件)
- [檔案位置](#檔案位置)
- [設定檔](#設定檔)
- [教學 新增一個 RPC](#教學-新增一個-rpc)
- [撰寫 proto 檔](#撰寫-proto-檔)
- [產生的 Go 程式碼](#產生的-go-程式碼)
- [修改 API 而不影響呼叫端](#修改-api-而不影響呼叫端)
- [CI 檢查的項目](#ci-檢查的項目)
- [疑難排解](#疑難排解)
- [參考資料](#參考資料)

## 組成元件

`.proto` 檔是合約，定義 message 與 service（RPC）。工具讀取它，為各語言產生程式碼。以 Go 來說，流程如下：

```mermaid
flowchart LR
  proto[".proto 檔<br/>app/backend/proto"] --> buf["buf<br/>（編譯器 + format、lint、breaking）"]
  buf --> pgo["protoc-gen-go<br/>message、enum"]
  buf --> pgrpc["protoc-gen-go-grpc<br/>client、server"]
  pgo --> pb["*.pb.go"]
  pgrpc --> grpcpb["*_grpc.pb.go"]
  pb & grpcpb --> dir["app/backend/pkg/pb<br/>（commit 進 repo）"]
```

| 元件 | 用途 | 本 repo 的版本 |
|---|---|---|
| [buf](https://buf.build/docs/cli/) | 編譯 `.proto` 檔並執行 plugin。它取代 `protoc` 和冗長的命令列，並提供格式化、lint 規則與 breaking change 檢查。 | v1.76.0 |
| [protoc-gen-go](https://pkg.go.dev/google.golang.org/protobuf/cmd/protoc-gen-go) | 產生 message 與 enum 型別（`*.pb.go`）的 plugin，屬於 [protobuf-go](https://github.com/protocolbuffers/protobuf-go)。 | v1.36.12 |
| [protoc-gen-go-grpc](https://pkg.go.dev/google.golang.org/grpc/cmd/protoc-gen-go-grpc) | 為每個 service 產生 client 與 server 程式碼（`*_grpc.pb.go`）的 plugin，屬於 grpc-go。 | v1.6.2 |
| [protovalidate](https://protovalidate.com/) | 寫在 `.proto` 檔裡的欄位規則（長度、範圍、enum），在執行時檢查。它不是程式碼產生器，而是一個 buf 依賴加上一個 Go 函式庫。 | `buf.build/go/protovalidate` v1.4.1 |
| [grpc-go](https://pkg.go.dev/google.golang.org/grpc) | 產生的程式碼所呼叫的執行期函式庫。go-framework 的 `grpcserver` 與 `grpcx` 包裝了它。 | v1.86.0 |

**為什麼用 buf 而不是 protoc。** 使用 `protoc` 時，每台機器都需要同一版的 `protoc` 執行檔、`PATH` 上有同樣的 plugin，還要在命令列寫出 import 路徑。buf 從兩個 YAML 檔讀取設定，自己下載 protovalidate 之類的依賴，並用同一個工具檢查格式、lint 與 breaking change。見 [buf 的 quickstart](https://buf.build/docs/generate/tutorial/)。

**不需要安裝任何東西。** `task backend:proto` 以 `go run github.com/bufbuild/buf/cmd/buf@v1.76.0` 執行 buf，buf.gen.yaml 也以同樣方式、固定版本執行兩個 plugin。任何裝了 Go 的機器都會產生一模一樣的程式碼。本 repo 執行 wire 與 golangci-lint 也是這個做法。

## 檔案位置

```text
app/backend/
├── buf.yaml            # module：.proto 檔的位置、依賴、lint 與 breaking 規則
├── buf.gen.yaml        # 程式碼產生：plugin、輸出目錄、managed mode
├── buf.lock            # 依賴的固定版本（由 buf 寫入，不要手動修改）
├── proto/              # 原始檔：一個 buf module
│   └── slotdemo/
│       ├── common/v1/page.proto          # 多個服務共用的 message
│       ├── auth/v1/user.proto            # package slotdemo.auth.v1
│       ├── game/v1/{round,player,settings}.proto
│       └── payment/v1/{order,report,reconciliation}.proto
└── pkg/pb/             # 只放產生的 Go 程式碼（commit 進 repo）
    └── slotdemo/auth/v1/
        ├── user.pb.go        # message 與 enum（protoc-gen-go）
        └── user_grpc.pb.go   # UserServiceClient / UserServiceServer（protoc-gen-go-grpc）
```

- 一個服務的 API 是 package `slotdemo.<service>.v1`，放在目錄 `proto/slotdemo/<service>/v1/`。目錄必須和 package 一致（lint 規則 `PACKAGE_DIRECTORY_MATCH`）。
- Go 的 import 路徑是 `slotdemo/pkg/pb/slotdemo/<service>/v1`，Go package 名稱是 `<service>v1`，例如 `authv1`。兩者都由 buf 的 managed mode 推導，所以 `.proto` 檔裡沒有 `option go_package`。
- **產生的程式碼會 commit 進 repo。** 這樣 `go build` 與 Docker 建置都不需要 buf，review 時也看得到 `.proto` 的修改如何改變 Go API。`pkg/pb` 和 `proto/` 產生的結果不一致時，CI 會失敗。
- 在產生的 message 與服務自己的型別之間轉換的輔助函式（分頁、時間）放在 `pkg/pbx`，不放在 `pkg/pb`，因為產生程式碼前會先清空 `pkg/pb`。

## 設定檔

### buf.yaml：module

```yaml
version: v2
modules:
  - path: proto                          # .proto 檔所在；import 路徑相對於它
deps:
  - buf.build/bufbuild/protovalidate     # buf/validate/validate.proto，來自 Buf Schema Registry
lint:
  use: [STANDARD]                        # buf 建議的規則集
breaking:
  use: [FILE]                            # 最嚴格的一組：連會破壞產生的 Go 程式碼的修改也抓得到
```

- `modules[].path`：import 路徑的根目錄。`import "slotdemo/common/v1/page.proto";` 對應到 `proto/slotdemo/common/v1/page.proto`。
- `deps`：來自 [Buf Schema Registry](https://buf.build/bufbuild/protovalidate) 的 module。buf 會下載它們，並把版本固定在 `buf.lock`。要升級時執行 `buf dep update`。`google/protobuf/timestamp.proto` 之類的 well-known type 是內建的，不需要依賴。
- `lint.use`：規則集。`STANDARD` 包含 `MINIMAL` 與 `BASIC`，再加上命名規則。可以用 `except` 或 `ignore` 調整，但本 repo 直接使用整組規則。
- `breaking.use`：`FILE` 會抓出所有在 wire、JSON 或產生的程式碼層面破壞呼叫端的修改，包括把 message 移到另一個檔案。較寬鬆的有 `PACKAGE`、`WIRE_JSON` 與 `WIRE`。

官方規則：[buf.yaml 參考](https://buf.build/docs/configuration/v2/buf-yaml/)、[lint 規則與分類](https://buf.build/docs/lint/rules/)、[breaking 規則與分類](https://buf.build/docs/breaking/rules/)、[依賴管理](https://buf.build/docs/bsr/module/dependency-management/)、[buf.lock](https://buf.build/docs/configuration/v2/buf-lock/)。

### buf.gen.yaml：程式碼產生

```yaml
version: v2
clean: true                              # 產生前先清空輸出目錄
managed:
  enabled: true
  override:
    - file_option: go_package_prefix
      value: slotdemo/pkg/pb             # go_package = slotdemo/pkg/pb/<目錄>;<名稱>v1
  disable:
    - file_option: go_package            # 保留 protovalidate 自己的 go_package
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

- `clean: true`：刪除或改名的 `.proto` 檔不會留下過期的 `.pb.go`。
- **Managed mode** 會設定原本要在每個 `.proto` 檔重複寫的 file option。這裡只設定 `go_package`，由 `go_package_prefix` 加上檔案所在目錄組成。`disable` 那一項保留 protovalidate 自己的 Go package（`buf.build/gen/go/...`，Go 函式庫 import 的就是它），否則 managed mode 會把它也指向 `pkg/pb`。
- `local`：執行 plugin 的指令。用 `go run ...@版本` 就能固定版本，又不用安裝。另一個做法是 remote plugin（`remote: buf.build/protocolbuffers/go`），在 Buf Schema Registry 上執行。
- `opt: paths=source_relative`：輸出檔放在和 `.proto` 檔相同的相對位置（相對於 `out`）。`proto/slotdemo/auth/v1/user.proto` 會產生 `pkg/pb/slotdemo/auth/v1/user.pb.go`。預設值 `paths=import` 則會依 Go import 路徑擺放。
- 保留 protoc-gen-go-grpc 的預設 `require_unimplemented_servers=true`。server 必須嵌入 `Unimplemented<Service>Server`，因此在 `.proto` 檔新增 RPC 時，還沒實作它的 server 不會編譯失敗。

官方規則：[buf.gen.yaml 參考](https://buf.build/docs/configuration/v2/buf-gen-yaml/)、[managed mode](https://buf.build/docs/generate/managed-mode/)、[inputs](https://buf.build/docs/reference/inputs/)、[Go 產生程式碼說明（`paths`、`go_package`）](https://protobuf.dev/reference/go/go-generated/)、[protoc-gen-go-grpc 選項](https://github.com/grpc/grpc-go/blob/master/cmd/protoc-gen-go-grpc/README.md)。

### Task

| Task | 執行內容 |
|---|---|
| `task backend:proto` | `buf format -w`（把檔案改寫成 buf 的格式）、`buf lint`、`buf generate` |
| `task backend:proto:breaking` | `buf breaking --against '../../.git#ref=main,subdir=app/backend'`；`AGAINST=<ref>` 可改和其他分支或 commit 比較 |

`backend:proto` 每次都會執行，即使 `.proto` 檔沒有改，所以也能修復被手動修改或合併錯誤的 `pkg/pb`。CLI 參考：[buf format](https://buf.build/docs/reference/cli/buf/format/)、[buf lint](https://buf.build/docs/reference/cli/buf/lint/)、[buf generate](https://buf.build/docs/reference/cli/buf/generate/)、[buf breaking](https://buf.build/docs/reference/cli/buf/breaking/)。

## 教學 新增一個 RPC

範例在 auth 的 `UserService` 新增 `CountUsers`，計算某個狀態的會員數。這只是範例，repo 裡沒有這個 RPC。

### 1. 撰寫合約

在 `app/backend/proto/slotdemo/auth/v1/user.proto`：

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

- 每個 RPC 都有自己的 `<Rpc>Request` 與 `<Rpc>Response`，再小也一樣。lint 會要求這點（`RPC_REQUEST_STANDARD_NAME`、`RPC_RESPONSE_STANDARD_NAME`、`RPC_REQUEST_RESPONSE_UNIQUE`），以後新增欄位才不會影響其他 RPC。
- 欄位規則由 server 在 handler 執行前檢查，見[欄位驗證](#欄位驗證)。
- 註解會成為產生的程式碼的 Go doc 註解。用英文寫給呼叫端看：這個 RPC 做什麼、會以哪些 code 拒絕。

### 2. 產生程式碼

```bash
task backend:proto
git status app/backend/pkg/pb      # user.pb.go 與 user_grpc.pb.go 有變動
```

`UserServiceClient` 現在有 `CountUsers` 了。`UnimplementedUserServiceServer` 會以 `Unimplemented` 回應它，所以 handler 還沒寫之前 auth 仍能編譯。

### 3. 實作 server

auth 的 handler 在 `app/backend/auth/internal/handler/users_grpc.go`。它嵌入產生的基底型別，並自行註冊：

```go
type usersServer struct {
	authv1.UnimplementedUserServiceServer // 以值嵌入：回應還沒實作的 RPC
	members *members.Service
}

func (s *usersServer) Register(r grpc.ServiceRegistrar) { authv1.RegisterUserServiceServer(r, s) }

func (s *usersServer) CountUsers(ctx context.Context, req *authv1.CountUsersRequest) (*authv1.CountUsersResponse, error) {
	n, err := s.members.Count(ctx, statusName(req.GetStatus()))
	if err != nil {
		return nil, err // errorx 錯誤；grpcx 會轉成 gRPC status
	}
	return &authv1.CountUsersResponse{Count: n}, nil
}
```

- `Register` 實作了 go-framework 的 `grpcserver.ServiceRegistry`。服務的 `handler/wire.go` 在 `ProvideGrpcServices` 列出各個 server，所以在既有的 service 新增 RPC 不需要改 wire。
- 錯誤的回傳方式和 HTTP handler 一樣（`errorx`），go-framework 會把 code 對應成 gRPC code，見 [07-protocol.zh-TW.md](07-protocol.zh-TW.md#內部-grpc-api)。
- 用 getter 讀欄位（`req.GetStatus()`）。message 是 nil 時 getter 回傳零值，所以缺少巢狀 message 也不會 panic。

### 4. 呼叫

admin 的 client 在 `app/backend/admin/internal/service/upstream/upstream.go` 建立，每個服務一條連線：

```go
cc, err := grpcx.Dial("auth", cfg.AuthGrpcAddr, cfg.UpstreamTimeout, grpcx.WithInternalToken(token))
users := authv1.NewUserServiceClient(cc)

res, err := users.CountUsers(ctx, &authv1.CountUsersRequest{Status: authv1.UserStatus_USER_STATUS_ACTIVE})
if r, ok := grpcx.AsRefused(err); ok {
	// server 拒絕了這次呼叫：r.Status、r.ErrorCode、r.Message
}
```

admin 已經在呼叫的 service 新增 RPC 時，只要加上呼叫即可。新的 service 則還需要在 admin 的設定加上位址，並在 `upstream.Services` 加上 client。

### 5. 測試

- **handler 測試**：把 server 開在記憶體中的 listener 上（[`bufconn`](https://pkg.go.dev/google.golang.org/grpc/test/bufconn)），連線到 `passthrough:///bufnet`，再透過產生的 client 呼叫，做法同 `auth/internal/handler/users_grpc_test.go`。呼叫會經過真正的 interceptor：內部 token、protovalidate 與錯誤對應。
- **手動呼叫**：compose 在 127.0.0.1 提供 [reflection](https://grpc.io/docs/guides/reflection/)，所以 [grpcurl](https://github.com/fullstorydev/grpcurl) 不需要 `.proto` 檔：

  ```bash
  grpcurl -plaintext 127.0.0.1:9081 list slotdemo.auth.v1.UserService
  grpcurl -plaintext -H "authorization: Bearer $(cat .secrets/internal.token)" \
    -d '{"status":"USER_STATUS_ACTIVE"}' 127.0.0.1:9081 slotdemo.auth.v1.UserService/CountUsers
  ```

- **端對端**：服務的 `e2e` 測試透過 `e2ekit` 呼叫（`e2ekit.AuthUsers(t)`、`e2ekit.Payment(t)` 等）。

### 6. 檢查並 commit

```bash
task backend:proto:breaking        # 新增 RPC 或欄位不算 breaking
git add app/backend/proto app/backend/pkg/pb
```

`.proto` 的修改和產生的程式碼一起 commit，並和 handler 放在同一個 commit。

## 撰寫 proto 檔

### 命名與結構（lint `STANDARD`）

| 規則 | 本 repo 的例子 |
|---|---|
| package 以版本結尾，目錄與它一致 | `slotdemo.payment.v1` 放在 `proto/slotdemo/payment/v1/` |
| service 名稱以 `Service` 結尾 | `ReconciliationService` |
| request 與 response 依 RPC 命名，每個 RPC 一組 | `StartRunRequest` / `StartRunResponse` |
| message 與 enum 用 `PascalCase`，欄位用 `lower_snake_case` | `message ReconItem { string ours_json = 9; }` |
| enum 值用 `UPPER_SNAKE_CASE`，並以 enum 名稱為前綴 | `RECON_KIND_PROVIDER` |
| enum 的零值是 `<ENUM>_UNSPECIFIED` | `ORDER_STATUS_UNSPECIFIED = 0;` |

`buf format -w` 會修正縮排與空白，不必用肉眼檢查格式。官方規則：[protobuf style guide](https://protobuf.dev/programming-guides/style/)、[buf lint 規則](https://buf.build/docs/lint/rules/)、[buf format](https://buf.build/docs/format/)。

### 欄位與編號

- 在 wire 上識別欄位的是**編號**，不是名稱。編號絕對不能重複使用或修改。要移除欄位時，把編號和名稱標成 `reserved`。
- 編號 1–15 在 wire 上只佔一個 byte，留給最常設定的欄位。
- proto3 的一般純量欄位（`string`、`int64`、`bool`）沒有「未設定」：`0`、`""`、`false` 不會送出，讀回來就是零值。需要區分「沒設定」和零值時標成 `optional`，Go 會產生指標與 `Has` 方法。message 欄位一定有「是否存在」（nil 或非 nil）。本 repo 盡量用 `UNSPECIFIED` enum 與零值的約定（「0 表示第一頁」），而不是 `optional`。
- **時間**用 `google.protobuf.Timestamp`，不用字串。Go 裡用 `timestamppb.New(t)` 與 `ts.AsTime()`；`pbx.Time` 會把零值時間轉成未設定的欄位。單純的日期（`2026-12-01`）維持字串並加上格式規則，報表就是這樣做的。
- **金額與點數**用最小單位的整數（`int64`），絕不用 `float` 或 `double`。
- **ID** 用 `uint64`。JSON（grpcurl、ProtoJSON）會把 64 位元整數印成字串，這也是 admin 的 web API 用字串傳 ID 的原因。

官方規則：[proto3 語言指南](https://protobuf.dev/programming-guides/proto3/)、[field presence](https://protobuf.dev/programming-guides/field_presence/)、[enum 行為](https://protobuf.dev/programming-guides/enum/)、[well-known types](https://protobuf.dev/reference/protobuf/google.protobuf/)、[ProtoJSON 對應](https://protobuf.dev/programming-guides/json/)、[proto 最佳實務（dos and don'ts）](https://protobuf.dev/best-practices/dos-donts/)。

### 欄位驗證

欄位規則來自 `buf/validate/validate.proto`（buf.yaml 的 `deps`）。go-framework 的 `grpcserver` 對每次呼叫執行 [protovalidate interceptor](https://github.com/grpc-ecosystem/go-grpc-middleware)。違反規則的 request 會得到 `InvalidArgument` 與欄位路徑，handler 不會執行。本 repo 的例子：

```proto
string keyword = 2 [(buf.validate.field).string.max_len = 254];
UserStatus status = 3 [(buf.validate.field).enum.defined_only = true];   // 不接受 enum 以外的數字
int32 size = 2 [(buf.validate.field).int32 = {gte: 0, lte: 100}];
uint64 id = 1 [(buf.validate.field).uint64.gt = 0];
repeated uint64 ids = 4 [(buf.validate.field).repeated = {
  max_items: 100
  items: {uint64: {gt: 0}}
}];
ReconKind kind = 2 [(buf.validate.field).enum = {in: [1, 2]}];           // 必須給值
```

- 描述值的形狀的規則（長度、範圍、必填的 enum）寫在 `.proto` 檔，讓每個呼叫端都看得到。需要查資料的規則（例如「訂單存在」）留在服務裡，回傳服務自己的 code。
- 標準規則寫不出來的條件，protovalidate 也接受 [CEL 運算式](https://protovalidate.com/schemas/custom-rules/)。

官方規則：[標準規則](https://protovalidate.com/schemas/standard-rules/)、[規則參考](https://protovalidate.com/reference/rules/)、[protovalidate 搭配 grpc-go](https://protovalidate.com/quickstart/grpc-go/)、[protovalidate-go](https://github.com/bufbuild/protovalidate-go)。

## 產生的 Go 程式碼

以 package `slotdemo.auth.v1` 的 `message User` 與 `service UserService` 為例：

| 產生的內容 | 用法 |
|---|---|
| `type User struct { Id uint64; Email string; ... }` | 用 literal 建立：`&authv1.User{Id: 1}`。一律以指標使用。 |
| `func (x *User) GetEmail() string` | 透過 getter 讀取：nil 也安全。 |
| `type UserStatus int32` 與 `UserStatus_USER_STATUS_ACTIVE` 等常數 | `.String()` 取得名稱。較新的 server 傳來未知的數字時會原樣保留（proto3 的 enum 是開放的）。 |
| `UserServiceClient`、`NewUserServiceClient(cc)` | client 介面與建構函式。測試可以 fake 這個介面。 |
| `UserServiceServer`、`UnimplementedUserServiceServer`、`RegisterUserServiceServer` | server 要實作的介面、要嵌入的基底，以及註冊方式。 |
| `UserService_ListUsers_FullMethodName` | 方法的完整名稱，例如給 interceptor 和 log 使用。 |

使用 message 的規則：

- **不要以值複製 message**，也不要用 `==` 或 `reflect.DeepEqual` 比較。message 帶有內部狀態，`go vet` 會對複製發出警告。請用 `proto.Clone`、`proto.Equal`，測試中可搭配 go-cmp 的 `protocmp.Transform()`，或直接比較 getter。
- **絕不手動修改 `pkg/pb`。** 下次 `task backend:proto` 會覆蓋它，CI 也會擋下差異。
- message 與服務自己的型別之間的轉換放在服務裡（`userMessage(u)`、`orderOf(o)`）或 `pkg/pbx`，不要放進產生的 package。
- protobuf-go 另外提供「opaque」API，把 struct 欄位藏在 getter 與 setter 後面（`api_level`）。本 repo 使用預設的開放 struct。

官方規則：[Go 產生程式碼說明](https://protobuf.dev/reference/go/go-generated/)、[Go FAQ](https://protobuf.dev/reference/go/faq/)、[opaque API](https://protobuf.dev/reference/go/go-generated-opaque/)、[gRPC Go 基礎](https://grpc.io/docs/languages/go/basics/)。

## 修改 API 而不影響呼叫端

呼叫端與 server 分開部署，所以會有一段時間是舊的呼叫端對新的 server，或反過來。使用 `FILE` 規則的 `buf breaking` 會抓出會影響它們的修改。

| 安全 | Breaking |
|---|---|
| 以新編號新增欄位 | 修改欄位的編號或型別 |
| 新增 RPC、message 或 enum 值 | 移除欄位、RPC、message 或 enum 值（移除的欄位要把編號與名稱標成 `reserved`） |
| 放寬驗證規則 | 任何改名，即使欄位保留編號也一樣：wire 不受影響，但 Go 程式碼與 JSON 會改變 |
| | 把 message 移到另一個檔案或 package（`FILE` 規則），或重複使用已 reserved 的編號 |

移除欄位的寫法：

```proto
message Order {
  reserved 8;
  reserved "provider_trade_no";
  // ...
}
```

真的必須做 breaking 修改時，在 `v1` 旁邊新增一個版本（`slotdemo.payment.v2`），把呼叫端移過去後再移除 `v1`。收緊驗證規則不會被 `buf breaking` 偵測到，但可能拒絕以前能通過的 request，請把它當成 breaking change 處理。

官方規則：[breaking 規則與分類](https://buf.build/docs/breaking/rules/)、[更新 message 型別](https://protobuf.dev/programming-guides/proto3/#updating)、[Google AIP-180：向後相容](https://google.aip.dev/180)。

## CI 檢查的項目

`app/backend/proto/`、buf 檔或 `pkg/pb` 有變動時，CI 的 `proto` job 會執行：

1. `buf format --diff --exit-code`：檔案已格式化。
2. `buf lint`：`STANDARD` 規則。
3. `buf generate` 後執行 `git status pkg/pb`：commit 的程式碼就是 `.proto` 檔產生的結果。
4. `buf breaking`，和 pull request 的 base commit 比較（push 時和前一個 commit 比較）。

`task backend:proto` 與 `task backend:proto:breaking` 在本機執行同樣的檢查。workflow 本身見 [github-actions-guide.zh-TW.md](github-actions-guide.zh-TW.md)。

## 疑難排解

| 症狀 | 原因與解法 |
|---|---|
| CI：`pkg/pb is not what proto/ generates` | 改了 `.proto` 檔卻沒有重新產生，或手動改了 `pkg/pb`。執行 `task backend:proto` 並 commit `pkg/pb`。 |
| `buf lint`：`Enum zero value name "..." should be suffixed with "_UNSPECIFIED"` 等 | 依訊息修正。[規則頁面](https://buf.build/docs/lint/rules/)說明了每個規則 ID。 |
| `buf breaking`：`Previously present field "8" ... was deleted` | 把編號與名稱標成 `reserved`，或把欄位加回來。 |
| `import "buf/validate/validate.proto": file does not exist` | 依賴還不在快取中：下次 `buf generate` 時 buf 會下載（需要網路）。修改 `deps` 後執行 `buf dep update`。 |
| VS Code / gopls 在 go.work 下：`ambiguous import: found package google.golang.org/genproto/googleapis/rpc/status in multiple modules` | cockroachdb/errors 仍依賴舊的單體 `google.golang.org/genproto`。在 workspace 中，它和拆分後的 `googleapis/rpc` module 都提供這個 package。把 `go.work.example` 裡的 `replace` 複製到你的 `go.work`，見 [08-infrastructure.zh-TW.md](08-infrastructure.zh-TW.md#go-workspace)。單獨建置的 module（CI、Docker）不受影響。 |
| 呼叫回 `Unimplemented` | server 執行的是還沒有這個 RPC 的舊版本，由它嵌入的 `Unimplemented...Server` 回應。重新建置並重啟服務。 |
| 呼叫回 `Unauthenticated` | 缺少 `authorization: Bearer <內部 token>` metadata，或 token 錯誤（`.secrets/internal.token`）。 |
| 呼叫回 `InvalidArgument`，handler 沒有執行 | request 違反了 protovalidate 規則。status 訊息會指出欄位與規則。 |

## 參考資料

**Protocol Buffers（語言與 Go）**

- [proto3 語言指南](https://protobuf.dev/programming-guides/proto3/)
- [Editions 概覽](https://protobuf.dev/programming-guides/editions/)（`syntax = "proto3"` 的後繼；本 repo 維持 proto3）
- [Style guide](https://protobuf.dev/programming-guides/style/)
- [Dos and don'ts](https://protobuf.dev/best-practices/dos-donts/)
- [Field presence](https://protobuf.dev/programming-guides/field_presence/) · [Enum 行為](https://protobuf.dev/programming-guides/enum/)
- [Well-known types](https://protobuf.dev/reference/protobuf/google.protobuf/) · [ProtoJSON 對應](https://protobuf.dev/programming-guides/json/)
- [Go 教學](https://protobuf.dev/getting-started/gotutorial/) · [Go 產生程式碼說明](https://protobuf.dev/reference/go/go-generated/) · [Go FAQ](https://protobuf.dev/reference/go/faq/) · [Opaque API](https://protobuf.dev/reference/go/go-generated-opaque/)
- [protobuf-go repository](https://github.com/protocolbuffers/protobuf-go) · [protoc-gen-go](https://pkg.go.dev/google.golang.org/protobuf/cmd/protoc-gen-go) · [timestamppb](https://pkg.go.dev/google.golang.org/protobuf/types/known/timestamppb)

**gRPC**

- [Go quickstart](https://grpc.io/docs/languages/go/quickstart/) · [Go 基礎教學](https://grpc.io/docs/languages/go/basics/)
- [protoc-gen-go-grpc 選項](https://github.com/grpc/grpc-go/blob/master/cmd/protoc-gen-go-grpc/README.md) · [package grpc](https://pkg.go.dev/google.golang.org/grpc)
- [Status codes](https://grpc.io/docs/guides/status-codes/) · [錯誤處理](https://grpc.io/docs/guides/error/) · [Deadlines](https://grpc.io/docs/guides/deadlines/) · [Metadata](https://grpc.io/docs/guides/metadata/)
- [Health checking](https://grpc.io/docs/guides/health-checking/) · [Keepalive](https://grpc.io/docs/guides/keepalive/) · [Reflection](https://grpc.io/docs/guides/reflection/)（[Go 教學](https://github.com/grpc/grpc-go/blob/master/Documentation/server-reflection-tutorial.md)）
- [go-grpc-middleware](https://github.com/grpc-ecosystem/go-grpc-middleware) · [grpcurl](https://github.com/fullstorydev/grpcurl)

**buf**

- [安裝](https://buf.build/docs/cli/installation/) · [Quickstart](https://buf.build/docs/generate/tutorial/)
- [buf.yaml](https://buf.build/docs/configuration/v2/buf-yaml/) · [buf.gen.yaml](https://buf.build/docs/configuration/v2/buf-gen-yaml/) · [buf.lock](https://buf.build/docs/configuration/v2/buf-lock/) · [Inputs](https://buf.build/docs/reference/inputs/)
- [產生程式碼](https://buf.build/docs/generate/) · [Managed mode](https://buf.build/docs/generate/managed-mode/)
- [Lint](https://buf.build/docs/lint/) · [Lint 規則](https://buf.build/docs/lint/rules/)
- [Breaking change](https://buf.build/docs/breaking/) · [Breaking 規則](https://buf.build/docs/breaking/rules/)
- [格式化](https://buf.build/docs/format/) · [依賴管理](https://buf.build/docs/bsr/module/dependency-management/)
- CLI：[buf format](https://buf.build/docs/reference/cli/buf/format/) · [buf lint](https://buf.build/docs/reference/cli/buf/lint/) · [buf generate](https://buf.build/docs/reference/cli/buf/generate/) · [buf breaking](https://buf.build/docs/reference/cli/buf/breaking/)

**protovalidate**

- [概覽](https://protovalidate.com/) · [Quickstart](https://protovalidate.com/quickstart/) · [搭配 grpc-go](https://protovalidate.com/quickstart/grpc-go/)
- [標準規則](https://protovalidate.com/schemas/standard-rules/) · [自訂（CEL）規則](https://protovalidate.com/schemas/custom-rules/) · [規則參考](https://protovalidate.com/reference/rules/)
- [protovalidate](https://github.com/bufbuild/protovalidate) · [protovalidate-go](https://github.com/bufbuild/protovalidate-go) · [BSR module](https://buf.build/bufbuild/protovalidate)

**API 設計**

- [Google AIP 索引](https://google.aip.dev/) · [AIP-158：分頁](https://google.aip.dev/158) · [AIP-180：向後相容](https://google.aip.dev/180) · [AIP-193：錯誤](https://google.aip.dev/193)
- [Google Cloud API 命名慣例](https://cloud.google.com/apis/design/naming_convention)
