# SPDX-License-Identifier: Apache-2.0
"""Starts the built image the way it ships and waits until it is healthy.

Runs the Compose profile `app` in a project of its own on free ports. It waits until the health
check of the image succeeds inside the container and `/readyz` answers on the host. It loads
`/v1/cv` and `/v1/cv.pdf` in both languages, checks the ETag and the answer to a matching
`If-None-Match`, and reads the metrics. Then it sends SIGTERM and requires that the container
exits with code 0. It stops everything at the end. It runs next to `task dev` and `task up`.
It does all of this twice, with `SHOW_SKILL_LEVELS` set to `false` and to `true`, and fails when
one run fails.

Usage:
    python scripts/image_run.py "<compose command>"
"""

from __future__ import annotations

import hashlib
import json
import secrets
import shlex
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path

TIMEOUT_SECONDS = 120.0
INTERVAL_SECONDS = 2.0
SERVICE = "cv-api"

Fetch = Callable[[str, dict[str, str]], tuple[int, dict[str, str], str]]


def compose_command(compose: str, project: str) -> list[str]:
    """Returns the Compose command with the project and the profile of the check."""
    return [*shlex.split(compose), "--project-name", project, "--profile", "app"]


def free_port() -> int:
    """Asks the system for a port nothing listens on."""
    import socket

    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return int(sock.getsockname()[1])


def wait_until(
    check: Callable[[], bool],
    timeout: float,
    interval: float,
    clock: Callable[[], float] = time.monotonic,
    sleep: Callable[[float], None] = time.sleep,
) -> bool:
    """Calls check until it returns True or the timeout passed."""
    deadline = clock() + timeout
    while True:
        if check():
            return True
        if clock() >= deadline:
            return False
        sleep(interval)


def header(headers: dict[str, str], name: str) -> str:
    """Returns a header value whatever the case of its name."""
    for key, value in headers.items():
        if key.lower() == name.lower():
            return value
    return ""


def document_problems(fetch: Fetch) -> list[str]:
    """Calls the API and returns what is wrong with its answers, empty when all is well."""
    problems: list[str] = []
    etags: dict[str, str] = {}
    for lang in ("de", "en"):
        path = f"/v1/cv?lang={lang}"
        try:
            status, headers, body = fetch(path, {})
        except OSError as error:
            problems.append(f"{path}: {error}")
            continue
        if status != 200:
            problems.append(f"{path}: status {status}")
            continue
        if not header(headers, "Content-Type").startswith("application/json"):
            problems.append(f"{path}: the content type is not JSON")
        try:
            document = json.loads(body)
        except ValueError:
            problems.append(f"{path}: the body is no JSON")
            continue
        if document.get("language") != lang:
            problems.append(f"{path}: the language is {document.get('language')!r}")
        etag = header(headers, "ETag")
        if not etag:
            problems.append(f"{path}: the answer has no ETag")
        etags[lang] = etag
    if len(set(etags.values())) < len(etags):
        problems.append("the two languages share one ETag")
    if etags.get("en"):
        path = "/v1/cv?lang=en"
        try:
            status, _headers, body = fetch(path, {"If-None-Match": etags["en"]})
        except OSError as error:
            problems.append(f"{path}: {error}")
        else:
            if status != 304:
                problems.append(f"{path}: a matching If-None-Match gave status {status}")
            if body:
                problems.append(f"{path}: the 304 has a body")
    try:
        status, _headers, _body = fetch("/v1/cv?lang=fr", {})
    except OSError as error:
        problems.append(f"/v1/cv?lang=fr: {error}")
    else:
        if status != 400:
            problems.append(f"/v1/cv?lang=fr: status {status}, want 400")
    return problems


def pdf_problems(fetch: Fetch) -> list[str]:
    """Calls the PDF route and returns what is wrong with its answers, empty when all is well.

    The image holds the PDFs, so a 503 here means they are missing or the service cannot read them.
    """
    problems: list[str] = []
    for lang in ("de", "en"):
        variants = [
            f"&contact={contact}&skill_levels={levels}"
            for contact in ("true", "false")
            for levels in ("true", "false")
        ]
        for suffix in ["", *variants]:
            path = f"/v1/cv.pdf?lang={lang}{suffix}"
            try:
                status, headers, body = fetch(path, {})
            except OSError as error:
                problems.append(f"{path}: {error}")
                continue
            if status != 200:
                problems.append(f"{path}: status {status}, want 200")
                continue
            if header(headers, "Content-Type") != "application/pdf":
                problems.append(f"{path}: the content type is not application/pdf")
            if not body.startswith("%PDF-"):
                problems.append(f"{path}: the body is no PDF")
            if not header(headers, "ETag"):
                problems.append(f"{path}: the answer has no ETag")
    return problems


def metrics_problems(fetch: Fetch) -> list[str]:
    """Reads the metrics port and looks for the counter of the documents."""
    try:
        status, _headers, body = fetch("/metrics", {})
    except OSError as error:
        return [f"/metrics: {error}"]
    problems = [] if status == 200 else [f"/metrics: status {status}"]
    for text in ('cvd_document_requests_total{lang="en",result="ok"} 1', "cvd_http_requests_total"):
        if text not in body:
            problems.append(f"/metrics: the body lacks {text}")
    return problems


@dataclass
class Steps:
    """What the check does to the outside world, replaceable in a test."""

    up: Callable[[], int]
    healthy: Callable[[], bool]
    ready: Callable[[], bool]
    # Calls the API and the metrics. True when every answer is right.
    api: Callable[[], bool]
    # Sends SIGTERM and returns the exit code of the container, or None when it never stopped.
    terminate: Callable[[], int | None]
    logs: Callable[[], None]
    down: Callable[[], None]


def check_image(
    steps: Steps,
    timeout: float = TIMEOUT_SECONDS,
    interval: float = INTERVAL_SECONDS,
    clock: Callable[[], float] = time.monotonic,
    sleep: Callable[[float], None] = time.sleep,
) -> int:
    """Runs the steps and always stops the project. Returns the exit code."""
    try:
        if steps.up() != 0:
            print("image_run: compose up failed", file=sys.stderr)
            steps.logs()
            return 1
        if not wait_until(steps.healthy, timeout, interval, clock, sleep) or not wait_until(
            steps.ready, timeout, interval, clock, sleep
        ):
            print("image_run: the service did not become healthy", file=sys.stderr)
            steps.logs()
            return 1
        if not steps.api():
            print("image_run: the API answered wrongly", file=sys.stderr)
            steps.logs()
            return 1
        code = steps.terminate()
        if code != 0:
            print(f"image_run: after SIGTERM the container exited with {code}", file=sys.stderr)
            steps.logs()
            return 1
        print("image_run: the image is healthy, answers and stops with exit code 0")
        return 0
    finally:
        steps.down()


def check_both(run: Callable[[bool], int]) -> int:
    """Runs the check without and with skill levels. Fails when one of the two fails."""
    codes = [run(skill_levels) for skill_levels in (False, True)]
    return 1 if any(codes) else 0


def real_steps(compose: str, skill_levels: bool) -> Steps:
    """The steps against a real container engine, on free ports."""
    import os

    base = compose_command(compose, f"cv-image-run-{os.getpid()}")
    engine = shlex.split(compose)[0]
    api_port = free_port()
    metrics_port = free_port()
    reader = secrets.token_urlsafe()
    directory = tempfile.TemporaryDirectory()
    # Only the inner directory is mounted for the unprivileged container user.
    mount = Path(directory.name, "mount")
    mount.mkdir()
    digest = hashlib.sha256(reader.encode()).hexdigest()
    (mount / "readers").write_text(f"smoke cv:read 2099-01-01T00:00:00Z {digest}\n")
    env = {
        **os.environ,
        "API_TOKENS_DIR": str(mount),
        "API_TOKENS_FILE": "/readers/readers",
        "API_PORT": str(api_port),
        "METRICS_PORT": str(metrics_port),
        "SHOW_SKILL_LEVELS": "true" if skill_levels else "false",
    }

    def run(arguments: list[str]) -> subprocess.CompletedProcess[str]:
        return subprocess.run(
            [*base, *arguments], check=False, capture_output=True, text=True, env=env
        )

    def fetch_from(port: int) -> Fetch:
        def fetch(path: str, headers: dict[str, str]) -> tuple[int, dict[str, str], str]:
            if path.startswith("/v1/"):
                headers = {**headers, "Authorization": f"Bearer {reader}"}
            request = urllib.request.Request(f"http://127.0.0.1:{port}{path}", headers=headers)
            try:
                with urllib.request.urlopen(request, timeout=3) as response:  # noqa: S310
                    return (
                        response.status,
                        dict(response.headers),
                        response.read().decode(errors="replace"),
                    )
            except urllib.error.HTTPError as error:
                return error.code, dict(error.headers), error.read().decode()

        return fetch

    fetch_api = fetch_from(api_port)
    fetch_metrics = fetch_from(metrics_port)

    def host_ready() -> bool:
        try:
            status, _headers, _body = fetch_api("/readyz", {})
        except OSError:
            return False
        return status == 200

    def api() -> bool:
        problems = [
            *document_problems(fetch_api),
            *pdf_problems(fetch_api),
            *metrics_problems(fetch_metrics),
        ]
        for problem in problems:
            print(f"image_run: {problem}", file=sys.stderr)
        return not problems

    def terminate() -> int | None:
        container = run(["ps", "--all", "--quiet", SERVICE]).stdout.strip()
        if not container or run(["kill", "--signal", "SIGTERM", SERVICE]).returncode != 0:
            return None
        deadline = time.monotonic() + 40
        while time.monotonic() < deadline:
            inspected = subprocess.run(
                [engine, "inspect", "--format", "{{.State.Status}} {{.State.ExitCode}}", container],
                check=False,
                capture_output=True,
                text=True,
            )
            status, _, code = inspected.stdout.strip().partition(" ")
            if status == "exited" and code.isdigit():
                return int(code)
            time.sleep(0.5)
        return None

    def down() -> None:
        try:
            subprocess.run([*base, "down", "--volumes"], check=False, env=env)
        finally:
            directory.cleanup()

    return Steps(
        up=lambda: (
            subprocess.run([*base, "up", "--build", "--detach"], check=False, env=env).returncode
        ),
        # The health check of the image, run inside the container.
        healthy=lambda: run(["exec", "-T", SERVICE, "/cvd", "healthcheck"]).returncode == 0,
        ready=host_ready,
        api=api,
        terminate=terminate,
        logs=lambda: subprocess.run([*base, "logs"], check=False, env=env),
        down=down,
    )


def main(argv: list[str]) -> int:
    if len(argv) != 2:
        print("usage: image_run.py <compose command>", file=sys.stderr)
        return 2
    return check_both(lambda skill_levels: check_image(real_steps(argv[1], skill_levels)))


if __name__ == "__main__":
    sys.exit(main(sys.argv))
