package market

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
)

const start = 1_800_000_000_000

type desk struct {
	t *testing.T
	*State
}

func newDesk(t *testing.T) *desk { return &desk{t, New()} }

func (d *desk) open(cash, shares int64) int64 {
	d.t.Helper()
	r := d.Apply(Command{Time: start, Open: &Open{Token: string(rune('a' + d.Seq)), Name: "t", Cash: cash, Shares: map[string]int64{"SMVR": shares}}})
	if r.Refusal != "" {
		d.t.Fatal(r)
	}
	return r.ID
}

func (d *desk) order(a int64, side Side, kind Kind, price, qty int64) Result {
	d.t.Helper()
	p := &Place{Account: a, Market: "SMVR", Side: side, Kind: kind, Price: price, Qty: qty}
	if kind == Stop {
		p.Price, p.Trigger = 0, price
	}
	r := d.Apply(Command{Time: d.Time, Place: p})
	if err := d.Audit(); err != nil {
		d.t.Fatal(err)
	}
	return r
}

func (d *desk) want(r Result, refusal Refusal, filled, resting int64) {
	d.t.Helper()
	if r.Refusal != refusal || r.Filled != filled || r.Resting != resting {
		d.t.Fatalf("got %+v, want refusal %q, filled %d, resting %d", r, refusal, filled, resting)
	}
}

func TestTheSameOrderTwiceIsOneOrder(t *testing.T) {
	d := newDesk(t)
	maker, buyer, busy := d.open(0, 100), d.open(1_000_000, 0), d.open(0, 100)
	d.order(maker, Sell, Limit, 18500, 100)
	place := func(ref string, qty int64) Result {
		r := d.Apply(Command{Time: d.Time, Place: &Place{Account: buyer, Market: "SMVR", Side: Buy, Kind: Limit, Price: 18500, Qty: qty, Ref: ref}})
		if err := d.Audit(); err != nil {
			t.Fatal(err)
		}
		return r
	}
	shares := func() int64 { return d.Account(buyer).Shares["SMVR"].Free }

	first := place("one", 10)
	d.want(first, "", 10, 0)
	if again := place("one", 10); again != first || shares() != 10 {
		t.Fatal("bought twice", again, shares())
	}
	d.want(place("one", 11), RefTaken, 0, 0)
	d.want(place("two", 5), "", 5, 0)
	d.want(place("", 1), "", 1, 0)
	d.want(place("", 1), "", 1, 0) // without a name every order is a new one
	d.want(place(string(make([]byte, 41)), 1), BadOrder, 0, 0)

	// A refusal has changed nothing, so the same order may succeed later.
	d.want(place("big", 900), NoMoney, 0, 0)

	// It is remembered after a restart too.
	data, err := d.Save()
	if err != nil {
		t.Fatal(err)
	}
	if d.State, err = Load(data); err != nil {
		t.Fatal(err)
	}
	if again := place("one", 10); again != first || shares() != 17 {
		t.Fatal("forgotten after a restart", again, shares())
	}
	for i := range maxAnswers + 50 {
		place(fmt.Sprint("n", i), 0) // refused
		d.Apply(Command{Time: d.Time, Place: &Place{Account: busy, Market: "SMVR", Side: Sell, Kind: IOC, Price: 27000, Qty: 1, Ref: fmt.Sprint("n", i)}})
	}
	if a := d.Account(busy); len(a.Answers) != maxAnswers || len(a.names) != maxAnswers {
		t.Fatal("the memory must have an end", len(a.Answers), len(a.names))
	}
	if _, ok := d.Account(busy).names["n49"]; ok {
		t.Fatal("the oldest must be forgotten first")
	}
	if _, ok := d.Account(busy).names["n50"]; !ok {
		t.Fatal("the last ones must be remembered")
	}
	if n := len(d.Account(buyer).Answers); n != 2 {
		t.Fatal("refusals are remembered", n)
	}
}

func TestBetterPriceThenEarlierOrder(t *testing.T) {
	d := newDesk(t)
	a, b, c, buyer := d.open(0, 100), d.open(0, 100), d.open(0, 100), d.open(1_000_000, 0)
	d.order(a, Sell, Limit, 18500, 10)
	d.order(b, Sell, Limit, 18450, 10)
	d.order(c, Sell, Limit, 18500, 10)
	r := d.order(buyer, Buy, Limit, 18600, 25)
	d.want(r, "", 25, 0)
	if r.Spent != 10*18450+15*18500 {
		t.Fatal("trades must be at the prices of the waiting orders:", r.Spent)
	}
	if d.Account(a).Shares["SMVR"].Free != 90 || len(d.Account(a).orders) != 0 || d.Account(c).Orders()[0].Left != 5 {
		t.Fatal("who came first must trade first")
	}
	fee := r.Spent * takerFee / feeBase
	if got := d.Account(buyer).Cash; got > 1_000_000-r.Spent-fee+1 || got < 1_000_000-r.Spent-fee {
		t.Fatal("money that was not needed must come back:", got)
	}
}

func TestKindsOfOrders(t *testing.T) {
	d := newDesk(t)
	maker, taker := d.open(10_000_000, 100), d.open(10_000_000, 100)
	d.want(d.order(taker, Buy, Market, 0, 1), NoLiquidity, 0, 0)
	d.order(maker, Sell, Limit, 18500, 10)
	d.want(d.order(taker, Buy, PostOnly, 18500, 1), WouldTrade, 0, 0)
	d.want(d.order(taker, Buy, PostOnly, 18450, 1), "", 0, 1)
	d.want(d.order(taker, Buy, FOK, 18500, 11), NoLiquidity, 0, 0)
	d.want(d.order(taker, Buy, IOC, 18500, 4), "", 4, 0)
	d.want(d.order(taker, Buy, FOK, 18500, 5), "", 5, 0)
	d.want(d.order(taker, Buy, Market, 0, 5), "", 1, 0)
	d.want(d.order(taker, Buy, Limit, 18503, 5), BadOrder, 0, 0)
	d.want(d.order(taker, Buy, Limit, 1000, 5), TooFar, 0, 0)
	d.want(d.order(taker, Sell, Limit, 18500, 1000), NoShares, 0, 0)
	d.want(d.order(maker, Buy, Limit, 18500, 100_000), NoMoney, 0, 0)
}

func TestNobodyTradesWithOneself(t *testing.T) {
	d := newDesk(t)
	a, b := d.open(10_000_000, 100), d.open(0, 100)
	d.order(a, Sell, Limit, 18500, 10)
	d.order(b, Sell, Limit, 18500, 10)
	d.want(d.order(a, Buy, FOK, 18500, 15), NoLiquidity, 0, 0)
	d.want(d.order(a, Buy, Limit, 18500, 10), "", 10, 0)
	if len(d.Account(a).orders) != 0 {
		t.Fatal("own waiting order must be cancelled")
	}
}

func TestStopsWakeEachOther(t *testing.T) {
	d := newDesk(t)
	maker, x, y := d.open(100_000_000, 100), d.open(0, 100), d.open(0, 100)
	for i := range int64(5) {
		d.order(maker, Buy, Limit, 18400-i*100, 10)
	}
	d.want(d.order(x, Sell, Stop, 18300, 10), "", 0, 10)
	d.want(d.order(y, Sell, Stop, 18200, 10), "", 0, 10)
	d.want(d.order(x, Sell, Stop, 19000, 10), BadOrder, 0, 0) // already reached
	// Falls to 18300, that sells down to 18200, and that wakes the second.
	d.want(d.order(x, Sell, Limit, 18300, 15), "", 15, 0)
	if d.Account(y).Shares["SMVR"].Free != 90 || d.Board("SMVR").Last() != 18100 {
		t.Fatal(d.Account(y).Shares["SMVR"], d.Board("SMVR").Last())
	}
}

func TestBigMoveStopsTheMarketForAWhile(t *testing.T) {
	d := newDesk(t)
	a, b := d.open(100_000_000, 100), d.open(0, 100)
	low := d.order(a, Buy, Limit, 16000, 10)
	d.want(d.order(b, Sell, IOC, 16000, 5), "", 5, 0)
	d.want(d.order(b, Sell, IOC, 16000, 5), Halted, 0, 0)
	if r := d.Apply(Command{Time: d.Time, Cancel: &Cancel{Account: a, Order: low.ID}}); r.Cancelled != 1 {
		t.Fatal("cancelling must work during a halt")
	}
	d.Time += haltFor
	d.want(d.order(a, Buy, Limit, 16000, 10), "", 0, 10)
}

func randomCommand(r *rand.Rand, s *State, people int64) Command {
	c := Command{Time: s.Time + r.Int64N(400)}
	a, symbol := 1+r.Int64N(people), Listings[r.IntN(2)].Symbol
	b := s.Board(symbol)
	if r.IntN(5) == 0 {
		c.Cancel = &Cancel{Account: a, Market: symbol}
		if orders := s.Account(a).Orders(); len(orders) > 0 && r.IntN(10) > 0 {
			c.Cancel = &Cancel{Account: a, Order: orders[r.IntN(len(orders))].ID}
		}
		return c
	}
	side, kind := []Side{Buy, Sell}[r.IntN(2)], []Kind{Limit, Limit, Limit, Limit, PostOnly, IOC, FOK, Market, Stop}[r.IntN(9)]
	price := b.last + (r.Int64N(41)-20)*b.Tick*4
	price -= price % b.Tick
	c.Place = &Place{Account: a, Market: symbol, Side: side, Kind: kind, Price: price, Trigger: price, Qty: 1 + r.Int64N(60)}
	return c
}

func opened(people int64) *State {
	s := New()
	for i := range people {
		s.Apply(Command{Time: start, Open: &Open{Token: string(rune('A' + i)), Cash: 3_000_000 + i, Shares: map[string]int64{"SMVR": 300, "RKTA": 20}}})
	}
	return s
}

// Thousands of random orders: after each one every rule must hold.
func TestRulesHoldForAnyOrders(t *testing.T) {
	for seed := range uint64(12) {
		r := rand.New(rand.NewPCG(seed, 1))
		s := opened(8)
		for i := range 4000 {
			c := randomCommand(r, s, 8)
			before := s.Totals()
			if res := s.Apply(c); res.Refusal != "" && s.nextTrade != before.Trades {
				t.Fatal("a refused command must not trade")
			}
			if err := s.Audit(); err != nil {
				t.Fatalf("seed %d, command %d %+v %+v: %v", seed, i, c.Place, c.Cancel, err)
			}
		}
		if s.nextTrade < 300 {
			t.Fatal("too few trades to prove anything:", s.nextTrade)
		}
	}
}

func save(t *testing.T, s *State) []byte {
	data, err := s.Save()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// The same commands give the same bytes, also with saving in the middle.
func TestReplayGivesTheSameState(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 7))
	s := opened(8)
	twin := opened(8)
	for i := range 6000 {
		c := randomCommand(r, s, 8)
		a, b := s.Apply(c), twin.Apply(c)
		if a != b {
			t.Fatal(i, a, b)
		}
		if i%500 == 0 {
			var err error
			if twin, err = Load(save(t, twin)); err != nil {
				t.Fatal(err)
			}
			if err := twin.Audit(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !bytes.Equal(save(t, s), save(t, twin)) {
		t.Fatal("states differ")
	}
}

func BenchmarkOrders(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 1))
	s := opened(20)
	commands := make([]Command, 0, 100_000)
	for range cap(commands) {
		c := randomCommand(r, s, 20)
		s.Apply(c)
		commands = append(commands, c)
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		if i%len(commands) == 0 {
			s = opened(20)
		}
		s.Apply(commands[i%len(commands)])
	}
}
