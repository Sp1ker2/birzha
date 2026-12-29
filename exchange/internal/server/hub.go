package server

import (
	"birzha/exchange/internal/market"
)

// viewer is one connected browser or robot.
type viewer struct {
	market  string
	account int64
	out     chan []byte
}

// hub sends changes. It is used only by the goroutine of the desk.
type hub struct {
	viewers map[*viewer]struct{}
	numbers map[string]int64 // of the last book message, by market
}

func newHub() *hub { return &hub{map[*viewer]struct{}{}, map[string]int64{}} }

type bookMessage struct {
	T      string         `json:"t"` // "book" is the whole of it, "diff" is what changed
	Market string         `json:"market"`
	N      int64          `json:"n"` // grows by one: a gap means something was lost
	Bids   []market.Level `json:"bids"`
	Asks   []market.Level `json:"asks"`
	Trades []market.Trade `json:"trades"`
}

func (h *hub) join(v *viewer, s *market.State) {
	h.viewers[v] = struct{}{}
	h.watch(v, v.market, s)
	v.send(encode(map[string]any{"t": "quotes", "quotes": quotes(s)}))
	if a := s.Account(v.account); a != nil {
		v.send(encode(map[string]any{"t": "account", "account": viewAccount(a)}))
	}
}

// watch sends the whole book. What changed since the last publish is in it
// already, and comes once more with the next diff; levels are absolute
// quantities, so this is harmless.
func (h *hub) watch(v *viewer, symbol string, s *market.State) {
	b := s.Board(symbol)
	if _, here := h.viewers[v]; b == nil || !here { // its request could come after it was sent away
		return
	}
	v.market = symbol
	v.send(encode(bookMessage{"book", symbol, h.numbers[symbol], b.Depth(market.Buy, 1000), b.Depth(market.Sell, 1000), []market.Trade{}}))
}

func (h *hub) leave(v *viewer) {
	if _, ok := h.viewers[v]; ok {
		delete(h.viewers, v)
		close(v.out)
	}
}

func (v *viewer) send(data []byte) bool {
	select {
	case v.out <- data:
		return true
	default:
		return false
	}
}

func (h *hub) publish(s *market.State, tick int) {
	messages := map[string][]byte{}
	for _, b := range s.Markets() {
		bids, asks, trades := b.Changes()
		if len(bids)+len(asks)+len(trades) == 0 {
			continue
		}
		if trades == nil {
			trades = []market.Trade{}
		}
		h.numbers[b.Symbol]++
		messages[b.Symbol] = encode(bookMessage{"diff", b.Symbol, h.numbers[b.Symbol], bids, asks, trades})
	}
	var prices []byte
	if tick%5 == 0 {
		prices = encode(map[string]any{"t": "quotes", "quotes": quotes(s)})
	}
	own := map[int64][]byte{}
	for v := range h.viewers {
		ok := true
		if m := messages[v.market]; m != nil {
			ok = v.send(m)
		}
		if prices != nil {
			ok = v.send(prices) && ok
		}
		if _, changed := s.Changed[v.account]; changed {
			if own[v.account] == nil {
				own[v.account] = encode(map[string]any{"t": "account", "account": viewAccount(s.Account(v.account))})
			}
			ok = v.send(own[v.account]) && ok
		}
		if !ok {
			h.leave(v) // too slow; it will come back and get everything anew
		}
	}
	clear(s.Changed)
}
