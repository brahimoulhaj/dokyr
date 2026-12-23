# Development image for the panel (the Laravel for Go application). `docker compose watch`
# syncs source edits into /src and restarts the container, which recompiles from a warm
# cache (dev/api.sh).
# The same Alpine as the runtime image (Dockerfile), so the pinned tools below are the same builds.
# Go is copied in from the image the runtime Dockerfile builds with: the golang images for an
# older Alpine stop getting Go releases, and go.mod then asks for a newer one than they have.
FROM golang:1.27-alpine AS go

FROM alpine:3.22
COPY --from=go /usr/local/go /usr/local/go
# GOTOOLCHAIN=auto fetches a newer Go when go.mod asks for one.
ENV GOPATH=/go PATH=/go/bin:/usr/local/go/bin:$PATH \
    CGO_ENABLED=0 GOFLAGS=-buildvcs=false GOTOOLCHAIN=auto
# sqlite copies the panel's database before it is migrated (dev/api.sh).
RUN apk add --no-cache ca-certificates tzdata sqlite
# git fetches Git apps (ssh for deploy keys); the docker CLI with buildx builds them on the mounted daemon.
# Pinned to a release each: Alpine replaces a package's revision (-r5) in place when it
# patches it, so the pin is on the version and takes those fixes, not on the revision,
# which would stop the build the day it is replaced. Keep both images on the same Alpine
# and the same four versions (TestBuilderPinsMatchImages).
ARG GIT_VERSION=2.49.1
ARG OPENSSH_VERSION=10.0_p1
ARG DOCKER_CLI_VERSION=28.3.3
ARG BUILDX_VERSION=0.24.0
RUN apk add --no-cache "git~${GIT_VERSION}" "openssh-client-default~${OPENSSH_VERSION}" "docker-cli~${DOCKER_CLI_VERSION}" "docker-cli-buildx~${BUILDX_VERSION}"
# Railpack builds Git apps that have no Dockerfile. Pinned and checksummed; keep the
# version equal to builder.RailpackVersion (its BuildKit frontend must match).
ARG RAILPACK_VERSION=0.43.0
ARG TARGETARCH
RUN set -eu; \
    case "$TARGETARCH" in \
      amd64) arch=x86_64; sum=248a8f60f36854aabed6124113631078a802de3461660855fc4de9c26065c1fb ;; \
      arm64) arch=arm64;  sum=732ece14eb4f4676a43ebba19431f954edf7b130acb76159ef0f2ff86ac42ac9 ;; \
      *) echo "no railpack for $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    file="railpack-v${RAILPACK_VERSION}-${arch}-unknown-linux-musl.tar.gz"; \
    wget -q -O "/tmp/$file" "https://github.com/railwayapp/railpack/releases/download/v${RAILPACK_VERSION}/$file"; \
    echo "$sum  /tmp/$file" | sha256sum -c -; \
    tar -xzf "/tmp/$file" -C /usr/local/bin railpack; \
    rm "/tmp/$file"; \
    railpack --version
# Nixpacks writes the Dockerfile of the Nixpacks builder. Pinned and checksummed; keep the
# version equal to builder.NixpacksVersion. (Buildpacks need no CLI: the builder image's
# own lifecycle runs in a container.)
ARG NIXPACKS_VERSION=1.41.0
RUN set -eu; \
    case "$TARGETARCH" in \
      amd64) arch=x86_64;  sum=0f55de7874507b9cf7502113120bd96f2ab6979f78d10eaf2eb2ade9207b3af6 ;; \
      arm64) arch=aarch64; sum=912bd02dd2bb6f9c3a9ed965fe8a68b4aa318dc7a2546e2eca6f2806a894ba39 ;; \
      *) echo "no nixpacks for $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    file="nixpacks-v${NIXPACKS_VERSION}-${arch}-unknown-linux-musl.tar.gz"; \
    wget -q -O "/tmp/$file" "https://github.com/railwayapp/nixpacks/releases/download/v${NIXPACKS_VERSION}/$file"; \
    echo "$sum  /tmp/$file" | sha256sum -c -; \
    tar -xzf "/tmp/$file" -C /usr/local/bin nixpacks; \
    rm "/tmp/$file"; \
    nixpacks --version
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

# Every folder the panel is compiled from. A new one goes here and in compose.yaml (watch).
COPY main.go dbgate.go ./
COPY bootstrap/ bootstrap/
COPY commands/ commands/
COPY database/ database/
COPY events/ events/
COPY handlers/ handlers/
COPY internal/ internal/
COPY jobs/ jobs/
COPY listeners/ listeners/
COPY models/ models/
COPY resources/resources.go resources/
COPY resources/views/ resources/views/
COPY routes/ routes/
COPY services/ services/
COPY support/ support/
COPY teams/ teams/
COPY public/ public/
RUN go build -o /usr/local/bin/panel .   # fills the build cache so restarts compile fast

COPY dev/api.sh /usr/local/bin/dev-api
CMD ["sh", "/usr/local/bin/dev-api"]
