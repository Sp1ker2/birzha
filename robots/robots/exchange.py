"""How robots talk to the exchange: the same way as everybody else."""

import asyncio
import json
import logging
from dataclasses import dataclass, field

import httpx
import websockets

log = logging.getLogger("robots")


@dataclass
class Listing:
    symbol: str
    name: str
    start: int
    tick: int

    def round(self, price: float) -> int:
        return max(self.tick, round(price / self.tick) * self.tick)


@dataclass
class Quotes:
    """The latest prices of all markets, kept fresh by one connection."""

    url: str
    now: dict[str, dict] = field(default_factory=dict)

    async def follow(self) -> None:
        while True:
            try:
                async with websockets.connect(
                    self.url.replace("http", "ws", 1) + "/api/live", max_size=2**22
                ) as ws:
                    async for text in ws:
                        message = json.loads(text)
                        if message["t"] == "quotes":
                            self.now = {q["symbol"]: q for q in message["quotes"]}
            except (OSError, websockets.WebSocketException, TimeoutError) as error:
                log.warning("quotes: %r", error)
            await asyncio.sleep(1)


class Refused(Exception):
    pass


class Trader:
    """One account. `internal` is the key of our own robots: they have no limits."""

    def __init__(self, http: httpx.AsyncClient, token: str, internal: str = ""):
        self.http = http
        self.headers = {"Authorization": f"Bearer {token}"} | (
            {"X-Internal-Key": internal} if internal else {}
        )

    async def account(self) -> dict:
        return self._check(await self.http.get("/api/account", headers=self.headers))

    async def orders(self, place: list[dict] = (), cancel_all: str | None = None) -> list[dict]:
        body: dict = {"place": list(place)}
        if cancel_all is not None:
            body["cancel_all"] = cancel_all
        return self._check(await self.http.post("/api/orders", json=body, headers=self.headers))["placed"]

    @staticmethod
    def _check(response: httpx.Response):
        if response.status_code == 401:
            raise Refused
        response.raise_for_status()
        return response.json()
