"""Exercise the package helper without contacting the host's user managers."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


HELPER = Path(__file__).resolve().parents[1] / "packaging/arch/package-restart"
UBUNTU_POSTINST = HELPER.parents[1] / "ubuntu/postinst"


@unittest.skipUnless(sys.platform == "linux" and shutil.which("bash") and shutil.which("timeout"),
                     "requires Linux /proc, Bash and timeout")
class PackageRestartTest(unittest.TestCase):
    def run_helper(self, snapshots, operation="restart", action_status=0):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            state = root / "state.json"
            state.write_text(json.dumps({"snapshots": snapshots, "shows": 0, "actions": [],
                                         "action_status": action_status}))
            executable = root / "fixture"
            executable.write_text(f"#!{sys.executable}\n" + '''
import json
import os
from pathlib import Path
import sys
state = Path(os.environ["PANORA_RESTART_TEST_STATE"])
data = json.loads(state.read_text())
name = Path(sys.argv[0]).name
snapshot = data["snapshots"][min(max(data["shows"] - 1, 0), len(data["snapshots"]) - 1)]
if name == "systemctl":
    if "list-units" in sys.argv:
        print(f"user@{os.getuid()}.service loaded active running")
    elif "show" in sys.argv:
        snapshot = data["snapshots"][min(data["shows"], len(data["snapshots"]) - 1)]
        data["shows"] += 1
        properties = {
            "Id": "panora.service", "LoadState": "loaded", "ActiveState": "active",
            "FragmentPath": "/usr/lib/systemd/user/panora.service", "DropInPaths": "",
            "NeedDaemonReload": "no", "MainPID": os.environ["PANORA_RESTART_TEST_PID"],
            "ExecStart": "{ path=/usr/bin/panora ; argv[]=/usr/bin/panora serve --pause-for-setup --gnome-session ; }",
        } | {k: v for k, v in snapshot.items() if k not in ("owner", "executable")}
        print("\\n".join(f"{k}={v}" for k, v in properties.items()))
    else:
        data["actions"].append(sys.argv[1:])
elif name == "stat":
    print(snapshot.get("owner", os.getuid()))
elif name == "readlink":
    print(snapshot.get("executable", "/usr/bin/panora (deleted)"))
state.write_text(json.dumps(data))
if name == "systemctl" and ("try-restart" in sys.argv or "stop" in sys.argv):
    sys.exit(data["action_status"])
''')
            executable.chmod(0o755)
            for name in ("systemctl", "stat", "readlink", "systemd-notify"):
                (root / name).symlink_to(executable)
            # Advance the helper's monotonic shell clock without a 20-second test.
            startup = root / "bash-env"
            startup.write_text("sleep() { SECONDS=$((SECONDS + 1)); }\n")
            env = os.environ | {"PATH": f"{root}:{os.environ['PATH']}", "BASH_ENV": str(startup),
                                "PANORA_RESTART_TEST_STATE": str(state),
                                "PANORA_RESTART_TEST_PID": str(os.getpid())}
            # Unprivileged tests cannot inspect PID 1 on a hardened host. Use
            # this process's root for the offline-root guard; all PID eligibility
            # checks below still inspect the real test process's /proc entry.
            helper = root / "package-restart"
            helper.write_text(HELPER.read_text().replace("/proc/1/root", f"/proc/{os.getpid()}/root"))
            result = subprocess.run(["bash", str(helper), "--gnome-session", operation],
                                    env=env, capture_output=True, text=True, timeout=10)
            return result, json.loads(state.read_text())

    def test_refreshes_old_process_after_activation(self):
        result, state = self.run_helper([{"ActiveState": "activating"}, {}])
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(state["shows"], 2)
        self.assertEqual(len(state["actions"]), 1)
        self.assertEqual(state["actions"][0][-3:], ["--job-mode=fail", "try-restart", "panora.service"])

    def test_rechecks_stock_unit_process_and_executable_after_activation(self):
        for changed in ({"ActiveState": "inactive", "MainPID": "0"},
                        {"ActiveState": "deactivating"}, {"executable": "/usr/bin/panora"},
                        {"owner": str(os.getuid() + 1)}, {"MainPID": "0"},
                        {"DropInPaths": "/custom.conf"}, {"FragmentPath": "/custom.service"},
                        {"Id": "custom.service"}, {"NeedDaemonReload": "yes"},
                        {"ExecStart": "custom command"}):
            with self.subTest(changed=changed):
                result, state = self.run_helper([{"ActiveState": "activating"}, changed])
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(state["shows"], 2)
                self.assertEqual(state["actions"], [])

    def test_leaves_stopped_custom_and_updated_services_alone(self):
        for snapshot in ({"ActiveState": "inactive", "MainPID": "0"},
                         {"DropInPaths": "/custom.conf"}, {"executable": "/usr/bin/panora"}):
            with self.subTest(snapshot=snapshot):
                result, state = self.run_helper([snapshot])
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(state["shows"], 1)
                self.assertEqual(state["actions"], [])

    def test_bounds_activation_wait(self):
        result, state = self.run_helper([{"ActiveState": "activating"}])
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertLessEqual(state["shows"], 21)
        self.assertEqual(state["actions"], [])

    def test_restart_job_conflict_reports_failure_without_forcing_a_job(self):
        result, state = self.run_helper([{}], action_status=1)
        self.assertEqual(result.returncode, 1)
        self.assertIn("could not restart", result.stderr)
        self.assertEqual(len(state["actions"]), 1)
        self.assertIn("--job-mode=fail", state["actions"][0])

    def test_removal_still_stops_activating_stock_service(self):
        result, state = self.run_helper([{"ActiveState": "activating"}], operation="stop")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(state["shows"], 1)
        self.assertEqual(state["actions"][0][-2:], ["stop", "panora.service"])


@unittest.skipUnless(sys.platform == "linux", "requires Linux /proc and stat")
class UbuntuPackageSetupTest(unittest.TestCase):
    def configure(self, reload_status=0, invalid_marker=False):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            marker = root / "marker"
            if invalid_marker:
                marker.symlink_to(root / "missing")
            reload_service = root / "deb-systemd-invoke"
            reload_service.write_text(
                f"#!/bin/sh\nprintf '%s\\n' \"$*\"\nexit {reload_status}\n"
            )
            restart = root / "package-restart"
            restart.write_text(
                "#!/bin/sh\nprintf '%s\\n' \"$*\"\n"
                "echo 'Panora could not restart after a conflicting job.' >&2\nexit 1\n"
            )
            for executable in (reload_service, restart):
                executable.chmod(0o755)
            # Redirect package state and commands to fixtures. No host managers
            # or administrator restart policy should be used by this check.
            postinst = (UBUNTU_POSTINST.read_text()
                         .replace("${DPKG_ROOT:-}/var/lib/panora-package-lifetime", '"$PANORA_TEST_ROOT/marker"')
                         .replace("'0:644:1'", f"'{os.getuid()}:644:1'")
                         .replace("/proc/1/root", "/proc/self/root")
                         .replace("/run/systemd/system", '"$PANORA_TEST_ROOT"')
                         .replace("/usr/sbin/policy-rc.d", '"$PANORA_TEST_ROOT/policy-rc.d"')
                         .replace("/usr/lib/panora/package-restart", '"$PANORA_TEST_ROOT/package-restart"'))
            env = os.environ | {"DPKG_ROOT": "", "PANORA_TEST_ROOT": str(root),
                                "PATH": f"{root}:{os.environ['PATH']}"}
            return subprocess.run(["sh", "-c", postinst, "postinst", "configure", "0.17.0-1"],
                                  env=env, capture_output=True, text=True, timeout=10)

    def test_restart_conflict_warns_without_failing_package_setup(self):
        result = self.configure()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout.splitlines(), ["--user daemon-reload", "--gnome-session"])
        self.assertIn("Panora could not restart", result.stderr)

    def test_manager_reload_failure_still_fails_package_setup(self):
        result = self.configure(reload_status=1)
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(result.stdout.splitlines(), ["--user daemon-reload"])

    def test_invalid_marker_still_fails_package_setup(self):
        result = self.configure(invalid_marker=True)
        self.assertEqual(result.returncode, 1)
        self.assertEqual(result.stdout, "")
        self.assertIn("could not verify the package lifetime file", result.stderr)


if __name__ == "__main__":
    unittest.main()
