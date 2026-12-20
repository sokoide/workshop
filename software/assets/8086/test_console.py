"""Drive the actual boot sector via the emulated COM1 port."""

import os
import select
import subprocess
import sys
import time
from pathlib import Path


def receive(process, pending, marker):
    deadline = time.monotonic() + 12
    while marker not in pending:
        timeout = deadline - time.monotonic()
        if timeout <= 0 or not select.select([process.stdout], [], [], timeout)[0]:
            raise AssertionError(f"waiting for {marker!r}; received {pending!r}")
        data = os.read(process.stdout.fileno(), 4096)
        if not data:
            raise AssertionError(f"QEMU closed its output: {pending!r}")
        pending += data
    at = pending.index(marker) + len(marker)
    return pending[:at], pending[at:]


def test(qemu, image):
    image = Path(image)
    boot = image.with_suffix(".bin").read_bytes()
    assert len(boot) == 512 and boot[-2:] == b"\x55\xaa"
    assert image.stat().st_size == 1440 * 1024
    with image.open("rb") as disk:
        assert disk.read(512) == boot
    command = [
        qemu, "-accel", "tcg", "-machine", "pc", "-m", "16M",
        "-display", "none", "-serial", "stdio", "-monitor", "none",
        "-nic", "none", "-boot", "a", "-drive",
        f"file={image},if=floppy,format=raw,readonly=on",
    ]
    with subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          stderr=subprocess.STDOUT) as process:
        def send(data):
            process.stdin.write(data)
            process.stdin.flush()

        try:
            _, pending = receive(process, b"", b"CI timing console (10 s budget)\r\n")
            pairs = [(3, 4), (6, 4), (7, 4), (9, 9), (0, 0)]
            for i, (a, b) in enumerate(pairs):
                _, pending = receive(process, pending, b"Build seconds [0-9]: ")
                send((b"!\r" if i == 0 else b"") + str(a).encode())
                echoed, pending = receive(process, pending, b"Test seconds [0-9]: ")
                assert echoed == f"{a}\r\nTest seconds [0-9]: ".encode(), echoed
                send(str(b).encode())
                total = a + b
                verdict = "within" if total <= 10 else "over"
                echoed, pending = receive(process, pending, b" budget\r\n")
                assert echoed == f"{b}\r\nTotal: {total} s - {verdict} budget\r\n".encode(), echoed
        finally:
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait()
    print("PASS: boot signature, input filtering, and 0/7/10/11/18 s via QEMU COM1")


if __name__ == "__main__":
    test(*sys.argv[1:])
