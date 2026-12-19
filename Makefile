# bathing-water-forecaster — common tasks.
# Run `make` (or `make help`) to list targets. Override knobs inline, e.g.
#   make data WORKERS=4

WORKERS ?= 8          # concurrent site fetches (higher risks EA API throttling)
LIMIT   ?= 0          # cap number of sites (0 = all designated sites)
BLOG    ?= ../umbralcalc.github.io
OUT      = $(strip $(BLOG))/data/bathing-water-forecaster.json

.DEFAULT_GOAL := help
.PHONY: data data-refresh plots check-blog build test fmt vet clean help

data: check-blog ## Refit with the latest data and write it into the blog checkout (BLOG=path)
	go run ./cmd/export-dashboard -all -workers $(WORKERS) -limit $(LIMIT) -out $(OUT)
	@echo "→ $(OUT) refreshed; review it there and run ./publish.sh"

data-refresh: check-blog ## Like 'data' but ignore the cache and refetch every site (slow; may rate-limit)
	go run ./cmd/export-dashboard -all -refresh -workers $(WORKERS) -limit $(LIMIT) -out $(OUT)
	@echo "→ $(OUT) fully refreshed; review it there and run ./publish.sh"

plots: ## Regenerate the blog's interactive rainfall plots in embeds/ from the cached data
	go run ./cmd/export-plots

check-blog:
	@test -d $(dir $(OUT)) || { echo "no blog checkout at $(BLOG); pass BLOG=path/to/umbralcalc.github.io"; exit 1; }

build: ## Compile everything
	go build ./...

test: ## Run all tests
	go test ./...

fmt: ## Format the Go sources
	gofmt -w cmd internal

vet: ## Run go vet
	go vet ./...

clean: ## Drop the per-site fetch cache (forces a full refetch next 'make data')
	rm -rf data/raw/sites

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
		| awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'
