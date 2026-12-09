# Shared Dockerfile for every backend service.
# Build context: app/backend
#   docker build --build-arg SERVICE=auth --build-arg CMD=server -t slot-auth-server .
FROM golang:1.26 AS builder

ARG SERVICE
ARG CMD=server
ARG VER_MODULE="github.com/thor0155/frameworks/config"
ARG ENV_NAME="production"
ARG BUILD_VERSION="v0.0.0"
ARG BUILD_DATE="unknown"
ARG BUILD_COMMIT="unknown"
ARG BUILD_BRANCH="unknown"

# Build each service as a standalone module; frameworks and pkg are resolved
# via their replace directives.
ENV GOWORK=off GOTOOLCHAIN=local

RUN go install github.com/google/wire/cmd/wire@v0.7.0

WORKDIR /src
COPY frameworks/go.mod frameworks/go.sum ./frameworks/
COPY pkg/go.mod pkg/go.sum ./pkg/
COPY ${SERVICE}/go.mod ${SERVICE}/go.sum ./${SERVICE}/
RUN cd ${SERVICE} && go mod download

COPY frameworks/ ./frameworks/
COPY pkg/ ./pkg/
COPY ${SERVICE}/ ./${SERVICE}/

WORKDIR /src/${SERVICE}
RUN wire ./cmd/${CMD}
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags \
    "-s -w \
    -X '${VER_MODULE}.appName=slot-${SERVICE}-${CMD}' \
    -X '${VER_MODULE}.envName=${ENV_NAME}' \
    -X '${VER_MODULE}.buildVersion=${BUILD_VERSION}' \
    -X '${VER_MODULE}.buildTime=${BUILD_DATE}' \
    -X '${VER_MODULE}.buildCommit=${BUILD_COMMIT}' \
    -X '${VER_MODULE}.buildBranch=${BUILD_BRANCH}'" \
    -o /out/app \
    ./cmd/${CMD}

FROM gcr.io/distroless/static:nonroot

ARG SERVICE
ENV GIN_MODE="release"
WORKDIR /
COPY --from=builder /out/app /app
COPY --from=builder /src/${SERVICE}/configs /configs
USER nonroot:nonroot
EXPOSE 8080 8081
ENTRYPOINT ["/app"]
