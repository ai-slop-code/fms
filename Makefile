SHELL := /bin/bash
GO    ?= go
NPM   ?= npm

.PHONY: dev build build-frontend test test-frontend lint lint-frontend migrate e2e e2e-install

## dev: run the service with development defaults
dev:
	cd backend && FMS_ENV=development $(GO) run ./cmd/fms

## build-frontend: build the PWA and embed it into backend/web/dist (04-frontend-shell §8)
build-frontend:
	cd frontend && $(NPM) run build
	rm -rf backend/web/dist
	mkdir -p backend/web/dist
	cp -R frontend/dist/. backend/web/dist/

## build: build the frontend, then the CGO-free binary that embeds it
build: build-frontend
	cd backend && CGO_ENABLED=0 $(GO) build -o ../bin/fms ./cmd/fms

## test: run all backend tests
test:
	cd backend && $(GO) test ./...

## test-frontend: run frontend unit tests
test-frontend:
	cd frontend && $(NPM) run test

## lint: vet and gofmt check
lint:
	cd backend && $(GO) vet ./...
	@cd backend && out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

## lint-frontend: eslint + prettier check
lint-frontend:
	cd frontend && $(NPM) run lint

## e2e-install: install the chromium browser used by Playwright (uses frontend deps)
e2e-install:
	cd frontend && npx playwright install chromium

## e2e: build & embed the PWA, then run Playwright (it auto-starts the backend).
## Links e2e/node_modules to the frontend's so the config can resolve
## @playwright/test, and removes the link afterwards.
e2e: build-frontend e2e-install
	ln -sfn ../frontend/node_modules e2e/node_modules
	cd frontend && npx playwright test -c ../e2e/playwright.config.ts $(E2E_ARGS); \
		ret=$$?; rm -f ../e2e/node_modules; exit $$ret

## migrate: placeholder; wired in 02-auth-and-tenancy
migrate:
	@echo "migrate: no migrations to run yet (see 02-auth-and-tenancy)"
