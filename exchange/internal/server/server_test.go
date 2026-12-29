package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"birzha/exchange/internal/market"
)

type client struct {
	t    *testing.T
	url  string
	auth map[string]string
	jar  []*http.Cookie
}

func start(t *testing.T, dir string) (string, func()) {
	t.Helper()
	d := NewDesk()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx, dir) }()
	s := httptest.NewServer(Handler(d, "inside"))
	stop := func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
		s.Close()
	}
	return s.URL, stop
}

func (c *client) call(method, path string, body, out any) int {
	c.t.Helper()
	data, _ := json.Marshal(body)
	r, _ := http.NewRequest(method, c.url+path, bytes.NewReader(data))
	for k, v := range c.auth {
		r.Header.Set(k, v)
	}
	for _, k := range c.jar {
		r.AddCookie(k)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	c.jar = append(c.jar, res.Cookies()...)
	answer, _ := io.ReadAll(res.Body)
	if out != nil && json.Unmarshal(answer, out) != nil {
		c.t.Fatal(string(answer))
	}
	return res.StatusCode
}

type placed struct {
	Placed, Cancelled []market.Result
}

func order(side, kind string, price, qty int64) map[string]any {
	return map[string]any{"market": "SMVR", "side": side, "kind": kind, "price": price, "qty": qty}
}

func robot(t *testing.T, url string) *client {
	c := &client{t: t, url: url, auth: map[string]string{"X-Internal-Key": "inside", "Authorization": "Bearer robot"}}
	if code := c.call("POST", "/internal/accounts", map[string]any{"token": "robot", "name": "Р", "cash": 1e10, "shares": map[string]int64{"SMVR": 1e6}}, nil); code != 200 {
		t.Fatal(code)
	}
	return c
}

func TestTradeIsSeenLiveAndSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	url, stop := start(t, dir)
	maker, person := robot(t, url), &client{t: t, url: url}
	if code := person.call("POST", "/api/session", nil, nil); code != 201 {
		t.Fatal(code)
	}
	header := http.Header{"Cookie": {person.jar[0].Name + "=" + person.jar[0].Value}}
	conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(url, "http")+"/api/live?market=SMVR", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	var p placed
	maker.call("POST", "/api/orders", map[string]any{"place": []any{order("sell", "limit", 18500, 100)}}, &p)
	person.call("POST", "/api/orders", map[string]any{"place": []any{order("buy", "limit", 18500, 30), order("buy", "limit", 18400, 5)}}, &p)
	if p.Placed[0].Filled != 30 || p.Placed[1].Resting != 5 {
		t.Fatalf("%+v", p)
	}

	// The browser follows the book with numbered changes and sees its account.
	book, number, trades, seen := map[int64]int64{}, int64(-1), int64(0), false
	limited, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for book[18500] != 70 || book[18400] != 5 || trades != 30 || !seen {
		_, data, err := conn.Read(limited)
		if err != nil {
			t.Fatal(err, book, trades, seen)
		}
		var m struct {
			bookMessage
			Account accountView `json:"account"`
		}
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		switch m.T {
		case "account":
			seen = m.Account.Shares["SMVR"] != nil && m.Account.Shares["SMVR"].Free == 30 && len(m.Account.Orders) == 1 && len(m.Account.Fills) == 1
		case "book", "diff":
			if number >= 0 && m.N != number+1 {
				t.Fatal("a gap in numbers", number, m.N)
			}
			number = m.N
			for _, l := range append(m.Bids, m.Asks...) {
				book[l[0]] = l[1]
			}
			for _, x := range m.Trades {
				trades += x.Qty
			}
		}
	}
	conn.CloseNow()
	stop()

	url, stop = start(t, dir)
	defer stop()
	person.url = url
	var proof market.Totals
	if person.call("GET", "/api/proof", nil, &proof); !proof.OK || proof.Trades != 1 || proof.Orders != 2 {
		t.Fatalf("%+v", proof)
	}
	if code := person.call("POST", "/api/session", nil, nil); code != 200 {
		t.Fatal("the session must survive:", code)
	}
}

func TestWhoMayDoWhat(t *testing.T) {
	url, stop := start(t, t.TempDir())
	defer stop()
	stranger, person := &client{t: t, url: url}, &client{t: t, url: url}
	for path, want := range map[string]int{"/api/orders": 401, "/api/key": 401, "/internal/accounts": 404, "/internal/history": 404} {
		if code := stranger.call("POST", path, map[string]any{}, nil); code != want {
			t.Error(path, code)
		}
	}
	person.call("POST", "/api/session", nil, nil)
	var key struct{ Key string }
	person.call("POST", "/api/key", nil, &key)
	helper := &client{t: t, url: url, auth: map[string]string{"Authorization": "Bearer " + key.Key}}
	if code := helper.call("POST", "/api/orders", map[string]any{"place": []any{order("buy", "limit", 18000, 1)}}, nil); code != 200 {
		t.Error("the robot must be able to trade", code)
	}
	if helper.call("PUT", "/api/name", map[string]string{"name": "Чужий"}, nil) != 400 || helper.call("POST", "/api/key", nil, nil) != 403 {
		t.Error("the robot must not be able to do anything else")
	}
	person.call("DELETE", "/api/key", nil, nil)
	if code := helper.call("POST", "/api/orders", map[string]any{"cancel_all": ""}, nil); code != 401 {
		t.Error("the key must stop working", code)
	}
	codes := map[int]int{}
	for range 8 {
		codes[person.call("POST", "/api/orders", map[string]any{"cancel": make([]int64, 30)}, nil)]++
	}
	if codes[429] == 0 {
		t.Error("nobody may flood the exchange", codes)
	}
	r, _ := http.NewRequest("POST", url+"/api/session", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if res, err := http.DefaultClient.Do(r); err != nil || res.StatusCode != 403 {
		t.Error("requests from other sites must be refused", err)
	}
}

func TestASlowViewerMayStillAsk(t *testing.T) {
	h, s := newHub(), market.New()
	v := &viewer{market: "SMVR", out: make(chan []byte)} // never reads
	h.join(v, s)
	h.publish(s, 5)
	if len(h.viewers) != 0 {
		t.Fatal("a slow viewer must be sent away")
	}
	h.watch(v, "RKTA", s) // must not write to its closed channel
}
