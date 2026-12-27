package market

import (
	"cmp"
	"slices"
)

type Order struct {
	ID      int64 `json:"id"`
	Account int64 `json:"account"`
	Side    Side  `json:"side"`
	Kind    Kind  `json:"kind"`
	Price   int64 `json:"price"`
	Trigger int64 `json:"trigger,omitempty"`
	Qty     int64 `json:"qty"`
	Left    int64 `json:"left"`
	Time    int64 `json:"time"`

	market     *Board
	level      *level
	prev, next *Order
}

// level is a queue of orders at one price: who came first trades first.
type level struct {
	price       int64
	qty         int64
	first, last *Order
}

func (l *level) push(o *Order) {
	o.level, o.prev = l, l.last
	if l.last == nil {
		l.first = o
	} else {
		l.last.next = o
	}
	l.last = o
	l.qty += o.Left
}

func (l *level) remove(o *Order) {
	if o.prev == nil {
		l.first = o.next
	} else {
		o.prev.next = o.next
	}
	if o.next == nil {
		l.last = o.prev
	} else {
		o.next.prev = o.prev
	}
	l.qty -= o.Left
	o.level, o.prev, o.next = nil, nil, nil
}

// ladder is one side of the book. The best price is at the end: most changes
// happen there, and the end of a slice is cheap to change.
type ladder struct {
	side   Side
	levels []*level
}

// find returns the place of the price from the worst to the best.
func (d *ladder) find(price int64) (int, bool) {
	return slices.BinarySearchFunc(d.levels, price, func(l *level, p int64) int {
		if d.side == Buy {
			return cmp.Compare(l.price, p)
		}
		return cmp.Compare(p, l.price)
	})
}

func (d *ladder) add(o *Order) {
	i, ok := d.find(o.Price)
	if !ok {
		d.levels = slices.Insert(d.levels, i, &level{price: o.Price})
	}
	d.levels[i].push(o)
}

func (d *ladder) remove(o *Order) {
	l := o.level
	l.remove(o)
	if l.first == nil {
		i, _ := d.find(l.price)
		d.levels = slices.Delete(d.levels, i, i+1)
	}
}

func (d *ladder) best() *level {
	if len(d.levels) == 0 {
		return nil
	}
	return d.levels[len(d.levels)-1]
}

func (d *ladder) qtyAt(price int64) int64 {
	if i, ok := d.find(price); ok {
		return d.levels[i].qty
	}
	return 0
}

// all lists orders from the first to be traded to the last.
func (d *ladder) all(yield func(*Order) bool) {
	for _, l := range slices.Backward(d.levels) {
		for o := l.first; o != nil; o = o.next {
			if !yield(o) {
				return
			}
		}
	}
}

// Board is one market: two sides of the book, sleeping stop orders and charts.
type Board struct {
	Listing
	bids, asks ladder
	stops      []*Order // by ID, that is by age
	last       int64
	haltUntil  int64
	candles    map[int][]Candle
	dirty      map[Side]map[int64]struct{} // levels changed since Changes()
	trades     []Trade                     // the same
}

func (b *Board) side(s Side) *ladder {
	if s == Buy {
		return &b.bids
	}
	return &b.asks
}

func (b *Board) touch(o *Order) { b.dirty[o.Side][o.Price] = struct{}{} }

func (b *Board) record(t Trade) {
	b.last = t.Price
	b.trades = append(b.trades, t)
	for _, step := range Steps {
		list := b.candles[step]
		start := t.Time - t.Time%int64(step*1000)
		if n := len(list); n > 0 && list[n-1].Time >= start {
			c := &list[n-1]
			c.High, c.Low, c.Close, c.Volume = max(c.High, t.Price), min(c.Low, t.Price), t.Price, c.Volume+t.Qty
			continue
		}
		if len(list) >= maxCandles+500 {
			list = slices.Clone(list[500:])
		}
		b.candles[step] = append(list, Candle{start, t.Price, t.Price, t.Price, t.Price, t.Qty})
	}
}

// minuteAgo is the price about a minute before the given time.
func (b *Board) minuteAgo(now int64) int64 {
	list := b.candles[10]
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Time <= now-60_000 {
			return list[i].Close
		}
	}
	return b.Start
}
