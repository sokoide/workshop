"""Two independent labs: a policy decision model and a child-only file-size limit."""
from dataclasses import dataclass
from pathlib import Path
import errno
import subprocess
import sys
import tempfile
import unittest


@dataclass(frozen=True)
class Direction:
    """One selected pod, one direction; tuples are (other pod, protocol, dest port)."""
    pod: str
    side: str
    allow: frozenset = frozenset()


def permits(policies, pod, side, flow):
    matches = [p for p in policies if (p.pod, p.side) == (pod, side)]
    return not matches or any(flow in p.allow for p in matches)


def net_decision(policies, src, dst, protocol="TCP", port=443):
    out = permits(policies, src, "out", (dst, protocol, port))
    incoming = permits(policies, dst, "in", (src, protocol, port))
    return out, incoming


class NetworkContract(unittest.TestCase):
    out = Direction("preview", "out", frozenset({("docs", "TCP", 443)}))
    incoming = Direction("docs", "in", frozenset({("preview", "TCP", 443)}))
    closed = Direction("docs", "in")

    def test_required_connection(self):
        self.assertEqual(net_decision([self.out, self.incoming], "preview", "docs"),
                         (True, True))

    def test_empty_ingress_is_not_unselected_ingress(self):
        self.assertEqual(net_decision([self.out, self.closed], "preview", "docs"),
                         (True, False))
        self.assertEqual(net_decision([self.out], "preview", "docs"), (True, True))

    def test_egress_is_independent(self):
        no_egress = Direction("preview", "out")
        self.assertEqual(net_decision([no_egress, self.incoming], "preview", "docs"),
                         (False, True))

    def test_policy_union_is_independent_of_order(self):
        for rules in ([self.closed, self.incoming], [self.incoming, self.closed]):
            self.assertEqual(net_decision(rules + [self.out], "preview", "docs"),
                             (True, True))

    def test_service_port_and_protocol_are_independent(self):
        for protocol, port in (("TCP", 444), ("UDP", 443)):
            with self.subTest(protocol=protocol, port=port):
                self.assertEqual(net_decision([self.out, self.incoming], "preview",
                                              "docs", protocol, port), (False, False))


class OutputContract(unittest.TestCase):
    @unittest.skipUnless(sys.platform in ("darwin", "linux"), "requires POSIX file-size limit")
    def test_os_stops_file_growth_but_parent_is_unchanged(self):
        import resource
        original = resource.getrlimit(resource.RLIMIT_FSIZE)
        with tempfile.TemporaryDirectory() as tmp:
            target = Path(tmp) / "preview.bin"
            run = subprocess.run(
                [sys.executable, "-I", "-B", str(Path(__file__).resolve()),
                 "--child", str(target)],
                capture_output=True, text=True, timeout=10,
            )
            self.assertEqual(run.returncode, 0, run.stderr)
            self.assertEqual(run.stdout.strip(), "1024 allowed; next byte rejected")
            self.assertEqual(target.read_bytes(), b"x" * 1024)
        self.assertEqual(resource.getrlimit(resource.RLIMIT_FSIZE), original)


def limited_writer(target):
    import resource
    import signal
    # Limit only this disposable process. Preserve the file on a refused write.
    resource.setrlimit(resource.RLIMIT_FSIZE, (1024, 1024))
    signal.signal(signal.SIGXFSZ, signal.SIG_IGN)
    with open(target, "xb", buffering=0) as f:
        if f.write(b"x" * 1024) != 1024:
            raise RuntimeError("unexpected short write before limit")
        try:
            f.write(b"!")
        except OSError as exc:
            if exc.errno != errno.EFBIG:
                raise
        else:
            raise AssertionError("growth beyond limit succeeded")
    print("1024 allowed; next byte rejected")


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--child":
        limited_writer(sys.argv[2])
    else:
        unittest.main()
