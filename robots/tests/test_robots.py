import json
import random
from pathlib import Path

import httpx
import numpy as np
import pytest

from robots import lab
from robots.exchange import Listing, Trader
from robots.hired import Agency, Job, decide
from robots.traders import Informed, Maker, Seen
from robots.world import Company, World, history

SAME = Path(__file__).parents[2] / "exchange/internal/robots/testdata/lab.json"
SMVR = Listing("SMVR", "Смачновар", 18420, 5)


def candles(closes, opens=None):
    opens = opens if opens is not None else [closes[0], *closes[:-1]]
    pairs = enumerate(zip(opens, closes, strict=True))
    return [{"t": i * 60_000, "o": o, "h": max(o, c), "l": min(o, c), "c": c, "v": 1} for i, (o, c) in pairs]


PARAMS = {
    "crossing": {"fast": 5, "slow": 20},
    "bounce": {"period": 20, "width": 1.5},
    "breakout": {"period": 20, "stop": 10},
}


@pytest.mark.parametrize("name", lab.STRATEGIES)
def test_strategy_does_not_see_the_future(name):
    prices = 10_000 * np.exp(np.cumsum(np.random.default_rng(3).normal(0, 0.003, 600)))
    full = lab.target(name, PARAMS[name], prices)
    assert 0 < full.mean() < 1
    for n in (1, 30, 299, 500):
        assert np.array_equal(lab.target(name, PARAMS[name], prices[:n]), full[:n])


def test_backtest_counts_like_a_person_with_a_calculator():
    # Falls, then grows: buys once and never sells.
    closes = [100_00, 90_00, 80_00, 100_00, 120_00, 130_00]
    result = lab.backtest("crossing", {"fast": 2, "slow": 3}, candles(closes))
    # Averages of 2 and of 3: 90, 90 at the 4th candle; 110 > 100 at the 5th, so buys at the 6th open.
    assert result["trades"] == [{"time": 5 * 60_000, "side": "buy", "price": 120_00}]
    paid = 1 - lab.FEE - lab.SPREAD
    assert result["profit"] == round((130 / 120 * paid - 1) * 100, 2)
    assert result["hold_profit"] == 30


def test_the_browser_version_has_the_same_laboratory():
    """The Go copy of the laboratory is checked against the same file. To make it
    again after a change of the rules, run this file as a script."""
    saved = json.loads(SAME.read_text())
    for case in saved["cases"]:
        again = lab.backtest(case["strategy"], case["params"], candles(saved["closes"], saved["opens"]))
        assert again.pop("trades") == case["report"].pop("trades")
        for key, value in case["report"].items():
            assert again[key] == pytest.approx(value, abs=0.0011), key


def test_trading_noise_only_costs_money():
    prices = 10_000 * np.exp(np.cumsum(np.random.default_rng(5).normal(0, 0.001, 3000)))
    result = lab.backtest("crossing", {"fast": 2, "slow": 5}, candles([int(p) for p in prices]))
    assert result["deals"] > 500 and result["profit"] < -20
    assert result["drawdown"] >= -result["profit"]


@pytest.mark.parametrize(
    "params", [{}, {"fast": 5}, {"fast": 5, "slow": 9999}, {"fast": 5, "slow": 20, "x": 1}]
)
def test_bad_parameters(params):
    with pytest.raises(lab.BadParameters):
        lab.target("crossing", params, np.ones(10))


def test_history_is_consistent():
    made = history(18420, 5, 1_800_000_000_000, 6, seed=1, usual=50)
    assert len(made[60]) == 3000 and len(made[3600]) == 144
    for step, rows in made.items():
        assert all(b["t"] - a["t"] == step * 1000 for a, b in zip(rows, rows[1:], strict=False))
        assert all(
            r["l"] <= min(r["o"], r["c"]) and r["h"] >= max(r["o"], r["c"]) and r["l"] % 5 == 0 for r in rows
        )
    last = made[3600][-1]
    minutes = made[60][-60:]
    assert last["h"] == max(m["h"] for m in minutes) and last["v"] == sum(m["v"] for m in minutes)
    assert abs(last["c"] - 18420) <= 5


def test_news_moves_the_value():
    world = World({"SMVR": Company("SMVR", 18420, 18420)}, random.Random(1))
    world.happen("SMVR", True, 0.1, 0, True)
    for _ in range(90):
        world.step(1)
    assert 1.06 < world.companies["SMVR"].value / 18420 < 1.15


def seen(shares, value=18420.0, last=18420):
    account = {"shares": {"SMVR": {"free": shares, "held": 0}}, "orders": []}
    return Seen(SMVR, {"last": last}, value, account, [])


def test_maker_with_too_many_shares_wants_to_sell():
    maker = Maker("SMVR", home=1000, size=10)

    def middle(shares):
        orders = maker.decide(seen(shares), random.Random(1))
        buys = [o["price"] for o in orders if o["side"] == "buy"]
        sells = [o["price"] for o in orders if o["side"] == "sell"]
        assert max(buys, default=0) < min(sells, default=10**9)
        return min(sells, default=0), max(buys, default=0), orders

    assert middle(1500)[0] < middle(1000)[0]
    assert middle(500)[1] > middle(1000)[1]
    assert all(o["side"] == "sell" for o in middle(2000)[2])


def test_informed_trades_towards_the_value_and_not_beyond():
    [deal] = Informed("SMVR", 10).decide(seen(100, value=19000), random.Random(1))
    assert (deal["side"], deal["price"]) == ("buy", 19000)
    assert Informed("SMVR", 10).decide(seen(100, value=18421), random.Random(1)) == []


def job(**more):
    return Job("k" * 26, "SMVR", "crossing", {"fast": 2, "slow": 3}, 60, 100_000_00, **more)


def test_hired_robot_waits_for_the_candle_to_finish():
    growing = candles([100_00, 100_00, 100_00, 110_00])
    j = job()
    assert decide(j, growing) is None  # the growth is in the unfinished candle
    assert decide(j, growing) is None
    deal = decide(j, candles([100_00, 100_00, 100_00, 110_00, 111_00]))
    assert deal["side"] == "buy" and deal["qty"] == 100_000_00 // (111_00 * 106 // 100)
    assert decide(job(shares=7), candles([100_00, 90_00, 80_00, 70_00])) == {**deal, "side": "sell", "qty": 7}


async def test_agency_keeps_its_word_after_a_refusal(tmp_path):
    answers = [{"refusal": "halted"}, {"id": 5, "filled": 9}]

    def exchange(request: httpx.Request) -> httpx.Response:
        if request.url.path == "/api/account":
            return httpx.Response(200, json={"shares": {"SMVR": {"free": 9}}})
        if request.url.path == "/api/candles":
            return httpx.Response(200, json=candles([100_00, 100_00, 110_00, 111_00]))
        return httpx.Response(200, json={"placed": [answers.pop(0)]})

    async with httpx.AsyncClient(transport=httpx.MockTransport(exchange), base_url="http://x") as http:
        agency = Agency(http, tmp_path / "jobs.json")
        j = job()
        agency.jobs[j.key] = j
        await agency.work(j, Trader(http, j.key))
        assert j.shares == 0 and j.candle == 0
        await agency.work(j, Trader(http, j.key))
        assert j.shares == 9
        assert (tmp_path / "jobs.json").stat().st_mode & 0o77 == 0


if __name__ == "__main__":
    dice = np.random.default_rng(8)
    path = [int(p) for p in 18_420 * np.exp(np.cumsum(dice.normal(0, 0.002, 901)))]
    data = {"opens": [p + int(dice.integers(-9, 9)) for p in path[:-1]], "closes": path[1:], "cases": []}
    for strategy, params in [*PARAMS.items(), ("breakout", {"period": 300, "stop": 300})]:
        report = lab.backtest(strategy, params, candles(data["closes"], data["opens"]))
        data["cases"].append({"strategy": strategy, "params": params, "report": report})
    SAME.write_text(json.dumps(data, separators=(",", ":")) + "\n")
