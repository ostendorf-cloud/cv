<div align="center">

<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/wordmark-dark.svg">
    <img src=".github/assets/wordmark.svg" alt="cv" height="48">
  </picture>
</h1>

**The curriculum vitae of Simon Ostendorf as data, and a service that serves it as JSON**

[![License](https://img.shields.io/badge/license-Apache--2.0-00656e?style=flat-square&labelColor=24292f)](LICENSE)
[![CI](https://img.shields.io/github/actions/workflow/status/ostendorf-cloud/cv/check.yaml?label=CI&style=flat-square&labelColor=24292f)](https://github.com/ostendorf-cloud/cv/actions/workflows/check.yaml)
[![Scorecard](https://img.shields.io/ossf-scorecard/github.com/ostendorf-cloud/cv?label=scorecard&style=flat-square&labelColor=24292f&color=00656e)](https://scorecard.dev/viewer/?uri=github.com/ostendorf-cloud/cv)

**[📦 Chart](charts/cv/README.md)** · **[🤝 Contributing](CONTRIBUTING.md)** · **[🔒 Security](SECURITY.md)**

</div>

---

## ✨ What it is

The content lives in two YAML files, `data/cv.de.yaml` and `data/cv.en.yaml`. Two programs work on them:

- `cv` checks the files and renders them as JSON and as PDF. `cv validate` reports every problem and fails on an invalid file or a pair that differs in structure. `cv render pdf` needs typst, which mise installs.
- `cvd` serves the same JSON from the data in its image: `GET /v1/cv?lang=de|en`. The answer carries an `ETag`, and a request with a matching `If-None-Match` gets 304. It serves the PDF of the same data at `GET /v1/cv.pdf?lang=de|en` with the same `ETag` handling. The image build renders the PDFs, and typst is not part of the image. When `cvd` holds no PDF of a language, the PDF route answers 503 with the code `pdf_unavailable` and the other routes work. It has health checks, metrics at `/metrics` and logs in JSON.

The websites that show the curriculum vitae read it from `cvd` at run time, so a change of the data reaches them with a release of the image and not with a build of each site.

## 🧰 What you need

- [mise](https://mise.jdx.dev) for the pinned tools.
- A container engine and Compose for `task up`: Podman by default, Docker with `COMPOSE="docker compose"`.

## 🚀 Quick start

```sh
mise install
task up
curl '127.0.0.1:8080/v1/cv?lang=en'
curl --output cv.en.pdf '127.0.0.1:8080/v1/cv.pdf?lang=en'
task down
```

`task build:cv` builds `bin/cv`. `bin/cv validate --dir data` checks the data without a server.

## 📄 License

The code is under the [Apache License 2.0](LICENSE). The curriculum vitae in `data/` is the data of one person and is proprietary: [data/LICENSE](data/LICENSE) grants no right to reuse it. See also [NOTICE](NOTICE).
