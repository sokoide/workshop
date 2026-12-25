"""Local, single-process models. No external side effects or actual persistence."""
from dataclasses import dataclass


@dataclass(frozen=True)
class Job:
    tenant: str
    key: str
    document: str


class Queue:
    """Require an already authorized Job; records contain synthetic IDs only."""

    def __init__(self, capacity, receipt_capacity, retention):
        if min(capacity, receipt_capacity, retention) < 1:
            raise ValueError("positive bounds required")
        self.capacity = capacity
        self.receipt_capacity = receipt_capacity
        self.retention = retention
        self.pending = {}
        self.completed = {}

    def prune(self, now):
        self.completed = {
            key: item for key, item in self.completed.items() if now < item[1]
        }

    def submit(self, job, now):
        self.prune(now)
        key = (job.tenant, job.key)
        if key in self.pending:
            return "repeat" if self.pending[key] == job else "conflict"
        if key in self.completed:
            return "repeat" if self.completed[key][0] == job else "conflict"
        if len(self.pending) >= self.capacity:
            return "busy"
        # Reserve a receipt slot when accepting, not only after completion.
        if len(self.pending) + len(self.completed) >= self.receipt_capacity:
            return "busy"
        self.pending[key] = job
        return "accepted"

    def complete(self, tenant, key, now):
        job = self.pending.pop((tenant, key))
        self.completed[(tenant, key)] = (job, now + self.retention)


@dataclass(frozen=True)
class Row:
    tenant: str
    ref: str
    expires_at: int


def visible(row, tenant, now):
    return row.tenant == tenant and now < row.expires_at


def restore(snapshot, now):
    """Preserve absolute expiry; drop already expired rows from the new copy."""
    return tuple(row for row in snapshot if now < row.expires_at)
