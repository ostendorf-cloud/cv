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
| `service.adminPort` | govue's admin listener's Service port: health, readiness, metrics. | `8081` |
| `ingress.enabled` | Expose the service through an Ingress. Mutually exclusive with `httpRoute.enabled`. | `false` |
| `httpRoute.enabled` | Expose through a Gateway API HTTPRoute. Mutually exclusive with `ingress.enabled`. | `false` |
| `httpRoute.parentRefs.name` | Name of the Gateway to attach to. Required when `httpRoute.enabled` is `true`. | `""` |
| `httpRoute.parentRefs.namespace` | Namespace the Gateway lives in. Required when `httpRoute.enabled` is `true`. | `""` |
| `metrics.serviceMonitor.enabled` | Render a ServiceMonitor for the Prometheus Operator, scraping the Service port `admin` at `/metrics`. | `false` |
| `metrics.serviceMonitor.interval` | Scrape interval, for example `30s`. Empty leaves the field out, so the interval of the Prometheus applies. | `""` |
| `metrics.serviceMonitor.labels` | Extra labels on the ServiceMonitor, for example the label its Prometheus selects monitors by. They win over a label of the chart with the same key. | `{}` |
| `config.addr` | The public listener's address, passed as `ADDR`. | `:8080` |
| `config.adminAddr` | govue's admin listener's address, passed as `ADMIN_ADDR`. | `:8081` |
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
  `admin` at `/metrics`.
- The chart has no NetworkPolicy, so nothing restricts ingress to the admin port. A future
  NetworkPolicy must admit the scraper with the `ostendorf-netpol.scraperRule` helper of the
  library chart, or the scrape fails.

## Upgrade notes

No breaking change yet; this is the chart's first version.

## Uninstall

`helm uninstall` removes every object this chart creates. Nothing is left behind: the
chart creates no PersistentVolumeClaim and no Secret.
