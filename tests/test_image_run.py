# SPDX-License-Identifier: Apache-2.0
"""Tests of the image run check, with the container engine replaced."""

import json
import socket
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts"))

import image_run  # noqa: E402


class FakeClock:
    def __init__(self) -> None:
        self.now = 0.0
        self.sleeps: list[float] = []

    def clock(self) -> float:
        return self.now

    def sleep(self, seconds: float) -> None:
        self.sleeps.append(seconds)
        self.now += seconds


class FakeSteps:
    """Records the calls of check_image."""

    def __init__(
        self,
        up: int = 0,
        healthy: bool = True,
        ready: bool = True,
        api: bool = True,
        exit_code: int | None = 0,
    ) -> None:
        self.calls: list[str] = []
        self._up, self._healthy, self._ready = up, healthy, ready
        self._api, self._exit_code = api, exit_code

    def steps(self) -> image_run.Steps:
        return image_run.Steps(
            up=self.up,
            healthy=lambda: self.record("healthy", self._healthy),
            ready=lambda: self.record("ready", self._ready),
            api=lambda: self.record("api", self._api),
            terminate=self.terminate,
            logs=lambda: self.calls.append("logs"),
            down=lambda: self.calls.append("down"),
        )

    def up(self) -> int:
        self.calls.append("up")
        return self._up

    def terminate(self) -> int | None:
        self.calls.append("terminate")
        return self._exit_code

    def record(self, name: str, value: bool) -> bool:
        self.calls.append(name)
        return value


class WaitUntilTest(unittest.TestCase):
    def test_returns_true_when_the_check_passes_later(self) -> None:
        fake = FakeClock()
        answers = iter([False, False, True])
        result = image_run.wait_until(lambda: next(answers), 10, 2, fake.clock, fake.sleep)
        self.assertTrue(result)
        self.assertEqual(fake.sleeps, [2, 2])

    def test_returns_false_after_the_timeout(self) -> None:
        fake = FakeClock()
        result = image_run.wait_until(lambda: False, 5, 2, fake.clock, fake.sleep)
        self.assertFalse(result)
        self.assertGreaterEqual(fake.now, 5)

    def test_checks_once_when_it_passes_at_once(self) -> None:
        fake = FakeClock()
        self.assertTrue(image_run.wait_until(lambda: True, 5, 2, fake.clock, fake.sleep))
        self.assertEqual(fake.sleeps, [])


class CheckImageTest(unittest.TestCase):
    def run_check(self, fake: FakeSteps) -> int:
        clock = FakeClock()
        return image_run.check_image(fake.steps(), 6, 2, clock.clock, clock.sleep)

    def test_success_stops_the_project(self) -> None:
        fake = FakeSteps()
        self.assertEqual(self.run_check(fake), 0)
        self.assertEqual(fake.calls, ["up", "healthy", "ready", "api", "terminate", "down"])

    def test_failed_up_prints_the_logs_and_stops(self) -> None:
        fake = FakeSteps(up=1)
        self.assertEqual(self.run_check(fake), 1)
        self.assertEqual(fake.calls, ["up", "logs", "down"])

    def test_an_unhealthy_service_fails(self) -> None:
        fake = FakeSteps(healthy=False)
        self.assertEqual(self.run_check(fake), 1)
        self.assertIn("logs", fake.calls)
        self.assertEqual(fake.calls[-1], "down")
        self.assertNotIn("api", fake.calls)

    def test_a_service_that_is_not_ready_fails(self) -> None:
        fake = FakeSteps(ready=False)
        self.assertEqual(self.run_check(fake), 1)
        self.assertNotIn("terminate", fake.calls)

    def test_a_wrong_answer_fails_before_the_stop(self) -> None:
        fake = FakeSteps(api=False)
        self.assertEqual(self.run_check(fake), 1)
        self.assertNotIn("terminate", fake.calls)
        self.assertEqual(fake.calls[-1], "down")

    def test_an_exit_code_other_than_zero_fails(self) -> None:
        for code in (1, 143, None):
            fake = FakeSteps(exit_code=code)
            self.assertEqual(self.run_check(fake), 1, code)
            self.assertIn("logs", fake.calls)
            self.assertEqual(fake.calls[-1], "down")


class CheckBothTest(unittest.TestCase):
    def test_runs_without_and_with_skill_levels(self) -> None:
        runs: list[bool] = []

        def run(skill_levels: bool) -> int:
            runs.append(skill_levels)
            return 0

        self.assertEqual(image_run.check_both(run), 0)
        self.assertEqual(runs, [False, True])

    def test_one_failed_run_fails_the_check(self) -> None:
        for codes in ((1, 0), (0, 1)):
            answers = iter(codes)
            code = image_run.check_both(lambda _, answers=answers: next(answers))
            self.assertEqual(code, 1, codes)
            self.assertIsNone(next(answers, None), codes)


class ComposeCommandTest(unittest.TestCase):
    def test_adds_the_project_and_the_profile(self) -> None:
        self.assertEqual(
            image_run.compose_command("docker compose", "p"),
            ["docker", "compose", "--project-name", "p", "--profile", "app"],
        )


class FreePortTest(unittest.TestCase):
    def test_returns_a_port_nothing_listens_on(self) -> None:
        port = image_run.free_port()
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
            self.assertNotEqual(sock.connect_ex(("127.0.0.1", port)), 0)


class Server:
    """A fake of the service: answers the calls of the check."""

    def __init__(
        self,
        language: dict[str, str] | None = None,
        etags: dict[str, str] | None = None,
        not_modified: int = 304,
        invalid: int = 400,
    ) -> None:
        self.language = language or {"de": "de", "en": "en"}
        self.etags = etags or {"de": '"aaa"', "en": '"bbb"'}
        self.not_modified = not_modified
        self.invalid = invalid

    def __call__(self, path: str, headers: dict[str, str]) -> tuple[int, dict[str, str], str]:
        lang = path.partition("lang=")[2]
        if lang not in ("de", "en"):
            return self.invalid, {"Content-Type": "application/problem+json"}, "{}"
        if headers.get("If-None-Match") == self.etags[lang]:
            return self.not_modified, {"ETag": self.etags[lang]}, ""
        body = json.dumps({"language": self.language[lang]})
        return 200, {"content-type": "application/json", "etag": self.etags[lang]}, body


class DocumentProblemsTest(unittest.TestCase):
    def test_a_right_service_has_no_problem(self) -> None:
        self.assertEqual(image_run.document_problems(Server()), [])

    def test_a_wrong_language_is_found(self) -> None:
        problems = image_run.document_problems(Server(language={"de": "de", "en": "de"}))
        self.assertTrue(any("language" in p for p in problems))

    def test_a_shared_etag_is_found(self) -> None:
        problems = image_run.document_problems(Server(etags={"de": '"a"', "en": '"a"'}))
        self.assertTrue(any("share one ETag" in p for p in problems))

    def test_a_missing_304_is_found(self) -> None:
        problems = image_run.document_problems(Server(not_modified=200))
        self.assertTrue(any("If-None-Match" in p for p in problems))

    def test_an_unknown_language_must_give_400(self) -> None:
        problems = image_run.document_problems(Server(invalid=200))
        self.assertTrue(any("lang=fr" in p for p in problems))

    def test_an_unreachable_service_is_reported(self) -> None:
        def down(path: str, headers: dict[str, str]) -> tuple[int, dict[str, str], str]:
            raise ConnectionRefusedError("refused")

        problems = image_run.document_problems(down)
        self.assertGreaterEqual(len(problems), 3)


class MetricsProblemsTest(unittest.TestCase):
    def fetch(self, body: str, status: int = 200):
        return lambda path, headers: (status, {}, body)

    def test_finds_the_counters(self) -> None:
        body = 'cvd_document_requests_total{lang="en",result="ok"} 1\ncvd_http_requests_total 3\n'
        self.assertEqual(image_run.metrics_problems(self.fetch(body)), [])

    def test_reports_a_missing_counter(self) -> None:
        self.assertTrue(image_run.metrics_problems(self.fetch("nothing")))

    def test_reports_a_wrong_status(self) -> None:
        self.assertTrue(image_run.metrics_problems(self.fetch("", 500)))


class MainTest(unittest.TestCase):
    def test_wrong_usage_returns_two(self) -> None:
        self.assertEqual(image_run.main(["image_run.py"]), 2)


class PdfServer:
    """A fake of the PDF route."""

    def __init__(
        self, status: int = 200, content_type: str = "application/pdf", body: str = "%PDF-1.7 x"
    ) -> None:
        self.status = status
        self.content_type = content_type
        self.body = body

    def __call__(self, path: str, headers: dict[str, str]) -> tuple[int, dict[str, str], str]:
        if self.status != 200:
            return self.status, {"Content-Type": "application/problem+json"}, "{}"
        return 200, {"content-type": self.content_type, "etag": '"a"'}, self.body


class PdfProblemsTest(unittest.TestCase):
    def test_a_right_service_has_no_problem(self) -> None:
        self.assertEqual(image_run.pdf_problems(PdfServer()), [])

    def test_a_503_is_found(self) -> None:
        problems = image_run.pdf_problems(PdfServer(status=503))
        self.assertEqual(len(problems), 10)
        self.assertTrue(all("status 503" in p for p in problems))

    def test_a_wrong_content_type_is_found(self) -> None:
        problems = image_run.pdf_problems(PdfServer(content_type="application/json"))
        self.assertTrue(any("content type" in p for p in problems))

    def test_a_body_that_is_no_pdf_is_found(self) -> None:
        problems = image_run.pdf_problems(PdfServer(body="<html>"))
        self.assertTrue(any("no PDF" in p for p in problems))

    def test_an_unreachable_service_is_reported(self) -> None:
        def down(path: str, headers: dict[str, str]) -> tuple[int, dict[str, str], str]:
            raise ConnectionRefusedError("refused")

        self.assertEqual(len(image_run.pdf_problems(down)), 10)


if __name__ == "__main__":
    unittest.main()
