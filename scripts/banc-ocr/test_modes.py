"""Essais sans OCR du contrôle des processus du banc."""
import subprocess
import sys
import threading
import unittest
from unittest.mock import patch

import modes


SILENCE = (["powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "Start-Sleep 30"]
           if sys.platform == "win32" else [sys.executable, "-c", "import time; time.sleep(30)"])


class TestBanc(unittest.TestCase):
    def test_silence(self):
        child = subprocess.Popen(SILENCE,
                                 stdin=subprocess.PIPE, stdout=subprocess.PIPE)
        # Garde extérieure indépendante du délai que le banc doit appliquer.
        guard = threading.Timer(3, child.kill)
        guard.start()
        try:
            with patch.object(modes.sp, "Popen", return_value=child), \
                    patch.object(modes, "REPLY_TIMEOUT", .2, create=True):
                with self.assertRaises(TimeoutError):
                    modes.check_modes(".", "test", None, None)
            self.assertIsNotNone(child.returncode)
        finally:
            guard.cancel()
            child.kill()
            child.wait()

    def test_arret_bloque(self):
        child = subprocess.Popen(SILENCE,
                                 stdout=subprocess.PIPE)
        try:
            with self.assertRaises(subprocess.TimeoutExpired):
                modes.finish(child, .1)
            self.assertIsNotNone(child.returncode)
        finally:
            child.kill()
            child.wait()
            child.stdout.close()
