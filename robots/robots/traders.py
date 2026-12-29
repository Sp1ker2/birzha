"""The robots that make the market alive. Each has an account and can lose."""

import random
from dataclasses import dataclass

from .exchange import Listing

Order = dict


def order(market: str, side: str, kind: str, qty: int, price: int = 0) -> Order:
    return {"market": market, "side": side, "kind": kind, "price": price, "qty": int(qty)}


@dataclass
class Seen:
    """Everything a robot knows when it decides."""

    listing: Listing
    quote: dict
    value: float  # a rough idea of the real value
    account: dict
    history: list[int]  # last prices, one a second

    def shares(self) -> int:
        holding = self.account["shares"].get(self.listing.symbol, {"free": 0, "held": 0})
        return holding["free"] + holding["held"]


@dataclass
class Maker:
    """Always ready to buy and to sell, and lives from the difference.

    With too many shares it moves both prices down, to sell sooner than to
    buy (the idea of Avellaneda and Stoikov).
    """

    market: str
    home: int  # shares it wants to have
    size: int
    width: float = 0.0006
    levels: int = 7
    pause: float = 0.8

    def decide(self, seen: Seen, rng: random.Random) -> list[Order]:
        extra = max(-1.0, min(1.0, (seen.shares() - self.home) / self.home))
        # Half trusts the market: a wrong idea of the value would ruin it.
        middle = (seen.value * 0.6 + seen.quote["last"] * 0.4) * (1 - extra * 0.004)
        orders = []
        for i in range(self.levels):
            away = self.width * (1 + i * 1.5 + rng.random() * 0.5)
            for side, sign, wish in (("buy", -1, 1 - extra), ("sell", 1, 1 + extra)):
                qty = self.size * (1 + i * 0.6) * wish * rng.uniform(0.6, 1.4)
                if qty >= 1:
                    orders.append(
                        order(self.market, side, "limit", qty, seen.listing.round(middle * (1 + sign * away)))
                    )
        return orders


@dataclass
class Crowd:
    """People who buy and sell for their own reasons, often without any."""

    market: str
    size: int
    pause: float = 1.3

    def decide(self, seen: Seen, rng: random.Random) -> list[Order]:
        side = "buy" if rng.random() < 0.5 + (seen.value / seen.quote["last"] - 1) * 20 else "sell"
        qty = max(1, int(rng.lognormvariate(0, 0.9) * self.size))
        if rng.random() < 0.75:
            return [order(self.market, side, "market", qty)]
        away = rng.expovariate(1 / 0.003) * (-1 if side == "buy" else 1)
        return [order(self.market, side, "limit", qty, seen.listing.round(seen.quote["last"] * (1 + away)))]


@dataclass
class Follower:
    """Buys what grows and sells what falls. It makes moves longer than they should be."""

    market: str
    size: int
    pause: float = 3.0

    def decide(self, seen: Seen, rng: random.Random) -> list[Order]:
        if len(seen.history) < 40:
            return []
        fast, slow = sum(seen.history[-8:]) / 8, sum(seen.history[-40:]) / 40
        if abs(fast / slow - 1) < 0.0008:
            return []
        return [
            order(
                self.market, "buy" if fast > slow else "sell", "market", self.size * rng.uniform(0.5, 1.5) + 1
            )
        ]


@dataclass
class Informed:
    """Reads the news first and trades until the price is right."""

    market: str
    size: int
    pause: float = 1.0

    def decide(self, seen: Seen, rng: random.Random) -> list[Order]:
        gap = seen.value / seen.quote["last"] - 1
        if abs(gap) < 0.002:
            return []
        strength = min(6.0, abs(gap) / 0.004)
        price = seen.listing.round(seen.value)
        return [order(self.market, "buy" if gap > 0 else "sell", "ioc", self.size * strength + 1, price)]


Robot = Maker | Crowd | Follower | Informed


def unit(listing: Listing) -> int:
    """Sizes are in shares, so cheap shares need more of them."""
    return max(1, round(2_000_00 / listing.start * 10))


def team(listing: Listing) -> dict[str, Robot]:
    """Robots of one market."""
    size, m, n = unit(listing), listing.symbol, listing.name
    return {
        f"Маклер {n}": Maker(m, home=size * 1000, size=size * 4),
        f"Міняйло {n}": Maker(m, home=size * 1000, size=size * 7, width=0.0011, pause=1.3),
        f"Юрба {n}": Crowd(m, size),
        f"Базар {n}": Crowd(m, size * 2, pause=2.1),
        f"Доганяйло {n}": Follower(m, size),
        f"Знайко {n}": Informed(m, size * 3),
    }
