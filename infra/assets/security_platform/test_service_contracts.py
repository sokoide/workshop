import unittest

from service_contracts import Job, Queue, Row, restore, visible


class QueueContract(unittest.TestCase):
    a = Job("blue", "r1", "doc1")
    b = Job("blue", "r2", "doc2")

    def test_repeat_and_conflict_do_not_consume_capacity(self):
        q = Queue(1, 4, 10)
        self.assertEqual(q.submit(self.a, 0), "accepted")
        self.assertEqual(q.submit(self.a, 1), "repeat")
        self.assertEqual(q.submit(Job("blue", "r1", "doc2"), 1), "conflict")
        self.assertEqual(q.submit(self.b, 1), "busy")
        self.assertEqual(q.pending, {("blue", "r1"): self.a})

    def test_same_key_is_tenant_scoped(self):
        q = Queue(2, 4, 10)
        other = Job("green", "r1", "doc2")
        self.assertEqual(q.submit(self.a, 0), "accepted")
        self.assertEqual(q.submit(other, 0), "accepted")
        self.assertEqual(set(q.pending), {("blue", "r1"), ("green", "r1")})

    def test_pending_record_survives_retention_interval(self):
        q = Queue(1, 2, 10)
        self.assertEqual(q.submit(self.a, 0), "accepted")
        self.assertEqual(q.submit(self.a, 100), "repeat")
        self.assertEqual(len(q.pending), 1)

    def test_completed_record_expires_at_boundary(self):
        q = Queue(1, 1, 10)
        self.assertEqual(q.submit(self.a, 0), "accepted")
        q.complete("blue", "r1", 1)
        self.assertEqual(q.submit(self.a, 10), "repeat")
        self.assertEqual(q.submit(self.b, 10), "busy")
        self.assertEqual(q.pending, {})
        self.assertEqual(q.submit(self.b, 11), "accepted")
        self.assertEqual(q.completed, {})

    def test_slots_are_reserved_for_unfinished_jobs(self):
        q = Queue(3, 1, 10)
        self.assertEqual(q.submit(self.a, 0), "accepted")
        self.assertEqual(q.submit(self.b, 0), "busy")
        self.assertEqual(q.pending, {("blue", "r1"): self.a})


class RestoreContract(unittest.TestCase):
    def test_expiry_does_not_depend_on_physical_removal(self):
        row = Row("blue", "doc1", 10)
        snapshot = (row,)
        self.assertTrue(visible(row, "blue", 9))
        self.assertFalse(visible(row, "blue", 10))
        self.assertFalse(visible(row, "green", 9))
        self.assertEqual(snapshot, (row,))

    def test_restore_does_not_resurrect_expired_rows_or_reset_ttl(self):
        gone = Row("blue", "doc1", 10)
        live = Row("blue", "doc2", 20)
        snapshot = (gone, live)
        copy = restore(snapshot, 10)
        self.assertEqual(copy, (live,))
        self.assertFalse(visible(copy[0], "blue", 20))
        self.assertEqual(snapshot, (gone, live))


if __name__ == "__main__":
    unittest.main()
