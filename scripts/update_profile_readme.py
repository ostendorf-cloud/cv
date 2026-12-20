# SPDX-License-Identifier: Apache-2.0
"""Renders the CV block for the GitHub profile README and proposes it as a pull request.

Run by .github/workflows/profile-readme.yaml. In order, it:

1. reads the README on the default branch of the profile repository,
2. replaces the block between the cv markers with `cv render readme`,
3. stops when the README does not change. It opens no pull request. It never closes one. An
   open pull request that carries an older block gets a warning, since merging it would undo the
   current block. An open pull request that matches is left alone,
4. prints the diff and stops when DRY_RUN is true,
5. otherwise writes the README to the dedicated branch BRANCH through the contents API and opens
   the pull request, or updates the open one.

It never writes to the default branch: it refuses a BRANCH equal to it, and every write names
BRANCH. It needs no checkout of the profile repository.

Environment:
    PROFILE_REPO        owner/name of the profile repository, required
    GH_TOKEN            a GitHub App installation token for that repository. Only gh reads it.
                        It is never printed.
    README_PATH         path of the README in that repository, default README.md
    README_GITHUB_USER  the GitHub account the stats images read, default the owner part of
                        PROFILE_REPO. Set but empty leaves the stats out.
    README_VARIANT      the layout of the block, skills or projects. Unset or empty means skills.
    BRANCH              the dedicated branch, default cv/readme-block
    DRY_RUN             true (the default) prints the diff and writes nothing, false writes
    CV_BIN              the cv binary, default ./bin/cv
    DATA_DIR            the directory that holds the two data files, default data
"""

from __future__ import annotations

import base64
import difflib
import enum
import os
import re
import subprocess
import sys
import tempfile
from collections.abc import Callable, Mapping, Sequence
from dataclasses import dataclass
from pathlib import Path

NAME = "update-profile-readme"
COMMIT_MESSAGE = "docs: update the CV block"
PR_TITLE = "docs: update the CV block"
PR_BODY = """\
The block between the cv markers is generated from the CV data in
ostendorf-cloud/cv. Nothing outside the markers changed.

Read the diff before merging. This pull request is the only way the block
reaches the profile, and it is never merged automatically.
"""

REPO_PATTERN = re.compile(r"[A-Za-z0-9._-]+/[A-Za-z0-9._-]+")
USER_PATTERN = re.compile(r"[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?")
PATH_PATTERN = re.compile(r"[A-Za-z0-9._/-]+")
VARIANTS = ("skills", "projects")


class InputError(Exception):
    """An input of the environment is missing or malformed."""


class StepError(Exception):
    """A command failed or answered nothing."""


@dataclass(frozen=True)
class Result:
    """What one command printed and how it ended."""

    returncode: int
    stdout: bytes = b""
    stderr: bytes = b""


# The one place that starts a process. `main` receives it, so a test replaces it.
Runner = Callable[[Sequence[str]], Result]


def run_command(args: Sequence[str]) -> Result:
    """Runs args without a shell. gh reads GH_TOKEN from the environment."""
    done = subprocess.run(list(args), capture_output=True, check=False)
    return Result(done.returncode, done.stdout, done.stderr)


@dataclass(frozen=True)
class Config:
    repo: str
    readme_path: str
    github_user: str
    variant: str
    branch: str
    dry_run: bool
    cv_bin: str
    data_dir: str


def read_config(env: Mapping[str, str]) -> Config:
    """Checks the inputs. Raises InputError for the first one that is wrong."""
    repo = env.get("PROFILE_REPO", "")
    if not repo:
        raise InputError("PROFILE_REPO is not set")
    if not REPO_PATTERN.fullmatch(repo):
        raise InputError("PROFILE_REPO must be owner/name")
    # Unset defaults to the owner. Set but empty turns the stats off.
    github_user = env["README_GITHUB_USER"] if "README_GITHUB_USER" in env else repo.split("/")[0]
    if github_user and not USER_PATTERN.fullmatch(github_user):
        raise InputError("README_GITHUB_USER is not a GitHub account name")
    readme_path = env.get("README_PATH") or "README.md"
    if not PATH_PATTERN.fullmatch(readme_path) or ".." in readme_path:
        raise InputError("README_PATH has characters outside [A-Za-z0-9._/-] or contains ..")
    branch = env.get("BRANCH") or "cv/readme-block"
    if not PATH_PATTERN.fullmatch(branch) or ".." in branch:
        raise InputError("BRANCH has characters outside [A-Za-z0-9._/-] or contains ..")
    variant = env.get("README_VARIANT") or "skills"
    if variant not in VARIANTS:
        raise InputError("README_VARIANT must be skills or projects")
    dry_run = env.get("DRY_RUN") or "true"
    if dry_run not in ("true", "false"):
        raise InputError("DRY_RUN must be true or false")
    return Config(
        repo=repo,
        readme_path=readme_path,
        github_user=github_user,
        variant=variant,
        branch=branch,
        dry_run=dry_run == "true",
        cv_bin=env.get("CV_BIN") or "./bin/cv",
        data_dir=env.get("DATA_DIR") or "data",
    )


class Decision(enum.Enum):
    UNCHANGED = "unchanged"
    UNCHANGED_STALE_PR = "unchanged, an open pull request carries an older block"
    DRY_RUN = "dry run"
    LEAVE_ALONE = "the open pull request already carries this block"
    UPDATE_PR = "update the open pull request"
    CREATE_PR = "create the branch and open a pull request"


def decide(
    current: bytes,
    proposed: bytes,
    open_pr: str,
    dry_run: bool,
    read_branch: Callable[[], bytes | None],
) -> Decision:
    """Says what to do. It reads the branch only when the answer needs it.

    open_pr is the number of the open pull request from the branch, empty for none.
    read_branch returns the README on the branch, or None when it cannot be read.
    """
    if current == proposed:
        if open_pr and (on_branch := read_branch()) is not None and on_branch != current:
            return Decision.UNCHANGED_STALE_PR
        return Decision.UNCHANGED
    if dry_run:
        return Decision.DRY_RUN
    if open_pr:
        return Decision.LEAVE_ALONE if read_branch() == proposed else Decision.UPDATE_PR
    return Decision.CREATE_PR


def unified_diff(current: bytes, proposed: bytes, default_branch: str, path: str) -> str:
    lines = difflib.unified_diff(
        current.decode("utf-8", "replace").splitlines(keepends=True),
        proposed.decode("utf-8", "replace").splitlines(keepends=True),
        fromfile=f"{default_branch}:{path}",
        tofile=f"proposed:{path}",
    )
    return "".join(line if line.endswith("\n") else line + "\n" for line in lines)


class Session:
    """The gh calls of one run, all through one runner."""

    def __init__(self, config: Config, runner: Runner) -> None:
        self.config = config
        self.runner = runner

    def _gh(self, *args: str) -> Result:
        return self.runner(["gh", *args])

    def must(self, result: Result, what: str) -> bytes:
        if result.returncode != 0:
            detail = result.stderr.decode("utf-8", "replace").strip()
            raise StepError(f"{what} failed" + (f": {detail}" if detail else ""))
        return result.stdout

    def default_branch(self) -> str:
        out = self.must(
            self._gh(
                "repo", "view", self.config.repo, "--json", "defaultBranchRef",
                "--jq", ".defaultBranchRef.name",
            ),
            "reading the default branch",
        )  # fmt: skip
        name = out.decode().strip()
        if not name:
            raise StepError(f"cannot read the default branch of {self.config.repo}")
        return name

    def raw(self, ref: str) -> Result:
        """The README as it is on ref."""
        return self._gh(
            "api", "-H", "Accept: application/vnd.github.raw+json",
            f"repos/{self.config.repo}/contents/{self.config.readme_path}?ref={ref}",
        )  # fmt: skip

    def open_pr(self) -> str:
        """The number of the open pull request from the branch, not cross-repository."""
        out = self.must(
            self._gh(
                "pr", "list", "--repo", self.config.repo, "--head", self.config.branch,
                "--state", "open", "--json", "number,isCrossRepository",
                "--jq", "[.[] | select(.isCrossRepository == false)][0].number // empty",
            ),
            "listing the pull requests",
        )  # fmt: skip
        return out.decode().strip()

    def ref_sha(self, name: str) -> str:
        """The head of a branch, empty when the branch does not exist."""
        result = self._gh(
            "api", f"repos/{self.config.repo}/git/ref/heads/{name}", "--jq", ".object.sha"
        )
        return result.stdout.decode().strip() if result.returncode == 0 else ""

    def write(self, default_branch: str, proposed: bytes, open_pr: str) -> None:
        config = self.config
        if not open_pr:
            head = self.ref_sha(default_branch)
            if not head:
                raise StepError(f"cannot read the head of {default_branch}")
            if self.ref_sha(config.branch):
                # A leftover of an earlier, merged or closed pull request: start again.
                self.must(
                    self._gh(
                        "api", "--method", "PATCH",
                        f"repos/{config.repo}/git/refs/heads/{config.branch}",
                        "-f", f"sha={head}", "-F", "force=true",
                    ),
                    "resetting the branch",
                )  # fmt: skip
            else:
                self.must(
                    self._gh(
                        "api", "--method", "POST", f"repos/{config.repo}/git/refs",
                        "-f", f"ref=refs/heads/{config.branch}", "-f", f"sha={head}",
                    ),
                    "creating the branch",
                )  # fmt: skip
        file_sha = self.must(
            self._gh(
                "api", f"repos/{config.repo}/contents/{config.readme_path}?ref={config.branch}",
                "--jq", ".sha",
            ),
            f"reading {config.readme_path} on {config.branch}",
        ).decode().strip()  # fmt: skip
        if not file_sha:
            raise StepError(f"cannot read {config.readme_path} on {config.branch}")
        self.must(
            self._gh(
                "api", "--method", "PUT", f"repos/{config.repo}/contents/{config.readme_path}",
                "-f", f"message={COMMIT_MESSAGE}",
                "-f", f"content={base64.b64encode(proposed).decode()}",
                "-f", f"branch={config.branch}",
                "-f", f"sha={file_sha}",
            ),
            "writing the README",
        )  # fmt: skip

    def create_pr(self, default_branch: str) -> str:
        config = self.config
        return self.must(
            self._gh(
                "pr", "create", "--repo", config.repo, "--base", default_branch,
                "--head", config.branch, "--title", PR_TITLE, "--body", PR_BODY,
            ),
            "opening the pull request",
        ).decode().strip()  # fmt: skip


def render(config: Config, runner: Runner, current: bytes) -> bytes:
    """Runs cv render readme over current and returns the README with the new block."""
    with tempfile.TemporaryDirectory(prefix=f"{NAME}.") as workdir:
        source = Path(workdir) / "current.md"
        source.write_bytes(current)
        result = runner(
            [
                config.cv_bin, "render", "readme",
                "--dir", config.data_dir,
                "--variant", config.variant,
                "--github-user", config.github_user,
                "--into", str(source),
            ]
        )  # fmt: skip
    if result.returncode != 0:
        detail = result.stderr.decode("utf-8", "replace").strip()
        raise StepError(
            f"cv render readme failed: {detail}" if detail else "cv render readme failed"
        )
    return result.stdout


def propose(config: Config, runner: Runner, say: Callable[[str], None]) -> None:
    session = Session(config, runner)
    default_branch = session.default_branch()
    if config.branch == default_branch:
        raise StepError(
            f"BRANCH {config.branch} is the default branch of {config.repo}, "
            "refusing to write to it"
        )
    current = session.must(session.raw(default_branch), f"reading {config.readme_path}")
    proposed = render(config, runner, current)
    open_pr = session.open_pr()

    def read_branch() -> bytes | None:
        result = session.raw(config.branch)
        return result.stdout if result.returncode == 0 else None

    decision = decide(current, proposed, open_pr, config.dry_run, read_branch)
    if decision in (Decision.UNCHANGED, Decision.UNCHANGED_STALE_PR):
        say(f"the block in {config.repo} is unchanged, no pull request")
        if decision is Decision.UNCHANGED_STALE_PR:
            say(
                f"warning: pull request #{open_pr} carries an older block, merging it would "
                "undo the current one. Close it by hand."
            )
        return
    say(f"the block in {config.repo} changes:")
    say(unified_diff(current, proposed, default_branch, config.readme_path).rstrip("\n"))
    if decision is Decision.DRY_RUN:
        say("dry run, nothing written")
        return
    if decision is Decision.LEAVE_ALONE:
        say(f"pull request #{open_pr} already carries this block, left alone")
        return
    session.write(default_branch, proposed, open_pr)
    if decision is Decision.UPDATE_PR:
        say(f"updated pull request #{open_pr}")
        return
    say(session.create_pr(default_branch))


def main(
    argv: Sequence[str] | None = None,
    env: Mapping[str, str] | None = None,
    runner: Runner = run_command,
    out: Callable[[str], None] = print,
    err: Callable[[str], None] | None = None,
) -> int:
    """Returns 0 when done, 1 when a step failed and 2 for a bad input."""
    if err is None:

        def err(text: str) -> None:
            print(text, file=sys.stderr)

    env = os.environ if env is None else env
    token = env.get("GH_TOKEN", "")

    def scrub(text: str) -> str:
        return text.replace(token, "***") if token else text

    if argv:
        err(f"{NAME}: takes no arguments, it reads the environment")
        return 2
    try:
        config = read_config(env)
    except InputError as problem:
        err(f"{NAME}: {scrub(str(problem))}")
        return 2
    try:
        propose(config, runner, lambda text: out(scrub(text)))
    except StepError as problem:
        err(f"{NAME}: {scrub(str(problem))}")
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
