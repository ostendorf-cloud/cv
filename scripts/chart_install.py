# SPDX-License-Identifier: Apache-2.0
"""Installs the chart into a throwaway k3s cluster with the image built from the branch.

The cluster is k3s in one container. It is k3s and not kind on purpose: k3s enforces NetworkPolicy
with kube-router, the controller of production, and a new pod waits about two seconds before
kube-router lets it through a policy. The default network of kind (kindnet) enforces no policy at
all, so a start-up that fails in that gap passes on kind and fails in production.

The check loads the image that `task image` built and installs the chart with the NetworkPolicy,
the PodDisruptionBudget, two replicas and the Ingress on. The install runs with `--wait` and
`--rollback-on-failure` (the new name of `--atomic` in Helm 4). The service has no database, no
secret and no migration, so nothing else is needed. The check then proves the policy from a pod
of another namespace: the HTTP port answers, the metrics port does not. It runs `helm test`, loads
the documents through the Service and upgrades twice, with a changed log level and with the
container hardening switched off (`ci/hardening-off.yaml`). `helm test` runs after each. A test
that did not run, or did not pass, fails the check. The cluster is deleted at the end, also after
a failure. A failure prints the pods, the events and the logs of the service.

Usage:
    python scripts/chart_install.py "<compose command>"

The container engine is the first word of the Compose command.
"""

from __future__ import annotations

import hashlib
import os
import platform
import secrets
import shlex
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request
from collections.abc import Callable, Sequence
from dataclasses import dataclass
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
CHART = ROOT / "charts" / "cv"
NAMESPACE = "cv"
RELEASE = "cv"
# The cluster image, by tag and digest. The tag is the Kubernetes version of `kubectl` in mise.toml.
K3S_IMAGE = (
    "rancher/k3s:v1.37.4-k3s1@sha256:"
    "df13d70f3ae9f8b4fc60516ef6c78d6f7da7367e41016611ed9a7f2e9b804f9a"
)
# Compose builds this. The engines name it differently (Podman adds localhost/), so the check tags
# it as localhost/<name>:local and loads that name into the cluster.
BUILT_IMAGE = "cv-api:local"
IMAGE = f"localhost/{BUILT_IMAGE}"

Runner = Callable[[Sequence[str]], int]
Capture = Callable[[Sequence[str]], tuple[int, str]]
Writer = Callable[[str, str], None]


@dataclass(frozen=True)
class Step:
    """One command. With expect the output of the command must equal it, with contains it must
    hold it. With fails the command must exit non-zero. With retries a failing command runs again
    after a pause. With write_to the output goes to that file, after the text of replace
    (old, new) is swapped."""

    label: str
    command: list[str]
    expect: str | None = None
    contains: str | None = None
    fails: bool = False
    retries: int = 0
    write_to: str | None = None
    replace: tuple[str, str] | None = None


# The check loads each address through the Service. The first column is the path below the Service,
# the second text that proves the answer is the one the address stands for.
ADDRESSES = (
    ("/v1/cv?lang=en", '"language": "en"'),
    ("/v1/cv?lang=de", '"language": "de"'),
    ("/v1/cv", '"language": "de"'),
    ("/v1/cv.pdf?lang=en&contact=false&skill_levels=true", "%PDF-"),
    ("/healthz", "ok"),
    ("/readyz", "ready"),
)


def engine_of(compose: str) -> str:
    """Returns the container engine, the first word of the Compose command."""
    return shlex.split(compose)[0]


def save_command(engine: str, image: str, archive: str, machine: str) -> list[str]:
    """Saves one image to an archive. Docker saves only the platform of the cluster: an image
    pulled by digest has no content for the other platforms, and the import would fail."""
    command = [engine, "save", "--output", archive]
    if engine == "docker":
        arch = {"x86_64": "amd64", "amd64": "amd64", "arm64": "arm64", "aarch64": "arm64"}.get(
            machine.lower(), machine
        )
        command += ["--platform", f"linux/{arch}"]
    return [*command, image]


def cluster_name(pid: int) -> str:
    return f"cv-chart-{pid}"


def free_port() -> int:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return int(sock.getsockname()[1])


def install_arguments() -> list[str]:
    """The values that point the chart at the local image, and switch on what production has: the
    NetworkPolicy, a second replica with its PodDisruptionBudget and the Ingress."""
    values = {
        "imageRepository": f"localhost/{BUILT_IMAGE.split(':')[0]}",
        "apiTokensSecretName": "smoke-readers",
        "githubEnabled": "false",
        "imageTag": "local",
        "imagePullPolicy": "Never",
        "replicaCount": "2",
        "networkPolicyEnabled": "true",
        "podDisruptionBudgetEnabled": "true",
        "ingressEnabled": "true",
        # One host with a path. The chart derives the public address from them.
        "ingressHost": "example.test",
        "ingressPath": "/api",
    }
    arguments: list[str] = []
    for key, value in values.items():
        arguments += ["--set", f"{key}={value}"]
    return arguments


def cluster_command(engine: str, name: str, port: int) -> list[str]:
    """Starts k3s. Traefik, the load balancer and the metrics server are off: the check needs none
    of them. The network policy controller, the storage class and the DNS stay on."""
    return [
        engine, "run", "--detach", "--name", name, "--privileged",
        "--tmpfs", "/run", "--tmpfs", "/var/run",
        "--publish", f"127.0.0.1:{port}:6443",
        K3S_IMAGE, "server",
        "--disable=traefik", "--disable=servicelb", "--disable=metrics-server",
        "--tls-san=127.0.0.1", "--write-kubeconfig-mode=644",
    ]  # fmt: skip


def setup_steps(engine: str, name: str, archive_dir: str, port: int) -> list[Step]:
    """The cluster, the image and the namespace."""
    kubeconfig = str(Path(archive_dir) / "kubeconfig")
    kubectl = ["kubectl", "--kubeconfig", kubeconfig]
    stem = IMAGE.split("/")[-1].split(":")[0]
    archive = str(Path(archive_dir) / (stem + ".tar"))
    return [
        Step("start the cluster", cluster_command(engine, name, port)),
        Step(
            "read the kubeconfig",
            [engine, "exec", name, "cat", "/etc/rancher/k3s/k3s.yaml"],
            retries=60,
            write_to=kubeconfig,
            replace=("https://127.0.0.1:6443", f"https://127.0.0.1:{port}"),
        ),
        Step(
            "wait for the node",
            [*kubectl, "wait", "--for=condition=Ready", "node", "--all", "--timeout=10s"],
            retries=30,
        ),
        Step(f"tag {IMAGE}", [engine, "tag", BUILT_IMAGE, IMAGE]),
        Step(f"save {IMAGE}", save_command(engine, IMAGE, archive, platform.machine())),
        Step(f"copy {IMAGE}", [engine, "cp", archive, f"{name}:/tmp/{stem}.tar"]),
        Step(
            f"import {IMAGE}",
            [
                engine,
                "exec",
                name,
                "ctr",
                "--namespace",
                "k8s.io",
                "images",
                "import",
                f"/tmp/{stem}.tar",
            ],
        ),  # fmt: skip
        Step("create the namespace", [*kubectl, "create", "namespace", NAMESPACE]),
    ]


def policy_steps(kubeconfig: str) -> list[Step]:
    """The policy must hold, or the install proves nothing about it. A pod of another namespace
    reaches the HTTP port, which the chart opens to every source by default, and never the metrics
    port, which the chart opens to named sources only. The image has no shell, so the probe runs
    its health check against the Service."""

    def probe(label: str, address: str, fails: bool) -> Step:
        command = [
            "kubectl", "--kubeconfig", kubeconfig, "run", "policy-probe", "--namespace", "default",
            "--rm", "--stdin", "--restart=Never", "--image", IMAGE, "--image-pull-policy=Never",
            "--env", f"CVD_LISTEN_ADDR={address}", "--command", "--", "/cvd", "healthcheck",
        ]  # fmt: skip
        # A pod of the control may reach the Service a moment after the install, so it tries again.
        return Step(label, command, fails=fails, retries=0 if fails else 10)

    service = f"{RELEASE}-api.{NAMESPACE}"
    return [
        probe("reach the HTTP port from another namespace", f"{service}:8080", fails=False),
        probe(
            "see the policy block the metrics port for another namespace",
            f"{RELEASE}-api-metrics.{NAMESPACE}:9090",
            fails=True,
        ),
    ]


def address_steps(kubeconfig: str) -> list[Step]:
    """Loads the documents and the health endpoints through the Service and looks for their text."""
    steps_: list[Step] = []
    for path, text in ADDRESSES:
        service = f"{RELEASE}-api"
        # Forward to the Service because the API server proxy consumes Authorization.
        steps_.append(
            Step(
                f"load {path}",
                [
                    "kubectl",
                    "--kubeconfig",
                    kubeconfig,
                    "--namespace",
                    NAMESPACE,
                    "port-forward",
                    f"service/{service}",
                    ":8080",
                    path,
                ],
                contains=text,
            )
        )
    return steps_


def helm_steps(kubeconfig: str) -> list[Step]:
    """Install, then two upgrades, each followed by the chart tests and a look at their pod."""
    kubectl = ["kubectl", "--kubeconfig", kubeconfig, "--namespace", NAMESPACE]
    base = ["--kubeconfig", kubeconfig, "--namespace", NAMESPACE]
    wait = ["--wait", "--rollback-on-failure", "--timeout", "5m"]
    chart_test = ["helm", "test", RELEASE, *base, "--timeout", "3m", "--logs"]
    # The pod of the test hook stays after a pass, so a test that never ran is noticed.
    test_pod = [
        *kubectl,
        "get",
        "pods",
        "--selector",
        "app.kubernetes.io/component=test",
        "--output",
        "jsonpath={.items[*].status.phase}",
    ]
    upgrade = ["helm", "upgrade", RELEASE, str(CHART), *base, *wait, "--reuse-values"]
    return [
        Step(
            "create the verifier Secret",
            [
                *kubectl,
                "create",
                "secret",
                "generic",
                "smoke-readers",
                f"--from-file=readers={Path(kubeconfig).parent / 'readers'}",
            ],
        ),
        Step(
            "install the chart",
            ["helm", "install", RELEASE, str(CHART), *base, *wait] + install_arguments(),
        ),
        *policy_steps(kubeconfig),
        Step("run the chart tests", chart_test),
        Step("see the chart test pod pass", test_pod, "Succeeded"),
        *address_steps(kubeconfig),
        Step("upgrade with a changed log level", [*upgrade, "--set", "logLevel=debug"]),
        Step("run the chart tests after the upgrade", chart_test),
        Step("see the chart test pod pass after the upgrade", test_pod, "Succeeded"),
        Step(
            "upgrade with the hardening switched off",
            [*upgrade, "--values", str(CHART / "ci" / "hardening-off.yaml")],
        ),
        Step("run the chart tests with the hardening off", chart_test),
        Step("see the chart test pod pass with the hardening off", test_pod, "Succeeded"),
        *address_steps(kubeconfig),
    ]


def steps(engine: str, name: str, archive_dir: str, port: int) -> list[Step]:
    kubeconfig = str(Path(archive_dir) / "kubeconfig")
    return [*setup_steps(engine, name, archive_dir, port), *helm_steps(kubeconfig)]


def diagnose_commands(engine: str, name: str, archive_dir: str) -> list[list[str]]:
    """What a person needs after a failure: the pods, the events, the description of the pods, and
    the logs of the service."""
    kubectl = ["kubectl", "--kubeconfig", str(Path(archive_dir) / "kubeconfig")]
    mine = [*kubectl, "--namespace", NAMESPACE]
    return [
        [*kubectl, "get", "pods,networkpolicies", "--all-namespaces", "--output", "wide"],
        [*mine, "get", "events", "--sort-by", ".lastTimestamp"],
        [*mine, "logs", "--selector", "app.kubernetes.io/component=api", "--prefix",
         "--all-containers", "--ignore-errors", "--tail=50"],
        [*mine, "describe", "pods"],
        ["helm", "history", RELEASE, "--kubeconfig", str(Path(archive_dir) / "kubeconfig"),
         "--namespace", NAMESPACE],
        [engine, "logs", "--tail", "40", name],
    ]  # fmt: skip


def run_install(
    engine: str,
    name: str,
    archive_dir: str,
    port: int,
    run: Runner,
    capture: Capture,
    write: Writer,
    pause: Callable[[float], None] = time.sleep,
) -> int:
    """Runs the plan and always deletes the cluster. Returns the exit code."""
    try:
        for step in steps(engine, name, archive_dir, port):
            attempts = step.retries + 1
            ok = False
            for attempt in range(attempts):
                if attempt:
                    pause(2)
                if step.write_to is not None:
                    code, output = capture(step.command)
                    ok = code == 0 and output != ""
                    if ok:
                        text = output
                        if step.replace is not None:
                            text = text.replace(*step.replace)
                        write(step.write_to, text)
                elif step.fails:
                    code, _ = capture(step.command)
                    ok = code != 0
                    if not ok and attempt == attempts - 1:
                        print("chart_install: the command was meant to fail", file=sys.stderr)
                elif step.contains is not None:
                    code, output = capture(step.command)
                    ok = code == 0 and step.contains in output
                    if not ok and attempt == attempts - 1:
                        print(
                            f"chart_install: {step.contains!r} is not in the answer",
                            file=sys.stderr,
                        )
                elif step.expect is None:
                    ok = run(step.command) == 0
                else:
                    code, output = capture(step.command)
                    ok = code == 0 and output.strip() == step.expect
                    if not ok and attempt == attempts - 1:
                        print(
                            f"chart_install: expected {step.expect!r}, got {output.strip()!r}",
                            file=sys.stderr,
                        )
                if ok:
                    break
            if not ok:
                print(f"chart_install: failed to {step.label}", file=sys.stderr)
                for diagnose in diagnose_commands(engine, name, archive_dir):
                    print("== diagnosis:", " ".join(diagnose), flush=True)
                    run(diagnose)
                return 1
        print("chart_install: the chart installed, upgraded twice and its tests passed")
        return 0
    finally:
        run([engine, "rm", "--force", "--volumes", name])


def fetch_service(command: Sequence[str], path: str, reader: str) -> tuple[int, str]:
    """Read from the loopback port assigned by kubectl."""
    with subprocess.Popen(
        [*command, "--address=127.0.0.1"], stdout=subprocess.PIPE, text=True
    ) as process:
        try:
            if process.stdout is None:
                return 1, ""
            address = (
                process.stdout.readline()
                .split(" -> ")[0]
                .removeprefix("Forwarding from 127.0.0.1:")
            )
            if not address.isdecimal():
                return 1, ""
            headers = {"Authorization": f"Bearer {reader}"} if path.startswith("/v1/") else {}
            request = urllib.request.Request(f"http://127.0.0.1:{address}{path}", headers=headers)
            with urllib.request.urlopen(request, timeout=10) as response:  # noqa: S310
                return 0, response.read().decode(errors="replace")
        except OSError:
            return 1, ""
        finally:
            process.terminate()


def main(argv: list[str]) -> int:
    if len(argv) != 2:
        print("usage: chart_install.py <compose command>", file=sys.stderr)
        return 2
    engine = engine_of(argv[1])

    def run(command: Sequence[str]) -> int:
        print("+", " ".join(command), flush=True)
        return subprocess.run(list(command), check=False).returncode  # noqa: S603

    reader = secrets.token_urlsafe()

    def capture(command: Sequence[str]) -> tuple[int, str]:
        if "port-forward" in command:
            return fetch_service(command[:-1], command[-1], reader)
        result = subprocess.run(  # noqa: S603
            list(command), check=False, capture_output=True, text=True
        )
        return result.returncode, result.stdout

    def write(path: str, text: str) -> None:
        Path(path).write_text(text, encoding="utf-8")

    with tempfile.TemporaryDirectory() as archive_dir:
        digest = hashlib.sha256(reader.encode()).hexdigest()
        Path(archive_dir, "readers").write_text(f"smoke cv:read 2099-01-01T00:00:00Z {digest}\n")
        return run_install(
            engine, cluster_name(os.getpid()), archive_dir, free_port(), run, capture, write
        )


if __name__ == "__main__":
    sys.exit(main(sys.argv))
