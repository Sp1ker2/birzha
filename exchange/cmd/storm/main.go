// Storm trades from many accounts and remembers every answer. The exchange may
// be killed meanwhile: at the end each confirmed order must be there, each
// confirmed cancellation must hold, and the money must be equal.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	mathrand "math/rand/v2"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"birzha/exchange/internal/market"
)

type trader struct {
	url, token string
	open       []int64 // confirmed and far from the market, so nobody trades with them
	closed     []int64
	known      map[int64]bool // all that the exchange has told about
	delays     []time.Duration
	commands   int
	lost       int // requests that had to be repeated
	filled     int64
}

func (t *trader) call(method, path string, body, out any) error {
	data, _ := json.Marshal(body)
	r, _ := http.NewRequest(method, t.url+path, bytes.NewReader(data))
	r.Header.Set("Authorization", "Bearer "+t.token)
	r.Header.Set("X-Internal-Key", os.Getenv("INTERNAL_KEY"))
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("%d %s", res.StatusCode, answer)
	}
	return json.Unmarshal(answer, out)
}

func (t *trader) trade(until time.Time, start int64) {
	const symbol = "SMVR"
	for time.Now().Before(until) {
		type order map[string]any
		side := []string{"buy", "sell"}[mathrand.IntN(2)]
		place := []order{
			{"ref": rand.Text(), "market": symbol, "side": "buy", "kind": "limit", "price": start * 6 / 10 / 5 * 5, "qty": 1},
			{"ref": rand.Text(), "market": symbol, "side": side, "kind": "ioc", "price": start/5*5 + int64(mathrand.IntN(41)-20)*5, "qty": 1 + mathrand.IntN(20)},
			{"ref": rand.Text(), "market": symbol, "side": side, "kind": "limit", "price": start/5*5 + int64(mathrand.IntN(41)-20)*5, "qty": 1 + mathrand.IntN(20)},
		}
		var cancel []int64
		if len(t.open) > 60 {
			cancel = append(cancel, t.open[:2]...)
			t.open = t.open[2:]
		}
		var res struct{ Placed, Cancelled []market.Result }
		began := time.Now()
		body := map[string]any{"cancel": cancel, "place": place}
		err := t.call("POST", "/api/orders", body, &res)
		if err == nil {
			t.delays = append(t.delays, time.Since(began))
		}
		// Nobody knows if a request without an answer was done. The same one is
		// sent until there is an answer, and it must not be done twice.
		for try := 0; err != nil; try++ {
			if try > 150 {
				log.Fatal("no answer for too long: ", err)
			}
			t.lost++
			time.Sleep(200 * time.Millisecond)
			err = t.call("POST", "/api/orders", body, &res)
		}
		t.commands += len(place) + len(cancel)
		t.closed = append(t.closed, cancel...)
		if r := res.Placed[0]; r.Resting > 0 {
			t.open = append(t.open, r.ID)
		}
		for _, r := range res.Placed {
			t.known[r.ID] = true
			t.filled += r.Filled
		}
	}
}

func main() {
	url := flag.String("url", "http://exchange:8000", "address of the exchange")
	n := flag.Int("n", 50, "traders")
	seconds := flag.Int("seconds", 15, "how long")
	flag.Parse()
	http.DefaultTransport.(*http.Transport).MaxIdleConnsPerHost = *n

	traders := make([]*trader, *n)
	for i := range traders {
		t := &trader{url: *url, token: rand.Text(), known: map[int64]bool{}}
		traders[i] = t
		var res market.Result
		if err := t.call("POST", "/internal/accounts", map[string]any{"token": t.token, "name": fmt.Sprint("Шторм ", i+1), "cash": int64(1e10), "shares": map[string]int64{"SMVR": 1e6}}, &res); err != nil {
			log.Fatal(err)
		}
	}
	var info struct{ Quotes []struct{ Last int64 } }
	if err := traders[0].call("GET", "/api/markets", nil, &info); err != nil {
		log.Fatal(err)
	}
	until := time.Now().Add(time.Duration(*seconds) * time.Second)
	var all sync.WaitGroup
	for _, t := range traders {
		all.Go(func() { t.trade(until, info.Quotes[0].Last) })
	}
	all.Wait()

	var delays []time.Duration
	commands, lost, confirmed, forgotten, risen, doubled := 0, 0, 0, 0, 0, 0
	var filled int64
	for _, t := range traders {
		var a struct{ Orders []struct{ ID int64 } }
		for try := 0; ; try++ {
			err := t.call("GET", "/api/account", nil, &a)
			if err == nil {
				break
			}
			if try > 100 {
				log.Fatal(err)
			}
			time.Sleep(200 * time.Millisecond)
		}
		now := map[int64]bool{}
		for _, o := range a.Orders {
			now[o.ID] = true
			if !t.known[o.ID] {
				doubled++
			}
		}
		for _, id := range t.open {
			if !now[id] {
				forgotten++
			}
		}
		for _, id := range t.closed {
			if now[id] {
				risen++
			}
		}
		confirmed += len(t.open) + len(t.closed)
		commands += t.commands
		lost += t.lost
		filled += t.filled
		delays = append(delays, t.delays...)
		_ = t.call("POST", "/api/orders", map[string]any{"cancel_all": ""}, &struct{}{})
	}
	var proof market.Totals
	if err := traders[0].call("GET", "/api/proof", nil, &proof); err != nil {
		log.Fatal(err)
	}
	slices.Sort(delays)
	at := func(q float64) time.Duration {
		return delays[int(q*float64(len(delays)-1))].Round(100 * time.Microsecond)
	}
	fmt.Printf("traders %d, commands %d (%d/s), shares traded %d\n", *n, commands, commands / *seconds, filled)
	fmt.Printf("answer after writing to the disk: p50 %v, p95 %v, p99 %v; requests repeated: %d\n", at(.5), at(.95), at(.99), lost)
	fmt.Printf("orders checked one by one: %d, forgotten %d, cancelled but alive %d, done twice %d\n", confirmed, forgotten, risen, doubled)
	fmt.Printf("money given %d = on accounts %d + fees %d; shares equal: %v\n", proof.Granted, proof.Cash, proof.Fees, proof.OK)
	if forgotten+risen+doubled > 0 || !proof.OK || filled == 0 {
		fmt.Println("CHECK FAILED")
		os.Exit(1)
	}
	fmt.Println("CHECK PASSED")
}
