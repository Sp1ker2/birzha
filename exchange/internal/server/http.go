package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	mathrand "math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/coder/websocket"
	"golang.org/x/time/rate"

	"birzha/exchange/internal/market"
	"birzha/exchange/internal/web"
)

const (
	cookie     = "birzha"
	startCash  = 1_000_000_00
	maxViewers = 5000
)

type api struct {
	desk     *Desk
	internal string // the key of our own robots
	mu       sync.Mutex
	limits   map[int64]*rate.Limiter
	viewers  int
}

func Handler(d *Desk, internalKey string) http.Handler {
	a := &api{desk: d, internal: internalKey, limits: map[int64]*rate.Limiter{}}
	mux := http.NewServeMux()
	handle := func(pattern string, h web.Handler) { mux.Handle(pattern, h) }
	handle("GET /healthz", func(r *http.Request) (int, any, error) { return 200, "ok", d.View(r.Context(), func(*market.State) {}) })
	mux.HandleFunc("POST /api/session", a.session)
	handle("GET /api/markets", a.markets)
	handle("GET /api/candles", a.candles)
	handle("GET /api/leaders", a.leaders)
	handle("GET /api/proof", a.proof)
	handle("GET /api/account", a.account)
	handle("POST /api/orders", a.orders)
	handle("PUT /api/name", a.rename)
	handle("POST /api/key", a.newKey)
	handle("DELETE /api/key", a.dropKey)
	mux.HandleFunc("GET /api/live", a.live)
	// nginx does not let these out.
	handle("POST /internal/accounts", a.inside(a.openRobot))
	handle("POST /internal/history", a.inside(a.history))
	return http.NewCrossOriginProtection().Handler(mux)
}

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func secret(r *http.Request) (value string, robot bool) {
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return token, true
	}
	if c, err := r.Cookie(cookie); err == nil {
		return c.Value, false
	}
	return "", false
}

// who finds the account. A robot that trades for a person has its own key.
func (a *api) who(r *http.Request) (id int64, robot bool, err error) {
	value, robot := secret(r)
	if value != "" {
		h := hash(value)
		err = a.desk.View(r.Context(), func(s *market.State) { id = s.ByToken(h) })
	}
	if err == nil && id == 0 {
		err = web.Fail(401, "no_session", "open a session first")
	}
	return id, robot, err
}

var names = []string{"Осторожный", "Быстрый", "Хитрый", "Спокойный", "Упрямый", "Весёлый", "Мудрый", "Смелый"}
var beasts = []string{"барсук", "филин", "хомяк", "бобр", "лис", "енот", "кит", "зубр"}

func (a *api) session(w http.ResponseWriter, r *http.Request) {
	web.Handler(func(r *http.Request) (int, any, error) {
		if id, robot, err := a.who(r); err == nil && !robot {
			return 200, map[string]int64{"id": id}, nil
		}
		token := rand.Text()
		name := names[mathrand.IntN(len(names))] + " " + beasts[mathrand.IntN(len(beasts))]
		res, err := a.desk.Do(r.Context(), market.Command{Open: &market.Open{Token: hash(token), Name: name, Cash: startCash}})
		if err != nil {
			return 0, nil, err
		}
		if res[0].Refusal != "" {
			return 0, nil, web.Fail(503, string(res[0].Refusal), "no more accounts")
		}
		http.SetCookie(w, &http.Cookie{Name: cookie, Value: token, Path: "/api", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: 180 * 86400})
		return 201, map[string]int64{"id": res[0].ID}, nil
	}).ServeHTTP(w, r)
}

func (a *api) markets(r *http.Request) (int, any, error) {
	var q []quote
	err := a.desk.View(r.Context(), func(s *market.State) { q = quotes(s) })
	return 200, map[string]any{"markets": market.Listings, "quotes": q}, err
}

func (a *api) candles(r *http.Request) (int, any, error) {
	step, _ := strconv.Atoi(r.URL.Query().Get("step"))
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	if n <= 0 || n > 3000 {
		n = 500
	}
	var out []market.Candle
	err := a.desk.View(r.Context(), func(s *market.State) {
		if b := s.Board(r.URL.Query().Get("market")); b != nil {
			list := b.Candles(step)
			out = append([]market.Candle{}, list[max(0, len(list)-n):]...)
		}
	})
	if err == nil && out == nil {
		err = web.Fail(404, "no_market", "no such market")
	}
	return 200, out, err
}

func (a *api) leaders(r *http.Request) (int, any, error) {
	var out []market.Leader
	err := a.desk.View(r.Context(), func(s *market.State) { out = s.Leaders(20) })
	return 200, out, err
}

func (a *api) proof(r *http.Request) (int, any, error) {
	var t market.Totals
	err := a.desk.View(r.Context(), func(s *market.State) { t = s.Totals() })
	return 200, t, err
}

func (a *api) account(r *http.Request) (int, any, error) {
	id, _, err := a.who(r)
	if err != nil {
		return 0, nil, err
	}
	var v accountView
	err = a.desk.View(r.Context(), func(s *market.State) { v = viewAccount(s.Account(id)) })
	return 200, v, err
}

type orderInput struct {
	Market  string      `json:"market"`
	Side    market.Side `json:"side"`
	Kind    market.Kind `json:"kind"`
	Price   int64       `json:"price"`
	Trigger int64       `json:"trigger"`
	Qty     int64       `json:"qty"`
	Ref     string      `json:"ref"`
}

// orders cancels and then places, in one go: a robot replaces its quotes
// without a moment when both the old and the new ones are in the book.
func (a *api) orders(r *http.Request) (int, any, error) {
	id, _, err := a.who(r)
	if err != nil {
		return 0, nil, err
	}
	var in struct {
		Cancel    []int64      `json:"cancel"`
		CancelAll *string      `json:"cancel_all"` // a market, or "" for all of them
		Place     []orderInput `json:"place"`
	}
	if err := web.Read(r, &in); err != nil {
		return 0, nil, err
	}
	n := len(in.Cancel) + len(in.Place)
	if n > 100 {
		return 0, nil, web.Fail(400, "too_many", "at most 100 commands at once")
	}
	if !a.ours(r) && !a.limit(id).AllowN(time.Now(), max(1, n)) {
		return 0, nil, web.Fail(429, "too_often", "too many orders, wait a second")
	}
	var commands []market.Command
	if in.CancelAll != nil {
		commands = append(commands, market.Command{Cancel: &market.Cancel{Account: id, Market: *in.CancelAll}})
	}
	for _, order := range in.Cancel {
		if order > 0 { // zero would mean all of them
			commands = append(commands, market.Command{Cancel: &market.Cancel{Account: id, Order: order}})
		}
	}
	first := len(commands)
	for _, o := range in.Place {
		commands = append(commands, market.Command{Place: &market.Place{Account: id, Market: o.Market, Side: o.Side, Kind: o.Kind, Price: o.Price, Trigger: o.Trigger, Qty: o.Qty, Ref: o.Ref}})
	}
	res, err := a.desk.Do(r.Context(), commands...)
	if err != nil {
		return 0, nil, err
	}
	return 200, map[string]any{"cancelled": res[:first], "placed": res[first:]}, nil
}

func (a *api) limit(id int64) *rate.Limiter {
	a.mu.Lock()
	defer a.mu.Unlock()
	l := a.limits[id]
	if l == nil {
		l = rate.NewLimiter(20, 100)
		a.limits[id] = l
	}
	return l
}

func (a *api) rename(r *http.Request) (int, any, error) {
	id, robot, err := a.who(r)
	if err != nil {
		return 0, nil, err
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := web.Read(r, &in); err != nil {
		return 0, nil, err
	}
	name := strings.TrimSpace(in.Name)
	bad := strings.ContainsFunc(name, func(c rune) bool { return !unicode.IsPrint(c) })
	if n := len([]rune(name)); robot || bad || n < 2 || n > 24 {
		return 0, nil, web.Fail(400, "bad_name", "from 2 to 24 letters")
	}
	_, err = a.desk.Do(r.Context(), market.Command{Rename: &market.Rename{Account: id, Name: name}})
	return 200, map[string]string{"name": name}, err
}

// newKey lets a robot trade. It can only place and cancel orders: names and
// keys need the cookie.
func (a *api) newKey(r *http.Request) (int, any, error)  { return a.setKey(r, rand.Text()) }
func (a *api) dropKey(r *http.Request) (int, any, error) { return a.setKey(r, "") }
func (a *api) setKey(r *http.Request, key string) (int, any, error) {
	id, robot, err := a.who(r)
	if err != nil {
		return 0, nil, err
	}
	if robot {
		return 0, nil, web.Fail(403, "forbidden", "a robot cannot give keys")
	}
	c := market.Key{Account: id}
	if key != "" {
		c.Token = hash(key)
	}
	_, err = a.desk.Do(r.Context(), market.Command{Key: &c})
	return 200, map[string]string{"key": key}, err
}

// --- our own robots

func (a *api) ours(r *http.Request) bool {
	given := r.Header.Get("X-Internal-Key")
	return a.internal != "" && subtle.ConstantTimeCompare([]byte(given), []byte(a.internal)) == 1
}

func (a *api) inside(next web.Handler) web.Handler {
	return func(r *http.Request) (int, any, error) {
		if !a.ours(r) {
			return 0, nil, web.Fail(404, "not_found", "not found")
		}
		return next(r)
	}
}

func (a *api) openRobot(r *http.Request) (int, any, error) {
	var in struct {
		Token  string           `json:"token"`
		Name   string           `json:"name"`
		Cash   int64            `json:"cash"`
		Shares map[string]int64 `json:"shares"`
	}
	if err := web.Read(r, &in); err != nil {
		return 0, nil, err
	}
	res, err := a.desk.Do(r.Context(), market.Command{Open: &market.Open{Token: hash(in.Token), Name: in.Name, Robot: true, Cash: in.Cash, Shares: in.Shares}})
	if err != nil {
		return 0, nil, err
	}
	if res[0].Refusal != "" && res[0].Refusal != market.NameTaken {
		return 0, nil, web.Fail(400, string(res[0].Refusal), "refused")
	}
	return 200, res[0], nil // opening twice gives the same account
}

func (a *api) history(r *http.Request) (int, any, error) {
	var h market.History
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8<<20)).Decode(&h); err != nil {
		return 0, nil, web.Fail(400, "bad_json", err.Error())
	}
	res, err := a.desk.Do(r.Context(), market.Command{History: &h})
	if err != nil {
		return 0, nil, err
	}
	return 200, res[0], nil
}

// --- live

func (a *api) live(w http.ResponseWriter, r *http.Request) {
	id, _, err := a.who(r)
	if err != nil {
		id = 0 // anybody may watch
	}
	a.mu.Lock()
	full := a.viewers >= maxViewers
	if !full {
		a.viewers++
	}
	a.mu.Unlock()
	if full {
		http.Error(w, "full", http.StatusServiceUnavailable)
		return
	}
	defer func() {
		a.mu.Lock()
		a.viewers--
		a.mu.Unlock()
	}()
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 10)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	v := &viewer{market: r.URL.Query().Get("market"), account: id, out: make(chan []byte, 64)}
	if a.desk.View(ctx, func(s *market.State) { a.desk.hub.join(v, s) }) != nil {
		conn.Close(websocket.StatusTryAgainLater, "stopping")
		return
	}
	defer func() {
		_ = a.desk.View(context.Background(), func(*market.State) { a.desk.hub.leave(v) })
	}()
	go func() {
		defer cancel()
		for {
			// The only thing a viewer says is which market to show.
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var m struct {
				Market string `json:"market"`
			}
			if json.Unmarshal(data, &m) != nil || a.desk.View(ctx, func(s *market.State) { a.desk.hub.watch(v, m.Market, s) }) != nil {
				return
			}
		}
	}()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case data, ok := <-v.out:
			if !ok {
				conn.Close(websocket.StatusTryAgainLater, "too slow")
				return
			}
			limited, done := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Write(limited, websocket.MessageText, data)
			done()
			if err != nil {
				return
			}
		case <-ping.C:
			limited, done := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(limited)
			done()
			if err != nil {
				return
			}
		case <-a.desk.stopped:
			conn.Close(websocket.StatusGoingAway, "stopping")
			return
		case <-ctx.Done():
			return
		}
	}
}
