"""Smoke-test a packaged native desktop launcher on a clean CI runner."""

import http.client
import hmac
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import sys
import time


def service_running(expected_version):
    if sys.platform == "darwin":
        config = Path.home() / "Library/Application Support"
    elif sys.platform == "win32":
        config = Path(os.environ["APPDATA"])
    else:
        config = Path(os.environ.get("XDG_CONFIG_HOME") or Path.home() / ".config")
    conn = http.client.HTTPConnection("127.0.0.1", 47653, timeout=1)
    try:
        credentials = json.loads((config / "WakeHinge/session.json").read_text(encoding="utf-8"))
        nonce = secrets.token_hex(16)
        conn.request("GET", "/api/identity/" + nonce)
        reply = conn.getresponse()
        reply.read()
        proof = reply.getheader("X-WakeHinge-Proof", "")
        expected = hmac.digest(credentials["token"].encode(), ("WakeHinge local identity v1:" + nonce).encode(), "sha256")
        if reply.status != 204 or not hmac.compare_digest(expected.hex(), proof):
            return False
        conn.request("GET", "/api/update", headers={"X-WakeHinge-Panel": credentials["panelKey"]})
        reply = conn.getresponse()
        if reply.status != 200:
            return False
        reported = json.loads(reply.read())["current"]
        if reported != expected_version:
            sys.exit(f"Updater reports version {reported!r}, expected {expected_version!r}.")
        return True
    except (OSError, ValueError, KeyError, http.client.HTTPException):
        return False
    finally:
        conn.close()


if __name__ == "__main__":
    with socket.socket() as probe:
        if probe.connect_ex(("127.0.0.1", 47653)) == 0:
            sys.exit("The local service port is already in use. Run this smoke test in a clean session.")
    desktop = subprocess.Popen([sys.argv[1]])
    try:
        deadline = time.monotonic() + 40
        while time.monotonic() < deadline:
            if desktop.poll() is not None:
                sys.exit(f"Desktop exited during startup with code {desktop.returncode}.")
            if service_running(sys.argv[2]):
                print("Native desktop launched its local service and reports the packaged version.")
                break
            time.sleep(0.25)
        else:
            sys.exit("The desktop failed to start the local service.")
    finally:
        if desktop.poll() is None:
            desktop.terminate()
            try:
                desktop.wait(timeout=6)
            except subprocess.TimeoutExpired:
                desktop.kill()
                desktop.wait()
