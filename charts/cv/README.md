# cv

The service cvd, which serves the curriculum vitae of Simon Ostendorf as JSON.

**Homepage:** <https://github.com/ostendorf-cloud/cv>

The image holds the data of the curriculum vitae, so a new release of the chart and the image brings new data. The service has no database. Without a reader verifier file all requests under `/v1` return 401. Probes and metrics work independently.

Set `apiTokensSecretName` and `apiTokensSecretKey` to mount the verifier file read-only. Each line contains `name cv:read expires sha256` with an RFC 3339 expiry and a 64-digit hexadecimal SHA-256 digest. Use separate names and digests for each reader. Restart the pods after rotation. Keep GitHub credentials separate. Use only a private Gateway and allow its dataplane or the reader pods in the ingress peers of the NetworkPolicy.

## Calling the service

The Go reader requires HTTPS except on loopback. Site servers send requests over the VPN through the private Gateway. The chart creates no Ingress or HTTPRoute by default.

```
GET /v1/cv?lang=en HTTP/1.1
Authorization: Bearer <reader-token>
```

`lang` is `de` or `en`, and `de` is the default. The answer carries an `ETag`, and a request with a matching `If-None-Match` is answered with 304.

The projects alone are at `/v1/projects?lang=en`. The two-hour refresh interval allows one replica to read 29 projects in 59 anonymous calls per round. Stagger restarts when several pods share an egress IP. Monitor `cvd_github_refresh_age_seconds` for stale data. A value of -1 means no round has completed.

The PDF of the same data is at `/v1/cv.pdf?lang=en`, with the same rules for `lang` and `ETag`. The image holds the PDFs and the chart sets `CVD_PDF_DIR=/pdf`. The service loads all eight variants. Each site can request `contact=false` to omit the contact block and `skill_levels=true` or `false` to override `showSkillLevels`. Omitted options use the full contact block and the configured skill setting. Without a PDF of a language the route answers 503 with the code `pdf_unavailable`.

## Hosts and paths

With `ingressHost` set, `ingressEnabled` creates an Ingress and `httpRouteEnabled` creates a Gateway API HTTPRoute. The HTTPRoute needs `httpRouteParentRefs`, the Gateway it attaches to: without one the installation fails. The chart does not create the Gateway. The service answers only `/v1`. With `ingressPath: /api` the private path is `/api/v1/cv`, and the route removes its prefix:

- The HTTPRoute of the chart has a `URLRewrite` filter with `ReplacePrefixMatch: /`.
- An Ingress needs the rewrite of its controller, set in `ingressAnnotations`. For ingress-nginx set `ingressRulePath: /api(/|$)(.*)` and the annotations `nginx.ingress.kubernetes.io/use-regex: "true"` and `nginx.ingress.kubernetes.io/rewrite-target: /$2`. For Traefik create a `StripPrefix` middleware and name it in `traefik.ingress.kubernetes.io/router.middlewares`.

## Source Code

* <https://github.com/ostendorf-cloud/cv>

## Requirements

Kubernetes: `>=1.30.0-0`

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| affinity | object | `{}` | Affinity of the pods. |
| apiTokensSecretKey | string | `"readers"` | Key of the verifier file in the existing Secret. |
| apiTokensSecretName | string | `""` | Existing Secret with reader verifiers. Empty denies all API requests. |
| extraEnv | list | `[]` | More environment variables of the service, in the form of a container `env` list. An entry may use `valueFrom`. |
| extraVolumeMounts | list | `[]` | More volume mounts of the container. |
| extraVolumes | list | `[]` | More volumes of the pod. |
| fullnameOverride | string | `""` | Replaces the whole resource name prefix. |
| githubEnabled | bool | `true` | Add each project's languages and latest release from GitHub to the documents, and refresh them (`CVD_GITHUB_ENABLED`). The pod needs egress to `api.github.com:443`. The `NetworkPolicy` of the chart limits ingress only, so it does not block this, but a cluster policy that denies egress must allow it. With `false` the service makes no GitHub call. |
| githubRefreshInterval | string | `"2h"` | Time between two refreshes of the GitHub data, a Go duration from `1m` to `168h` (`CVD_GITHUB_REFRESH_INTERVAL`). Without a token one refresh makes one call per inventory page and two calls per project, against GitHub's limit of 60 calls an hour for anonymous calls. |
| githubTokenSecretKey | string | `"token"` | Key of the token in the Secret. |
| githubTokenSecretName | string | `""` | Name of an existing Secret that holds a GitHub token. The chart mounts it as a file and sets `CVD_GITHUB_TOKEN_FILE`. Empty means anonymous calls. The token needs no scope: the service reads public repositories only. |
| hardeningEnabled | bool | `true` | Harden the pod and the container: non-root user 65532, read-only root file system, no privilege escalation, all capabilities dropped, seccomp `RuntimeDefault`. With `false` the chart sets only `podSecurityContext` and `securityContext`. The test pod follows it. |
| httpRouteEnabled | bool | `false` | Create a Gateway API HTTPRoute for the host. The chart does not create the Gateway. |
| httpRouteParentRefs | list | `[]` | Parent references of the HTTPRoute, for example `[{name: gateway, namespace: infra}]`. Required while `httpRouteEnabled` is on and `ingressHost` is set: the chart fails without one, because such a route attaches to no Gateway. |
| imageDigest | string | `""` | Digest of the image, for example `sha256:...`. It replaces the tag. |
| imagePullPolicy | string | `"IfNotPresent"` | Pull policy of the image. |
| imagePullSecrets | list | `[]` | Names of existing image pull Secrets, for example `[{name: registry-pull}]`. |
| imageRepository | string | `"ghcr.io/ostendorf-cloud/cv-api"` | Repository of the image of the service `cvd`. |
| imageTag | string | `""` | Tag of the image. Empty means the `appVersion` of the chart. |
| ingressAnnotations | object | `{}` | Annotations of the Ingress, for example the path rewrite of the controller. |
| ingressClassName | string | `""` | Ingress class, for example `nginx` or `traefik`. Empty uses the default class. |
| ingressEnabled | bool | `false` | Create an Ingress for the host. |
| ingressHost | string | `""` | Host of the Ingress and the HTTPRoute. Empty creates none. The websites call the service inside the cluster, so the default is no host. |
| ingressPath | string | `""` | Path prefix of the service on its host, for example `/api`. Empty means the root. The service always speaks `/v1`: the HTTPRoute removes the prefix with a `URLRewrite` filter, and an Ingress needs the rewrite annotation of its controller in `ingressAnnotations`. |
| ingressRulePath | string | `""` | The path of the Ingress rule when it differs from the prefix. ingress-nginx removes a prefix with a regular expression, for example `/api(/|$)(.*)`. The rule then has the path type `ImplementationSpecific`. Empty uses `ingressPath` with the path type `Prefix`. |
| ingressTlsSecret | string | `""` | Name of the TLS Secret of the host. Empty adds no TLS block. |
| logLevel | string | `"info"` | Log level: `debug`, `info`, `warn` or `error` (`CVD_LOG_LEVEL`). |
| nameOverride | string | `""` | Replaces the chart name in resource names. |
| networkPolicyEnabled | bool | `false` | Create a NetworkPolicy. It limits ingress only. |
| networkPolicyIngressFrom | list | `[]` | Peers that may reach the HTTP port, in the form of `NetworkPolicy` `from` entries. Empty allows every source. |
| networkPolicyMetricsFrom | list | `[]` | Peers that may reach the metrics port, in the form of `NetworkPolicy` `from` entries. Empty creates no rule for the port, so no source may reach it. |
| nodeSelector | object | `{}` | Node selector of the pods. |
| podAnnotations | object | `{}` | Annotations of the pods. |
| podDisruptionBudgetEnabled | bool | `false` | Create a PodDisruptionBudget. |
| podDisruptionBudgetMaxUnavailable | int | `1` | Pods that may be unavailable during a voluntary disruption. |
| podLabels | object | `{}` | Labels of the pods. |
| podSecurityContext | object | `{}` | Security context of the pod. Used only with `hardeningEnabled: false`. |
| preStopSleepSeconds | int | `5` | Seconds the pod waits in `preStop` before the service gets `SIGTERM`. The service stops accepting at once, so this gives the Service time to drop the pod from its endpoints and a rolling update does not produce failed requests. The pod gets this plus 30 seconds to stop. Needs Kubernetes 1.30. |
| replicaCount | int | `1` | Number of pods. The service is stateless: every pod renders the same documents from the data in its image. |
| resources | object | `{}` | Resources of the container. Empty by default. Example: `{requests: {cpu: 20m, memory: 32Mi}, limits: {memory: 64Mi}}`. |
| securityContext | object | `{}` | Security context of the container. Used only with `hardeningEnabled: false`. |
| serviceAccountAnnotations | object | `{}` | Annotations of the ServiceAccount. |
| serviceAccountCreate | bool | `true` | Create a ServiceAccount. |
| serviceAccountName | string | `""` | Name of the ServiceAccount. Empty means the name of the component. |
| serviceMonitorEnabled | bool | `false` | Create a ServiceMonitor. It needs the CRD of the Prometheus Operator. |
| serviceMonitorInterval | string | `"30s"` | Scrape interval. |
| serviceMonitorLabels | object | `{}` | Extra labels of the ServiceMonitor, for example the release label the operator selects on. |
| serviceType | string | `"ClusterIP"` | Service type of the Service that carries the HTTP port. The metrics port has a Service of its own, always of type ClusterIP. |
| showSkillLevels | bool | `false` | Serve the PDF that prints the level of every skill (`CVD_SHOW_SKILL_LEVELS`). It changes the PDF only. The levels of languages always show. |
| tolerations | list | `[]` | Tolerations of the pods. |
