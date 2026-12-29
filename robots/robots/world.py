"""What shares are "really" worth here. Nobody sees this number: it moves the
robots, and the robots move the price."""

import random
from dataclasses import dataclass, field

import numpy as np

SIGMA = 1.6e-4  # per square root of a second
PULL = 2e-6  # back to the first price, so that in a month it is not zero
STEPS = (10, 60, 300, 3600)

GOOD = {
    "SMVR": ["Чайники «Смачновар» навчилися мовчати вранці", "«Смачновар» відкрив завод у Полтаві"],
    "RKTA": ["Ракета долетіла й повернулася", "«Ракета» продала квитки на рік уперед"],
    "MEDV": ["«Медовик» виграв конкурс тортів", "Черга по медовик розтяглася на квартал"],
    "PARS": ["Кораблі «Паруса» дійшли раніше строку", "«Парус» отримав велике замовлення на перевезення"],
}
BAD = {
    "SMVR": ["Чайники «Смачновар» закипають самі собою", "«Смачновар» відкликає партію чайників"],
    "RKTA": ["Старт ракети знову перенесли", "Ракета полетіла не туди"],
    "MEDV": ["У «Медовика» закінчився мед", "«Медовик» переплутав сіль і цукор"],
    "PARS": ["Корабель «Паруса» сів на мілину", "«Парус» застряг: на морі штиль"],
}


@dataclass
class Company:
    symbol: str
    start: float
    value: float
    waiting: float = 0.0  # part of the news not yet in the value

    def step(self, dt: float, rng: random.Random) -> None:
        digest = self.waiting * min(1.0, dt / 12)
        self.waiting -= digest
        drift = PULL * dt * float(np.log(self.start / self.value))
        self.value *= float(np.exp(drift + digest + SIGMA * dt**0.5 * rng.gauss(0, 1)))


@dataclass
class World:
    companies: dict[str, Company]
    rng: random.Random = field(default_factory=random.Random)
    news: list[dict] = field(default_factory=list)

    def step(self, dt: float) -> None:
        for company in self.companies.values():
            company.step(dt, self.rng)

    def happen(self, symbol: str, good: bool, strength: float, time: int, by_visitor: bool) -> dict:
        self.companies[symbol].waiting += strength if good else -strength
        text = self.rng.choice((GOOD if good else BAD)[symbol])
        number = self.news[-1]["id"] + 1 if self.news else 1
        item = {
            "id": number,
            "time": time,
            "market": symbol,
            "good": good,
            "text": text,
            "visitor": by_visitor,
        }
        self.news = [*self.news[-29:], item]
        return item


def history(
    start: int, tick: int, now_ms: int, days: float, seed: int, usual: float
) -> dict[int, list[dict]]:
    """Candles of the days before the opening, made by the same rules.

    `usual` is how many shares change hands in 10 seconds."""
    rng = np.random.default_rng(seed)
    n = int(days * 8640)  # steps of 10 seconds, each of 5 trades
    moves = rng.normal(0, SIGMA * 2**0.5, (n, 5))
    jumps = (rng.random(n) < 1 / 600) * rng.normal(0, 0.012, n)
    fade = np.exp(-np.arange(12) / 1.5)  # news come into the price in about half a minute
    moves += np.convolve(jumps, fade / fade.sum())[:n, None] / 5
    path = np.cumsum(moves.ravel())
    path -= np.linspace(0, path[-1], path.size)  # ends at the opening price
    prices = (np.round(start * np.exp(path) / tick) * tick).astype(np.int64).reshape(n, 5)
    volume = (usual * rng.lognormal(0, 0.7, n) * (1 + 400 * np.abs(moves.sum(axis=1)))).astype(np.int64) + 1
    end = now_ms // 10_000 * 10_000
    times = end - (np.arange(n, 0, -1) * 10_000)
    result = {}
    for step in STEPS:
        buckets = times // (step * 1000) * (step * 1000)
        edges = np.flatnonzero(np.r_[True, buckets[1:] != buckets[:-1]])
        low, high = (
            np.minimum.reduceat(prices.min(axis=1), edges),
            np.maximum.reduceat(prices.max(axis=1), edges),
        )
        last = np.r_[edges[1:] - 1, n - 1]
        rows = zip(
            buckets[edges],
            prices[edges, 0],
            high,
            low,
            prices[last, -1],
            np.add.reduceat(volume, edges),
            strict=True,
        )
        result[step] = [dict(zip("tohlcv", map(int, row), strict=True)) for row in rows][-3000:]
    return result
