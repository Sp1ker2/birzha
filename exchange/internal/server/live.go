package server

import (
	"context"
	"encoding/json"
	"time"

	"github.com/coder/websocket"

	"birzha/exchange/internal/market"
)

// Pipe carries live messages: over a WebSocket, or inside a page.
type Pipe struct {
	Read  func() ([]byte, error)
	Write func([]byte) error
	Ping  func() error
}

// Follow sends everything new about the market and the account until one of
// the sides stops. It returns what to say on closing, if there is anything.
func (d *Desk) Follow(ctx context.Context, account int64, symbol string, p Pipe) (websocket.StatusCode, string) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	v := &viewer{market: symbol, account: account, out: make(chan []byte, 64)}
	if d.View(ctx, func(s *market.State) { d.hub.join(v, s) }) != nil {
		return websocket.StatusTryAgainLater, "stopping"
	}
	defer func() {
		_ = d.View(context.Background(), func(*market.State) { d.hub.leave(v) })
	}()
	go func() {
		defer cancel()
		for {
			// The only thing a viewer says is which market to show.
			data, err := p.Read()
			if err != nil {
				return
			}
			var m struct {
				Market string `json:"market"`
			}
			if json.Unmarshal(data, &m) != nil || d.View(ctx, func(s *market.State) { d.hub.watch(v, m.Market, s) }) != nil {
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
				return websocket.StatusTryAgainLater, "too slow"
			}
			if p.Write(data) != nil {
				return 0, ""
			}
		case <-ping.C:
			if p.Ping() != nil {
				return 0, ""
			}
		case <-d.stopped:
			return websocket.StatusGoingAway, "stopping"
		case <-ctx.Done():
			return 0, ""
		}
	}
}
