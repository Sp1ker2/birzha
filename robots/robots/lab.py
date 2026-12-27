"""The strategy lab: how would a robot have traded in the past?"""

from collections.abc import Callable

import numpy as np

FEE = 0.0005
SPREAD = 0.0006  # half of the difference between buying and selling

Series = np.ndarray


def average(x: Series, n: int) -> Series:
    """Mean of the last n values; before there are n, of all there are."""
    total = np.cumsum(np.r_[0.0, x])
    start = np.maximum(0, np.arange(1, x.size + 1) - n)
    return (total[1:] - total[start]) / (np.arange(1, x.size + 1) - start)


def hold(signal: Series) -> Series:
    """1 is "buy", -1 is "sell", 0 is "as before". Gives 1 or 0: in shares or in money."""
    last = np.maximum.accumulate(np.where(signal != 0, np.arange(signal.size), -1))
    return np.where(last >= 0, signal[last] > 0, False).astype(float)


def crossing(c: Series, fast: int, slow: int) -> Series:
    return (average(c, fast) > average(c, slow)).astype(float)


def bounce(c: Series, period: int, width: float) -> Series:
    mean = average(c, period)
    sd = np.sqrt(np.maximum(average(c * c, period) - mean * mean, 0))
    return hold(np.where(c < mean - width * sd, 1, np.where(c > mean, -1, 0)))


def breakout(c: Series, period: int, stop: int) -> Series:
    def before(n: int, best: Callable) -> Series:
        padded = np.r_[np.full(n, c[0]), c[:-1]]
        return best(np.lib.stride_tricks.sliding_window_view(padded, n), axis=1)[-c.size :]

    return hold(np.where(c > before(period, np.max), 1, np.where(c < before(stop, np.min), -1, 0)))


# name: (function, {parameter: (least, most)})
STRATEGIES: dict[str, tuple[Callable[..., Series], dict[str, tuple[float, float]]]] = {
    "crossing": (crossing, {"fast": (2, 100), "slow": (3, 300)}),
    "bounce": (bounce, {"period": (5, 300), "width": (0.5, 4)}),
    "breakout": (breakout, {"period": (5, 300), "stop": (3, 300)}),
}


class BadParameters(ValueError):
    pass


def target(name: str, params: dict[str, float], closes: Series) -> Series:
    """What part of the money to keep in shares after each candle."""
    if name not in STRATEGIES:
        raise BadParameters("strategy")
    function, limits = STRATEGIES[name]
    if set(params) != set(limits):
        raise BadParameters("params")
    for key, (least, most) in limits.items():
        if not least <= params[key] <= most:
            raise BadParameters(key)
    whole = {k: v if k == "width" else int(v) for k, v in params.items()}
    return function(closes.astype(float), **whole)


def backtest(name: str, params: dict[str, float], candles: list[dict]) -> dict:
    """Decides at the end of a candle and trades at the start of the next one:
    a robot must not know the price before it happens."""
    times = np.array([c["t"] for c in candles])
    opens = np.array([c["o"] for c in candles], float)
    closes = np.array([c["c"] for c in candles], float)
    wish = np.r_[0.0, target(name, params, closes)[:-1]]
    change = np.diff(np.r_[0.0, wish])
    before = np.r_[opens[0], closes[:-1]]
    # From the last close to this open with the old position, then with the new.
    growth = (1 + (wish - change) * (opens / before - 1)) * (1 + wish * (closes / opens - 1))
    cost = 1 - np.abs(change) * (FEE + SPREAD)
    equity = np.cumprod(growth * cost)
    shares = closes / opens[0]
    peak = np.maximum.accumulate(np.r_[1.0, equity])[1:]
    trades = np.flatnonzero(change)
    wins = [
        opens[out] * (1 - FEE - SPREAD) > opens[into] * (1 + FEE + SPREAD)
        for into, out in zip(trades[::2], trades[1::2], strict=False)
    ]
    middle = len(candles) // 2
    thin = max(1, len(candles) // 400)
    show = np.r_[np.arange(0, len(candles) - 1, thin), len(candles) - 1]
    return {
        "time": times[show].tolist(),
        "equity": np.round((equity[show] - 1) * 100, 3).tolist(),
        "hold": np.round((shares[show] - 1) * 100, 3).tolist(),
        "trades": [
            {"time": int(times[i]), "side": "buy" if change[i] > 0 else "sell", "price": int(opens[i])}
            for i in trades[-200:]
        ],
        "profit": round((equity[-1] - 1) * 100, 2),
        "hold_profit": round((shares[-1] - 1) * 100, 2),
        "halves": [
            round((equity[middle] - 1) * 100, 2),
            round((equity[-1] / equity[middle] - 1) * 100, 2),
        ],
        "drawdown": round(float((1 - equity / peak).max() * 100), 2),
        "deals": int(trades.size),
        "wins": round(100 * sum(wins) / len(wins)) if wins else None,
        "costs": round(trades.size * (FEE + SPREAD) * 100, 2),
    }
