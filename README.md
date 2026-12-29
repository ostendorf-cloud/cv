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

- `cv` checks the files and renders them as JSON and as PDF. Each language file must contain exactly one YAML document. `cv validate` reports every problem and fails on an invalid file or a pair that differs in structure. `cv render pdf` needs typst, which mise installs, and prints the level of each skill with `--skill-levels`. Use `--omit-contact` to leave out the contact block. `cv suggest-skills` prints the skills that are missing or stale against the languages GitHub reports for the projects, and writes nothing.
- `cvd` serves the same JSON from the data in its image: `GET /v1/cv?lang=de|en`. The answer carries an `ETag`, and a request with a matching `If-None-Match` gets 304. It adds each project's languages and latest release from GitHub and refreshes them every two hours, and keeps the last good data when GitHub fails. `cvd` calls GitHub only when it is enabled, and the first answer does not wait for it. It serves the PDF of the same data at `GET /v1/cv.pdf?lang=de|en` with the same `ETag` handling. The image build renders the PDFs, and typst is not part of the image. The PDF includes contact details by default. Use `?lang=en&contact=false&skill_levels=true` to omit the contact block and print skill levels. Both options accept `true` or `false`. When omitted, `skill_levels` follows `CVD_SHOW_SKILL_LEVELS`. A missing variant returns 503. The levels of languages always print. When `cvd` holds no PDF of a language, the PDF route answers 503 with the code `pdf_unavailable` and the other routes work. It has health checks, metrics at `/metrics` and logs in JSON.

The websites `ostendorf.dev` and `simon-ostendorf.de` copy the rendered JSON at build time, so a change of the data reaches a site when its copy is updated and the site is built again.

## 🧰 What you need

- [mise](https://mise.jdx.dev) for the pinned tools.
- A container engine and Compose for `task up`: Podman by default, Docker with `COMPOSE="docker compose"`.

## 📚 Project data

`cv render json` and `cv render pdf` render both languages before opening the output files. If either file fails to open, the command removes files it just created and leaves existing files unchanged. A later error during truncation, writing or closing can leave partial output. The command prints the German path followed by the English path only after both files close successfully.

`cv render json` works offline. It includes the checked-in releases and the same project fields as `GET /v1/projects?lang=en`. The latter returns `items` and `refreshed_at` only. Filter by `category_id` (apps, tools, libraries, automation or sites) and display the translated `category` and `audience`. The curated technologies describe the stack. GitHub languages count bytes. Treat Elastic-2.0 projects as source available.

`cv drift` checks the public inventory against both files and exits nonzero on differences or incomplete results. Review code and licenses before adding projects. Archived, empty and old repositories are excluded. The service refreshes in the background. Until a complete refresh, `refreshed_at` is null and `cvd_github_refresh_age_seconds` is -1. Failed rounds preserve both languages and the last success time in memory. Restarting restores the pinned data.

Allow one request per inventory page and two per eligible project, plus language checks for ambiguous entries. For 29 projects on one page that is 59 calls per round, averaging 29.5 per hour for one replica at the two-hour default. The anonymous hourly limit of 60 is shared by replicas, restarts and other traffic on the same egress IP. Avoid simultaneous starts. The client pauses at its call cap or a rate limit. After the reset it reads the inventory again and reuses completed lookups for repositories whose push time has stayed the same.

## 🔒 Reader access

All `/v1` requests require a bearer token. Before upgrading anonymous clients, give each server its own token and mount the verifier file on cvd. Without a file cvd denies all API requests. Health and metrics are unchanged. Keep cvd behind the VPN and keep tokens out of browsers.

Set `CVD_API_TOKENS_FILE` to a file with one line per reader. Each line contains a unique name, the scope `cv:read`, an RFC 3339 expiry and the 64 hexadecimal digits of the SHA-256 digest of the token. Blank lines and lines beginning with `#` are ignored. Replace or remove a line and restart cvd to rotate or revoke one reader. GET and HEAD require authentication even for a matching ETag. Private caches must revalidate. You can send a comma-separated list of tags in `If-None-Match` across one or more field lines. Any weak or strong match returns 304.

## 🌐 Reading from a site server

Import `github.com/ostendorf-cloud/cv`. The Go reader requires HTTPS except on loopback. Site servers connect through the private Gateway over the VPN. Keep the plaintext reader token in a file on the site server. The server starts the polling loop and cancels its context at shutdown.

```go
levels := false
reader, err := cv.NewReader(cv.Config{
    BaseURL: "https://cvd.ostendorf.cloud",
    TokenFile: "/run/secrets/cv-reader",
    RefreshInterval: 15 * time.Minute,
    Sections: []string{"language", "experience", "education", "skills"},
    PDF: true,
    SkillLevels: &levels,
})
if err != nil {
    return err
}
go reader.Run(ctx, func(err error) { log.Print(err) })
mux.Handle("/portfolio/", http.StripPrefix("/portfolio", reader.Handler()))
```

The mount serves `/projects`, `/cv` and the enabled `/cv.pdf`. The browser may select only `lang=de` or `lang=en`. Leave `SkillLevels` nil for the service default. Set `Contact: true` only if the entire PDF may include contact details. JSON also requires `"contact"` in `Sections`. A missing safe PDF never triggers a full PDF request.

`reader.Snapshot("en")` returns the parsed CV and project snapshot plus a readiness flag. This server-side copy contains the full upstream CV. Select individual fields before publishing. The handler returns 503 until the first complete refresh, retains the previous data on errors, and derives its own ETags from the selected output.

When PDF access is enabled, a missing PDF in either language prevents the entire refresh, including JSON. After a failure the reader retries after one second and doubles the delay up to one minute or the configured interval, whichever is shorter. A successful refresh restores the normal interval.

## 🚀 Quick start

For Compose, set `API_TOKENS_DIR` to a directory containing only the verifier file and `API_TOKENS_FILE` to its path inside the mount, for example `/readers/readers`.

```sh
mise install
task up
curl -H 'Authorization: Bearer <reader-token>' '127.0.0.1:8080/v1/cv?lang=en'
curl -H 'Authorization: Bearer <reader-token>' --output cv.en.pdf '127.0.0.1:8080/v1/cv.pdf?lang=en'
task down
```

`task build:cv` builds `bin/cv`. `bin/cv validate --dir data` checks the data without a server.

## 🪪 Profile README

`cv render readme` writes a Markdown block from the English data on stdout, for the README of a GitHub profile. It shows the public profiles and the skills as shields.io badges, then the projects. With `--github-user` it adds GitHub stats images for that account. It has no experience, education, certificates, languages, email, street, references, engagements or tools. A skill without a badge entry gets a gray badge.

```sh
bin/cv render readme --github-user <user>
bin/cv render readme --no-stats
bin/cv render readme --github-user <user> --into README.md
bin/cv render readme --variant projects
```

- `--variant` is `skills` (the default) or `projects`. Anything else fails with exit code 2.
- `skills` needs `--github-user` or `--no-stats`. An empty `--github-user` leaves the stats out too. The name must be a GitHub account name, because it goes into an image URL.
- `projects` starts with a header: the name, the city, the current role and a link to the `ostendorf-cloud` organization, then the contact badges. `## 🚀 Projects` lists the projects under `### <category>`, in the order the categories first appear. It has no skills and no stats, so it needs neither `--github-user` nor `--no-stats`.
- The block sits between `<!-- cv:begin -->` and `<!-- cv:end -->`. With `--into` the command writes the given README on stdout with the block between the markers replaced. Every other byte stays. It never writes a file. A README with CRLF line endings gets a CRLF block.
- A README with a missing marker, a duplicated marker or the end marker first is refused. So is CV text with an HTML comment opener, a project repository that is not `owner/name` and a profile URL that is not a plain https URL.

The workflow `profile-readme` proposes the block to the profile repository as a pull request from the branch `cv/readme-block`. It runs `scripts/update_profile_readme.py`.

- It never pushes to the default branch of the profile repository, never merges and never closes a pull request. A pull request that carries an older block gets a warning in the log and stays open.
- A block that did not change opens no pull request.
- A manual run starts as a dry run. It prints the diff and opens nothing. Set the input `dry-run` to `false` to write. A push to `main` that touches the data, `cmd/cv`, `internal/cv` or the script writes.
- The workflow is skipped until the repository variables `PROFILE_README_OWNER`, `PROFILE_README_REPOSITORY` and `GH_APP_PROFILE_README_APP_ID` exist. CONTRIBUTING.md, "Profile README", lists what the owner sets up.
- The branch `cv/readme-block` belongs to the workflow. A commit on it by hand is discarded.
- Closing a pull request does not stop the proposals: the next push that touches the data opens a new one. To stop them, disable the workflow `profile-readme` in the Actions tab or remove the variable `PROFILE_README_REPOSITORY`.

## 📄 License

The code is under the [Apache License 2.0](LICENSE). The content (the curriculum vitae in `data/`, the portrait and the wordmarks) is all rights reserved: see [NOTICE](NOTICE).
