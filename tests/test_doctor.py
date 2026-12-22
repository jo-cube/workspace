"""Exercise the platform section of the doctor with the answers of other kernels."""

import re
import subprocess
import tempfile
import unittest
from pathlib import Path

DOCTOR = (Path(__file__).resolve().parents[1] / "scripts/doctor.sh").read_text()
DENIED = "Operation not permitted"
WITH_PTRACE, WITHOUT_PTRACE = "00000000a80c25fb", "00000000a80425fb"


def platform_limits(start="0", attach="0", landlock="7", scope=None, capabilities=None, machine="x86_64"):
    """Run the section with fixed answers. None leaves out a file."""
    parts = [re.search(rf"^{name}\(\) {{.*?}}$", DOCTOR, re.M | re.S if name != "info" else re.M)[0]
             for name in ("info", "verdict", "platform_limits")]
    with tempfile.TemporaryDirectory() as proc:
        for path, text in (("sys/kernel/yama/ptrace_scope", scope),
                           ("self/status", capabilities and f"CapEff:\t0\nCapBnd:\t{capabilities}\n")):
            if text is not None:
                file = Path(proc, path)
                file.parent.mkdir(parents=True)
                file.write_text(text)
        script = "\n".join(["set -euo pipefail", *parts, """
            uname() { echo "$MACHINE"; }
            kernel() {
              case "$*" in
                '444 0 0 1') echo "$LANDLOCK" ;;
                '101 0 0 0 0' | '117 0 0 0 0') echo "$START" ;;
                "101 16902 $$ 0 0" | "117 16902 $$ 0 0") echo "$ATTACH" ;;
                *) echo "unexpected call: $*" ;;
              esac
            }
            platform_limits"""]).replace("/proc/", proc + "/")
        return subprocess.run(["bash", "-c", script], check=True, capture_output=True, text=True, timeout=5,
                              env={"PATH": "/usr/bin:/bin", "MACHINE": machine, "START": start, "ATTACH": attach,
                                   "LANDLOCK": landlock}).stdout


class PlatformLimitsTests(unittest.TestCase):
    def test_debuggers_that_work_need_no_explanation(self):
        for machine in ("x86_64", "aarch64"):
            out = platform_limits(scope="1\n", capabilities=WITHOUT_PTRACE, machine=machine)
            self.assertIn("start a program: works\n", out)
            self.assertIn("attach to a program you already run: works\n", out)
            self.assertNotIn("only read", out)
            self.assertNotIn("what to do", out)

    def test_refused_debuggers_come_with_the_settings_that_were_read(self):
        for scope, start in (("0", DENIED), ("1", "0"), ("2", DENIED), ("3", DENIED)):
            for capabilities, sudo in ((WITH_PTRACE, "open to sudo"), (WITHOUT_PTRACE, "missing, even for sudo"),
                                       (None, "unknown")):
                with self.subTest(scope=scope, sudo=sudo):
                    out = platform_limits(start, DENIED, scope=scope + "\n", capabilities=capabilities)
                    self.assertIn(f"start a program: {'works' if start == '0' else DENIED}\n", out)
                    self.assertIn(f"already run: {DENIED}\n", out)
                    self.assertIn(f"only read: ptrace_scope {scope}, capability SYS_PTRACE {sudo}\n", out)
                    self.assertIn("docs/tools.md#if-a-debugger-is-refused", out)

    def test_unknown_is_not_reported_as_working(self):
        for unknown in (platform_limits("", "", ""), platform_limits(machine="riscv64")):
            self.assertIn("start a program: unknown", unknown)
            self.assertIn("already run: unknown", unknown)
            self.assertIn("ptrace_scope unknown, capability SYS_PTRACE unknown", unknown)
        self.assertIn("Landlock: unknown", platform_limits(landlock=""))

    def test_landlock_versions(self):
        for answer, line, link in (("Function not implemented", "Landlock: Function not implemented. MCP", False),
                                   ("1", "Landlock version 1: some programs of an agent", True),
                                   ("2", "Landlock version 2: some programs of an agent", True),
                                   ("3", "Landlock version 3: the limits", False),
                                   ("12", "Landlock version 12: the limits", False)):
            with self.subTest(answer=answer):
                out = platform_limits(landlock=answer)
                self.assertIn(line, out)
                self.assertEqual("docs/mcp.md#older-kernels" in out, link)


if __name__ == "__main__":
    unittest.main()
