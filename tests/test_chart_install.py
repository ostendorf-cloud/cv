# SPDX-License-Identifier: Apache-2.0
"""Tests of the chart install check, with every command replaced."""

import sys
import unittest
from collections.abc import Sequence
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "scripts"))

import chart_install  # noqa: E402

EXIT = ["docker", "rm", "--force", "--volumes", "c1"]


class Recorder:
    """Records commands. A capture answers with what the step looks for."""

    def __init__(self, failing: str | None = None, phase: str = "Succeeded") -> None:
        self.commands: list[list[str]] = []
        self.written: dict[str, str] = {}
        self.pauses: list[float] = []
        self.failing = failing
        self.phase = phase

    def __call__(self, command: Sequence[str]) -> int:
        self.commands.append(list(command))
        if self.failing and self.failing in command:
            return 1
        return 0

    def capture(self, command: Sequence[str]) -> tuple[int, str]:
        self.commands.append(list(command))
        if "port-forward" in command:
            # An answer that holds the text every address is checked for.
            return 0, " ".join(text for _, text in chart_install.ADDRESSES)
        if "cat" in command:
            return 0, "server: https://127.0.0.1:6443"
        if "policy-probe" in command:
            # The pod of the metrics probe fails, as the policy makes it.
            return (1, "") if any("api-metrics" in part for part in command) else (0, "")
        return 0, self.phase

    def write(self, path: str, text: str) -> None:
        self.written[path] = text

    def go(self, engine: str = "docker") -> int:
        return chart_install.run_install(
            engine, "c1", "/tmp/x", 40000, self, self.capture, self.write, self.pauses.append
        )

    def flat(self) -> list[str]:
        return [" ".join(c) for c in self.commands]


class EngineTest(unittest.TestCase):
    def test_the_engine_is_the_first_word(self) -> None:
        self.assertEqual(chart_install.engine_of("podman compose"), "podman")
        self.assertEqual(chart_install.engine_of("docker compose"), "docker")


class SaveCommandTest(unittest.TestCase):
    def test_docker_saves_one_platform(self) -> None:
        self.assertEqual(
            chart_install.save_command("docker", "img", "a.tar", "x86_64"),
            ["docker", "save", "--output", "a.tar", "--platform", "linux/amd64", "img"],
        )
        self.assertIn("linux/arm64", chart_install.save_command("docker", "i", "a", "aarch64"))

    def test_podman_has_no_platform_flag(self) -> None:
        self.assertEqual(
            chart_install.save_command("podman", "img", "a.tar", "arm64"),
            ["podman", "save", "--output", "a.tar", "img"],
        )


class ClusterTest(unittest.TestCase):
    def test_k3s_is_pinned_by_tag_and_digest(self) -> None:
        self.assertRegex(
            chart_install.K3S_IMAGE, r"^rancher/k3s:v[\d.]+-k3s\d@sha256:[0-9a-f]{64}$"
        )

    def test_the_cluster_keeps_the_network_policy_controller(self) -> None:
        command = " ".join(chart_install.cluster_command("docker", "c1", 40000))
        self.assertIn("--privileged", command)
        self.assertIn("127.0.0.1:40000:6443", command)
        self.assertNotIn("disable-network-policy", command)
        self.assertNotIn("flannel-backend=none", command)

    def test_the_chart_is_the_one_of_this_repository(self) -> None:
        self.assertTrue((chart_install.CHART / "Chart.yaml").is_file())
        self.assertTrue((chart_install.CHART / "ci" / "hardening-off.yaml").is_file())


class InstallArgumentsTest(unittest.TestCase):
    def test_points_the_chart_at_the_local_image_and_never_pulls(self) -> None:
        joined = " ".join(chart_install.install_arguments())
        self.assertIn("imageRepository=localhost/cv-api", joined)
        self.assertIn("imageTag=local", joined)
        self.assertEqual(joined.count("imagePullPolicy=Never"), 1)

    def test_switches_on_what_production_has(self) -> None:
        joined = " ".join(chart_install.install_arguments())
        for part in (
            "networkPolicyEnabled=true",
            "ingressEnabled=true",
            "podDisruptionBudgetEnabled=true",
            "replicaCount=2",
            "ingressPath=/api",
        ):
            self.assertIn(part, joined)


class RunInstallTest(unittest.TestCase):
    def test_runs_every_step_and_removes_the_cluster(self) -> None:
        run = Recorder()
        self.assertEqual(run.go(), 0)
        self.assertEqual(sum(c.startswith("helm test") for c in run.flat()), 3)
        self.assertEqual(run.commands[-1], EXIT)

    def test_the_kubeconfig_points_at_the_published_port(self) -> None:
        run = Recorder()
        run.go()
        self.assertEqual(run.written["/tmp/x/kubeconfig"], "server: https://127.0.0.1:40000")

    def test_imports_the_image_before_the_install(self) -> None:
        run = Recorder()
        run.go()
        flat = run.flat()
        imports = [i for i, c in enumerate(flat) if " images import " in c]
        install = next(i for i, c in enumerate(flat) if c.startswith("helm install"))
        self.assertEqual(len(imports), 1)
        self.assertLess(imports[0], install)

    def test_installs_with_the_flags_that_make_the_install_count(self) -> None:
        run = Recorder()
        run.go()
        install = next(c for c in run.flat() if c.startswith("helm install"))
        for flag in ("--wait", "--rollback-on-failure"):
            self.assertIn(flag, install)

    def test_waits_for_the_cluster_with_pauses(self) -> None:
        class Late(Recorder):
            def capture(self, command: Sequence[str]) -> tuple[int, str]:
                if "cat" in command and not self.pauses:
                    self.commands.append(list(command))
                    return 1, ""
                return super().capture(command)

        run = Late()
        self.assertEqual(run.go(), 0)
        self.assertEqual(run.pauses[:1], [2])

    def test_a_failed_install_prints_the_diagnosis_and_removes_the_cluster(self) -> None:
        run = Recorder(failing="install")
        self.assertEqual(run.go(), 1)
        flat = run.flat()
        self.assertFalse(any(c.startswith("helm test") for c in flat))
        for needle in (
            "describe pods",
            "get events",
            "component=api",
            "get pods,networkpolicies --all-namespaces",
            "helm history cv",
        ):
            self.assertTrue(any(needle in c for c in flat), needle)
        self.assertEqual(run.commands[-1], EXIT)


class PolicyTest(unittest.TestCase):
    def probes(self, run: Recorder) -> list[str]:
        return [c for c in run.flat() if "policy-probe" in c]

    def test_proves_the_policy_from_another_namespace_after_the_install(self) -> None:
        run = Recorder()
        run.go()
        flat = run.flat()
        install = next(i for i, c in enumerate(flat) if c.startswith("helm install"))
        probes = [i for i, c in enumerate(flat) if "policy-probe" in c]
        self.assertEqual(len(probes), 2)
        self.assertTrue(all(i > install for i in probes))
        self.assertIn("--namespace default", flat[probes[0]])
        self.assertIn("CVD_LISTEN_ADDR=cv-api.cv:8080", flat[probes[0]])
        self.assertIn("CVD_LISTEN_ADDR=cv-api-metrics.cv:9090", flat[probes[1]])
        self.assertTrue(flat[probes[1]].endswith("/cvd healthcheck"))

    def test_a_policy_that_blocks_nothing_fails_the_check(self) -> None:
        class Open(Recorder):
            def capture(self, command: Sequence[str]) -> tuple[int, str]:
                if "policy-probe" in command:
                    self.commands.append(list(command))
                    return 0, ""
                return super().capture(command)

        run = Open()
        self.assertEqual(run.go(), 1)
        self.assertFalse(any(c.startswith("helm test") for c in run.flat()))
        self.assertEqual(run.commands[-1], EXIT)

    def test_a_policy_that_blocks_the_http_port_fails_the_check(self) -> None:
        class Closed(Recorder):
            def __call__(self, command: Sequence[str]) -> int:
                self.commands.append(list(command))
                return 1 if "policy-probe" in command else 0

        run = Closed()
        self.assertEqual(run.go(), 1)
        self.assertEqual(run.commands[-1], EXIT)


class AddressesTest(unittest.TestCase):
    def test_loads_every_address_through_the_service(self) -> None:
        run = Recorder()
        run.go()
        loads = [c for c in run.flat() if "port-forward" in c]
        # After the install and again after the last upgrade.
        self.assertEqual(len(loads), 2 * len(chart_install.ADDRESSES))
        for path, _ in chart_install.ADDRESSES:
            self.assertTrue(any("service/cv-api" in c and c.endswith(path) for c in loads), path)

    def test_both_languages_are_loaded(self) -> None:
        texts = [text for _, text in chart_install.ADDRESSES]
        self.assertIn('"language": "en"', texts)
        self.assertIn('"language": "de"', texts)

    def test_a_page_without_the_text_fails_the_check(self) -> None:
        class Silent(Recorder):
            def capture(self, command: Sequence[str]) -> tuple[int, str]:
                if "port-forward" in command:
                    self.commands.append(list(command))
                    return 0, ""
                return super().capture(command)

        run = Silent()
        self.assertEqual(run.go(), 1)
        self.assertEqual(run.commands[-1], EXIT)


class UpgradeAndTestPodTest(unittest.TestCase):
    def test_upgrades_twice_and_tests_after_each(self) -> None:
        run = Recorder()
        run.go()
        upgrades = [c for c in run.flat() if c.startswith("helm upgrade")]
        self.assertEqual(len(upgrades), 2)
        self.assertIn("logLevel=debug", upgrades[0])
        self.assertIn("ci/hardening-off.yaml", upgrades[1])
        for upgrade in upgrades:
            self.assertIn("--wait", upgrade)

    def test_a_test_that_never_ran_fails_the_check(self) -> None:
        run = Recorder(phase="")
        self.assertEqual(run.go(), 1)
        self.assertEqual(run.commands[-1], EXIT)
        self.assertFalse(any(c.startswith("helm upgrade") for c in run.flat()))

    def test_a_test_pod_that_failed_fails_the_check(self) -> None:
        self.assertEqual(Recorder(phase="Failed").go(), 1)


class MainTest(unittest.TestCase):
    def test_wrong_usage_returns_two(self) -> None:
        self.assertEqual(chart_install.main(["chart_install.py"]), 2)


if __name__ == "__main__":
    unittest.main()
