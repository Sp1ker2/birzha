"""Robots that visitors run on their own accounts."""

import asyncio
import json
import logging
import os
from dataclasses import asdict, dataclass
from pathlib import Path

import httpx
import numpy as np

from .exchange import Refused, Trader
from .lab import target
from .traders import order

log = logging.getLogger("robots")
LIMIT = 200


@dataclass
class Job:
    key: str
    market: str
    strategy: str
    params: dict[str, float]
    step: int
    money: int  # kopecks it may keep in shares
    shares: int = 0  # bought by it, not by the person
    candle: int = 0  # the last one it has looked at


def decide(job: Job, candles: list[dict]) -> dict | None:
    """The last candle is not finished yet, so it is left out."""
    done = candles[:-1]
    if not done or done[-1]["t"] == job.candle:
        return None
    job.candle = done[-1]["t"]
    wish = target(job.strategy, job.params, np.array([c["c"] for c in done]))[-1]
    if wish > 0 and job.shares == 0:
        qty = job.money // (candles[-1]["c"] * 106 // 100)  # a reserve for the slip and the fee
        return order(job.market, "buy", "market", qty) if qty else None
    if wish == 0 and job.shares > 0:
        return order(job.market, "sell", "market", job.shares)
    return None


class Agency:
    """Runs jobs and keeps them in a file, so that a restart does not fire anybody."""

    def __init__(self, http: httpx.AsyncClient, path: Path):
        self.http, self.path = http, path
        self.jobs: dict[str, Job] = {}
        self.tasks: set[asyncio.Task] = set()

    def load(self) -> None:
        if self.path.exists():
            for row in json.loads(self.path.read_text()):
                self._start(Job(**row))

    def save(self) -> None:
        temp = self.path.with_suffix(".tmp")
        with open(os.open(temp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as file:
            json.dump([asdict(job) for job in self.jobs.values()], file)
        temp.replace(self.path)

    def hire(self, job: Job) -> bool:
        if len(self.jobs) >= LIMIT or job.key in self.jobs:
            return False
        self._start(job)
        self.save()
        return True

    def _start(self, job: Job) -> None:
        self.jobs[job.key] = job
        task = asyncio.create_task(self._run(job))
        self.tasks.add(task)
        task.add_done_callback(self.tasks.discard)

    async def _run(self, job: Job) -> None:
        trader = Trader(self.http, job.key)
        while True:
            try:
                await self.work(job, trader)
            except Refused:  # the person took the key back
                del self.jobs[job.key]
                self.save()
                return
            except httpx.HTTPError as error:
                log.warning("job: %r", error)
            await asyncio.sleep(2)

    async def work(self, job: Job, trader: Trader) -> None:
        account = await trader.account()
        holding = account["shares"].get(job.market, {"free": 0})
        job.shares = min(job.shares, holding["free"])  # the person could sell some
        query = {"market": job.market, "step": job.step, "n": 700}
        response = await self.http.get("/api/candles", params=query)
        response.raise_for_status()
        seen = job.candle
        deal = decide(job, response.json())
        if deal:
            [result] = await trader.orders([deal])
            if result.get("refusal"):
                job.candle = seen  # try again: the market may be halted
            filled = result.get("filled", 0)
            job.shares += filled if deal["side"] == "buy" else -filled
        if job.candle != seen:
            self.save()
