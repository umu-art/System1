"""Per-process admission control for the async handlers."""

import asyncio
from collections import OrderedDict
from time import monotonic

from psycopg.errors import QueryCanceled
from psycopg_pool import PoolTimeout


class LoadGuard:
    def __init__(self, capacity=12):
        self.capacity = capacity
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
        if len(self.pending) >= self.capacity:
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


class ReadGuards:
    """One running DB operation per identity, with separate login and report breakers."""

    def __init__(self):
        self.owners = OrderedDict()
        self.slots = asyncio.Semaphore(12)

    def _owner(self, identity):
        if identity not in self.owners:
            if len(self.owners) >= 4096:
                idle = next(
                    (
                        k
                        for k, (_, login, read) in self.owners.items()
                        if not login.pending and not read.pending
                    ),
                    None,
                )
                if idle is None:
                    raise ConnectionError("Queue full")
                del self.owners[idle]
            self.owners[identity] = (asyncio.Lock(), LoadGuard(), LoadGuard())
        self.owners.move_to_end(identity)
        return self.owners[identity]

    async def run(self, identity, login, fn, args, dispatch):
        lock, authentication, reports = self._owner(identity)
        guard = authentication if login else reports

        async def limited(operation, *params):
            try:
                await asyncio.wait_for(lock.acquire(), timeout=3)
            except TimeoutError:
                raise ConnectionError("Owner queue timeout") from None
            try:
                if monotonic() < guard.retry_after:
                    raise ConnectionError("Circuit open")
                if self.slots.locked():
                    raise ConnectionError("Queue full")
                async with self.slots:
                    return await dispatch(operation, *params)
            finally:
                lock.release()

        return await guard.run(fn, args, limited)
