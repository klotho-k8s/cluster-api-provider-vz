# Makefile for cluster-api-provider-vz.
#
# controller-gen and kustomize are invoked with `go run` at pinned versions, so
# no separately installed kubebuilder/controller-gen is required.
#
# NOTE on platforms: the controller (build-manager) is cross-platform Go and
# builds anywhere. The daemon (build-daemon) is portable Go but is only useful on
# macOS (it shells out to launchctl). The runner (build-runner) links Apple's
# Virtualization.framework via cgo and ONLY builds on macOS with Xcode command
# line tools; `make sign` codesigns it with the virtualization entitlement.

CONTROLLER_GEN_VER ?= v0.19.0
KUSTOMIZE_VER ?= v5.8.1
CONTROLLER_GEN = go run sigs.k8s.io/controller-tools/cmd/controller-gen@$(CONTROLLER_GEN_VER)
KUSTOMIZE = go run sigs.k8s.io/kustomize/kustomize/v5@$(KUSTOMIZE_VER)

# Apple-Silicon target for the darwin binaries.
DARWIN_ARCH ?= arm64

.PHONY: all
all: generate manifests fmt vet build test

.PHONY: generate
generate: ## Generate DeepCopy methods.
	$(CONTROLLER_GEN) object:headerFile="hack/boilerplate.go.txt" paths="./api/v1alpha1"

.PHONY: manifests
manifests: ## Generate CRDs and RBAC.
	$(CONTROLLER_GEN) crd paths="./api/v1alpha1" output:crd:artifacts:config=config/crd/bases
	$(CONTROLLER_GEN) rbac:roleName=manager-role paths="./internal/controller/..." output:rbac:artifacts:config=config/rbac

.PHONY: fmt
fmt: ## Run gofmt.
	gofmt -w .

.PHONY: vet
vet: ## Run go vet for the Linux controller build.
	GOOS=linux CGO_ENABLED=0 go vet ./...

.PHONY: build
build: build-manager ## Build the Linux controller binary (alias).

.PHONY: build-manager
build-manager: ## Build the manager (Linux controller) binary.
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/manager ./cmd/manager

.PHONY: build-daemon
build-daemon: ## Build capvz-daemon (run on macOS).
	GOOS=darwin GOARCH=$(DARWIN_ARCH) go build -o bin/capvz-daemon ./cmd/capvz-daemon

.PHONY: build-runner
build-runner: ## Build capvz-runner (MAC ONLY: links Virtualization.framework via cgo).
	GOOS=darwin GOARCH=$(DARWIN_ARCH) CGO_ENABLED=1 go build -o bin/capvz-runner ./cmd/capvz-runner

.PHONY: sign
sign: ## Codesign capvz-runner with the virtualization entitlement (MAC ONLY). Sign once; every VM uses this binary.
	codesign --entitlements entitlements.plist -s - ./bin/capvz-runner
	codesign --entitlements entitlements.plist -s - ./bin/capvz-daemon

.PHONY: proto
proto: ## Regenerate the gRPC stubs from proto/ (needs protoc + protoc-gen-go + protoc-gen-go-grpc).
	protoc --proto_path=proto \
		--go_out=. --go_opt=module=github.com/klotho-k8s/cluster-api-provider-vz \
		--go-grpc_out=. --go-grpc_opt=module=github.com/klotho-k8s/cluster-api-provider-vz \
		proto/vzagent/v1/agent.proto

.PHONY: test
test: ## Run unit tests (no macOS host required).
	CGO_ENABLED=0 go test ./... -count=1

.PHONY: release-manifests
release-manifests: manifests ## Render the infrastructure-components manifest.
	$(KUSTOMIZE) build config/default > infrastructure-components.yaml
