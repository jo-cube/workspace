"""Exercise the opener with a controlling terminal and with no terminal."""

import errno
import os
import pty
import signal
import subprocess
import tempfile
import unittest
from pathlib import Path

OPENER = str(Path(__file__).resolve().parents[1] / "scripts/xdg-open.sh")
LOGIN = "https://login.example/a?redirect_uri=http%3A%2F%2Flocalhost%3A9501%2Fcb&state=a%2Fb"


def detached(*args, browser=""):
    return subprocess.run(["sh", OPENER, *args], start_new_session=True, capture_output=True,
                          env={"PATH": os.defpath, "BROWSER": browser}, text=True, timeout=5)


def in_terminal(hidden, browser=""):
    pid, master = pty.fork()
    if not pid:
        signal.alarm(5)
        if hidden:
            with open(os.devnull, "w") as sink:
                os.dup2(sink.fileno(), 1)
                os.dup2(sink.fileno(), 2)
        os.execve("/bin/sh", ["sh", OPENER, LOGIN], {"PATH": os.defpath, "BROWSER": browser})

    output = bytearray()
    with os.fdopen(master, "rb", buffering=0) as terminal:
        try:
            while chunk := terminal.read(4096):
                output.extend(chunk)
        except OSError as error:
            if error.errno != errno.EIO:  # Linux reports EIO at the end of a pty.
                raise
    return os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]), output.decode()


class OpenerTests(unittest.TestCase):
    def test_address_visible_once_even_if_caller_discards_output(self):
        for hidden in (True, False):
            with self.subTest(hidden=hidden):
                status, visible = in_terminal(hidden)
                self.assertEqual((status, visible.splitlines().count(LOGIN)), (0, 1), repr(visible))

        result = detached(LOGIN)
        self.assertEqual(result.returncode, 3)
        self.assertIn(LOGIN, result.stderr.splitlines())
        self.assertEqual(result.stdout, "")

    def test_browser_gets_one_literal_web_address_or_falls_back(self):
        with tempfile.TemporaryDirectory() as directory:
            browser = Path(directory) / "test browser"
            calls = Path(directory) / "calls"
            browser.write_text('#!/bin/sh\nprintf "%s\\n" "$#" "$@" >> "${0%/*}/calls"\n')
            browser.chmod(0o755)
            url = "https://login.example/?q=$(echo)&a='*';true"
            result = detached(url, browser=browser)
            self.assertEqual((result.returncode, result.stderr.splitlines().count(url)), (0, 1))
            status, visible = in_terminal(True, browser)
            self.assertEqual((status, visible.splitlines().count(LOGIN)), (0, 1))
            self.assertIn("/code/proxy/9501", visible)
            for args in ([], [""], ["-x"], ["a b"], [url, url], [url + "\033[31m"], ["café"]):
                self.assertEqual(detached(*args, browser=browser).returncode, 1, args)
            self.assertEqual(detached("file:///tmp/item", browser=browser).returncode, 3)
            self.assertEqual(calls.read_text().splitlines(), ["1", url, "1", LOGIN])

            browser.write_text("#!/bin/sh\nexit 1\n")
            for failed in (browser, OPENER, "eval", f"{browser} --flag"):
                with self.subTest(browser=failed):
                    result = detached(url, browser=failed)
                    self.assertEqual((result.returncode, result.stderr.splitlines().count(url)), (3, 1))
                    status, visible = in_terminal(True, failed)
                    self.assertEqual((status, visible.splitlines().count(LOGIN)), (0, 1))

    def test_address_does_not_wait_for_the_browser(self):
        with tempfile.TemporaryDirectory() as directory:
            browser = Path(directory) / "browser"
            browser.write_text("#!/bin/sh\nexec sleep 60\n")
            browser.chmod(0o755)
            opener = subprocess.Popen(["sh", OPENER, LOGIN], start_new_session=True, stderr=subprocess.PIPE,
                                      env={"PATH": os.defpath, "BROWSER": str(browser)}, text=True)
            try:
                with self.assertRaises(subprocess.TimeoutExpired):
                    opener.communicate(timeout=2)
            finally:
                os.killpg(opener.pid, signal.SIGKILL)
            self.assertEqual(opener.communicate()[1].splitlines().count(LOGIN), 1)

    def test_browser_opens_even_if_nobody_reads_standard_error(self):
        with tempfile.TemporaryDirectory() as directory:
            browser = Path(directory) / "browser"
            browser.write_text('#!/bin/sh\n: > "${0%/*}/opened"\n')
            browser.chmod(0o755)
            reader, writer = os.pipe()
            os.close(reader)
            with os.fdopen(writer, "wb") as closed:
                subprocess.run(["sh", OPENER, LOGIN], start_new_session=True, stderr=closed,
                               env={"PATH": os.defpath, "BROWSER": str(browser)}, timeout=5)
            self.assertTrue((browser.parent / "opened").exists())

    def test_hint_only_for_a_loopback_redirect_with_a_valid_port(self):
        base = "http://login.example/?a=b&redirect_uri="
        for url, port in ((LOGIN, 9501), (base + "http://127.0.0.1:3001/cb?x=a%2Fb", 3001),
                          (base + "https%3a%2f%2flocalhost%3a65535&state=x", 65535)):
            with self.subTest(url=url):
                result = detached(url)
                self.assertIn(url, result.stderr.splitlines())
                self.assertIn(f"/code/proxy/{port}", result.stderr)
        for url in (base + "http://localhost.example:42", base + "http://localhost:42@elsewhere",
                    base + "http://localhost:0", base + "http://localhost:65536",
                    base + "http://127.0.0.1:80bad", LOGIN.replace("?", "#?"),
                    base + "https://example.org&redirect_uri=http://localhost:3001/",
                    LOGIN.replace("redirect_uri", "other_redirect_uri")):
            self.assertNotIn("/code/proxy/", detached(url).stderr, url)


if __name__ == "__main__":
    unittest.main()
