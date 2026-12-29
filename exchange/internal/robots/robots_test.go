package robots

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"birzha/exchange/internal/market"
	"birzha/exchange/internal/server"
	"birzha/exchange/internal/web"
)

func candles(opens, closes []int64) []market.Candle {
	out := make([]market.Candle, len(closes))
	for i, c := range closes {
		out[i] = market.Candle{Time: int64(i) * 60_000, Open: opens[i], High: max(opens[i], c), Low: min(opens[i], c), Close: c, Volume: 1}
	}
	return out
}

// The file is made by the laboratory in Python.
func TestSameLaboratoryAsInPython(t *testing.T) {
	data, err := os.ReadFile("testdata/lab.json")
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Opens, Closes []int64
		Cases         []struct {
			Strategy string
			Params   map[string]float64
			Report   Report
		}
	}
	if err := json.Unmarshal(data, &saved); err != nil || len(saved.Cases) < 4 {
		t.Fatal(err, len(saved.Cases))
	}
	for _, c := range saved.Cases {
		got, err := backtest(c.Strategy, c.Params, candles(saved.Opens, saved.Closes))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.Time, c.Report.Time) || !slices.Equal(got.Trades, c.Report.Trades) || got.Deals != c.Report.Deals || !reflect.DeepEqual(got.Wins, c.Report.Wins) {
			t.Errorf("%s: other deals: %d, not %d", c.Strategy, got.Deals, c.Report.Deals)
		}
		numbers := func(r *Report) []float64 {
			return slices.Concat(r.Equity, r.Hold, r.Halves[:], []float64{r.Profit, r.HoldProfit, r.Drawdown, r.Costs})
		}
		for i, want := range numbers(&c.Report) {
			if math.Abs(numbers(got)[i]-want) > 0.0011 {
				t.Fatalf("%s: number %d is %v, not %v", c.Strategy, i, numbers(got)[i], want)
			}
		}
	}
}

func TestStrategyDoesNotSeeTheFuture(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 3))
	prices, at := make([]float64, 600), 10_000.0
	for i := range prices {
		at *= math.Exp(0.003 * rng.NormFloat64())
		prices[i] = at
	}
	for name, params := range map[string]map[string]float64{"crossing": {"fast": 5, "slow": 20}, "bounce": {"period": 20, "width": 1.5}, "breakout": {"period": 20, "stop": 10}} {
		full, err := target(name, params, prices)
		if err != nil || !slices.Contains(full, true) || !slices.Contains(full, false) {
			t.Fatal(name, err)
		}
		for _, n := range []int{1, 30, 299, 500} {
			if part, _ := target(name, params, prices[:n]); !slices.Equal(part, full[:n]) {
				t.Error(name, n)
			}
		}
	}
}

func TestBadParameters(t *testing.T) {
	for _, p := range []map[string]float64{{}, {"fast": 5}, {"fast": 5, "slow": 9999}, {"fast": math.NaN(), "slow": 20}, {"fast": 5, "slow": 20, "x": 1}} {
		if _, err := target("crossing", p, []float64{1}); err == nil {
			t.Error(p)
		}
	}
}

func TestHistoryIsConsistent(t *testing.T) {
	made := history(18420, 5, 1_800_000_000_000, 6, 1, 50)
	if len(made[60]) != 3000 || len(made[3600]) != 144 {
		t.Fatal(len(made[60]), len(made[3600]))
	}
	for step, list := range made {
		for i, c := range list {
			if i > 0 && c.Time-list[i-1].Time != int64(step)*1000 || c.Low > min(c.Open, c.Close) || c.High < max(c.Open, c.Close) || c.Low%5 != 0 || c.Volume <= 0 {
				t.Fatal(step, i, c)
			}
		}
	}
	last, hour := made[3600][143], int64(0)
	for _, m := range made[60][2940:] {
		hour += m.Volume
	}
	if hour != last.Volume || last.Close != 18420 {
		t.Error(hour, last)
	}
}

func TestHiredRobotWaitsForTheCandleToFinish(t *testing.T) {
	j := Job{Plan: Plan{"SMVR", "crossing", map[string]float64{"fast": 2, "slow": 3}, 60}, Money: 100_000_00}
	growing := []int64{100_00, 100_00, 100_00, 110_00}
	if j.decide(candles(growing, growing)) != nil {
		t.Fatal("the growth is in the unfinished candle")
	}
	growing = append(growing, 111_00)
	if o := j.decide(candles(growing, growing)); o == nil || o.Side != market.Buy || o.Qty != 100_000_00/(111_00*106/100) {
		t.Fatal(o)
	}
	j.Shares, j.Candle = 7, 0
	falling := []int64{100_00, 90_00, 80_00, 70_00}
	if o := j.decide(candles(falling, falling)); o == nil || o.Side != market.Sell || o.Qty != 7 {
		t.Fatal(o)
	}
}

func TestInformedTradesTowardsTheValueAndNotBeyond(t *testing.T) {
	s := seen{Listing: market.Listings[0], last: 18420, value: 19000}
	if o := informed(10)(&s, nil); len(o) != 1 || o[0].Side != market.Buy || o[0].Price != 19000 {
		t.Error(o)
	}
	s.value = 18421
	if o := informed(10)(&s, nil); o != nil {
		t.Error(o)
	}
}

// Five minutes of the whole floor: in the clock of the test they are over at once.
func TestTheFloorLives(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		d, state := server.NewDesk(), market.New()
		done := make(chan error, 1)
		go func() { done <- d.RunOn(ctx, state, server.NoLog{}) }()
		api := server.Handler(d, "inside")
		f := New(d, api, "inside")
		if err := f.Open(ctx); err != nil {
			t.Fatal(err)
		}
		ended := make(chan struct{})
		go func() { f.Run(ctx, nil); close(ended) }()
		time.Sleep(time.Second)
		d.View(ctx, func(s *market.State) {
			if b := s.Board("SMVR"); len(b.Depth(market.Buy, 9)) < 5 || len(b.Depth(market.Sell, 9)) < 5 {
				t.Error("the book must be there at once")
			}
		})

		// A person hires a robot, and it leaves when the key is taken back.
		opened, err := d.Do(ctx, market.Command{Open: &market.Open{Token: "x", Name: "Людина", Cash: 1_000_000_00}})
		if err != nil {
			t.Fatal(err)
		}
		const key = "a key of the person, long enough"
		person := opened[0].ID
		d.Do(ctx, market.Command{Key: &market.Key{Account: person, Token: fmt.Sprintf("%x", sha256.Sum256([]byte(key)))}})
		hire := map[string]any{"market": "SMVR", "strategy": "bounce", "params": map[string]float64{"period": 5, "width": 0.5}, "step": 10, "key": key, "money": 100_000_00}
		if status := ask(t, f, ctx, "POST", "/robots/hire", hire); status != 201 {
			t.Fatal(status)
		}
		if status := ask(t, f, ctx, "POST", "/robots/hire", hire); status != 409 {
			t.Error("the same robot cannot be hired twice", status)
		}
		last := func() (price float64) {
			d.View(ctx, func(s *market.State) { price = float64(s.Board("RKTA").Last()) })
			return price
		}
		before := last()
		if ask(t, f, ctx, "POST", "/robots/news", map[string]any{"market": "RKTA", "good": false}) != 200 || ask(t, f, ctx, "POST", "/robots/news", map[string]any{"market": "RKTA", "good": false}) != 429 {
			t.Error("news once in 15 seconds")
		}
		time.Sleep(time.Minute)
		if now := last(); now > before*0.98 {
			t.Error("bad news must push the price down", before, now)
		}
		time.Sleep(4 * time.Minute)
		d.View(ctx, func(s *market.State) {
			if len(f.Jobs()) != 1 || s.Account(person).Traded == 0 {
				t.Error("the hired robot must trade", f.Jobs())
			}
		})
		d.Do(ctx, market.Command{Key: &market.Key{Account: person}})
		time.Sleep(5 * time.Second)
		if len(f.Jobs()) != 0 {
			t.Error("the robot must leave with its key")
		}
		if status := ask(t, f, ctx, "POST", "/robots/backtest", map[string]any{"market": "SMVR", "strategy": "crossing", "params": map[string]float64{"fast": 20, "slow": 100}, "step": 60}); status != 200 {
			t.Error(status)
		}
		stop()
		<-ended
		<-done
		if err := state.Audit(); err != nil {
			t.Error(err)
		}
		if trades := state.Totals().Trades; trades < 1000 {
			t.Error("too quiet:", trades)
		}
	})
}

func ask(t *testing.T, f *Floor, ctx context.Context, method, path string, body any) int {
	t.Helper()
	status, _ := web.Call(ctx, f.Handler(ctx), method, path, nil, body, nil)
	return status
}

func TestSavedExchangeGetsNamesOfToday(t *testing.T) {
	s := market.New()
	add := func(token, name string) int64 {
		return s.Apply(market.Command{Open: &market.Open{Token: token, Name: name, Cash: 100}}).ID
	}
	maker := add(hashed("robot: Меняла Самовар"), "Меняла Самовар")
	crowd := add(hashed("robot: Толпа Парус"), "Толпа Парус")
	guest, person := add("guest", "Весёлый хомяк"), add("person", "Самовар")
	data, err := s.Save()
	if err != nil {
		t.Fatal(err)
	}
	after, err := market.Load(Renamed(data))
	if err != nil {
		t.Fatal(err)
	}
	for id, name := range map[int64]string{maker: "Міняйло Смачновар", crowd: "Юрба Парус", guest: "Веселий хом’як", person: "Самовар"} {
		if got := after.Account(id).Name; got != name {
			t.Errorf("%q instead of %q", got, name)
		}
	}
	if after.ByToken(hashed(key("Міняйло Смачновар"))) != maker || after.ByToken(hashed(key("Юрба Парус"))) != crowd {
		t.Error("the robots must find their accounts")
	}
}
