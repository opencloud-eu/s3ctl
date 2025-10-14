# Simple Makefile for building the s3ctl binary

# Binary name (derived from module/repo name)
BINARY := s3ctl
BIN_DIR := bin
OUT := $(BIN_DIR)/$(BINARY)

# Allow overriding GOOS/GOARCH externally, e.g., `make build GOOS=linux GOARCH=amd64`
GOOS ?=
GOARCH ?=
CGO_ENABLED ?= 0

.PHONY: all build run install clean help

all: build ## Build the project (default)

$(BIN_DIR):
	@mkdir -p $(BIN_DIR)

build: $(BIN_DIR) ## Build the s3ctl binary
	@echo "Building $(OUT)"
	CGO_ENABLED=$(CGO_ENABLED) GOOS=$(GOOS) GOARCH=$(GOARCH) go build -o $(OUT) .
	@echo "Built $(OUT)"

run: ## Run the project from source (go run .)
	go run .

install: ## Install the binary into your GOPATH/bin
	go install .

clean: ## Remove build artifacts
	@echo "Cleaning build artifacts"
	rm -rf $(BIN_DIR)

# Show help for each target with a description (defined by '##')
help: ## Show this help with available targets
	@echo "Available targets:" && \
	awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_.-]+:.*## / {printf "  %-12s %s\n", $$1, $$2}' $(MAKEFILE_LIST) | sort

