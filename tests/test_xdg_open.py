"""Exercise the opener with a controlling terminal and with no terminal."""

import errno
import os
import pty
import signal
import subprocess
import unittest
from pathlib import Path

OPENER = str(Path(__file__).resolve().parents[1] / "scripts/xdg-open.sh")
LOGIN = "https://login.example/a?redirect_uri=http%3A%2F%2Flocalhost%3A9501%2Fcb&state=a%2Fb"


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

        detached = subprocess.run(["sh", OPENER, LOGIN], start_new_session=True,
                                  env={"PATH": os.defpath}, capture_output=True, text=True, timeout=5)
        self.assertEqual(detached.returncode, 3)
        self.assertIn(LOGIN, detached.stderr.splitlines())
        self.assertEqual(detached.stdout, "")


if __name__ == "__main__":
    unittest.main()
