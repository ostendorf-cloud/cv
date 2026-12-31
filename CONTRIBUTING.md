# Contributing

The code is under the Apache License 2.0, see [LICENSE](LICENSE). The content is all rights reserved, see [NOTICE](NOTICE). Contributions to the code are under the Apache License 2.0. This page is for the owner and for agents that work on the repository.

## Set up

```sh
mise install
git config core.hooksPath hooks/git
```

The commit hook needs `python3` on the path.

## Run it locally

You need a container engine for `task up`. Set `COMPOSE="docker compose"` when you use Docker. The default is Podman.

```sh
task up      # build the image and run cvd on http://127.0.0.1:8080
task down    # stop
task dev     # run cvd on the host with reload
```

The service has no backing service. API requests need a bearer token verified against `CVD_API_TOKENS_FILE`. The GitHub token is separate and optional. The settings are the environment variables `CVD_LISTEN_ADDR` (default `:8080`), `CVD_METRICS_ADDR` (`:9090`), `CVD_DATA_DIR` (`/data`), `CVD_PDF_DIR` (`/pdf`), `CVD_SHOW_SKILL_LEVELS` (`false`), `CVD_LOG_LEVEL` (`info`), `CVD_GITHUB_ENABLED` (`true`), `CVD_GITHUB_REFRESH_INTERVAL` (`2h`, from `1m` to `168h`) and `CVD_GITHUB_TOKEN_FILE` (unset, so the calls are anonymous). `CVD_GITHUB_TOKEN_FILE` is the path of a file that holds the token, and a file that is set but unreadable or empty stops the start. `CVD_PDF_DIR` holds `cv.de.pdf` and `cv.en.pdf`, which the image build renders. The service also reads the `skill-levels`, `no-contact` and `no-contact/skill-levels` directories. `CVD_SHOW_SKILL_LEVELS` selects the default. `SHOW_SKILL_LEVELS=true task up` sets it for the local container. A missing default file is logged as a warning and `GET /v1/cv.pdf` answers 503 with the code `pdf_unavailable` for its language. A file that is not a PDF stops the start. `task dev` sets the settings for the data in `data/` and the PDFs in `rendered/`, which `task render:pdf` writes. `task dev` and `task up` turn GitHub off, so local runs stay offline.

The command `cv` works on the data without a server:

```sh
task build:cv
bin/cv validate --dir data           # exit 1 and the problems on stderr when the data is invalid
bin/cv render json --dir data --out rendered
bin/cv render pdf --dir data --out rendered   # cv.de.pdf and cv.en.pdf, needs typst from mise
bin/cv render pdf --skill-levels --out rendered/skill-levels   # the same with skill levels
bin/cv suggest-skills --dir data     # needs GitHub, writes nothing, exits 0 when GitHub cannot be reached
```

## The data

`data/cv.de.yaml` and `data/cv.en.yaml` are the content, one file per language. `cv validate` checks each file and the pair: the same sections, the same projects, the same dates. Change both files in one commit. The schema and its rules are in `internal/cv`.

Keep project IDs, repository names, order, display names, links, category IDs, technologies, licenses, state and pinned releases identical in both files. Translate the category heading, audience, summary and description. States are `active`, `maintained`, `in_development` and `archived`. Use HTTPS repository, docs and website links. Omit demos and application hosts. Verify each license against the source. Elastic-2.0 is source available. Run `cv drift` separately to check the public inventory.

The state of a project says whether people can use it and whether it goes on. `in_development`: nothing to use yet. `active`: there is something to use and work goes on, also before version 1.0.0. `maintained`: only faults and updates. `archived`: it has ended. How mature a project is, its version shows.

## The API

`api/openapi.yaml` is the source. Change it first, then run `task generate`, which writes `internal/api/gen`. A hand edit of the generated file fails `check:generate`.

## Checks

```sh
task check
```

Each check is its own task named `check:<name>`. CI runs one job per check, named like the check. Each job is a required status of `main`.

`check:gitignore` fails when the `.gitignore` differs from the stacks in its managed region. `task gitignore:sync` renders the region again after a tool update. Add own lines below the region, with a comment that says why.

`check:image-run` and `check:chart-install` need a container engine. The second starts k3s in a privileged container, so it runs where that is allowed.

## Profile README

The workflow `.github/workflows/profile-readme.yaml` renders the block with `cv render readme` and proposes it to the profile repository as a pull request. The owner reads and merges it. Nothing merges it automatically. How the command and the workflow behave is in README.md, "Profile README".

The owner sets this up once. The workflow runs only when the variables below exist. Create the secret first: the job tests the three variables, and a secret cannot be tested there, so a missing key fails the run once they exist.

| Name | Kind | Value |
| --- | --- | --- |
| `PROFILE_README_OWNER` | repository variable | The account that owns the profile repository. It is also the account the stats images read. |
| `PROFILE_README_REPOSITORY` | repository variable | The name of the profile repository, `<user>` for a user profile. |
| `PROFILE_README_PATH` | repository variable, optional | The path of the README, default `README.md`. |
| `PROFILE_README_VARIANT` | repository variable, optional | `skills` (the default) or `projects`. |
| `GH_APP_PROFILE_README_APP_ID` | organization variable | The id of the GitHub App. |
| `GH_APP_PROFILE_README_PRIVATE_KEY` | organization secret | The private key of the GitHub App. |

The App is installed on the profile repository only. Its repository permissions:

- Contents: read and write. It writes the dedicated branch through the contents and refs API.
- Pull requests: read and write. It lists, opens and updates the pull request.
- Metadata: read, which every App has.

The token is minted per run for that one repository. A dry run asks for read permissions only. A ruleset on the profile repository that protects its default branch and requires a pull request stays in force: the App has no bypass.

The profile README must carry `<!-- cv:begin -->` and `<!-- cv:end -->` once each, in this order. Text outside them is never changed. Any other marker state fails the run.

The script writes only to the branch `cv/readme-block` and refuses a branch equal to the default branch. An open pull request is updated when the block changed, and left alone when its branch already carries the block. A leftover branch without an open pull request is reset to the default branch with a forced update of the ref before the next write. To stop the workflow, disable it in the Actions tab or remove `PROFILE_README_REPOSITORY`.

## Commits and pull requests

- Conventional Commit: `type(scope): subject`, at most 72 characters.
- Every commit is signed and has a `Signed-off-by` line: `git commit -s`.
- Three checks guard this: `commit-subjects` (the subject form), `commit-signoff` (the `Signed-off-by` line) and `commit-signatures` (GitHub reports every commit as verified).
- One feature per pull request, with its tests and its documentation.
- Pull requests are squash merged.

## Releases

Releases are cut with `release-me`. It keeps one release pull request open with the next version and the changelog. Merging that pull request tags the commit and creates the release as a draft. The workflow `release` then publishes, for that tag:

- the image `ghcr.io/ostendorf-cloud/cv-api`. GitHub Actions builds `linux/amd64` on `ubuntu-latest` and `linux/arm64` on `ubuntu-24.04-arm`. The shared workflow requires both digests, each with its SBOM and provenance, and signs the combined index with keyless `cosign`.
- the chart as `oci://ghcr.io/<owner>/charts/cv`, signed. The version of the chart and of its `appVersion` is the release version, and the release pull request sets both.

A release has no binaries. The image holds the data of the version, so a change of the data is a release.

The image and chart can be pulled before the release is public. Once both are signed, the workflow makes the release public. The promotion job moves `latest` only if GitHub lists that stable release as the latest. `task release:next` shows the next version. Releases start once the variable `GH_APP_RELEASE_CLIENT_ID` and the secret `GH_APP_RELEASE_PRIVATE_KEY` of a GitHub App with write access to contents, pull requests and issues exist. Until then the release job is skipped.

After the first release the owner makes the packages `cv-api` and `charts/cv` public in the package settings, because the chart pulls without a pull secret.

The `image-platforms` pull request job builds both platforms with a read-only token.

For a failed release, choose **Re-run failed jobs** on the original run while its digest artifacts are available. The merge job verifies the existing version against those digests and can finish signing it. A manual run on `main` accepts an existing tag with a GitHub release. It rebuilds the platforms and requires any existing image version to match the rebuilt index byte for byte. New provenance timestamps can cause a mismatch.

Verify new image indexes with the Sigstore issuer `https://token.actions.githubusercontent.com` and the certificate identity `https://github.com/ostendorf-cloud/workflows/.github/workflows/common-image.yaml@276a8791650b0023834d02d721ac3f2cc8f06e9b`. Use `ostendorf-cloud/cv` as the GitHub workflow repository and `refs/heads/main` as the workflow ref. Verify older images and charts with the certificate identity `https://github.com/ostendorf-cloud/cv/.github/workflows/release.yaml@refs/heads/main`.
