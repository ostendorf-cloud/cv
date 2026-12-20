# cv

The curriculum vitae of Simon Ostendorf as data, and the service that serves it. The skills of `ostendorf-cloud/skills` carry the rules. They load through `.claude/settings.json`.

- `data/cv.de.yaml` and `data/cv.en.yaml` are the source of the content. Their schema is `internal/cv`.
- `internal/github` is the client of the GitHub API that adds languages and the latest release to the projects. `internal/document` holds the rendered documents and refreshes them.
- `cmd/cv` validates the data and renders it as JSON. `cmd/cvd` serves it over HTTP.
- `api/openapi.yaml` is the source of the API. `internal/api/gen` is generated from it by `task generate`, never edited by hand.
- `build/api/Containerfile`, `compose.yaml` and `charts/cv` ship the service.
- `scripts/` holds the Python of the checks and the release, `tests/` their tests.
- `task check` runs every check. Each is a task named `check:<name>`.
- Every source file starts with `SPDX-License-Identifier: Apache-2.0`. `task fix:license-headers` adds it.
