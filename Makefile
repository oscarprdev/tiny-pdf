.PHONY: run stop backend frontend install test build start sample clean help

# Go < 1.22 links binaries that recent macOS refuses to load (missing
# LC_UUID). The system linker avoids that and is harmless on newer Go.
# Go < 1.22 also stamps the build ID after the linker signed the binary,
# which breaks the signature, so re-sign it (ad hoc) after go build.
SIGN := true
ifeq ($(shell uname),Darwin)
GO_FLAGS := -ldflags=-linkmode=external
SIGN := codesign -f -s -
endif

BIN := $(CURDIR)/backend/bin/tiny-pdf

# Stops any earlier tiny-pdf, builds the current code and runs both servers.
# If either server exits (for example a port is taken), the other stops too.
run: frontend/node_modules stop ## Start backend (:8080) and frontend (:5173) together
	cd backend && go build $(GO_FLAGS) -o bin/tiny-pdf . && $(SIGN) bin/tiny-pdf
	@for port in 8080 5173; do \
		if lsof -nP -iTCP:$$port -sTCP:LISTEN >/dev/null 2>&1; then \
			echo "Port $$port is used by another program:"; lsof -nP -iTCP:$$port -sTCP:LISTEN; exit 1; \
		fi; \
	done
	@echo "tiny-pdf → http://localhost:5173  (Ctrl+C to stop)"
	@trap 'trap - INT TERM; kill 0' INT TERM; \
	(cd backend && $(BIN); kill 0) & \
	(cd frontend && npm run dev; kill 0) & \
	wait

stop: ## Stop a tiny-pdf started earlier with make run
	@# The [x] in each pattern stops pkill from matching this shell's own command line.
	@pkill -f '$(CURDIR)/backend/bin/tiny-pd[f]' || true
	@pkill -f '$(CURDIR)/frontend/node_modules/.bin/nex[t]' || true
	@for pid in $$(lsof -nP -tiTCP:5173 -sTCP:LISTEN 2>/dev/null); do kill $$pid 2>/dev/null || true; done # next-server has no path in its name
	@pkill -f 'go-build[0-9]*/b001/exe/tinyp[d]f' || true # started by older Makefiles
	@for i in 1 2 3 4 5 6 7 8 9 10; do \
		lsof -nP -iTCP:8080 -iTCP:5173 -sTCP:LISTEN >/dev/null 2>&1 || break; sleep 0.3; \
	done

backend: ## Start only the Go API on :8080
	cd backend && go run $(GO_FLAGS) .

frontend: frontend/node_modules ## Start only the Next.js dev server on :5173
	cd frontend && npm run dev

install: frontend/node_modules ## Install frontend dependencies

frontend/node_modules: frontend/package.json
	cd frontend && npm install
	@touch $@

test: frontend/node_modules ## Run backend tests and the frontend type check
	cd backend && go vet ./... && go test $(GO_FLAGS) ./...
	cd frontend && npm run typecheck

build: frontend/node_modules ## Build the frontend (static export in frontend/out) and the backend binary
	cd frontend && npm run build
	cd backend && go build $(GO_FLAGS) -o bin/tiny-pdf . && $(SIGN) bin/tiny-pdf

start: build ## Run one process serving the API and the built frontend on :8080
	cd backend && STATIC_DIR=../frontend/out ./bin/tiny-pdf

sample: ## Write sample-form.pdf, a small fillable PDF to try the app with
	cd backend && go run $(GO_FLAGS) ./cmd/sample ../sample-form.pdf

clean: ## Remove build output
	rm -rf backend/bin frontend/out frontend/.next

help: ## List targets
	@grep -E '^[a-z]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  make %-10s %s\n", $$1, $$2}'
