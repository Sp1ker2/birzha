// Package server lets people and robots reach the exchange.
package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"time"

	"birzha/exchange/internal/journal"
	"birzha/exchange/internal/market"
)

const (
	batch     = 512
	flush     = 100 * time.Millisecond
	rotateAt  = 200_000 // commands between saved states
	bookDepth = 40
)

type request struct {
	commands []market.Command
	view     func(*market.State)
	done     chan []market.Result
}

// Desk owns the state: only its goroutine touches it, so there are no locks.
// Commands that came while the disk was busy are written together.
type Desk struct {
	requests chan request
	hub      *hub
	stopped  chan struct{}
}

func NewDesk() *Desk {
	return &Desk{requests: make(chan request, 4096), hub: newHub(), stopped: make(chan struct{})}
}

var errStopped = errors.New("the exchange is stopping")

func (d *Desk) send(ctx context.Context, r request) ([]market.Result, error) {
	r.done = make(chan []market.Result, 1)
	select {
	case d.requests <- r:
	case <-d.stopped:
		return nil, errStopped
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case results := <-r.done:
		return results, nil
	case <-d.stopped:
		return nil, errStopped
	}
}

// Do applies commands one after another. When it returns, they are on the disk.
func (d *Desk) Do(ctx context.Context, commands ...market.Command) ([]market.Result, error) {
	return d.send(ctx, request{commands: commands})
}

// View reads the state. The function must not keep references to it.
func (d *Desk) View(ctx context.Context, view func(*market.State)) error {
	_, err := d.send(ctx, request{view: view})
	return err
}

// Run works until ctx is cancelled. An error of the disk stops the exchange:
// it is better to be closed than to forget a deal.
func (d *Desk) Run(ctx context.Context, dir string) error {
	started := time.Now()
	j, s, err := journal.Open(dir)
	if err == nil {
		err = s.Audit()
	}
	if err != nil {
		close(d.stopped)
		return err
	}
	slog.Info("state is ready", "commands", s.Seq, "took", time.Since(started).Round(time.Millisecond).String())
	return d.RunOn(ctx, s, j)
}

// Log keeps commands. The server has a journal on the disk.
type Log interface {
	Append(market.Command) error
	Sync() error
	Rotate(*market.State) error
	Close() error
}

// NoLog forgets everything: for the browser version, which has no disk.
type NoLog struct{}

func (NoLog) Append(market.Command) error { return nil }
func (NoLog) Sync() error                 { return nil }
func (NoLog) Rotate(*market.State) error  { return nil }
func (NoLog) Close() error                { return nil }

// RunOn is Run with a ready state and any log.
func (d *Desk) RunOn(ctx context.Context, s *market.State, j Log) error {
	defer close(d.stopped)
	rotated := s.Seq
	tick := time.NewTicker(flush)
	defer tick.Stop()
	type answer struct {
		done    chan []market.Result
		results []market.Result
	}
	var answers []answer
	for n := 0; ; {
		select {
		case <-ctx.Done():
			return errors.Join(j.Sync(), j.Rotate(s), j.Close())
		case <-tick.C:
			n++
			d.hub.publish(s, n)
			if s.Seq-rotated >= rotateAt {
				if err := j.Rotate(s); err != nil {
					return err
				}
				rotated = s.Seq
			}
		case r := <-d.requests:
			answers = answers[:0]
			for count := 0; ; {
				results := make([]market.Result, len(r.commands))
				for i, c := range r.commands {
					c.Time = max(time.Now().UnixMilli(), s.Time)
					if err := j.Append(c); err != nil {
						return err
					}
					results[i] = s.Apply(c)
				}
				if r.view != nil {
					r.view(s)
				}
				answers = append(answers, answer{r.done, results})
				count += len(r.commands)
				if count >= batch || len(d.requests) == 0 {
					break
				}
				r = <-d.requests
			}
			if err := j.Sync(); err != nil {
				return err
			}
			for _, a := range answers {
				a.done <- a.results
			}
		}
	}
}

// --- what is sent to browsers

type quote struct {
	Symbol string `json:"symbol"`
	Last   int64  `json:"last"`
	Day    int64  `json:"day"` // the price a day ago
	Bid    int64  `json:"bid"`
	Ask    int64  `json:"ask"`
	Halt   int64  `json:"halt,omitempty"`
}

func quotes(s *market.State) []quote {
	var out []quote
	for _, b := range s.Markets() {
		q := quote{Symbol: b.Symbol, Last: b.Last(), Day: b.Start}
		if b.HaltUntil() > time.Now().UnixMilli() {
			q.Halt = b.HaltUntil()
		}
		if l := b.Depth(market.Buy, 1); len(l) > 0 {
			q.Bid = l[0][0]
		}
		if l := b.Depth(market.Sell, 1); len(l) > 0 {
			q.Ask = l[0][0]
		}
		hours := b.Candles(3600)
		if i, _ := slices.BinarySearchFunc(hours, time.Now().UnixMilli()-86_400_000, func(c market.Candle, t int64) int { return cmp.Compare(c.Time, t) }); i < len(hours) {
			q.Day = hours[i].Open
		}
		out = append(out, q)
	}
	return out
}

type orderView struct {
	market.Order
	Market string `json:"market"`
}
type accountView struct {
	ID     int64                      `json:"id"`
	Name   string                     `json:"name"`
	Cash   int64                      `json:"cash"`
	Held   int64                      `json:"held"`
	Worth  int64                      `json:"worth"`
	Fees   int64                      `json:"fees"`
	Robot  bool                       `json:"robot"` // a robot may trade for the account
	Shares map[string]*market.Holding `json:"shares"`
	Orders []orderView                `json:"orders"`
	Fills  []market.Fill              `json:"fills"` // newest first
}

func viewAccount(a *market.Account) accountView {
	v := accountView{ID: a.ID, Name: a.Name, Cash: a.Cash, Held: a.Held, Worth: a.Worth, Fees: a.Fees, Robot: a.Key != "", Shares: map[string]*market.Holding{}, Orders: []orderView{}, Fills: []market.Fill{}}
	for symbol, h := range a.Shares {
		copied := *h
		v.Shares[symbol] = &copied
	}
	for _, o := range a.Orders() {
		v.Orders = append(v.Orders, orderView{*o, o.Symbol()})
	}
	for _, f := range slices.Backward(a.Fills) {
		if len(v.Fills) == 50 {
			break
		}
		v.Fills = append(v.Fills, f)
	}
	return v
}

func encode(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err) // only own types come here
	}
	return data
}
