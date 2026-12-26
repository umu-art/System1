import asyncio

import pytest
from psycopg_pool import PoolTimeout

from load_guard import LoadGuard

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
