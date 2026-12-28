package market

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

func (s *State) Account(id int64) *Account { return s.accounts[id] }
func (s *State) ByToken(hash string) int64 { return s.tokens[hash] }
func (s *State) Markets() []*Board         { return s.markets }

// Orders lists open orders, oldest first.
func (a *Account) Orders() []*Order {
	return slices.SortedFunc(maps.Values(a.orders), func(x, y *Order) int { return cmp.Compare(x.ID, y.ID) })
}

func (o *Order) Symbol() string          { return o.market.Symbol }
func (b *Board) Last() int64             { return b.last }
func (b *Board) HaltUntil() int64        { return b.haltUntil }
func (b *Board) Candles(st int) []Candle { return b.candles[st] }

// Equity is what the account would cost at the last prices.
func (s *State) Equity(a *Account) int64 {
	sum := a.Cash + a.Held
	for symbol, h := range a.Shares {
		sum += (h.Free + h.Held) * s.Board(symbol).last
	}
	return sum
}

// Level is a price and the quantity at it. Zero means there is nothing now.
type Level [2]int64

func (b *Board) Depth(side Side, n int) []Level {
	out := []Level{}
	for _, l := range slices.Backward(b.side(side).levels) {
		if len(out) == n {
			break
		}
		out = append(out, Level{l.price, l.qty})
	}
	return out
}

// Changes returns what happened since the previous call.
func (b *Board) Changes() (bids, asks []Level, trades []Trade) {
	take := func(side Side) []Level {
		out := make([]Level, 0, len(b.dirty[side]))
		for price := range b.dirty[side] {
			out = append(out, Level{price, b.side(side).qtyAt(price)})
		}
		clear(b.dirty[side])
		return out
	}
	trades, b.trades = b.trades, nil
	return take(Buy), take(Sell), trades
}

type Leader struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Robot  bool   `json:"robot"`
	Equity int64  `json:"equity"`
	Profit int64  `json:"profit"`
	Traded int64  `json:"traded"`
}

// Leaders are the traders with the best result in percent.
func (s *State) Leaders(n int) []Leader {
	out := []Leader{}
	for _, a := range s.accounts {
		if a.Traded > 0 {
			e := s.Equity(a)
			out = append(out, Leader{a.ID, a.Name, a.Robot, e, e - a.Worth, a.Traded})
		}
	}
	part := func(l Leader) float64 { return float64(l.Profit) / float64(l.Equity-l.Profit) }
	slices.SortFunc(out, func(x, y Leader) int { return cmp.Or(cmp.Compare(part(y), part(x)), cmp.Compare(x.ID, y.ID)) })
	return out[:min(n, len(out))]
}

// Totals proves that no kopeck and no share appeared or vanished.
type Totals struct {
	Commands int64            `json:"commands"`
	Trades   int64            `json:"trades"`
	Accounts int              `json:"accounts"`
	Orders   int              `json:"orders"`
	Granted  int64            `json:"granted"`
	Cash     int64            `json:"cash"` // on accounts, free and held
	Fees     int64            `json:"fees"`
	Issued   map[string]int64 `json:"issued"`
	Shares   map[string]int64 `json:"shares"`
	OK       bool             `json:"ok"`
}

func (s *State) Totals() Totals {
	t := Totals{Commands: s.Seq, Trades: s.nextTrade, Accounts: len(s.accounts), Granted: s.granted, Fees: s.fees, Issued: maps.Clone(s.issued), Shares: map[string]int64{}}
	for _, a := range s.accounts {
		t.Cash += a.Cash + a.Held
		t.Orders += len(a.orders)
		for symbol, h := range a.Shares {
			t.Shares[symbol] += h.Free + h.Held
		}
	}
	t.OK = t.Cash+t.Fees == t.Granted
	for symbol, n := range t.Shares {
		t.OK = t.OK && n == t.Issued[symbol]
	}
	return t
}

// Audit checks every rule of the state. It is slow and is for tests and for
// the start after a crash.
func (s *State) Audit() error {
	if t := s.Totals(); !t.OK {
		return fmt.Errorf("totals differ: %+v", t)
	}
	held := map[string]int64{}
	money := map[int64]int64{}
	check := func(o *Order) error {
		if o.Left <= 0 || s.accounts[o.Account].orders[o.ID] != o {
			return fmt.Errorf("order %d is broken", o.ID)
		}
		if o.Side == Buy {
			money[o.Account] += need(o.Price, o.Left)
		} else {
			held[fmt.Sprint(o.Account, o.market.Symbol)] += o.Left
		}
		return nil
	}
	n := 0
	for _, b := range s.markets {
		if bid, ask := b.bids.best(), b.asks.best(); bid != nil && ask != nil && bid.price >= ask.price {
			return fmt.Errorf("%s: bid %d is not below ask %d", b.Symbol, bid.price, ask.price)
		}
		for _, d := range []*ladder{&b.bids, &b.asks} {
			for _, l := range d.levels {
				sum := int64(0)
				for o := l.first; o != nil; o = o.next {
					if err := check(o); err != nil {
						return err
					}
					sum += o.Left
					n++
				}
				if sum != l.qty || sum == 0 {
					return fmt.Errorf("%s: level %d has %d, not %d", b.Symbol, l.price, sum, l.qty)
				}
			}
		}
		for _, o := range b.stops {
			if err := check(o); err != nil {
				return err
			}
			n++
		}
	}
	for _, a := range s.accounts {
		if a.Cash < 0 || a.Held != money[a.ID] {
			return fmt.Errorf("account %d: cash %d, held %d, orders need %d", a.ID, a.Cash, a.Held, money[a.ID])
		}
		for symbol, h := range a.Shares {
			if h.Free < 0 || h.Cost < 0 || h.Held != held[fmt.Sprint(a.ID, symbol)] {
				return fmt.Errorf("account %d: %s %+v", a.ID, symbol, *h)
			}
		}
		n -= len(a.orders)
	}
	if n != 0 {
		return fmt.Errorf("%d orders are in books but not in accounts", n)
	}
	return nil
}

// saved is the state as it lies on the disk.
type saved struct {
	Seq, Time, NextID, NextTrade, Fees, Granted int64
	Issued                                      map[string]int64
	Accounts                                    []*Account
	Markets                                     []savedBoard
}
type savedBoard struct {
	Symbol          string
	Last, HaltUntil int64
	Orders          []*Order // in the order of trading, so the queues stay
	Stops           []*Order
	Candles         map[int][]Candle
}

// Save gives the same bytes for the same state.
func (s *State) Save() ([]byte, error) {
	out := saved{Seq: s.Seq, Time: s.Time, NextID: s.nextID, NextTrade: s.nextTrade, Fees: s.fees, Granted: s.granted, Issued: s.issued}
	out.Accounts = slices.SortedFunc(maps.Values(s.accounts), func(x, y *Account) int { return cmp.Compare(x.ID, y.ID) })
	for _, b := range s.markets {
		m := savedBoard{Symbol: b.Symbol, Last: b.last, HaltUntil: b.haltUntil, Stops: b.stops, Candles: b.candles}
		m.Orders = slices.AppendSeq(slices.Collect(b.bids.all), b.asks.all)
		out.Markets = append(out.Markets, m)
	}
	return json.Marshal(out)
}

func Load(data []byte) (*State, error) {
	var in saved
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, err
	}
	s := New()
	s.Seq, s.Time, s.nextID, s.nextTrade, s.fees, s.granted = in.Seq, in.Time, in.NextID, in.NextTrade, in.Fees, in.Granted
	maps.Copy(s.issued, in.Issued)
	for _, a := range in.Accounts {
		a.orders, a.names = map[int64]*Order{}, map[string]int{}
		for i, old := range a.Answers {
			a.names[old.Place.Ref] = i
		}
		s.accounts[a.ID], s.tokens[a.Token] = a, a.ID
		if a.Key != "" {
			s.tokens[a.Key] = a.ID
		}
	}
	for _, m := range in.Markets {
		b := s.Board(m.Symbol)
		if b == nil {
			return nil, fmt.Errorf("unknown market %s", m.Symbol)
		}
		b.last, b.haltUntil, b.stops = m.Last, m.HaltUntil, m.Stops
		maps.Copy(b.candles, m.Candles)
		for _, o := range m.Orders {
			b.side(o.Side).add(o)
		}
		for _, o := range slices.Concat(m.Orders, m.Stops) {
			o.market = b
			s.accounts[o.Account].orders[o.ID] = o
		}
	}
	return s, nil
}
