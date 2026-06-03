SHELL := /bin/bash
GO    ?= go

.PHONY: dev build test lint migrate

## dev: run the service with development defaults
dev:
	cd backend && FMS_ENV=development $(GO) run ./cmd/fms

## build: build the CGO-free binary (frontend build wired in later specs)
build:
	cd backend && CGO_ENABLED=0 $(GO) build -o ../bin/fms ./cmd/fms

## test: run all backend tests
test:
	cd backend && $(GO) test ./...

## lint: vet and gofmt check
lint:
	cd backend && $(GO) vet ./...
	@cd backend && out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

## migrate: placeholder; wired in 02-auth-and-tenancy
migrate:
	@echo "migrate: no migrations to run yet (see 02-auth-and-tenancy)"
