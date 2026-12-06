# cv

Helm chart for `cvd`, the service serving Simon Ostendorf's curriculum vitae over HTTP
inside the cluster.

## Prerequisites

- Kubernetes 1.26 or newer.
- The Gateway API CRDs installed and a `Gateway` already running, only if `httpRoute.enabled`
  is set to `true`.

## Values

The table lists the main keys only. `values.yaml` and `values.schema.json` hold every key.

| Key | Description | Default |
| --- | --- | --- |
| `replicaCount` | Number of pod replicas. | `1` |
| `image.repository` | Container image repository. | `ghcr.io/ostendorf-cloud/cv` |
| `image.tag` | Image tag. Defaults to the chart's `appVersion`. | `""` |
| `image.pullPolicy` | Image pull policy. | `IfNotPresent` |
| `serviceAccount.create` | Whether to create a ServiceAccount. | `true` |
| `service.port` | Public listener's Service port. | `8080` |
| `service.metricsPort` | govue's metrics port, the Service port for health, readiness and metrics. | `8081` |
| `ingress.enabled` | Expose the service through an Ingress. Mutually exclusive with `httpRoute.enabled`. | `false` |
| `httpRoute.enabled` | Expose through a Gateway API HTTPRoute. Mutually exclusive with `ingress.enabled`. | `false` |
| `httpRoute.parentRefs.name` | Name of the Gateway to attach to. Required when `httpRoute.enabled` is `true`. | `""` |
| `httpRoute.parentRefs.namespace` | Namespace the Gateway lives in. Required when `httpRoute.enabled` is `true`. | `""` |
| `metrics.serviceMonitor.enabled` | Render a ServiceMonitor for the Prometheus Operator, scraping the Service port `metrics` at `/metrics`. | `false` |
| `metrics.serviceMonitor.interval` | Scrape interval, for example `30s`. Empty leaves the field out, so the interval of the Prometheus applies. | `""` |
| `metrics.serviceMonitor.labels` | Extra labels on the ServiceMonitor, for example the label its Prometheus selects monitors by. They win over a label of the chart with the same key. | `{}` |
| `networkPolicy.enabled` | Render a default deny NetworkPolicy for the pods of this release. | `true` |
| `networkPolicy.ingress.namespace` | Namespace of the ingress controller or Gateway allowed to reach the `http` port. | `gateway-system` |
| `networkPolicy.monitoring.namespace` | Namespace of the Prometheus allowed to reach the `metrics` port. | `monitoring` |
| `config.addr` | The public listener's address, passed as `ADDR`. | `:8080` |
| `config.metricsAddr` | govue's metrics port address, passed as `METRICS_ADDR`. | `:8081` |
| `config.logLevel` | `LOG_LEVEL`. | `info` |
| `config.dataDir` | Absolute path of the CV data directory, passed as `DATA_DIR`. | `/data` |
| `data.existingConfigMap` | Name of a ConfigMap with the keys `cv.de.yaml` and `cv.en.yaml`, mounted read only at `config.dataDir`. Empty uses the data embedded in the image. | empty |

`cvd` reads the data once at start, and the chart does not create the ConfigMap, so it adds
no checksum annotation. After a change to the ConfigMap, restart the deployment, for example
with `kubectl rollout restart` on the release's deployment.

## Metrics

`templates/servicemonitor.yaml` is copied from the reference ServiceMonitor of the
`ostendorf-netpol` library chart (charts repository, version 0.2.0). It renders nothing
until `metrics.serviceMonitor.enabled` is `true`.

- The ServiceMonitor CRD of the Prometheus Operator must exist in the cluster, but only
  while the switch is on. The chart never ships the CRD.
- It selects this release's Service by its selector labels and scrapes the port named
  `metrics` at `/metrics`.
- The chart's NetworkPolicy admits the scraper to the `metrics` port from
  `networkPolicy.monitoring.namespace`. Set it to the namespace of your Prometheus.

## Network policy

`templates/networkpolicy.yaml` renders by default and denies all other traffic to and from
the pods.

- Ingress to the `http` port comes from `networkPolicy.ingress.namespace` only.
- Ingress to the `metrics` port comes from `networkPolicy.monitoring.namespace` only.
- Egress allows DNS (port 53, UDP and TCP) and TCP 443.
- Set `networkPolicy.enabled` to `false` only when the cluster enforces its own policy.
- The two namespace defaults are placeholders. Set them to match the cluster.

## Upgrade notes

Next release:

- The NetworkPolicy is on by default. It denies all traffic the chart does not allow.
- `networkPolicy.ingress.namespace` (default `gateway-system`) and
  `networkPolicy.monitoring.namespace` (default `monitoring`) are placeholders. Set them to
  the real namespaces of the cluster, or traffic to the pods is cut.
- `networkPolicy.enabled=false` restores the old behaviour.
- The admin port is now the metrics port, with no alias. The container port, the Service
  port, the ServiceMonitor endpoint and the NetworkPolicy rule are named `metrics`, not
  `admin`.
- The environment variable `ADMIN_ADDR` is now `METRICS_ADDR`. `cvd` ignores `ADMIN_ADDR`.
- The values `service.adminPort` and `config.adminAddr` are now `service.metricsPort` and
  `config.metricsAddr`. The chart no longer reads the old keys, so rename both in your
  values.
- Update anything outside the chart that refers to the port name `admin`, such as a
  PodMonitor or a NetworkPolicy of your own.

## Uninstall

`helm uninstall` removes every object this chart creates. Nothing is left behind: the
chart creates no PersistentVolumeClaim and no Secret.
