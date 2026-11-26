# cluster-api-provider-vz

A [Cluster API](https://cluster-api.sigs.k8s.io/) infrastructure provider for
**Apple's Virtualization.framework** (`vz`). It reconciles Cluster API `Machine`s
into lightweight Linux VMs on an Apple-Silicon Mac, delivering bootstrap data
over a NoCloud cloud-init seed.

> **⚠️ Experimental — single-node, Apple-Silicon dev clusters only.**
> This provider is **experimental** and intended for local development on a
> **single Apple-Silicon Mac**. It is **not** production-ready. There is no
> multi-host support, no load balancer, and no HA: the agreed shape is a **flat,
> single control-plane-node cluster** you spin up on your laptop to iterate on.
> The Linux controller is built, unit tested, and implements the Cluster API
> v1beta2 provider contract. The macOS daemon and runner are written against the
> real `Code-Hex/vz/v3` API and compile in CI on `macos-latest`, but the
> end-to-end VM bring-up has **not** yet been run on hardware — that is what the
> "test on your Mac" section below is for.

## The little-hypervisor architecture

Virtualization.framework objects are cgo-bound and **run-loop / main-thread
affine**: one process can comfortably host one VM with one run loop. There is
also no remote API — the framework only runs locally on macOS. So this provider
splits into three pieces, the same controller/host-agent split the Hyper-V and
Proxmox klotho providers use, adapted to macOS:

```
 Linux pod (in the mgmt cluster)          Apple-Silicon Mac host
 ┌───────────────────────────┐            ┌───────────────────────────────────┐
 │ manager (this controller) │  gRPC/TLS  │ capvz-daemon (launchd LaunchAgent) │
 │  VZCluster / VZMachine     │ ─────────▶ │  - holds ZERO VM objects           │
 │  reconcilers               │  bearer    │  - on-disk registry (vmid→spec)    │
 │  never links vz            │  token     │  - one runner per VM via launchd   │
 └───────────────────────────┘            │  - re-adopts runners on restart    │
                                          │                                    │
                                          │   launchctl bootstrap │ unix sock  │
                                          │            ▼          │   status/  │
                                          │   ┌──────────────────┐│   stop     │
                                          │   │ capvz-runner #vm │◀┘            │
                                          │   │  ONE VZVirtual-  │             │
                                          │   │  Machine + its   │             │
                                          │   │  own run loop    │             │
                                          │   └──────────────────┘             │
                                          └───────────────────────────────────┘
```

1. **`capvz-daemon`** (macOS, host-side, launchd-managed) — the gRPC server the
   in-cluster controller calls. It **holds no VM objects itself**. It keeps a
   small on-disk **registry** (`vmid → cluster, machine, spec, runner control
   socket, launchd label`), manages **one runner process per VM via launchd**
   (`launchctl bootstrap`/`bootout` a per-VM service labeled
   `io.klotho.capvz.<vmid>`), and **reconciles on startup** by scanning the
   registry and `launchctl print`-ing each label to re-adopt live runners. The
   gRPC infra API (Create/Get/Start/Stop/Remove/AttachCloudInit/GetIPAddresses)
   is realized by driving the right runner. **Bouncing the daemon never kills a
   VM** — launchd keeps the runners alive and the daemon re-adopts them.
2. **`capvz-runner`** (macOS, one process per VM) — holds exactly **one**
   `VZVirtualMachine` (via `github.com/Code-Hex/vz/v3`) with its **own run
   loop**. launchd starts it as `capvz-runner --vmid=… --cluster=… --disk=…
   --seed=… …`. It boots a Linux guest and exposes a **Unix-socket control
   channel** back to the daemon (status, graceful/force stop). It exits when its
   VM stops. Identity (cluster/machine) lives in its args + the registry, which
   gives **adopt-by-name recovery** for a lost status write — the same resilience
   the Proxmox/Hyper-V providers have.
3. **The controller** (`cmd/manager`, cross-platform Go, runs as a Linux pod) —
   CRDs **VZCluster / VZClusterTemplate / VZMachine / VZMachineTemplate**, with
   reconcilers that call the daemon over gRPC (the client implements the same
   `pkg/vz.Client` interface the fake and the daemon share).

## CRDs

Four CRDs in the `infrastructure.cluster.x-k8s.io` group (API version
`v1alpha1`):

| Kind | Purpose |
| --- | --- |
| `VZCluster` / `VZClusterTemplate` | Cluster-level infra. Holds the control plane endpoint, the vz `host`, and optional failure domains. |
| `VZMachine` / `VZMachineTemplate` | A single vz VM backing a Cluster API `Machine`. |

## Adoption by name (boot node zero, then adopt)

The machine controller **looks up an existing VM by name first and adopts it if
present**, creating one only when none exists. An external tool can pre-create
"node zero" and hand it to Cluster API, which takes ownership without recreating
it. Lookup name precedence:

1. `VZMachine.spec.vmName`, else
2. the owning `Machine`'s name, else
3. the `VZMachine`'s name.

Adopted VMs are recorded with `status.adopted: true` and are **not**
re-provisioned (no seed re-attach); the provider only ensures they are running.

## Cloud-init delivery (NoCloud seed as a virtio-block device)

Bootstrap data (the Cluster API bootstrap secret's `value`) is delivered as a
**NoCloud `cidata` seed**: an iso9660 image with volume label `CIDATA`
containing `user-data` (the bootstrap secret verbatim) and `meta-data`, built
in-process with [`github.com/kdomanski/iso9660`](https://github.com/kdomanski/iso9660).
Virtualization.framework has **no CD/DVD device**, so the seed is attached as a
**second, read-only `virtio-block` device**; cloud-init's NoCloud datasource
locates it by the `CIDATA` filesystem label whether it is a CD-ROM or a plain
block device. The daemon builds and stores the seed on the Mac (under its data
dir), so no ISO path ever crosses the Linux/macOS boundary.

The guest boots from a **raw arm64 cloud image** you provide via
`VZMachine.spec.image`, using an **EFI boot loader** with a per-VM persistent EFI
variable store (so the image's own GRUB runs). Use an arm64 cloud image (for
example an Ubuntu arm64 cloud image converted to raw).

## Provider ID

```
vz://<host>/<vmid>
```

`<host>` is `VZCluster.spec.host` (default `localhost`), `<vmid>` is the UUID the
daemon assigns the VM (also the cloud-init `instance-id`). The controller sets
`VZMachine.spec.providerID` once the VM exists; the cluster template wires
kubeadm's `--provider-id` to `vz://<host>/{{ ds.meta_data.instance_id }}` so the
node object matches.

## Guest IP discovery

The NAT device does not expose the guest IP directly. The runner discovers it by
matching the VM's stable, locally-administered MAC against the host DHCP lease
database (`/var/db/dhcpd_leases`) and reports it over the control socket. This is
best-effort and only appears after the guest has requested DHCP.

## Security model (mirrors the Hyper-V daemon)

- **Transport:** TLS is always on. With `--tls-cert`/`--tls-key` the daemon
  serves the given cert; otherwise it generates a self-signed cert into its data
  dir on first run, covering `localhost`, the bound host IPs, the hostname, and
  any `--tls-hosts`. The controller trusts it via `--vz-daemon-ca` (system roots
  if empty).
- **Authentication:** every RPC must carry a bearer token, checked by a gRPC
  unary interceptor with a constant-time compare. The controller reads the token
  from `VZ_DAEMON_TOKEN` (shared as a Kubernetes Secret); the daemon reads it
  from `VZ_DAEMON_TOKEN` or a locked-down `--token-file`. Anyone who can reach
  the daemon and present the token can drive your VMs — that is the trust
  boundary; keep the token file `chmod 600` and prefer binding a specific LAN IP.

## Build, sign, and run on your Mac

You need an **Apple-Silicon Mac** with **Xcode command line tools** (`xcode-select
--install`) and **Go 1.26+**.

```sh
# 1. Build the host binaries (the runner links Virtualization.framework via cgo).
make build-daemon       # bin/capvz-daemon
make build-runner       # bin/capvz-runner   (cgo; macOS only)

# 2. Codesign the runner ONCE with the virtualization entitlement. All VMs use
#    this same signed binary. (The daemon is signed too for good measure.)
make sign               # codesign --entitlements entitlements.plist -s - bin/capvz-runner

# 3. Install the binaries and a token, then run the daemon as a LaunchAgent.
sudo mkdir -p /opt/capvz/data
sudo cp bin/capvz-daemon bin/capvz-runner /opt/capvz/
printf '%s' "$(openssl rand -hex 32)" | sudo tee /opt/capvz/data/token >/dev/null
sudo chmod 600 /opt/capvz/data/token

cp launchd/io.klotho.capvz.daemon.plist ~/Library/LaunchAgents/
#   edit paths/token in the plist if you installed elsewhere, then:
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/io.klotho.capvz.daemon.plist

# …or just run it in the foreground while iterating:
VZ_DAEMON_TOKEN=$(cat /opt/capvz/data/token) \
  ./bin/capvz-daemon run --data-dir ./data --runner-bin ./bin/capvz-runner --listen 0.0.0.0:7443
```

Provide a raw arm64 Linux cloud image on the Mac (the path you set in
`VZMachine.spec.image`). A qcow2 cloud image can be converted with
`qemu-img convert -O raw in.qcow2 out.raw`.

## Wire the controller to the daemon

```sh
# Install the provider CRDs/controller (rendered manifest), e.g.:
kubectl apply -f infrastructure-components.yaml

# Share the SAME token the daemon uses:
kubectl create secret generic capvz-daemon-token \
  --from-literal=token="$(cat /opt/capvz/data/token)" -n capi-vz-system

# Point the controller at the Mac. From a cluster running in Docker/Lima on the
# same Mac, host.docker.internal:7443 reaches the daemon; otherwise use the
# Mac's LAN IP. Set VZ_DAEMON_ENDPOINT in config/manager/manager.yaml.
```

With `clusterctl`, this repo is a local provider: `metadata.yaml` maps the v0.1
series to the v1beta2 contract, `templates/cluster-template.yaml` is the flat
single-node topology, and `infrastructure-components.yaml` is the rendered
install manifest.

## What I could and could NOT verify

- **Verified on Linux/CI:** `GOOS=linux go build ./...`, `go vet`, and the unit
  tests (`pkg/agent` gRPC round-trip + auth, `internal/service/vmservice`
  adopt/create/delete, `pkg/cloudinit` seed). The darwin daemon and the non-cgo
  packages also cross-compile for `darwin/arm64`.
- **Verified only in CI (`macos-latest`):** that `cmd/capvz-runner/run_darwin.go`
  (the `Code-Hex/vz/v3` cgo code) and `capvz-daemon` build on a real Mac,
  unsigned. See `.github/workflows/release.yml`.
- **NOT yet verified on hardware:** actually booting a guest, cloud-init pickup
  of the seed, IP discovery via the DHCP leases, and a full single-node cluster
  bring-up. Treat the vz boot path as a first, reviewable implementation.

## Repository layout

```
api/v1alpha1/            CRD types + generated deepcopy
internal/controller/     VZCluster and VZMachine reconcilers
internal/service/vmservice/  adopt-or-create and stop-then-remove VM lifecycle
pkg/vz/                  vz.Client interface + in-memory fake
pkg/agent/               gRPC transport (TLS + bearer token), client/server
pkg/cloudinit/           NoCloud cidata seed builder
pkg/control/             daemon↔runner Unix-socket control protocol
pkg/registry/            daemon's on-disk VM registry
proto/vzagent/v1/        gRPC service definition + generated stubs
cmd/manager/             the Linux controller
cmd/capvz-daemon/        the macOS host daemon (launchd + registry + runners)
cmd/capvz-runner/        the per-VM runner (vz run loop; run_darwin.go is cgo)
launchd/                 daemon LaunchAgent + per-VM runner plist template
entitlements.plist       com.apple.security.virtualization for codesigning
config/                  CRDs, RBAC, manager Deployment, kustomize
templates/               flat single-node Cluster API topology
Dockerfile.linux         controller image
```

## Developing

Requires Go 1.26+. `controller-gen` and `kustomize` run via `go run` at pinned
versions, so no kubebuilder install is needed.

```sh
make generate          # DeepCopy
make manifests         # CRDs + RBAC
make build             # Linux controller binary
make test              # unit tests (no Mac required)
make proto             # regenerate gRPC stubs (needs protoc + the Go plugins)
make release-manifests # render infrastructure-components.yaml
```

## License

MIT (see [LICENSE](LICENSE)). Note the Cluster API ecosystem norm is Apache-2.0;
switch the license if you prefer to align with upstream conventions.
