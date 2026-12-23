# The product name lives in internal/brand/brand.go; everything here derives from it.
SLUG    := $(shell sed -n 's/^[[:space:]]*Slug = "\([^"]*\)".*/\1/p' internal/brand/brand.go)
PREFIX  := $(shell echo $(SLUG) | tr a-z A-Z)_
VERSION ?= dev
NAME    := $(shell sed -n 's/^[[:space:]]*Name = "\([^"]*\)".*/\1/p' internal/brand/brand.go)
IMAGE   ?= ghcr.io/brahimoulhaj/paas

GOLANGCI_LINT ?= v2.15.0
SQLC          ?= v1.31.1

.PHONY: help deps web build cli test test-docker lint sqlc installer-e2e dev dev-docker dev-down image installer clean

help:
	@echo "make deps     - download Go modules and npm packages"
	@echo "make dev      - run the Laravel Go server, queue worker, and Vite dev server"
	@echo "make dev-docker - run the panel and Vite in Docker with live reload (compose watch); open :10000"
	@echo "make dev-down - stop the compose dev stack"
	@echo "make web      - build frontend assets into public/build"
	@echo "make build    - build bin/$(SLUG) (Laravel Go panel binary)"
	@echo "make cli      - build bin/cli/$(SLUG), the remote CLI for a personal machine"
	@echo "make test     - Go tests and frontend typecheck"
	@echo "make test-docker - the Go tests that need a real Docker daemon (they skip themselves otherwise)"
	@echo "make lint     - golangci-lint (Go) and Vite Plus check (frontend)"
	@echo "make sqlc     - regenerate the typed queries (internal/store/sqlcgen) from internal/store/queries"
	@echo "make image    - build the Docker image $(IMAGE):$(VERSION)"
	@echo "make installer-e2e - install from a local image on a throwaway VM and check it (CI)"
	@echo "make installer - write bin/install.sh for $(IMAGE):$(VERSION) (IMAGE=registry/name to change)"

deps:
	go mod tidy
	npm install

web:
	npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X app/internal/brand.Version=$(VERSION)" -o bin/$(SLUG) .

# The remote CLI: an API client only, so no web app to build first. It lives in bin/cli
# because bin/$(SLUG) is the panel.
cli:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/cli/$(SLUG) ./cmd/dokyr

test:
	go vet ./...
	go test ./...
	npm run types:check

# The tests `go test -short` leaves out, with a check that none of them skipped itself.
test-docker:
	sh dev/real-tests.sh

# The linters CI runs. golangci-lint is fetched and built at the pinned version on first use.
lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT) run ./...
	npm run check

# Typed queries: sqlc.yaml, internal/store/queries/*.sql against internal/store/schema.sql.
# sqlc is fetched and built at the pinned version on first use (it needs a C compiler).
sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC) generate

dev:
	npm run dev

# Everything in containers, with live reload. The shared network must exist before
# compose starts, because compose.yaml declares it external.
dev-docker:
	docker network inspect $(SLUG) >/dev/null 2>&1 || docker network create $(SLUG)
	docker compose up --build --watch

dev-down:
	docker compose down

image:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) .

# The installer is a template filled from the brand constants and the release image.
installer:
	@mkdir -p bin
	sed -e 's|@@NAME@@|$(NAME)|g' -e 's|@@SLUG@@|$(SLUG)|g' -e 's|@@PREFIX@@|$(PREFIX)|g' \
	    -e 's|@@DATA_DIR@@|/var/lib/$(SLUG)|g' -e 's|@@IMAGE@@|$(IMAGE)|g' -e 's|@@VERSION@@|$(VERSION)|g' \
	    -e 's|@@ARCHIVE_URL@@|$(ARCHIVE_URL)|g' -e 's|@@ARCHIVE_SHA256@@|$(ARCHIVE_SHA256)|g' \
	    install/install.sh.tmpl > bin/install.sh
	chmod 755 bin/install.sh
	@! grep -n '@@' bin/install.sh || { echo "unfilled placeholder in bin/install.sh"; exit 1; }

# Installs for real, so only on a machine made for it (CI, or E2E_FRESH_VM=1): see install/e2e.sh.
installer-e2e: image installer
	sh install/e2e.sh $(SLUG) $(PREFIX) $(IMAGE):$(VERSION)

clean:
	rm -rf bin tmp .data public/build
