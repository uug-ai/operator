# Tool versions; `go run` fetches them, nothing is installed globally.
CONTROLLER_GEN ?= go run sigs.k8s.io/controller-tools/cmd/controller-gen@v0.23.0
SETUP_ENVTEST  ?= go run sigs.k8s.io/controller-runtime/tools/setup-envtest@release-0.25
ENVTEST_K8S    ?= 1.37.0
ENVTEST_DIR    ?= $(CURDIR)/bin/envtest
VERSION        ?= dev

.PHONY: all generate manifests test build run fmt vet

all: generate manifests build

## generate: deepcopy methods of the API types.
generate:
	$(CONTROLLER_GEN) object paths=./api/...

## manifests: CRDs (config/crd/bases) and the ClusterRole (config/rbac/role.yaml).
manifests:
	$(CONTROLLER_GEN) crd rbac:roleName=operator paths=./... \
		output:crd:artifacts:config=config/crd/bases \
		output:rbac:artifacts:config=config/rbac

fmt:
	gofmt -w cmd api internal

vet:
	go vet ./...

## test: unit tests and the controller tests against a real API server (envtest).
test:
	@assets="$$($(SETUP_ENVTEST) use $(ENVTEST_K8S) -p path --bin-dir $(ENVTEST_DIR))" && test -n "$$assets" || \
		{ echo "could not fetch the envtest binaries" >&2; exit 1; }; \
	KUBEBUILDER_ASSETS="$$assets" OPERATOR_REQUIRE_ENVTEST=1 go test -race -count=1 ./...

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$(VERSION)" -o bin/operator ./cmd/operator

## run: the operator against the cluster of the current kubectl context.
run: generate manifests
	go run ./cmd/operator --metrics-bind-address=0
