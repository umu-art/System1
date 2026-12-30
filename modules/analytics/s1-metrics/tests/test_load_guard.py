import asyncio

import pytest
from load_guard import LoadGuard, ReadGuards
from psycopg_pool import PoolTimeout

pytestmark = pytest.mark.unit


def test_singleflight():
    async def scenario():
        guard = LoadGuard()
        calls = []

        async def dispatch(fn, owner):
            calls.append(owner)
            await asyncio.sleep(0)
            return owner

        results = await asyncio.gather(
            *(guard.run(str, (n,), dispatch) for n in (1, 1, 2))
        )
        assert calls == [1, 2] and results == [1, 1, 2]
        assert not guard.pending

    asyncio.run(scenario())


def test_circuit(monkeypatch):
    async def scenario():
        guard = LoadGuard()

        async def fail(*args):
            raise PoolTimeout

        async def ok(*args):
            return 42

        for _ in range(5):
            with pytest.raises(PoolTimeout):
                await guard.run(str, (), fail)
        with pytest.raises(ConnectionError):
            await guard.run(str, (), ok)
        monkeypatch.setattr("load_guard.monotonic", lambda: guard.retry_after + 1)
        assert await guard.run(str, (), ok) == 42
        assert not guard.retry_after

    asyncio.run(scenario())


def test_owner_timeout_does_not_consume_other_owners_capacity():
    async def scenario():
        guards = ReadGuards()
        release = asyncio.Event()
        started = asyncio.Event()
        calls = []

        async def slow(fn, n):
            calls.append(n)
            started.set()
            await release.wait()
            raise PoolTimeout

        async def ok(*args):
            return 42

        tasks = [
            asyncio.create_task(guards.run("alice", False, str, (n,), slow))
            for n in range(9)
        ]
        await started.wait()
        assert await asyncio.wait_for(guards.run("bob", False, str, (), ok), 1) == 42
        assert len(calls) == 1
        release.set()
        results = await asyncio.gather(*tasks, return_exceptions=True)
        assert len(calls) == 5
        assert sum(isinstance(e, PoolTimeout) for e in results) == 5
        assert sum(isinstance(e, ConnectionError) for e in results) == 4
        assert await guards.run("alice", True, str, (), ok) == 42
        with pytest.raises(ConnectionError):
            await guards.run("alice", False, str, (), ok)
        assert await guards.run("bob", False, str, (), ok) == 42

    asyncio.run(scenario())
