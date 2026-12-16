.PHONY: dev dev-ui dev-api build build-ui build-api clean setup sqlc-gen swagger-gen api-types \
        test test-go test-race test-ui test-tear seed fmt-go fmt-ui full-build regen-all i18n-extract i18n-build lint-ui

VITE_PORT ?= 5173

# Development commands (requires global tools)
dev:
	@trap 'kill 0 2>/dev/null; exit' EXIT; \
	echo "Starting Vite dev server on port $(VITE_PORT)..."; \
	cd ui && pnpm dev -- --port $(VITE_PORT) & \
	sleep 2; \
	echo "Starting backend with Air..."; \
	air -c .air.toml

dev-ui:
	@echo "Starting Vite dev server on port $(VITE_PORT)..."
	@cd ui && pnpm dev -- --port $(VITE_PORT)

dev-api:
	@echo "Starting backend with Air..."
	@air -c .air.toml

# Build commands
build:
	@echo "Building UI..."
	cd ui && pnpm build
	@echo "Building Go binary..."
	go build -ldflags "-X ipmanlk/plume/internal/version.Version=$$(git describe --tags --always --dirty 2>/dev/null || echo dev)" -o bin/plume ./cmd/server

# build-with-codegen regenerates sqlc + swagger + api-types before building.
# Use this after schema/handler changes so generated code is never stale.
build-with-codegen: regen-all build

build-ui:
	@echo "Building UI..."
	cd ui && pnpm build
	@# vite empties dist/ on build; restore the committed .gitkeep placeholder
	@# so the embedded-dir contract (see ui/embed.go) and the tree stay intact.
	touch ui/dist/.gitkeep

build-api:
	@echo "Building Go binary..."
	go build -ldflags "-X ipmanlk/plume/internal/version.Version=$$(git describe --tags --always --dirty 2>/dev/null || echo dev)" -o bin/plume ./cmd/server

# Database and code generation
sqlc-gen:
	@echo "Generating sqlc code..."
	@command -v sqlc >/dev/null 2>&1 || { echo "sqlc is not installed. Please install it (https://docs.sqlc.dev/en/latest/overview/install.html) and try again."; exit 1; }
	@sqlc generate

swagger-gen:
	@echo "Generating Swagger docs..."
	@command -v swag >/dev/null 2>&1 || { echo "swag is not installed. Please install it (go install github.com/swaggo/swag/cmd/swag@latest) and try again."; exit 1; }
	@swag init -g cmd/server/main.go -o api/swagger --parseInternal

api-types:
	@echo "Generating TypeScript types from OpenAPI spec..."
	@cd ui && pnpm api-types

.PHONY: lint-ui
lint-ui:
	@echo "Checking for .innerHTML usage in ui/src (excluding generated api/)..."
	@if grep -rn '\.innerHTML[[:space:]]*=' ui/src/ --include='*.ts' --exclude-dir=api; then \
		echo "❌ Found .innerHTML usage. Use createElement or replaceChildren instead."; exit 1; \
	else \
		echo "✅ No .innerHTML usage found."; \
	fi

# Testing
test:
	@echo "Running Go tests..."
	@go test ./internal/... -count=1

test-go:
	@echo "Running Go tests..."
	@go test ./internal/... -count=1

test-race:
	@echo "Running Go tests with race detector..."
	@go test ./internal/... -race -count=1

test-ui:
	@echo "Running UI tests..."
	@cd ui && pnpm test

test-tear:
	@echo "Building Go Tear host..."
	@mkdir -p tests/tear/.bin
	@go build -o tests/tear/.bin/go-lexorank-host ./tests/tear/go-lexorank
	@go build -o tests/tear/.bin/go-task-dependencies-host ./tests/tear/go-task-dependencies
	@go build -o tests/tear/.bin/go-time-entry-host ./tests/tear/go-time-entry
	@go build -o tests/tear/.bin/go-project-memberships-host ./tests/tear/go-project-memberships
	@go build -o tests/tear/.bin/go-task-status-host ./tests/tear/go-task-status
	@go build -o tests/tear/.bin/go-task-delete-host ./tests/tear/go-task-delete
	@go build -o tests/tear/.bin/go-cycle-completion-host ./tests/tear/go-cycle-completion
	@go build -o tests/tear/.bin/go-user-owners-host ./tests/tear/go-user-owners
	@go build -o tests/tear/.bin/go-invite-create-host ./tests/tear/go-invite-create
	@go build -o tests/tear/.bin/go-task-batch-host ./tests/tear/go-task-batch
	@go build -o tests/tear/.bin/go-task-dependency-access-host ./tests/tear/go-task-dependency-access
	@go build -o tests/tear/.bin/go-manual-time-entry-host ./tests/tear/go-manual-time-entry
	@go build -o tests/tear/.bin/go-custom-field-scope-host ./tests/tear/go-custom-field-scope
	@echo "Running Tear models against Go services..."
	@PLUME_TEAR_GO_HOST="$(CURDIR)/tests/tear/.bin/go-lexorank-host" \
		PLUME_TEAR_DEP_HOST="$(CURDIR)/tests/tear/.bin/go-task-dependencies-host" \
		PLUME_TEAR_TIME_HOST="$(CURDIR)/tests/tear/.bin/go-time-entry-host" \
		PLUME_TEAR_MEMBER_HOST="$(CURDIR)/tests/tear/.bin/go-project-memberships-host" \
		PLUME_TEAR_STATUS_HOST="$(CURDIR)/tests/tear/.bin/go-task-status-host" \
		PLUME_TEAR_DELETE_HOST="$(CURDIR)/tests/tear/.bin/go-task-delete-host" \
		PLUME_TEAR_CYCLE_HOST="$(CURDIR)/tests/tear/.bin/go-cycle-completion-host" \
		PLUME_TEAR_OWNER_HOST="$(CURDIR)/tests/tear/.bin/go-user-owners-host" \
		PLUME_TEAR_INVITE_HOST="$(CURDIR)/tests/tear/.bin/go-invite-create-host" \
		PLUME_TEAR_BATCH_TASK_HOST="$(CURDIR)/tests/tear/.bin/go-task-batch-host" \
		PLUME_TEAR_DEPENDENCY_ACCESS_HOST="$(CURDIR)/tests/tear/.bin/go-task-dependency-access-host" \
		PLUME_TEAR_MANUAL_TIME_HOST="$(CURDIR)/tests/tear/.bin/go-manual-time-entry-host" \
		PLUME_TEAR_CUSTOM_FIELD_HOST="$(CURDIR)/tests/tear/.bin/go-custom-field-scope-host" \
		pnpm --dir tests/tear test

# Database seeding
seed:
	@echo "Seeding database with sample data (destroys existing data)..."
	@go run ./cmd/seed -force

# Setup and utilities
setup:
	@echo "Installing Go dependencies..."
	go mod tidy
	@echo "Installing UI dependencies..."
	cd ui && pnpm install --frozen-lockfile
	@echo ""
	@echo "Global tools required (install manually):"
	@echo "  go install github.com/air-verse/air@latest              (hot-reload)"
	@echo "  go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest   (code gen)"

clean:
	rm -rf bin/ tmp/
	rm -rf tests/tear/.bin/
	rm -rf ui/dist/*
	@# Remove stray binaries from earlier ad-hoc `go build`/`go test -c` runs
	rm -f server seed e2e.test handler.test plume

# Formatting
fmt-go:
	@echo "Formatting Go code..."
	@go fmt ./...

fmt-ui:
	@echo "Formatting TypeScript code..."
	@cd ui && pnpm format

# Full development workflow
full-build: clean build
	@echo "Full build complete. Binary at bin/plume"

regen-all: sqlc-gen swagger-gen api-types
	@echo "All code generation complete"

# Internationalization (see docs/i18n/)
# i18n-extract: scan ui/src for msg() calls and update src/i18n/messages/*.xlf
# i18n-build:    merge translated .xlf into runtime modules src/i18n/locales/*.js
# Run extract after adding/changing msg() strings; run build after editing .xlf files.
# NOTE: components must `import { msg } from "@lit/localize"` directly (not from @/i18n)
# or the extractor won't detect the msg() calls (brand-symbol type resolution).
i18n-extract:
	@echo "Extracting i18n messages..."
	@cd ui && pnpm exec lit-localize extract --config=lit-localize.json

i18n-build:
	@echo "Building i18n locale modules..."
	@cd ui && pnpm exec lit-localize build --config=lit-localize.json
