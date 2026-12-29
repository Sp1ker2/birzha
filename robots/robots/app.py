import asyncio
import hashlib
import logging
import os
import random
import time
from collections import defaultdict, deque
from contextlib import asynccontextmanager
from pathlib import Path
from typing import Literal

import httpx
import numpy as np
from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from .exchange import Listing, Quotes, Refused, Trader
from .hired import Agency, Job
from .lab import BadParameters, backtest, target
from .traders import Maker, Robot, Seen, team, unit
from .world import Company, World, history

logging.basicConfig(level=logging.INFO, format="%(levelname)s %(name)s: %(message)s")
logging.getLogger("httpx").setLevel(logging.WARNING)
log = logging.getLogger("robots")

URL = os.environ.get("EXCHANGE_URL", "http://exchange:8000")
KEY = os.environ.get("INTERNAL_KEY", "")
DATA = Path(os.environ.get("DATA_DIR", "/data"))
CASH = 5_000_000_00


class Floor:
    """All that lives while the service runs."""

    def __init__(self) -> None:
        self.http = httpx.AsyncClient(base_url=URL, timeout=10, limits=httpx.Limits(max_connections=60))
        self.quotes = Quotes(URL)
        self.prices: dict[str, deque[int]] = defaultdict(lambda: deque(maxlen=60))
        self.world = World({})
        self.agency = Agency(self.http, DATA / "jobs.json")
        self.listings: dict[str, Listing] = {}
        self.pressed = 0.0

    async def inside(self, path: str, body: dict) -> dict:
        response = await self.http.post(path, json=body, headers={"X-Internal-Key": KEY}, timeout=30)
        response.raise_for_status()
        return response.json()

    async def open(self) -> None:
        while True:
            try:
                response = await self.http.get("/api/markets")
                response.raise_for_status()
                break
            except httpx.HTTPError:
                await asyncio.sleep(1)
        data = response.json()
        fields = ("symbol", "name", "start", "tick")
        self.listings = {m["symbol"]: Listing(**{k: m[k] for k in fields}) for m in data["markets"]}
        last = {q["symbol"]: q["last"] for q in data["quotes"]}
        for i, (symbol, listing) in enumerate(self.listings.items()):
            self.world.companies[symbol] = Company(symbol, listing.start, last[symbol])
            candles = history(
                listing.start, listing.tick, int(time.time() * 1000), 6, seed=i + 1, usual=unit(listing) * 12
            )
            await self.inside(
                "/internal/history", {"market": symbol, "candles": candles}
            )  # refused if traded

    async def live(self) -> None:
        """The clock of the world: values, prices and accidental news."""
        rng = self.world.rng
        while True:
            await asyncio.sleep(1)
            self.world.step(1)
            for symbol, quote in self.quotes.now.items():
                self.prices[symbol].append(quote["last"])
            if rng.random() < 1 / 150:
                symbol = rng.choice(list(self.listings))
                self.happen(symbol, rng.random() < 0.5, rng.uniform(0.008, 0.03), False)

    def happen(self, symbol: str, good: bool, strength: float, by_visitor: bool) -> dict:
        return self.world.happen(symbol, good, strength, int(time.time() * 1000), by_visitor)

    async def robot(self, listing: Listing, name: str, robot: Robot) -> None:
        rng = random.Random(name)
        token = hashlib.sha256(f"{KEY}:{name}".encode()).hexdigest()
        shares = robot.home if isinstance(robot, Maker) else robot.size * 400
        account = {"token": token, "name": name, "cash": CASH * 4, "shares": {listing.symbol: shares}}
        trader = Trader(self.http, token, KEY)
        opened = False
        while True:
            await asyncio.sleep(robot.pause * rng.uniform(0.7, 1.3))
            quote = self.quotes.now.get(listing.symbol)
            if not quote or quote.get("halt"):
                continue
            try:
                if not opened:
                    await self.inside("/internal/accounts", account)
                    opened = True
                value = self.world.companies[listing.symbol].value * (1 + rng.gauss(0, 0.0004))
                seen = Seen(listing, quote, value, await trader.account(), list(self.prices[listing.symbol]))
                orders = robot.decide(seen, rng)
                many = len(seen.account["orders"])
                if isinstance(robot, Maker) or many > 25:
                    await trader.orders(orders, cancel_all=listing.symbol)
                elif orders:
                    await trader.orders(orders)
            except (httpx.HTTPError, Refused) as error:
                opened = False
                log.warning("%s: %r", name, error)
                await asyncio.sleep(2)


floor: Floor


@asynccontextmanager
async def lifespan(_: FastAPI):
    global floor
    floor = Floor()
    await floor.open()
    async with asyncio.TaskGroup() as group:
        tasks = [group.create_task(floor.quotes.follow()), group.create_task(floor.live())]
        for listing in floor.listings.values():
            tasks += [group.create_task(floor.robot(listing, n, r)) for n, r in team(listing).items()]
        floor.agency.load()
        yield
        for task in [*tasks, *floor.agency.tasks]:
            task.cancel()
    await floor.http.aclose()


app = FastAPI(title="Роботи Біржі", lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)


@app.get("/healthz")
def healthz() -> str:
    return "ok"


@app.get("/robots/news")
def news() -> list[dict]:
    return floor.world.news[::-1]


class Accident(BaseModel):
    market: str
    good: bool


@app.post("/robots/news")
def press(accident: Accident) -> dict:
    """A visitor makes the news. Big enough to stop the trading sometimes."""
    if accident.market not in floor.listings:
        raise HTTPException(404, "market")
    if time.monotonic() - floor.pressed < 15:
        raise HTTPException(429, "wait")
    floor.pressed = time.monotonic()
    return floor.happen(accident.market, accident.good, random.uniform(0.05, 0.13), True)


class Plan(BaseModel):
    market: str
    strategy: str
    params: dict[str, float] = Field(max_length=4)
    step: Literal[10, 60, 300, 3600] = 60


async def check(plan: Plan) -> list[dict]:
    if plan.market not in floor.listings:
        raise HTTPException(404, "market")
    response = await floor.http.get(
        "/api/candles", params={"market": plan.market, "step": plan.step, "n": 3000}
    )
    response.raise_for_status()
    candles = response.json()
    if len(candles) < 50:
        raise HTTPException(409, "too little history")
    return candles


@app.post("/robots/backtest")
async def test(plan: Plan) -> dict:
    try:
        return backtest(plan.strategy, plan.params, await check(plan))
    except BadParameters as error:
        raise HTTPException(422, str(error)) from error


class Contract(Plan):
    key: str = Field(min_length=20, max_length=64)
    money: int = Field(ge=1_000_00, le=1_000_000_00)


@app.post("/robots/hire", status_code=201)
async def hire(contract: Contract) -> dict:
    if contract.market not in floor.listings:
        raise HTTPException(404, "market")
    try:
        target(contract.strategy, contract.params, np.ones(3))
    except BadParameters as error:
        raise HTTPException(422, str(error)) from error
    try:
        await Trader(floor.http, contract.key).account()
    except Refused as error:
        raise HTTPException(403, "key") from error
    if not floor.agency.hire(Job(**contract.model_dump())):
        raise HTTPException(409, "busy")
    return {"ok": True}
