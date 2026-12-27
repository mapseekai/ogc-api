.PHONY: tools go-tools lint-tool apidiff fmt check lint test consumers tidy schema

GOLANGCI_LINT_VERSION := 2.16.0
GOLANGCI_LINT_CHECKSUMS_SHA256 := 0a5ac511a2cc975ef51a0f7f488fad2a4b8a4b9ad0171456ea9d020f1c7f00b8
GOLANGCI_LINT ?= $(if $(wildcard .artifacts/tools/golangci-lint),.artifacts/tools/golangci-lint,golangci-lint)

fmt:
	python3 scripts/compatibility.py --write
	python3 scripts/format.py

check: lint
	./scripts/check.sh

lint:
	@test "$$("$(GOLANGCI_LINT)" version --short)" = "$(GOLANGCI_LINT_VERSION)" || \
		{ echo "Required: golangci-lint v$(GOLANGCI_LINT_VERSION)" >&2; exit 1; }
	@set -e; export GOWORK="$(CURDIR)/go.work"; \
		modules="$$(go list -m -f '{{.Dir}}')"; \
		printf '%s\n' "$$modules" | while IFS= read -r module; do \
			echo "Linting $$module"; \
			"$(GOLANGCI_LINT)" run --config .golangci.yml --modules-download-mode=readonly "$$module/..."; \
		done

lint-tool:
	@set -eu; \
		name=golangci-lint-$(GOLANGCI_LINT_VERSION)-$$(go env GOHOSTOS)-$$(go env GOHOSTARCH); \
		url=https://github.com/golangci/golangci-lint/releases/download/v$(GOLANGCI_LINT_VERSION); \
		dest="$(CURDIR)/.artifacts/tools"; mkdir -p "$$dest"; \
		tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; cd "$$tmp"; \
		curl -fsSL "$$url/golangci-lint-$(GOLANGCI_LINT_VERSION)-checksums.txt" -o checksums.txt; \
		echo "$(GOLANGCI_LINT_CHECKSUMS_SHA256)  checksums.txt" | shasum -a 256 -c -; \
		curl -fsSLO "$$url/$$name.tar.gz"; \
		awk -v file="$$name.tar.gz" '$$2 == file' checksums.txt | shasum -a 256 -c -; \
		tar -xzf "$$name.tar.gz" "$$name/golangci-lint"; \
		install -m 755 "$$name/golangci-lint" "$$dest/golangci-lint"

test:
	@set -e; modules="$$(go list -m -f '{{.Dir}}')"; \
		test -n "$$modules" || { echo "No workspace modules found" >&2; exit 1; }; \
		printf '%s\n' "$$modules" | while IFS= read -r module; do \
		(cd "$$module" && go test ./...) || exit $$?; \
	done

consumers:
	python3 scripts/test_consumers.py

apidiff:
	python3 scripts/check_api.py

tidy:
	python3 scripts/tidy.py

schema:
	python3 scripts/validate_xml.py

tools: go-tools lint-tool

# Build isolated tools with Go 1.27.2; Staticcheck v0.8.2 supports its export format.
go-tools:
	mkdir -p "$(CURDIR)/.artifacts/tools"
	GOWORK=off GOTOOLCHAIN=go1.27.2 GOBIN="$(CURDIR)/.artifacts/tools" go install golang.org/x/tools/cmd/goimports@v0.51.0
	GOWORK=off GOTOOLCHAIN=go1.27.2 GOBIN="$(CURDIR)/.artifacts/tools" go install honnef.co/go/tools/cmd/staticcheck@v0.8.2
	GOWORK=off GOTOOLCHAIN=go1.27.2 GOBIN="$(CURDIR)/.artifacts/tools" go install golang.org/x/exp/cmd/apidiff@v0.0.0-20261218190411-d2ce13eaf1d9
