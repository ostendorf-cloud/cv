# SPDX-License-Identifier: Apache-2.0
"""Tests of the profile README script, with every command replaced by a fake runner."""

import base64
import sys
import unittest
from collections.abc import Sequence
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts"))

import update_profile_readme as script  # noqa: E402

TOKEN = "ghs_secret_token_value"
CURRENT = b"hello\n<!-- cv:begin -->\nold block\n<!-- cv:end -->\nbye\n"
PROPOSED = b"hello\n<!-- cv:begin -->\nnew block\n<!-- cv:end -->\nbye\n"
OLDER = b"hello\n<!-- cv:begin -->\nolder block\n<!-- cv:end -->\nbye\n"
BASE_ENV = {"PROFILE_REPO": "me/me", "GH_TOKEN": TOKEN, "DRY_RUN": "false"}


class FakeRunner:
    """Records every command and answers the way gh and cv would."""

    def __init__(
        self,
        current: bytes = CURRENT,
        proposed: bytes = PROPOSED,
        default_branch: str = "main",
        open_pr: str = "",
        branch_readme: bytes | None = None,
        branch_exists: bool = False,
    ) -> None:
        self.current = current
        self.proposed = proposed
        self.default_branch = default_branch
        self.open_pr = open_pr
        self.branch_readme = branch_readme
        self.branch_exists = branch_exists
        self.calls: list[list[str]] = []
        self.cv_input: bytes | None = None

    def __call__(self, args: Sequence[str]) -> script.Result:
        args = list(args)
        self.calls.append(args)
        if args[0] != "gh":
            self.cv_input = Path(args[args.index("--into") + 1]).read_bytes()
            return script.Result(0, self.proposed)
        text = " ".join(args)
        if args[1:3] == ["repo", "view"]:
            return script.Result(0, self.default_branch.encode() + b"\n")
        if args[1:3] == ["pr", "list"]:
            return script.Result(0, self.open_pr.encode())
        if "Accept: application/vnd.github.raw+json" in args:
            ref = text.rsplit("?ref=", 1)[1]
            if ref == self.default_branch:
                return script.Result(0, self.current)
            if self.branch_readme is None:
                return script.Result(1, b"", b"HTTP 404")
            return script.Result(0, self.branch_readme)
        if "/git/ref/heads/" in text:
            name = text.split("/git/ref/heads/")[1].split()[0]
            if name == self.default_branch:
                return script.Result(0, b"defaultsha\n")
            if self.branch_exists:
                return script.Result(0, b"branchsha\n")
            return script.Result(1, b"", b"HTTP 404")
        if "--jq .sha" in text:
            return script.Result(0, b"filesha\n")
        if "pr create" in text:
            return script.Result(0, b"https://github.com/me/me/pull/7\n")
        return script.Result(0)

    def writes(self) -> list[list[str]]:
        """The calls that change something on GitHub."""
        return [
            c
            for c in self.calls
            if c[0] == "gh"
            and (c[1:3] == ["pr", "create"] or any(m in c for m in ("PUT", "PATCH", "POST")))
        ]

    def put(self) -> list[str]:
        (call,) = [c for c in self.calls if "PUT" in c]
        return call


def run_main(env: dict[str, str], runner: FakeRunner) -> tuple[int, str, str]:
    out: list[str] = []
    err: list[str] = []
    code = script.main([], env, runner, out.append, err.append)
    return code, "\n".join(out), "\n".join(err)


def field(call: list[str], name: str) -> str:
    return next(a.split("=", 1)[1] for a in call if a.startswith(f"{name}="))


class RejectedInputTest(unittest.TestCase):
    def rejects(self, **env: str) -> str:
        runner = FakeRunner()
        code, _, err = run_main({**BASE_ENV, **env}, runner)
        self.assertEqual(code, 2, err)
        self.assertEqual(runner.calls, [], "nothing runs before the inputs are checked")
        return err

    def test_no_repository(self) -> None:
        self.assertIn("PROFILE_REPO is not set", self.rejects(PROFILE_REPO=""))

    def test_repository_that_is_not_owner_name(self) -> None:
        for repo in ("me", "me/me/me", "me/me; rm -rf /", "me/ me"):
            with self.subTest(repo=repo):
                self.assertIn("owner/name", self.rejects(PROFILE_REPO=repo))

    def test_github_user_that_is_not_an_account_name(self) -> None:
        for user in ("a&b=c", "-a", "a-", "a" * 40):
            with self.subTest(user=user):
                self.assertIn("README_GITHUB_USER", self.rejects(README_GITHUB_USER=user))

    def test_readme_path(self) -> None:
        for path in ("a b", "../README.md", "a/../b", "a;b"):
            with self.subTest(path=path):
                self.assertIn("README_PATH", self.rejects(README_PATH=path))

    def test_branch(self) -> None:
        for branch in ("a b", "a/../b", "a;b"):
            with self.subTest(branch=branch):
                self.assertIn("BRANCH", self.rejects(BRANCH=branch))

    def test_variant(self) -> None:
        for variant in ("both", "Projects", "skills,projects"):
            with self.subTest(variant=variant):
                self.assertIn("README_VARIANT", self.rejects(README_VARIANT=variant))

    def test_dry_run(self) -> None:
        for value in ("yes", "TRUE", "1"):
            with self.subTest(value=value):
                self.assertIn("DRY_RUN", self.rejects(DRY_RUN=value))

    def test_arguments(self) -> None:
        code = script.main(["extra"], BASE_ENV, FakeRunner(), lambda _: None, lambda _: None)
        self.assertEqual(code, 2)


class ConfigTest(unittest.TestCase):
    def test_defaults(self) -> None:
        config = script.read_config({"PROFILE_REPO": "me/me"})
        self.assertEqual(config.readme_path, "README.md")
        self.assertEqual(config.variant, "skills")
        self.assertEqual(config.branch, "cv/readme-block")
        self.assertTrue(config.dry_run)
        self.assertEqual(config.cv_bin, "./bin/cv")
        self.assertEqual(config.data_dir, "data")

    def test_empty_values_mean_the_default(self) -> None:
        config = script.read_config(
            {"PROFILE_REPO": "me/me", "README_VARIANT": "", "README_PATH": "", "BRANCH": ""}
        )
        self.assertEqual(config.variant, "skills")
        self.assertEqual(config.readme_path, "README.md")
        self.assertEqual(config.branch, "cv/readme-block")

    def test_github_user_unset_is_the_owner(self) -> None:
        self.assertEqual(script.read_config({"PROFILE_REPO": "owner/name"}).github_user, "owner")

    def test_github_user_empty_is_no_stats(self) -> None:
        env = {"PROFILE_REPO": "owner/name", "README_GITHUB_USER": ""}
        self.assertEqual(script.read_config(env).github_user, "")

    def test_github_user_set(self) -> None:
        env = {"PROFILE_REPO": "owner/name", "README_GITHUB_USER": "someone-else"}
        self.assertEqual(script.read_config(env).github_user, "someone-else")


class CvCallTest(unittest.TestCase):
    def cv_call(self, **env: str) -> list[str]:
        runner = FakeRunner()
        run_main({**BASE_ENV, "DRY_RUN": "true", **env}, runner)
        (call,) = [c for c in runner.calls if c[0] != "gh"]
        return call

    def test_user_defaults_to_the_owner(self) -> None:
        call = self.cv_call()
        self.assertEqual(call[call.index("--github-user") + 1], "me")
        self.assertEqual(call[call.index("--variant") + 1], "skills")

    def test_empty_user_is_passed_empty(self) -> None:
        call = self.cv_call(README_GITHUB_USER="")
        self.assertEqual(call[call.index("--github-user") + 1], "")

    def test_variant_binary_and_data_are_passed(self) -> None:
        call = self.cv_call(README_VARIANT="projects", CV_BIN="/x/cv", DATA_DIR="d")
        self.assertEqual(call[0], "/x/cv")
        self.assertEqual(call[call.index("--variant") + 1], "projects")
        self.assertEqual(call[call.index("--dir") + 1], "d")

    def test_cv_reads_the_readme_of_the_default_branch(self) -> None:
        runner = FakeRunner()
        run_main({**BASE_ENV, "DRY_RUN": "true"}, runner)
        self.assertEqual(runner.cv_input, CURRENT)


class RunTest(unittest.TestCase):
    def test_default_branch_is_refused(self) -> None:
        runner = FakeRunner()
        code, _, err = run_main({**BASE_ENV, "BRANCH": "main"}, runner)
        self.assertEqual(code, 1)
        self.assertIn("default branch", err)
        self.assertEqual(runner.writes(), [])

    def test_unchanged(self) -> None:
        runner = FakeRunner(proposed=CURRENT)
        code, out, _ = run_main(BASE_ENV, runner)
        self.assertEqual(code, 0)
        self.assertIn("unchanged", out)
        self.assertEqual(runner.writes(), [])

    def test_unchanged_with_a_stale_open_pull_request_warns_and_writes_nothing(self) -> None:
        runner = FakeRunner(proposed=CURRENT, open_pr="7", branch_readme=OLDER)
        code, out, _ = run_main(BASE_ENV, runner)
        self.assertEqual(code, 0)
        self.assertIn("warning: pull request #7 carries an older block", out)
        self.assertEqual(runner.writes(), [])

    def test_unchanged_with_an_open_pull_request_that_matches_does_not_warn(self) -> None:
        runner = FakeRunner(proposed=CURRENT, open_pr="7", branch_readme=CURRENT)
        _, out, _ = run_main(BASE_ENV, runner)
        self.assertNotIn("warning", out)
        self.assertEqual(runner.writes(), [])

    def test_dry_run_prints_the_diff_and_writes_nothing(self) -> None:
        runner = FakeRunner()
        code, out, _ = run_main({**BASE_ENV, "DRY_RUN": "true"}, runner)
        self.assertEqual(code, 0)
        self.assertIn("--- main:README.md", out)
        self.assertIn("+++ proposed:README.md", out)
        self.assertIn("-old block", out)
        self.assertIn("+new block", out)
        self.assertIn("dry run, nothing written", out)
        self.assertEqual(runner.writes(), [])

    def test_dry_run_is_the_default(self) -> None:
        runner = FakeRunner()
        env = {"PROFILE_REPO": "me/me", "GH_TOKEN": TOKEN}
        code, _, _ = run_main(env, runner)
        self.assertEqual(code, 0)
        self.assertEqual(runner.writes(), [])

    def test_first_run_creates_the_branch_writes_and_opens_the_pull_request(self) -> None:
        runner = FakeRunner()
        code, out, _ = run_main(BASE_ENV, runner)
        self.assertEqual(code, 0)
        writes = runner.writes()
        self.assertEqual([c[1:3] for c in writes], [["api", "--method"]] * 2 + [["pr", "create"]])
        post, put, create = writes
        self.assertIn("POST", post)
        self.assertEqual(field(post, "ref"), "refs/heads/cv/readme-block")
        self.assertEqual(field(post, "sha"), "defaultsha")
        self.assertEqual(field(put, "message"), "docs: update the CV block")
        self.assertEqual(field(put, "branch"), "cv/readme-block")
        self.assertEqual(field(put, "sha"), "filesha")
        self.assertEqual(base64.b64decode(field(put, "content")), PROPOSED)
        self.assertEqual(create[create.index("--base") + 1], "main")
        self.assertEqual(create[create.index("--head") + 1], "cv/readme-block")
        self.assertEqual(create[create.index("--title") + 1], "docs: update the CV block")
        self.assertIn("never merged automatically", create[create.index("--body") + 1])
        self.assertIn("pull/7", out)

    def test_leftover_branch_is_reset_with_a_forced_patch(self) -> None:
        runner = FakeRunner(branch_exists=True)
        code, _, _ = run_main(BASE_ENV, runner)
        self.assertEqual(code, 0)
        patch = runner.writes()[0]
        self.assertIn("PATCH", patch)
        self.assertIn("repos/me/me/git/refs/heads/cv/readme-block", patch)
        self.assertEqual(field(patch, "sha"), "defaultsha")
        self.assertIn("force=true", patch)
        self.assertNotIn("POST", [a for c in runner.writes() for a in c])
        self.assertEqual(runner.writes()[-1][1:3], ["pr", "create"])

    def test_open_pull_request_that_is_up_to_date_is_left_alone(self) -> None:
        runner = FakeRunner(open_pr="7", branch_readme=PROPOSED, branch_exists=True)
        code, out, _ = run_main(BASE_ENV, runner)
        self.assertEqual(code, 0)
        self.assertIn("pull request #7 already carries this block", out)
        self.assertEqual(runner.writes(), [])

    def test_open_pull_request_with_an_older_block_is_updated(self) -> None:
        runner = FakeRunner(open_pr="7", branch_readme=OLDER, branch_exists=True)
        code, out, _ = run_main(BASE_ENV, runner)
        self.assertEqual(code, 0)
        (put,) = runner.writes()
        self.assertIn("PUT", put)
        self.assertEqual(field(put, "branch"), "cv/readme-block")
        self.assertEqual(base64.b64decode(field(put, "content")), PROPOSED)
        self.assertIn("updated pull request #7", out)

    def test_no_call_targets_the_default_branch(self) -> None:
        scenarios = (
            FakeRunner(),
            FakeRunner(branch_exists=True),
            FakeRunner(open_pr="7", branch_readme=OLDER, branch_exists=True),
        )
        for runner in scenarios:
            with self.subTest(open_pr=runner.open_pr, branch_exists=runner.branch_exists):
                run_main(BASE_ENV, runner)
                for call in runner.writes():
                    text = " ".join(call)
                    self.assertNotIn("heads/main", text)
                    self.assertNotIn("branch=main", text)
                    self.assertNotIn("--head main", text)
                    self.assertTrue(
                        "cv/readme-block" in text or call[1:3] == ["pr", "create"], text
                    )

    def test_pull_requests_are_never_closed(self) -> None:
        runner = FakeRunner(open_pr="7", branch_readme=OLDER, branch_exists=True)
        run_main(BASE_ENV, runner)
        for call in runner.calls:
            self.assertNotIn("close", call)
            self.assertNotIn("merge", call)

    def test_a_custom_branch_and_path(self) -> None:
        runner = FakeRunner()
        env = {**BASE_ENV, "BRANCH": "bot/cv", "README_PATH": "docs/README.md"}
        run_main(env, runner)
        put = runner.put()
        self.assertIn("repos/me/me/contents/docs/README.md", put)
        self.assertEqual(field(put, "branch"), "bot/cv")

    def test_a_failing_command_ends_with_1(self) -> None:
        class Failing(FakeRunner):
            def __call__(self, args: Sequence[str]) -> script.Result:
                if args[0] != "gh":
                    return script.Result(1, b"", b"cv: invalid data\n")
                return super().__call__(args)

        code, _, err = run_main(BASE_ENV, Failing())
        self.assertEqual(code, 1)
        self.assertIn("cv: invalid data", err)

    def test_the_token_never_appears_in_the_output(self) -> None:
        class Leaking(FakeRunner):
            def __call__(self, args: Sequence[str]) -> script.Result:
                if args[:3] == ["gh", "pr", "list"]:
                    return script.Result(1, b"", f"bad credentials {TOKEN}".encode())
                return super().__call__(args)

        for runner in (FakeRunner(), FakeRunner(open_pr="7", branch_readme=OLDER), Leaking()):
            with self.subTest(runner=type(runner).__name__):
                for dry_run in ("true", "false"):
                    _, out, err = run_main({**BASE_ENV, "DRY_RUN": dry_run}, runner)
                    self.assertNotIn(TOKEN, out)
                    self.assertNotIn(TOKEN, err)
                    for call in runner.calls:
                        self.assertNotIn(TOKEN, " ".join(call))


class DecideTest(unittest.TestCase):
    def test_the_branch_is_not_read_when_the_answer_does_not_need_it(self) -> None:
        def unreachable() -> bytes | None:
            raise AssertionError("the branch was read")

        self.assertIs(
            script.decide(CURRENT, CURRENT, "", False, unreachable), script.Decision.UNCHANGED
        )
        self.assertIs(
            script.decide(CURRENT, PROPOSED, "", True, unreachable), script.Decision.DRY_RUN
        )
        self.assertIs(
            script.decide(CURRENT, PROPOSED, "", False, unreachable), script.Decision.CREATE_PR
        )

    def test_open_pull_request(self) -> None:
        self.assertIs(
            script.decide(CURRENT, PROPOSED, "7", False, lambda: PROPOSED),
            script.Decision.LEAVE_ALONE,
        )
        self.assertIs(
            script.decide(CURRENT, PROPOSED, "7", False, lambda: OLDER), script.Decision.UPDATE_PR
        )

    def test_unreadable_branch_is_not_a_stale_warning(self) -> None:
        self.assertIs(
            script.decide(CURRENT, CURRENT, "7", False, lambda: None), script.Decision.UNCHANGED
        )


if __name__ == "__main__":
    unittest.main()
