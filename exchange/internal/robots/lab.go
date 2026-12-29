package robots

import (
	"errors"
	"math"
	"slices"

	"birzha/exchange/internal/market"
)

const (
	fee    = 0.0005
	spread = 0.0006 // half of the difference between buying and selling
)

// average is the mean of the last n values; before there are n, of all there are.
func average(x []float64, n int) []float64 {
	total := make([]float64, len(x)+1)
	for i, v := range x {
		total[i+1] = total[i] + v
	}
	out := make([]float64, len(x))
	for i := range x {
		start := max(0, i+1-n)
		out[i] = (total[i+1] - total[start]) / float64(i+1-start)
	}
	return out
}

// hold turns signals into a position: buy at the first, sell at the second,
// otherwise as before.
func hold(n int, signal func(i int) (buy, sell bool)) []bool {
	out := make([]bool, n)
	for i := range out {
		buy, sell := signal(i)
		out[i] = buy || !sell && i > 0 && out[i-1]
	}
	return out
}

func crossing(c []float64, p map[string]float64) []bool {
	fast, slow := average(c, int(p["fast"])), average(c, int(p["slow"]))
	out := make([]bool, len(c))
	for i := range c {
		out[i] = fast[i] > slow[i]
	}
	return out
}

func bounce(c []float64, p map[string]float64) []bool {
	squares := make([]float64, len(c))
	for i, v := range c {
		squares[i] = v * v
	}
	mean, square := average(c, int(p["period"])), average(squares, int(p["period"]))
	return hold(len(c), func(i int) (bool, bool) {
		sd := math.Sqrt(max(square[i]-mean[i]*mean[i], 0))
		return c[i] < mean[i]-p["width"]*sd, c[i] > mean[i]
	})
}

func breakout(c []float64, p map[string]float64) []bool {
	before := func(i, n int) []float64 { return c[max(0, i-n):max(1, i)] }
	return hold(len(c), func(i int) (bool, bool) {
		return c[i] > slices.Max(before(i, int(p["period"]))), c[i] < slices.Min(before(i, int(p["stop"])))
	})
}

type strategy struct {
	run    func([]float64, map[string]float64) []bool
	limits map[string][2]float64 // least and most
}

var strategies = map[string]strategy{
	"crossing": {crossing, map[string][2]float64{"fast": {2, 100}, "slow": {3, 300}}},
	"bounce":   {bounce, map[string][2]float64{"period": {5, 300}, "width": {0.5, 4}}},
	"breakout": {breakout, map[string][2]float64{"period": {5, 300}, "stop": {3, 300}}},
}

var errParams = errors.New("bad parameters")

// target says after each candle whether to be in shares.
func target(name string, params map[string]float64, closes []float64) ([]bool, error) {
	s, ok := strategies[name]
	if !ok || len(params) != len(s.limits) {
		return nil, errParams
	}
	for key, l := range s.limits {
		if v, ok := params[key]; !ok || !(v >= l[0] && v <= l[1]) {
			return nil, errParams
		}
	}
	return s.run(closes, params), nil
}

type deal struct {
	Time  int64       `json:"time"`
	Side  market.Side `json:"side"`
	Price int64       `json:"price"`
}

type Report struct {
	Time       []int64    `json:"time"`
	Equity     []float64  `json:"equity"`
	Hold       []float64  `json:"hold"`
	Trades     []deal     `json:"trades"`
	Profit     float64    `json:"profit"`
	HoldProfit float64    `json:"hold_profit"`
	Halves     [2]float64 `json:"halves"`
	Drawdown   float64    `json:"drawdown"`
	Deals      int        `json:"deals"`
	Wins       *float64   `json:"wins"`
	Costs      float64    `json:"costs"`
}

// backtest decides at the end of a candle and trades at the start of the next
// one: a robot must not know the price before it happens.
func backtest(name string, params map[string]float64, candles []market.Candle) (*Report, error) {
	n := len(candles)
	closes := make([]float64, n)
	for i, c := range candles {
		closes[i] = float64(c.Close)
	}
	wish, err := target(name, params, closes)
	if err != nil {
		return nil, err
	}
	r := &Report{Trades: []deal{}}
	equity := make([]float64, n)
	money, peak, in, before, bought, pairs, wins := 1.0, 1.0, false, float64(candles[0].Open), 0.0, 0, 0
	for i, c := range candles {
		open, now := float64(c.Open), i > 0 && wish[i-1]
		// From the last close to this open with the old position, then with the new.
		if in {
			money *= open / before
		}
		if now {
			money *= closes[i] / open
		}
		if now != in {
			money *= 1 - (fee + spread)
			side := market.Sell
			if now {
				side, bought = market.Buy, open
			} else {
				pairs++
				if open*(1-fee-spread) > bought*(1+fee+spread) {
					wins++
				}
			}
			r.Trades = append(r.Trades, deal{c.Time, side, c.Open})
		}
		in, before, equity[i] = now, closes[i], money
		peak = max(peak, money)
		r.Drawdown = max(r.Drawdown, 1-money/peak)
	}
	first := float64(candles[0].Open)
	show := func(i int) {
		r.Time = append(r.Time, candles[i].Time)
		r.Equity = append(r.Equity, round((equity[i]-1)*100, 3))
		r.Hold = append(r.Hold, round((closes[i]/first-1)*100, 3))
	}
	for i := 0; i < n-1; i += max(1, n/400) {
		show(i)
	}
	show(n - 1)
	last, middle := equity[n-1], equity[n/2]
	r.Deals = len(r.Trades)
	r.Trades = r.Trades[max(0, r.Deals-200):]
	r.Profit, r.HoldProfit = round((last-1)*100, 2), round((closes[n-1]/first-1)*100, 2)
	r.Halves = [2]float64{round((middle-1)*100, 2), round((last/middle-1)*100, 2)}
	r.Drawdown = round(r.Drawdown*100, 2)
	r.Costs = round(float64(r.Deals)*(fee+spread)*100, 2)
	if pairs > 0 {
		part := round(100*float64(wins)/float64(pairs), 0)
		r.Wins = &part
	}
	return r, nil
}

func round(v float64, digits int) float64 {
	k := math.Pow10(digits)
	return math.RoundToEven(v*k) / k
}
