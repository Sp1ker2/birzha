package robots

import (
	"context"
	"errors"
	"hash/fnv"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"birzha/exchange/internal/market"
	"birzha/exchange/internal/server"
	"birzha/exchange/internal/web"
)

const cash = 5_000_000_00 * 4

var errRefused = errors.New("the key does not work")

// Floor is all that lives next to the exchange. Robots trade through the same
// API as people, only without a network between them.
type Floor struct {
	desk     *server.Desk
	exchange http.Handler
	internal string
	agency   agency
	wait     sync.WaitGroup

	mu      sync.Mutex // of what is below
	world   world
	quotes  map[string]quote
	prices  map[string][]int64 // the last minute, one a second
	pressed time.Time
}

func New(d *server.Desk, exchange http.Handler, internalKey string) *Floor {
	return &Floor{
		desk: d, exchange: exchange, internal: internalKey, agency: agency{jobs: map[string]*Job{}},
		world:  world{map[string]*company{}, rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())), nil},
		quotes: map[string]quote{}, prices: map[string][]int64{},
	}
}

// Open draws the past of the markets that have not traded yet.
func (f *Floor) Open(ctx context.Context) error {
	fresh := map[string]bool{}
	if err := f.desk.View(ctx, func(s *market.State) {
		for _, b := range s.Markets() {
			fresh[b.Symbol] = len(b.Candles(60)) == 0
		}
	}); err != nil {
		return err
	}
	for i, l := range market.Listings {
		if !fresh[l.Symbol] {
			continue
		}
		h := market.History{Market: l.Symbol, Candles: history(l.Start, l.Tick, time.Now().UnixMilli(), 6, uint64(i+1), float64(unit(l)*12))}
		if _, err := f.desk.Do(ctx, market.Command{History: &h}); err != nil {
			return err
		}
	}
	return f.look(ctx, false)
}

// Run lets everybody work until ctx ends.
func (f *Floor) Run(ctx context.Context, jobs []Job) {
	f.every(ctx, 500*time.Millisecond, func(n int) {
		if n%2 == 1 {
			f.live()
		}
		_ = f.look(ctx, n%2 == 1)
	})
	for _, l := range market.Listings {
		for _, r := range team(l) {
			f.wait.Go(func() { f.work(ctx, l, r) })
		}
	}
	for _, j := range jobs {
		f.start(ctx, j)
	}
	f.wait.Wait()
}

func (f *Floor) every(ctx context.Context, pause time.Duration, do func(n int)) {
	f.wait.Go(func() {
		for n := 0; sleep(ctx, pause); n++ {
			do(n)
		}
	})
}

// Jobs are kept between visits.
func (f *Floor) Jobs() []Job { return f.agency.list() }

func (f *Floor) look(ctx context.Context, remember bool) error {
	var in struct{ Quotes []quote }
	if _, err := f.call(ctx, "GET", "/api/markets", "", nil, &in); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, q := range in.Quotes {
		f.quotes[q.Symbol] = q
		if c := f.world.companies[q.Symbol]; c == nil {
			i := slices.IndexFunc(market.Listings, func(l market.Listing) bool { return l.Symbol == q.Symbol })
			f.world.companies[q.Symbol] = &company{start: float64(market.Listings[i].Start), value: float64(q.Last)}
		}
		if remember {
			list := append(f.prices[q.Symbol], q.Last)
			f.prices[q.Symbol] = list[max(0, len(list)-60):]
		}
	}
	return nil
}

// live is the clock of the world: values and accidental news.
func (f *Floor) live() {
	f.mu.Lock()
	defer f.mu.Unlock()
	rng := f.world.rng
	f.world.step(1)
	if rng.Float64() < 1.0/150 {
		l := market.Listings[rng.IntN(len(market.Listings))]
		f.world.happen(l.Symbol, rng.Float64() < 0.5, between(rng, 0.008, 0.03), time.Now().UnixMilli(), false)
	}
}

func (f *Floor) work(ctx context.Context, l market.Listing, r robot) {
	h := fnv.New64()
	h.Write([]byte(r.name))
	rng := rand.New(rand.NewPCG(h.Sum64(), rand.Uint64()))
	token, opened := "robot: "+r.name, false
	pause := r.pause * rng.Float64()
	if r.maker {
		pause = 0 // the book must not be empty when somebody comes
	}
	for sleep(ctx, time.Duration(pause*float64(time.Second))) {
		pause = r.pause * between(rng, 0.7, 1.3)
		f.mu.Lock()
		q := f.quotes[l.Symbol]
		s := seen{Listing: l, last: q.Last, value: f.world.companies[l.Symbol].value * (1 + rng.NormFloat64()*0.0004), history: slices.Clone(f.prices[l.Symbol])}
		f.mu.Unlock()
		if q.Halt != 0 {
			continue
		}
		if !opened {
			body := map[string]any{"token": token, "name": r.name, "cash": cash, "shares": map[string]int64{l.Symbol: r.home}}
			if status, err := f.call(ctx, "POST", "/internal/accounts", "", body, nil); err != nil || status != 200 {
				pause = 2
				continue
			}
			opened = true
		}
		own, err := f.account(ctx, token)
		if err != nil {
			opened, pause = false, 2
			continue
		}
		s.shares = own.Shares[l.Symbol].Free + own.Shares[l.Symbol].Held
		orders := r.decide(&s, rng)
		body := map[string]any{"place": orders}
		if r.maker || len(own.Orders) > 25 {
			body["cancel_all"] = l.Symbol
		} else if len(orders) == 0 {
			continue
		}
		_, _ = f.call(ctx, "POST", "/api/orders", token, body, nil)
	}
}

func (f *Floor) start(ctx context.Context, j Job) bool {
	if !f.agency.hire(&j) {
		return false
	}
	f.wait.Go(func() {
		for {
			if errors.Is(f.serve(ctx, &j), errRefused) { // the person took the key back
				f.agency.fire(&j)
				return
			}
			if !sleep(ctx, 2*time.Second) {
				return
			}
		}
	})
	return true
}

// serve is one look of a hired robot at its market.
func (f *Floor) serve(ctx context.Context, shared *Job) error {
	own, err := f.account(ctx, shared.Key)
	if err != nil {
		return err
	}
	j := *shared
	j.Shares = min(j.Shares, own.Shares[j.Market].Free) // the person could sell some
	candles, err := f.candles(ctx, j.Market, j.Step, 700)
	if err != nil {
		return err
	}
	before := j.Candle
	if o := j.decide(candles); o != nil {
		var out struct{ Placed []market.Result }
		status, err := f.call(ctx, "POST", "/api/orders", j.Key, map[string]any{"place": []*order{o}}, &out)
		if err != nil || status != 200 || len(out.Placed) != 1 {
			return errors.Join(err, errors.New("no answer"))
		}
		if out.Placed[0].Refusal != "" {
			j.Candle = before // try again: the market may be halted
		}
		if o.Side == market.Buy {
			j.Shares += out.Placed[0].Filled
		} else {
			j.Shares -= out.Placed[0].Filled
		}
	}
	f.agency.mu.Lock()
	*shared = j
	f.agency.mu.Unlock()
	return nil
}

func (f *Floor) account(ctx context.Context, token string) (*account, error) {
	var a account
	status, err := f.call(ctx, "GET", "/api/account", token, nil, &a)
	if err == nil && status != 200 {
		err = errRefused
	}
	return &a, err
}

func (f *Floor) candles(ctx context.Context, symbol string, step, n int) ([]market.Candle, error) {
	var out []market.Candle
	_, err := f.call(ctx, "GET", "/api/candles?market="+symbol+"&step="+strconv.Itoa(step)+"&n="+strconv.Itoa(n), "", nil, &out)
	return out, err
}

// call is a request without a network. Requests with the key of a visitor go
// without our own one, so the usual limits hold for them.
func (f *Floor) call(ctx context.Context, method, path, token string, body, out any) (int, error) {
	headers := map[string]string{}
	if token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	f.agency.mu.Lock()
	if f.agency.jobs[token] == nil {
		headers["X-Internal-Key"] = f.internal
	}
	f.agency.mu.Unlock()
	return web.Call(ctx, f.exchange, method, path, headers, body, out)
}

func sleep(ctx context.Context, pause time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(pause):
		return true
	}
}

// --- what visitors ask for

// Plan is a rule and where to use it.
type Plan struct {
	Market   string             `json:"market"`
	Strategy string             `json:"strategy"`
	Params   map[string]float64 `json:"params"`
	Step     int                `json:"step"`
}

func (p *Plan) check() error {
	if !known(p.Market) {
		return web.Fail(404, "no_market", "no such market")
	}
	if p.Step == 0 {
		p.Step = 60
	}
	if _, err := target(p.Strategy, p.Params, []float64{1, 1, 1}); err != nil || !slices.Contains(market.Steps, p.Step) {
		return web.Fail(422, "bad_params", "bad parameters")
	}
	return nil
}

func known(symbol string) bool {
	return slices.ContainsFunc(market.Listings, func(l market.Listing) bool { return l.Symbol == symbol })
}

// Handler answers to /robots/. Hired robots work until ctx ends.
func (f *Floor) Handler(ctx context.Context) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /robots/news", web.Handler(func(*http.Request) (int, any, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		list := append([]News{}, f.world.news...)
		slices.Reverse(list)
		return 200, list, nil
	}))
	mux.Handle("POST /robots/news", web.Handler(f.press))
	mux.Handle("POST /robots/backtest", web.Handler(func(r *http.Request) (int, any, error) {
		var p Plan
		if err := web.Read(r, &p); err != nil {
			return 0, nil, err
		}
		if err := p.check(); err != nil {
			return 0, nil, err
		}
		candles, err := f.candles(r.Context(), p.Market, p.Step, 3000)
		if err != nil {
			return 0, nil, err
		}
		if len(candles) < 50 {
			return 0, nil, web.Fail(409, "early", "too little history")
		}
		report, err := backtest(p.Strategy, p.Params, candles)
		return 200, report, err
	}))
	mux.Handle("POST /robots/hire", web.Handler(func(r *http.Request) (int, any, error) {
		var j struct {
			Plan
			Key   string `json:"key"`
			Money int64  `json:"money"`
		}
		if err := web.Read(r, &j); err != nil {
			return 0, nil, err
		}
		if err := j.check(); err != nil {
			return 0, nil, err
		}
		if len(j.Key) < 20 || len(j.Key) > 64 || j.Money < 1_000_00 || j.Money > 1_000_000_00 {
			return 0, nil, web.Fail(422, "bad_params", "bad key or money")
		}
		if _, err := f.account(r.Context(), j.Key); err != nil {
			return 0, nil, web.Fail(403, "key", "the key does not work")
		}
		if !f.start(ctx, Job{Plan: j.Plan, Key: j.Key, Money: j.Money}) {
			return 0, nil, web.Fail(409, "busy", "too many robots")
		}
		return 201, map[string]bool{"ok": true}, nil
	}))
	return mux
}

// press lets a visitor make the news. Big enough to stop the trading sometimes.
func (f *Floor) press(r *http.Request) (int, any, error) {
	var in struct {
		Market string `json:"market"`
		Good   bool   `json:"good"`
	}
	if err := web.Read(r, &in); err != nil {
		return 0, nil, err
	}
	if !known(in.Market) {
		return 0, nil, web.Fail(404, "no_market", "no such market")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if time.Since(f.pressed) < 15*time.Second {
		return 0, nil, web.Fail(429, "wait", "the market is still upset")
	}
	f.pressed = time.Now()
	return 200, f.world.happen(in.Market, in.Good, between(f.world.rng, 0.05, 0.13), time.Now().UnixMilli(), true), nil
}
