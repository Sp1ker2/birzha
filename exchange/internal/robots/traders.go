package robots

import (
	"math"
	"math/rand/v2"

	"birzha/exchange/internal/market"
)

type order struct {
	Market string      `json:"market"`
	Side   market.Side `json:"side"`
	Kind   market.Kind `json:"kind"`
	Price  int64       `json:"price"`
	Qty    int64       `json:"qty"`
}

type holding struct {
	Free int64 `json:"free"`
	Held int64 `json:"held"`
}

// account is what a robot needs to know about its own one.
type account struct {
	Shares map[string]holding `json:"shares"`
	Orders []struct{}         `json:"orders"`
}

type quote struct {
	Symbol string `json:"symbol"`
	Last   int64  `json:"last"`
	Halt   int64  `json:"halt"`
}

// seen is everything a robot knows when it decides.
type seen struct {
	market.Listing
	last    int64
	value   float64 // a rough idea of the real value
	shares  int64
	history []int64 // last prices, one a second
}

func (s *seen) round(price float64) int64 {
	return max(s.Tick, int64(math.RoundToEven(price/float64(s.Tick)))*s.Tick)
}

// robot makes the market alive. It has an account and can lose.
type robot struct {
	name   string
	home   int64   // shares it begins with
	pause  float64 // seconds between decisions
	maker  bool    // its old orders are replaced by the new ones
	decide func(*seen, *rand.Rand) []order
}

// maker is always ready to buy and to sell, and lives from the difference.
// With too many shares it moves both prices down, to sell sooner than to buy
// (the idea of Avellaneda and Stoikov).
func maker(home, size int64, width float64) func(*seen, *rand.Rand) []order {
	return func(s *seen, rng *rand.Rand) []order {
		extra := max(-1, min(1, float64(s.shares-home)/float64(home)))
		// Half trusts the market: a wrong idea of the value would ruin it.
		middle := (s.value*0.6 + float64(s.last)*0.4) * (1 - extra*0.004)
		var out []order
		for i := range 7 {
			away := width * (1 + float64(i)*1.5 + rng.Float64()*0.5)
			base := float64(size) * (1 + float64(i)*0.6)
			if qty := base * (1 - extra) * between(rng, 0.6, 1.4); qty >= 1 {
				out = append(out, order{s.Symbol, market.Buy, market.Limit, s.round(middle * (1 - away)), int64(qty)})
			}
			if qty := base * (1 + extra) * between(rng, 0.6, 1.4); qty >= 1 {
				out = append(out, order{s.Symbol, market.Sell, market.Limit, s.round(middle * (1 + away)), int64(qty)})
			}
		}
		return out
	}
}

// crowd is people who buy and sell for their own reasons, often without any.
func crowd(size int64) func(*seen, *rand.Rand) []order {
	return func(s *seen, rng *rand.Rand) []order {
		o := order{Market: s.Symbol, Side: market.Sell, Kind: market.Market}
		if rng.Float64() < 0.5+(s.value/float64(s.last)-1)*20 {
			o.Side = market.Buy
		}
		o.Qty = max(1, int64(math.Exp(0.9*rng.NormFloat64())*float64(size)))
		if rng.Float64() >= 0.75 {
			away := rng.ExpFloat64() * 0.003
			if o.Side == market.Buy {
				away = -away
			}
			o.Kind, o.Price = market.Limit, s.round(float64(s.last)*(1+away))
		}
		return []order{o}
	}
}

// follower buys what grows and sells what falls. It makes moves longer than
// they should be.
func follower(size int64) func(*seen, *rand.Rand) []order {
	return func(s *seen, rng *rand.Rand) []order {
		n := len(s.history)
		if n < 40 {
			return nil
		}
		fast, slow := mean(s.history[n-8:]), mean(s.history[n-40:])
		if math.Abs(fast/slow-1) < 0.0008 {
			return nil
		}
		side := market.Sell
		if fast > slow {
			side = market.Buy
		}
		return []order{{s.Symbol, side, market.Market, 0, int64(float64(size)*between(rng, 0.5, 1.5)) + 1}}
	}
}

// informed reads the news first and trades until the price is right.
func informed(size int64) func(*seen, *rand.Rand) []order {
	return func(s *seen, _ *rand.Rand) []order {
		gap := s.value/float64(s.last) - 1
		if math.Abs(gap) < 0.002 {
			return nil
		}
		side := market.Sell
		if gap > 0 {
			side = market.Buy
		}
		strength := min(6, math.Abs(gap)/0.004)
		return []order{{s.Symbol, side, market.IOC, s.round(s.value), int64(float64(size)*strength + 1)}}
	}
}

func between(rng *rand.Rand, low, high float64) float64 { return low + (high-low)*rng.Float64() }

func mean(list []int64) float64 {
	sum := int64(0)
	for _, v := range list {
		sum += v
	}
	return float64(sum) / float64(len(list))
}

// unit is the usual size: in shares, so cheap shares need more of them.
func unit(l market.Listing) int64 {
	return max(1, int64(math.RoundToEven(2_000_00/float64(l.Start)*10)))
}

func team(l market.Listing) []robot {
	u, n := unit(l), l.Name
	return []robot{
		{"Маклер " + n, u * 1000, 0.8, true, maker(u*1000, u*4, 0.0006)},
		{"Міняйло " + n, u * 1000, 1.3, true, maker(u*1000, u*7, 0.0011)},
		{"Юрба " + n, u * 400, 1.3, false, crowd(u)},
		{"Базар " + n, u * 2 * 400, 2.1, false, crowd(u * 2)},
		{"Доганяйло " + n, u * 400, 3, false, follower(u)},
		{"Знайко " + n, u * 3 * 400, 1, false, informed(u * 3)},
	}
}
