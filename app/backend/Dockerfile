# Shared Dockerfile for every backend service.
# Build context: app/backend
#   docker build --build-arg SERVICE=auth --build-arg CMD=server -t slot-auth-server .
# TOOLS names more commands of the service (cmd/<tool>, no wire) to put in
# the image as /usr/local/bin/<tool>: platform's migrate image carries
# platformctl, say.
FROM golang:1.27 AS builder

ARG SERVICE
ARG CMD=server
ARG TOOLS=""

# Build each service as a standalone module: pkg is resolved via its replace
# directive, go-framework is downloaded at the version in go.mod.
ENV GOWORK=off GOTOOLCHAIN=local

RUN go install github.com/google/wire/cmd/wire@v0.7.0

WORKDIR /src
COPY pkg/go.mod pkg/go.sum ./pkg/
COPY ${SERVICE}/go.mod ${SERVICE}/go.sum ./${SERVICE}/
RUN cd ${SERVICE} && go mod download

COPY pkg/ ./pkg/
COPY ${SERVICE}/ ./${SERVICE}/

WORKDIR /src/${SERVICE}
RUN wire ./cmd/${CMD}
# Compile first, without the build metadata: the compiled packages stay in
# this layer's Go build cache, so with unchanged code the layer comes from the
# cache, and the build below, whose -X values change on every build, only
# links (-ldflags do not change the compiled packages).
ENV CGO_ENABLED=0 GOOS=linux
RUN go build -o /dev/null ./cmd/${CMD}
RUN mkdir -p /out/tools && for t in ${TOOLS}; do go build -ldflags "-s -w" -o /out/tools/$t ./cmd/$t || exit 1; done
# The build metadata comes last: every RUN after an ARG sees it, so a date or
# commit that changes on each build would otherwise rebuild every layer above
# from scratch, the wire install and the module download included.
ARG VER_MODULE="github.com/thor0155/go-framework/config"
ARG ENV_NAME="production"
ARG BUILD_VERSION="v0.0.0"
ARG BUILD_DATE="unknown"
ARG BUILD_COMMIT="unknown"
ARG BUILD_BRANCH="unknown"
RUN go build \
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
COPY --from=builder /out/tools/ /usr/local/bin/
COPY --from=builder /src/${SERVICE}/configs /configs
USER nonroot:nonroot
EXPOSE 8080 8081
ENTRYPOINT ["/app"]
