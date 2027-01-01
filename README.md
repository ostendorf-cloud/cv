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

Two programs read `data/cv.de.yaml`, `data/cv.en.yaml` and the shared technology catalog.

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

### Technologies and logos

Keep `data/technologies.yaml` and `data/logos/` beside the language files. The catalog assigns technologies to projects, skills and engagements by record ID. A name applies to both languages unless `de` overrides it. Each language file holds the short engagement titles and texts. Older directories with inline project labels and skill names still work without a catalog.

Join each project's or engagement's `technology_ids` to `technologies` in the CV for the same language. Follow `group_id` to `technology_groups`. Keep the order of the IDs, including the separate `hosting_technology_ids` selection. Use the project's `technologies` labels for its original spelling. For example, the project label `Vue` refers to `Vue.js`. An entry can omit its homepage or logo. Both themes can share a PNG. See [NOTICE](NOTICE) for artwork credits and terms.

Run this Go function in the site build for each available light and dark asset. Pass a trusted HTTPS origin from server configuration, the server's reader token, the asset's `url` and `sha256`, and an empty staging directory. Publish the verified PNG files after the build succeeds. Keep the token and the CV snapshot outside the public directory.

```go
func saveLogo(ctx context.Context, origin, token, path, digest, dir string) error {
    hash, err := hex.DecodeString(digest)
    if err != nil || len(hash) != sha256.Size || path != "/v1/technology-logos/"+digest {
        return errors.New("invalid logo descriptor")
    }
    base, err := url.Parse(origin)
    if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil {
        return errors.New("invalid cvd origin")
    }
    endpoint := base.ResolveReference(&url.URL{Path: path})
    req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
    if err != nil {
        return err
    }
    req.Header.Set("Authorization", "Bearer "+token)
    client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
        return http.ErrUseLastResponse
    }}
    resp, err := client.Do(req)
    if err != nil {
        return err
    }
    defer resp.Body.Close()
    if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" {
        return errors.New("expected a PNG from cvd")
    }
    body, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
    if err != nil || len(body) > 2<<20 || sha256.Sum256(body) != [32]byte(hash) {
        return errors.New("could not verify logo")
    }
    return os.WriteFile(filepath.Join(dir, digest+".png"), body, 0644)
}
```

## 🖨️ PDF rows

`cv render pdf` prints one row per entry, in file order, from the fields of the entry. The optional key `pdf` in a language file changes this for `experience`, `engagements`, `education`, `awards` and `volunteering`. A section you leave out keeps one row per entry. The JSON never contains this key, and it keeps every entry in full.

```yaml
pdf:
  education:
    - ids: [example-university-msc]
      exam_result_id: master-thesis
    - ids: [example-university-bsc]
  awards:
    - ids: [example-grant-2024, example-grant-2023]
      title: Example grant
      place: two years in a row
      text: ""
```

- `ids` names the entries of the row. List every entry of the section exactly once. The rows print in the order you write them.
- The dates come from the entries. A group runs from the earliest start to the latest end, and it stays open while one of its entries has no end. Grouped awards print years only.
- `title`, `place` and `text` are optional and replace what the first entry of the row says. `text: ""` prints no text.
- `exam_result_id` works in `education` only. It prints the name and the grade of that exam result below the degree and removes it from the exam results.

`cv validate` rejects an ID that is unknown, repeated, missing or from another section, and an exam result that is unknown or used twice. Both language files need the same groups, order and exam results. The texts may differ.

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
