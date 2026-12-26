"""Per-process admission control for the async handlers."""

import asyncio
from time import monotonic

from psycopg.errors import QueryCanceled
from psycopg_pool import PoolTimeout


class LoadGuard:
    def __init__(self):
        self.pending = {}
        self.failures = 0
        self.retry_after = 0
        self.probing = False

    async def run(self, fn, args, dispatch):
        key = (fn, args)
        if key in self.pending:
            return await asyncio.shield(self.pending[key])
        if self.probing or monotonic() < self.retry_after:
            raise ConnectionError("Circuit open")
        if len(self.pending) >= 12:
            raise ConnectionError("Queue full")
        probe = bool(self.retry_after)
        self.probing = probe
        task = asyncio.create_task(self._perform(key, dispatch, probe))
        self.pending[key] = task
        task.add_done_callback(self._consume)
        return await asyncio.shield(task)

    @staticmethod
    def _consume(task):
        if not task.cancelled():
            task.exception()

    async def _perform(self, key, dispatch, probe):
        fn, args = key
        try:
            result = await dispatch(fn, *args)
        except (PoolTimeout, QueryCanceled):
            self.failures += 1
            if probe or self.failures >= 5:
                self.retry_after = monotonic() + 30
            raise
        else:
            if probe or not self.retry_after:
                self.failures = 0
                self.retry_after = 0
            return result
        finally:
            if probe:
                self.probing = False
            self.pending.pop(key, None)
