.PHONY: run backend frontend install test build start sample clean help

# Go < 1.22 links binaries that recent macOS refuses to load (missing
# LC_UUID). The system linker avoids that and is harmless on newer Go.
ifeq ($(shell uname),Darwin)
GO_FLAGS := -ldflags=-linkmode=external
endif

run: frontend/node_modules ## Start backend (:8080) and frontend (:5173) together
	@echo "tiny-pdf → http://localhost:5173  (Ctrl+C to stop)"
	@trap 'kill 0' INT TERM; \
	(cd backend && go run $(GO_FLAGS) .) & \
	(cd frontend && npm run dev -- --open) & \
	wait

backend: ## Start only the Go API on :8080
	cd backend && go run $(GO_FLAGS) .

frontend: frontend/node_modules ## Start only the Qwik dev server on :5173
	cd frontend && npm run dev

install: frontend/node_modules ## Install frontend dependencies

frontend/node_modules: frontend/package.json
	cd frontend && npm install
	@touch $@

test: frontend/node_modules ## Run backend tests and the frontend type check
	cd backend && go vet ./... && go test $(GO_FLAGS) ./...
	cd frontend && npx tsc --noEmit

build: frontend/node_modules ## Build the frontend bundle and the backend binary
	cd frontend && npm run build
	cd backend && go build $(GO_FLAGS) -o bin/tiny-pdf .

start: build ## Run one process serving the API and the built frontend on :8080
	cd backend && STATIC_DIR=../frontend/dist ./bin/tiny-pdf

sample: ## Write sample-form.pdf, a small fillable PDF to try the app with
	cd backend && go run $(GO_FLAGS) ./cmd/sample ../sample-form.pdf

clean: ## Remove build output
	rm -rf backend/bin frontend/dist

help: ## List targets
	@grep -E '^[a-z]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  make %-10s %s\n", $$1, $$2}'
