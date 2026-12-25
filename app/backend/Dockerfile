# Shared Dockerfile for every backend service.
# Build context: app/backend
#   docker build --build-arg SERVICE=auth --build-arg CMD=server -t slot-auth-server .
# TOOLS names more commands of the service (cmd/<tool>, no wire) to put in
# the image as /usr/local/bin/<tool>: platform's migrate image carries
# platformctl, say.
#
# The stages up to "compile" take no build argument, so they are the same
# for every image: BuildKit builds them once when compose builds the images
# together, and every image's dependencies (grpc, gorm, gin, OpenTelemetry...)
# are compiled once, not once per image. Each image then only links.
#
# The module and build caches are BuildKit cache mounts, kept by the builder
# from one build to the next: a code change rebuilds the compile layer, but
# its go build recompiles only the packages that changed, and a go.mod change
# downloads only the modules that are new. The caches stay out of the image
# layers; `docker builder prune` empties them. CI carries them between runs
# by their ids, go-mod and go-build (.github/workflows/ci.yml, e2e).
FROM golang:1.27 AS deps

# Build each service as a standalone module: pkg is resolved via its replace
# directive, go-framework is downloaded at the version in go.mod.
ENV GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux

RUN go install github.com/google/wire/cmd/wire@v0.7.0

WORKDIR /src
COPY pkg/go.mod pkg/go.sum ./pkg/
COPY auth/go.mod auth/go.sum ./auth/
COPY game/go.mod game/go.sum ./game/
COPY admin/go.mod admin/go.sum ./admin/
COPY payment/go.mod payment/go.sum ./payment/
COPY platform/go.mod platform/go.sum ./platform/
RUN --mount=type=cache,id=go-mod,target=/go/pkg/mod \
    for s in auth game admin payment platform; do (cd $s && go mod download) || exit 1; done

# Every service's commands, compiled without the build metadata, so the
# build below, whose -X values change on every build, finds the compiled
# packages in the build cache and only links (-ldflags do not change the
# compiled packages).
FROM deps AS compile
COPY . .
RUN --mount=type=cache,id=go-mod,target=/go/pkg/mod --mount=type=cache,id=go-build,target=/root/.cache/go-build \
    for s in auth game admin payment platform; do \
      (cd $s && wire ./cmd/... && go build ./cmd/...) || exit 1; \
    done

FROM compile AS builder
ARG SERVICE
ARG CMD=server
ARG TOOLS=""
WORKDIR /src/${SERVICE}
RUN --mount=type=cache,id=go-mod,target=/go/pkg/mod --mount=type=cache,id=go-build,target=/root/.cache/go-build \
    mkdir -p /out/tools && for t in ${TOOLS}; do go build -ldflags "-s -w" -o /out/tools/$t ./cmd/$t || exit 1; done
# The build metadata comes last: every RUN after an ARG sees it, so a date or
# commit that changes on each build would otherwise run the tools' build in
# this stage on every build too, not only the final link. (An ARG is seen in
# its own stage only, so deps and compile never see these.)
ARG VER_MODULE="github.com/thor0155/go-framework/config"
ARG ENV_NAME="production"
ARG BUILD_VERSION="v0.0.0"
ARG BUILD_DATE="unknown"
ARG BUILD_COMMIT="unknown"
ARG BUILD_BRANCH="unknown"
RUN --mount=type=cache,id=go-mod,target=/go/pkg/mod --mount=type=cache,id=go-build,target=/root/.cache/go-build \
    go build \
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
