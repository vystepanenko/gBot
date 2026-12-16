# gBot

A simple Telegram bot written in Go as a test task for the **DevOps and Kubernetes** course.

Bot: [t.me/devops_g_bot](https://t.me/devops_g_bot)

Built with [cobra](https://github.com/spf13/cobra) for the CLI and [telebot v4](https://gopkg.in/telebot.v4) for the Telegram Bot API.

## Requirements

- Go 1.26+
- `make` (optional, for the shortcuts below)
- A Telegram bot token from [@BotFather](https://t.me/BotFather)

## Getting a bot token

1. Open [@BotFather](https://t.me/BotFather) in Telegram.
2. Send `/newbot` and follow the instructions (choose a name and a username ending in `bot`).
3. Copy the token BotFather gives you. It looks like `123456789:AAH...`.

Keep the token secret: anyone who has it can control your bot.

## Configuration

The bot reads its token from the `TELE_TOKEN` environment variable:

```bash
read -s TELE_TOKEN   # paste the token, it won't be echoed
export TELE_TOKEN
```

## Running

### With make

```bash
make run C=start
```

### With go

```bash
go run main.go start
```

### From a built binary

```bash
make build
./gbot start
```

The bot logs JSON lines. When it has connected to Telegram you will see:

```json
{"time":"...","level":"INFO","msg":"gBot started","version":"<version>"}
```

The version is taken from git automatically: `<last tag>-<short commit>`, e.g. `v1.0.0-ce7828e`
(`make version` prints it; run `git fetch --tags` first, without tags it is `v0.0.0-<commit>`).

Now open your bot in Telegram and send `/start`.

> Only one instance of the bot can run with the same token at a time. A second one fails with `409 Conflict`.

## CLI commands

| Command         | Description                                   |
|-----------------|-----------------------------------------------|
| `gBot start`    | Start the Telegram bot (alias for `gBot gbot`) |
| `gBot version`  | Print the application version                 |
| `gBot help`     | Show CLI help                                 |

## Bot commands

| Command         | Description                                              |
|-----------------|----------------------------------------------------------|
| `/start`        | Start the bot                                            |
| `/help`         | Show the list of available commands                      |
| `/version`      | Show the bot version                                     |
| `/conversation` | Start a short conversation with inline **Yes/No** buttons |
| `/about`        | Information about the bot                                |
| `/demo_error`   | Simulate a failure, the reply contains the trace id (monitoring demo) |
| `/demo_slow`    | Answer after 1.5–3 s, the reply contains the trace id (monitoring demo) |

The bot also replies to plain text messages:

| Message          | Reply                                        |
|------------------|----------------------------------------------|
| `hello` / `hi`   | Greets you by your first name                |
| `version`        | Shows the bot version                        |
| anything else    | Suggests typing `/help`                      |

## Observability

Every update that the bot handles is one trace. The same trace id is in all three signals:

| Signal  | What | Where it goes |
|---------|------|---------------|
| Traces  | `update <command>` with child spans `telegram <method>` for the Bot API calls | OTLP gRPC |
| Metrics | `gbot.updates` (counter: `command`, `status`), `gbot.update.duration` and `gbot.telegram.request.duration` (histograms, seconds), with trace ids as exemplars | OTLP gRPC, every 10 s |
| Logs    | one JSON line per update with `trace_id`, `span_id`, `command`, `status`, `duration_ms` | stdout |

Set `OTEL_EXPORTER_OTLP_ENDPOINT` to the URL of an OpenTelemetry Collector to export traces and metrics, e.g.
`http://localhost:4317`. The scheme is required. Without the variable nothing is exported and the bot works as usual.

Message texts, user names and chat ids are never recorded. Errors of the long polling itself (for example
`409 Conflict` from a second instance) are not logged: telebot does not report them.

The monitoring stack for Kubernetes is in [gbot-monitoring](https://github.com/vystepanenko/gbot-monitoring).

## Make targets

| Target              | Description                                                                                       |
|---------------------|---------------------------------------------------------------------------------------------------|
| `make version`      | Print the version used for binaries and image tags: `<last tag>-<short commit>`                 |
| `make run C=<args>` | Run the app with `go run`. `C` is passed as CLI arguments, e.g. `make run C=start`                |
| `make format`       | Format all Go sources with `gofmt -s -w`                                                          |
| `make lint`         | Run `go vet ./...`                                                                                |
| `make test`         | Run `go test -v ./...`                                                                            |
| `make get`          | Download Go module dependencies                                                                   |
| `make build`        | Build the `gbot` binary for the host platform (or `TARGETOS`/`TARGETARCH` if set)                 |
| `make linux`        | Build for Linux amd64 → `gbot`                                                                    |
| `make arm`          | Build for Linux arm64 → `gbot`                                                                    |
| `make macos`        | Build for macOS arm64 (Apple Silicon) → `gbot`                                                    |
| `make windows`      | Build for Windows amd64 → `gbot.exe`                                                              |
| `make image`        | Build a Docker image for the host architecture                                                    |
| `make push`         | Push the image to the registry (`ghcr.io/vystepanenko/gbot` by default: `REGISTRY`/`REPOSITORY`)  |
| `make clean`        | Remove built binaries and the Docker image (`docker rmi <IMAGE_TAG>`)                             |

## Multi-platform builds and testing (for QA)

This section describes how to build the bot and run tests on different platforms and architectures:
Linux, arm, macOS and Windows.

### Requirements

- `make`, `git`, Go 1.26+ (for local binaries)
- Docker 23+ with BuildKit enabled (the default). A plain `docker build` is used, **no buildx and no QEMU** needed
- **Windows:** run `make` from Git Bash, MSYS2 or WSL (`uname` is needed to detect the host platform); `cmd.exe` and PowerShell are not supported
- Push to the registry only: `docker login ghcr.io`

### Building binaries

Each target cross-compiles a static binary (`CGO_ENABLED=0`) into the project root:

```bash
make linux     # Linux   amd64 → ./gbot
make arm       # Linux   arm64 → ./gbot
make macos     # macOS   arm64 → ./gbot
make windows   # Windows amd64 → ./gbot.exe
```

Any other combination can be built directly:

```bash
make build TARGETOS=darwin TARGETARCH=amd64   # macOS on Intel
make build TARGETOS=linux  TARGETARCH=arm64
```

> All targets except `windows` write to the same `./gbot` file, so the last build overwrites the previous one.

Check the result:

```bash
file gbot        # e.g. "ELF 64-bit LSB executable, ARM aarch64" or "Mach-O 64-bit arm64 executable"
./gbot version   # only on a matching host
```

### Docker image for test runs

`make image` builds an image **for the architecture of the host where it is run**:

| Host                         | Image platform | Emulation      |
|------------------------------|----------------|----------------|
| Linux x86_64                 | `linux/amd64`  | none           |
| Linux arm64 (Raspberry Pi, Graviton) | `linux/arm64` | none   |
| macOS Apple Silicon (M1+)    | `linux/arm64`  | none (no Rosetta, no QEMU) |
| macOS Intel                  | `linux/amd64`  | none           |
| Windows x86_64 (Docker Desktop) | `linux/amd64` | none          |

How this works without emulation: the builder stage runs on the native platform of the build host
(`FROM --platform=$BUILDPLATFORM`), and Go cross-compiles the binary for the target platform
(`GOOS=$TARGETOS GOARCH=$TARGETARCH`). The final image is `scratch` and contains only the binary and CA certificates.

Images are tagged as:

```
<REGISTRY>/<REPOSITORY>:<version>-linux-<arch>
# e.g. ghcr.io/vystepanenko/gbot:v1.0.0-ce7828e-linux-amd64
```

The image is always a Linux image, so the OS part is always `linux` (not the host OS). This matches the
Helm chart, which builds the image reference as `<registry>/<repository>:<tag>-<os>-<arch>`
from `helm/values.yaml`.

The base image (`quay.io/projectquay/golang`) and the registry (`ghcr.io`) are not on Docker Hub,
so Docker Hub licensing and pull rate limits do not apply.

### Typical test flow

```bash
# 1. Build the image for this host
make image

# 2. Find the tag
docker image ls ghcr.io/vystepanenko/gbot

# 3. Run the binary in the container
docker run --rm ghcr.io/vystepanenko/gbot:<tag> version
docker run --rm -e TELE_TOKEN ghcr.io/vystepanenko/gbot:<tag> start

# 4. Clean up: removes the binaries and the image built in step 1
make clean
```

An image for a different architecture can also be built (the binary is still cross-compiled, no emulation during the build).
Running it, however, needs a host with that architecture:

```bash
make image TARGETARCH=arm64
make clean TARGETARCH=arm64
```

> `make clean` removes the image whose tag is computed from the **current** commit.
> Run it before committing or switching branches, otherwise remove the old image manually with `docker rmi <tag>`.

### Release image

A release image is tagged with the release version only (no commit hash), by overriding `VERSION`.
`TARGETARCH=amd64` builds the architecture the Helm chart uses by default, whatever the host architecture:

```bash
make image VERSION=v1.0.0 TARGETARCH=amd64    # → ghcr.io/vystepanenko/gbot:v1.0.0-linux-amd64
make push  VERSION=v1.0.0 TARGETARCH=amd64
make clean VERSION=v1.0.0 TARGETARCH=amd64    # without VERSION, clean targets the <tag>-<commit> image
```

> The published chart `gbot-1.0.0.tgz` (see [Helm](#helm)) predates the `-linux-` part and uses the image
> `ghcr.io/vystepanenko/gbot:v1.0.0-amd64`.

## Helm

The bot can be installed on a Kubernetes cluster with the Helm chart from the [GitHub releases](https://github.com/vystepanenko/gBot/releases).
The chart source is in [`helm/`](helm); on the `develop` branch it is deployed automatically by ArgoCD
or Flux (see [CI/CD](#cicd) and [Delivery with Flux](#delivery-with-flux)). The steps below install the published chart `1.0.0`.

1. Create a Telegram bot token with [@BotFather](https://t.me/BotFather) (see [Getting a bot token](#getting-a-bot-token)).
2. Store it in a Kubernetes Secret. The chart reads the key `token` from the Secret `gbot` into `TELE_TOKEN`:

   ```bash
   read -s TELE_TOKEN   # paste the token, it won't be echoed or saved in shell history
   kubectl create secret generic gbot --from-literal=token="$TELE_TOKEN"
   ```

3. Install the chart:

   ```bash
   helm install gbot https://github.com/vystepanenko/gBot/releases/download/v1.0.0/gbot-1.0.0.tgz
   ```

4. Check that the bot is running: the pod is `Running` with 0 restarts and the log shows `gBot v1.0.0 started`
   (the log line alone is not enough: it is printed before the token is checked):

   ```bash
   kubectl get pods -l app.kubernetes.io/instance=gbot
   kubectl logs deploy/gbot
   ```

   Then send `/start` to the bot in Telegram.

Chart values (chart `1.2.0` in [`helm/`](helm); the image is `<registry>/<repository>:<tag>-<os>-<arch>`):

| Value                  | Default              | Description                                                      |
|------------------------|----------------------|------------------------------------------------------------------|
| `image.registry`       | `ghcr.io`            | Container registry                                               |
| `image.repository`     | `vystepanenko/gbot`  | Image repository in the registry                                 |
| `image.tag`            | `v1.0.0-<commit>`    | `<last tag>-<short commit>`; set by CI on every push to `develop` |
| `image.os`             | `linux`              | Image OS, part of the tag                                        |
| `image.arch`           | `amd64`              | Image architecture, the tag suffix                               |
| `teleToken.secretName` | `gbot`               | Secret with the bot token, read into `TELE_TOKEN`                |
| `teleToken.secretKey`  | `token`              | Key of the token in that Secret                                  |
| `otel.endpoint`        | `""`                 | OpenTelemetry Collector URL with the scheme, e.g. `http://otel-collector.monitoring:4317`; empty = no export |
| `resources`            | 10m / 32Mi, limit 128Mi | Container resources                                           |
| `replicaCount`         | `1`                  | Keep 1: a second replica with the same token gets `409 Conflict` |

Chart `1.0.0` (the published release) has `image.repository: ghcr.io/vystepanenko`, `image.tag: v1.0.0`,
`image.arch: amd64` and builds the image as `<repository>/<chart name>:<tag>-<arch>`.

The commands above assume the release name `gbot` and the current namespace: with another release name
the Deployment is called `<release>-gbot` (unless the release name already contains `gbot`),
and the Secret must be in the release namespace.

Build and test the chart locally:

```bash
helm lint helm
helm template gbot helm
helm package helm        # → gbot-<chart version>.tgz
```

## CI/CD

Every push to the `develop` branch runs the GitHub Actions workflow [`.github/workflows/cicd.yaml`](.github/workflows/cicd.yaml).
It tests the code, builds the image, pushes it to `ghcr.io` and writes the new tag into `helm/values.yaml`.
ArgoCD watches `helm/` on `develop` and deploys every new tag to Kubernetes (GitOps: CI never talks to the cluster).

```mermaid
flowchart TB
    dev([Developer]) -->|"git push develop"| repo[("GitHub repo gBot<br/>branch develop")]
    repo -->|"push event"| ci

    subgraph actions["GitHub Actions: cicd.yaml"]
        direction TB
        ci["Job CI<br/>checkout (with tags)<br/>make test<br/>make version<br/>login ghcr.io<br/>make image push"]
        cd["Job CD<br/>yq: image.tag = version<br/>commit + push"]
        ci -->|"needs: ci"| cd
    end

    ci -->|"image v1.0.0-commit-linux-amd64"| ghcr[("ghcr.io<br/>vystepanenko/gbot")]
    cd -->|"commit helm/values.yaml"| repo

    subgraph k8s["Kubernetes cluster"]
        argo["ArgoCD<br/>Application gbot"]
        deploy["Deployment gbot<br/>namespace gbot"]
        secret["Secret gbot<br/>TELE_TOKEN"]
        argo -->|"helm template + sync"| deploy
        secret -.->|"env TELE_TOKEN"| deploy
    end

    repo -->|"ArgoCD polls helm/ on develop"| argo
    ghcr -->|"pull image"| deploy
    deploy <-->|"long polling"| tg["Telegram Bot API"]
    user([Telegram user]) <-->|"/start, /version"| tg
```

| Step | Where | What happens |
|------|-------|--------------|
| 1. Push | developer | `git push` to `develop` triggers the workflow |
| 2. Job `CI` | GitHub Actions | checkout with full history (the version comes from git tags), `make test`, `make version` → `v1.0.0-<commit>`, login to `ghcr.io` with `GITHUB_TOKEN`, `make image push TARGETARCH=amd64` → `ghcr.io/vystepanenko/gbot:v1.0.0-<commit>-linux-amd64` |
| 3. Job `CD` | GitHub Actions | runs only after `CI` succeeded: `yq` sets `image.tag` in `helm/values.yaml` to the same version, `github-actions` commits and pushes it to `develop` (a push with `GITHUB_TOKEN` does not start the workflow again) |
| 4. Sync | ArgoCD | notices the new commit (polls every ~3 minutes), renders the chart and rolls out the Deployment with the new image |
| 5. Run | Kubernetes | the pod pulls the image from `ghcr.io` and the bot answers in Telegram; `/version` shows `v1.0.0-<commit>` |

Runs go one at a time: if several pushes arrive while a run is in progress, only the newest one is built
(the older pending runs are cancelled). After each run `develop` on GitHub has one more commit (the tag update), so
run `git pull` before the next push. If the `CD` push is rejected because `develop` moved meanwhile, don't re-run
it (a re-run checks out the same commit and is rejected again): the run of the newer push sets the tag.

### One-time setup

1. **ghcr.io access for the workflow.** If the package `gbot` was first pushed from the command line, open
   the package settings → *Manage Actions access* → add the repository `gBot` with the **Write** role.
   Otherwise the image push fails with `403`. The package must be public for the cluster to pull it without credentials.
2. **Kubernetes cluster with ArgoCD**, e.g. a local [kind](https://kind.sigs.k8s.io/) cluster with its own kubeconfig:

   ```bash
   kind create cluster --name gbot-argocd --kubeconfig ~/.kube/gbot-argocd.yaml
   export KUBECONFIG=~/.kube/gbot-argocd.yaml
   kubectl config current-context    # kind-gbot-argocd
   kubectl create namespace argocd
   kubectl apply -n argocd --server-side -f https://raw.githubusercontent.com/argoproj/argo-cd/stable/manifests/install.yaml
   kubectl wait -n argocd --for=condition=Ready pods --all --timeout=300s
   ```

   > Every `kubectl` command in this section and in [Check a deployment](#check-a-deployment) must target
   > this cluster. `KUBECONFIG` is set only in the current shell: in a new terminal run the `export` again
   > (each block below starts with it), otherwise `kubectl` falls back to the default kubeconfig and its
   > current context, which may be a different cluster.

3. **Bot token Secret** in the namespace the bot runs in (the token is never stored in git):

   ```bash
   export KUBECONFIG=~/.kube/gbot-argocd.yaml
   kubectl create namespace gbot
   read -s TELE_TOKEN
   kubectl create secret generic gbot -n gbot --from-literal=token="$TELE_TOKEN"
   ```

4. **ArgoCD Application** ([`argocd/application.yaml`](argocd/application.yaml)): chart `helm/` from the branch
   `develop`, release `gbot` in the namespace `gbot`, automatic sync:

   ```bash
   export KUBECONFIG=~/.kube/gbot-argocd.yaml
   kubectl apply -f argocd/application.yaml
   ```

### Check a deployment

```bash
export KUBECONFIG=~/.kube/gbot-argocd.yaml
kubectl get application gbot -n argocd     # SYNC STATUS Synced, HEALTH STATUS Healthy
kubectl get pods -n gbot                   # Running, 0 restarts
kubectl logs -n gbot deploy/gbot           # "msg":"gBot started","version":"v1.0.0-<commit>"
```

Then send `/version` to the bot: it answers with the same `v1.0.0-<commit>` as `image.tag` in `helm/values.yaml`.

ArgoCD UI: `kubectl port-forward svc/argocd-server -n argocd 8080:443`, open https://localhost:8080,
user `admin`, password from `kubectl get secret argocd-initial-admin-secret -n argocd -o jsonpath='{.data.password}' | base64 -d`.

### Delivery with Flux

The same tag-update commit can be delivered by [Flux](https://fluxcd.io/) instead of ArgoCD: CI does not change,
Flux is just another consumer of `helm/` on `develop`. The GKE cluster, Flux and its GitOps repository are created
with Terraform in [tf-gke-infra](https://github.com/vystepanenko/tf-gke-infra); the gBot manifests live in
[flux-gitops](https://github.com/vystepanenko/flux-gitops) under `clusters/gbot/`:

| Object | Spec |
|--------|------|
| `Namespace gbot` | — |
| `GitRepository gbot` | this repo, branch `develop`, checked every minute |
| `HelmRelease gbot` | chart `./helm` from `GitRepository/gbot`, `reconcileStrategy: Revision`, every minute |

`reconcileStrategy: Revision` builds a new chart artifact (`1.2.0+<commit>`) for every commit on `develop`.
With the default `ChartVersion` Flux would only upgrade when `version` in `helm/Chart.yaml` changes, and CI
changes `image.tag` in `values.yaml`, not the chart version. The Secret `gbot` is created by hand in the `gbot`
namespace, before the `HelmRelease` is committed (`kubectl -n gbot create secret generic gbot --from-literal=token=...`,
see [flux-gitops](https://github.com/vystepanenko/flux-gitops#the-token-secret)).

```bash
flux get sources git gbot -n gbot     # develop@sha1:<commit of the tag update>
flux get helmreleases -n gbot         # 1.2.0+<same commit>, Ready
kubectl get deploy gbot -n gbot -o jsonpath='{..image}'   # ...:v1.0.0-<code commit>-linux-amd64
```

## Jenkins pipeline

[`pipeline/jenkins.groovy`](pipeline/jenkins.groovy) is a declarative Jenkins Pipeline for a parameterized
multi-platform build. It runs on the Jenkins controller itself (`agent any`) and calls the same make targets
as a local build. Each build archives one binary: `gbot`, or `gbot.exe` for Windows.

| Parameter    | Choices / default                      | Effect                              |
|--------------|----------------------------------------|-------------------------------------|
| `OS`         | `linux` (default), `darwin`, `windows` | `TARGETOS` of `make build`          |
| `ARCH`       | `amd64` (default), `arm64`             | `TARGETARCH` of `make build`        |
| `SKIP_LINT`  | `false`                                | skip the `Lint` stage (`make lint`) |
| `SKIP_TESTS` | `false`                                | skip the `Test` stage (`make test`) |

Stages: `Lint` → `Test` → `Build` (`make build`, archive the binary). The workspace is deleted after every build.

### One-time setup

Jenkins runs in a local [kind](https://kind.sigs.k8s.io/) cluster, installed with the official Helm chart and
[`pipeline/jenkins/values.yaml`](pipeline/jenkins/values.yaml):

- the controller image is [`pipeline/jenkins/Dockerfile`](pipeline/jenkins/Dockerfile): the stock
  `jenkins/jenkins` image plus `make` and Go, which the build needs;
- the controller has 1 executor and there are no Kubernetes agent pod templates, so builds run on the controller;
- the job `gbot` is created at startup by Configuration as Code + Job DSL.

```bash
docker build -t gbot-jenkins:2.580.2-jdk25-go1.26 pipeline/jenkins
kind create cluster --name jenkins --kubeconfig ~/.kube/jenkins-kind.yaml
kind load docker-image gbot-jenkins:2.580.2-jdk25-go1.26 --name jenkins

export KUBECONFIG=~/.kube/jenkins-kind.yaml
kubectl config current-context    # kind-jenkins
helm repo add jenkinsci https://charts.jenkins.io/
helm repo update
helm install jenkins jenkinsci/jenkins --version 5.13.3 -f pipeline/jenkins/values.yaml
kubectl rollout status statefulset/jenkins --timeout=600s
```

> `KUBECONFIG` is set only in the current shell: in a new terminal run the `export` again (each block below
> starts with it), otherwise `kubectl` falls back to the default kubeconfig and its current context, which may
> be a different cluster.

Open the UI (the command keeps running, use a separate terminal for the rest):

```bash
export KUBECONFIG=~/.kube/jenkins-kind.yaml
kubectl port-forward svc/jenkins 8080:8080
```

Open http://localhost:8080, user `admin`, password from:

```bash
export KUBECONFIG=~/.kube/jenkins-kind.yaml
kubectl get secret jenkins -o jsonpath='{.data.jenkins-admin-password}' | base64 -d
```

> The image tag in the Dockerfile, the chart version and `controller.image.tag` in the values go together: the
> chart `5.13.3` ships Jenkins `2.580.2`. The image is never pulled (`pullPolicy: Never`): after rebuilding it,
> run `kind load` again and restart the controller with `kubectl delete pod jenkins-0` (then restart the
> port-forward too).

The job `gbot` is the same as one created by hand: *New Item* → *Pipeline* → Definition
**Pipeline script from SCM** → SCM **Git** → Repository URL `https://github.com/vystepanenko/gBot`,
Credentials `- none -` → Branch Specifier `*/develop` → Script Path `pipeline/jenkins.groovy`.

### Running a build

- The **first** build of the job is started with *Build Now*: Jenkins learns the parameters from
  `jenkins.groovy` during that run, which builds with the defaults (`linux` / `amd64`).
- After that the job shows **Build with Parameters**: pick `OS`, `ARCH` and the skip flags, or keep the defaults.
- The binary is under *Build Artifacts* of the build.

The job is recreated from the configuration on every Jenkins restart, so after a restart the first build is
again a *Build Now*.

## GitLab CI

[`.gitlab-ci.yml`](.gitlab-ci.yml) is the same parameterized multi-platform build as the Jenkins pipeline,
ported to GitLab CI/CD. The repository is pushed to GitLab as a second remote:
[gitlab.com/vystepanenko/gbot](https://gitlab.com/vystepanenko/gbot), where the pipeline runs on GitLab.com
instance runners.

Jobs: `lint` → `test` → `build`. Every job runs in `quay.io/projectquay/golang:1.26` (the toolchain of the
`Dockerfile` builder) and calls the same make targets as Jenkins. `build` keeps one binary as the job
artifact: `gbot`, or `gbot.exe` for Windows.

| Input        | Jenkins parameter | Choices / default                      | Effect                           |
|--------------|-------------------|----------------------------------------|----------------------------------|
| `os`         | `OS`              | `linux` (default), `darwin`, `windows` | `TARGETOS` of `make build`       |
| `arch`       | `ARCH`            | `amd64` (default), `arm64`             | `TARGETARCH` of `make build`     |
| `skip_lint`  | `SKIP_LINT`       | `false`                                | no `lint` job                    |
| `skip_tests` | `SKIP_TESTS`      | `false`                                | no `test` job                    |

### Running a pipeline

- A push to any branch runs the pipeline with the defaults (`linux` / `amd64`, lint and tests on).
- With other inputs: *Build* → *Pipelines* → *New pipeline* → pick the branch → set the values under
  *Inputs* → *New pipeline*.
- The binary is in the artifacts of the `build` job (*Download artifacts* on the job or pipeline page).

### Jenkins → GitLab mapping

| Jenkins (`pipeline/jenkins.groovy`)                           | GitLab (`.gitlab-ci.yml`)                                             |
|---------------------------------------------------------------|-----------------------------------------------------------------------|
| `parameters { choice / booleanParam }`                        | `spec: inputs` (`options`, `type: boolean`, `default`, `description`) |
| *Build with Parameters*                                       | *New pipeline* form, section *Inputs*                                 |
| `environment { TARGETOS = "${params.OS}" … }`                 | global `variables` with `$[[ inputs.os ]]`                            |
| `EXT = params.OS == 'windows' ? '.exe' : ''`                  | `workflow: rules: … variables: { EXT: .exe }`                         |
| `stage('Lint') { when { expression { !params.SKIP_LINT } } }` | job `lint` with `rules: - if: … when: never`                          |
| `agent any` + controller image with `make` and Go             | `default: image:` (a fresh container for every job)                   |
| implicit `checkout scm`                                       | the runner clones the commit (`GIT_DEPTH: "0"` for tags)              |
| `archiveArtifacts artifacts: "gbot${env.EXT ?: ''}"`          | `artifacts: paths: [gbot$EXT]`                                        |
| `post { always { deleteDir() } }`                             | not needed: every job starts from a clean clone                       |

> New GitLab.com projects don't allow pipeline variables to be set from the *New pipeline* form by default,
> so the build parameters are pipeline inputs, not variables. Inputs are substituted when the pipeline is
> created, so a job can't change them.

## Project structure

```
.
├── main.go               # entry point, calls cmd.Execute()
├── Makefile              # build, cross-compile, image and clean targets
├── Dockerfile            # multi-stage build: quay.io golang builder → scratch
├── .dockerignore         # files excluded from the Docker build context
├── .github/workflows/
│   └── cicd.yaml         # CI/CD: test, build and push the image, update the tag in the chart
├── .gitlab-ci.yml        # GitLab CI: the Jenkins multi-platform build ported to GitLab
├── argocd/
│   └── application.yaml  # ArgoCD Application: deploys helm/ from the develop branch
├── pipeline/
│   ├── jenkins.groovy    # Jenkins Pipeline: parameterized multi-platform build
│   └── jenkins/          # Jenkins controller image (make + Go) and Helm chart values
├── helm/                 # Helm chart `gbot`
│   ├── Chart.yaml        # chart version and appVersion
│   ├── values.yaml       # image (tag updated by CI), TELE_TOKEN Secret and OpenTelemetry settings
│   └── templates/        # Deployment, helpers, install notes
├── cmd/                  # CLI commands (cobra)
│   ├── root.go           # root command
│   ├── gbot.go           # `gbot` (`start`) command: creates and starts the bot
│   └── version.go        # `version` command and appVersion variable
└── internal/
    ├── telemetry/        # OpenTelemetry providers and the JSON logger with trace ids
    └── bot/              # Telegram bot logic
        ├── bot.go        # command list and handler registration (Register)
        ├── instrument.go # trace, metrics and log line around every handler
        ├── start.go      # /start
        ├── help.go       # /help (generated from the command list)
        ├── text.go       # plain text messages (OnText)
        ├── version.go    # /version
        ├── about.go      # /about
        ├── demo.go       # /demo_error and /demo_slow
        └── conversation.go # /conversation and inline buttons
```

## Adding a new bot command

1. Declare it in `internal/bot/bot.go`:
   ```go
   cmdPing = command{name: "/ping", description: "check that the bot is alive"}
   ```
2. Add it to the `commands` slice so it appears in `/help`.
3. Create a handler in its own file, e.g. `internal/bot/ping.go`:
   ```go
   func handlePing(ctx telebot.Context) error {
   	return ctx.Send("pong")
   }
   ```
4. Register it in `Register`:
   ```go
   handleCommand(cmdPing, handlePing)
   ```
