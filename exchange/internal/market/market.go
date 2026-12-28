package market

import (
	"slices"
)

type Holding struct {
	Free int64 `json:"free"`
	Held int64 `json:"held"` // promised to open sell orders
	Cost int64 `json:"cost"` // what was paid for all of them
}

type Account struct {
	ID      int64               `json:"id"`
	Name    string              `json:"name"`
	Robot   bool                `json:"robot,omitempty"`
	Token   string              `json:"token"`
	Key     string              `json:"key,omitempty"`
	Cash    int64               `json:"cash"`
	Held    int64               `json:"held"` // promised to open buy orders
	Shares  map[string]*Holding `json:"shares"`
	Worth   int64               `json:"worth"` // at the opening
	Fees    int64               `json:"fees"`
	Traded  int64               `json:"traded"` // money turned over
	Fills   []Fill              `json:"fills"`
	Answers []Answered          `json:"answers,omitempty"` // a ring
	Oldest  int                 `json:"oldest,omitempty"`  // in the ring
	Changed bool                `json:"-"`                 // since the server looked last time

	orders map[int64]*Order
	names  map[string]int // of the orders in Answers
}

func (a *Account) holding(symbol string) *Holding {
	h := a.Shares[symbol]
	if h == nil {
		h = &Holding{}
		a.Shares[symbol] = h
	}
	return h
}

type State struct {
	Seq       int64 // number of the last command
	Time      int64
	nextID    int64
	nextTrade int64
	fees      int64            // earned by the exchange
	granted   int64            // all money that was ever given out
	issued    map[string]int64 // all shares that were ever given out
	accounts  map[int64]*Account
	tokens    map[string]int64
	markets   []*Board
	Changed   map[int64]struct{} // accounts changed since the server looked
}

func New() *State {
	s := &State{issued: map[string]int64{}, accounts: map[int64]*Account{}, tokens: map[string]int64{}, Changed: map[int64]struct{}{}}
	for _, l := range Listings {
		s.markets = append(s.markets, newBoard(l))
	}
	return s
}

func newBoard(l Listing) *Board {
	return &Board{
		Listing: l, last: l.Start, candles: map[int][]Candle{},
		bids: ladder{side: Buy}, asks: ladder{side: Sell},
		dirty: map[Side]map[int64]struct{}{Buy: {}, Sell: {}},
	}
}

func (s *State) Board(symbol string) *Board {
	for _, b := range s.markets {
		if b.Symbol == symbol {
			return b
		}
	}
	return nil
}

func (s *State) id() int64 {
	s.nextID++
	return s.nextID
}

// Apply does one command. A refused command changes nothing but Seq and Time.
func (s *State) Apply(c Command) Result {
	s.Seq++
	s.Time = max(s.Time, c.Time)
	switch {
	case c.Open != nil:
		return s.open(c.Open)
	case c.Place != nil:
		return s.place(c.Place)
	case c.Cancel != nil:
		return s.cancel(c.Cancel)
	case c.Rename != nil:
		if a := s.accounts[c.Rename.Account]; a != nil {
			a.Name = c.Rename.Name
			s.changed(a)
			return Result{ID: a.ID}
		}
		return Result{Refusal: NoAccount}
	case c.Key != nil:
		return s.key(c.Key)
	case c.History != nil:
		return s.history(c.History)
	}
	return Result{Refusal: BadOrder}
}

func (s *State) changed(a *Account) { s.Changed[a.ID] = struct{}{} }

func (s *State) open(c *Open) Result {
	if id, ok := s.tokens[c.Token]; ok {
		return Result{Refusal: NameTaken, ID: id}
	}
	if len(s.accounts) >= maxAccounts {
		return Result{Refusal: TooManyUsers}
	}
	if c.Token == "" || c.Cash < 0 {
		return Result{Refusal: BadOrder}
	}
	for symbol, qty := range c.Shares {
		if s.Board(symbol) == nil || qty < 0 {
			return Result{Refusal: BadOrder}
		}
	}
	a := &Account{ID: s.id(), Name: c.Name, Robot: c.Robot, Token: c.Token, Cash: c.Cash, Worth: c.Cash, Shares: map[string]*Holding{}, orders: map[int64]*Order{}}
	for symbol, qty := range c.Shares {
		worth := qty * s.Board(symbol).last
		*a.holding(symbol) = Holding{Free: qty, Cost: worth}
		a.Worth += worth
		s.issued[symbol] += qty
	}
	s.granted += c.Cash
	s.accounts[a.ID], s.tokens[a.Token] = a, a.ID
	s.changed(a)
	return Result{ID: a.ID}
}

func (s *State) key(c *Key) Result {
	a := s.accounts[c.Account]
	if a == nil {
		return Result{Refusal: NoAccount}
	}
	if _, taken := s.tokens[c.Token]; taken {
		return Result{Refusal: NameTaken}
	}
	if a.Key != "" {
		delete(s.tokens, a.Key)
	}
	if a.Key = c.Token; a.Key != "" {
		s.tokens[a.Key] = a.ID
	}
	s.changed(a)
	return Result{ID: a.ID}
}

func (s *State) history(c *History) Result {
	b := s.Board(c.Market)
	if b == nil || len(b.candles) > 0 {
		return Result{Refusal: BadOrder}
	}
	for _, step := range Steps {
		if list := c.Candles[step]; len(list) > 0 {
			b.candles[step] = slices.Clone(list[max(0, len(list)-maxCandles):])
			b.last = list[len(list)-1].Close
		}
	}
	return Result{}
}

// need is the money for a purchase with the biggest possible fee.
func need(price, qty int64) int64 {
	sum := price * qty
	return sum + sum*takerFee/feeBase
}

// place does an order once, however many times it comes with the same Ref.
// Refusals are not remembered: they change nothing, so they may be tried again.
func (s *State) place(c *Place) Result {
	a := s.accounts[c.Account]
	if a == nil || c.Ref == "" {
		return s.enter(c)
	}
	if len(c.Ref) > maxRef {
		return Result{Refusal: BadOrder}
	}
	if i, ok := a.names[c.Ref]; ok {
		if old := &a.Answers[i]; old.Place == *c {
			return old.Result
		}
		return Result{Refusal: RefTaken}
	}
	r := s.enter(c)
	if r.Refusal == "" {
		a.remember(Answered{*c, r})
	}
	return r
}

func (a *Account) remember(new Answered) {
	i := len(a.Answers)
	if i < maxAnswers {
		a.Answers = append(a.Answers, new)
	} else {
		i = a.Oldest
		delete(a.names, a.Answers[i].Place.Ref)
		a.Answers[i], a.Oldest = new, (i+1)%maxAnswers
	}
	if a.names == nil {
		a.names = map[string]int{}
	}
	a.names[new.Place.Ref] = i
}

func (s *State) enter(c *Place) Result {
	a, b := s.accounts[c.Account], s.Board(c.Market)
	switch {
	case a == nil:
		return Result{Refusal: NoAccount}
	case b == nil:
		return Result{Refusal: NoMarket}
	case c.Qty <= 0 || c.Qty > maxQty || c.Side != Buy && c.Side != Sell:
		return Result{Refusal: BadOrder}
	case s.Time < b.haltUntil:
		return Result{Refusal: Halted}
	case len(a.orders) >= maxOrders:
		return Result{Refusal: TooMany}
	}
	o := &Order{Account: a.ID, Side: c.Side, Kind: c.Kind, Price: c.Price, Qty: c.Qty, Left: c.Qty, Time: s.Time, market: b}
	other := b.side(opposite(c.Side))
	switch c.Kind {
	case Limit, PostOnly, IOC, FOK:
		if c.Price <= 0 || c.Price > maxPrice || c.Price%b.Tick != 0 {
			return Result{Refusal: BadOrder}
		}
		if d := c.Price - b.last; max(d, -d)*100 > b.last*bandPercent {
			return Result{Refusal: TooFar}
		}
		if c.Kind == PostOnly && other.best() != nil && crosses(o, other.best().price) {
			return Result{Refusal: WouldTrade}
		}
		if c.Kind == FOK && !fillable(o, other) {
			return Result{Refusal: NoLiquidity}
		}
	case Market:
		if other.best() == nil {
			return Result{Refusal: NoLiquidity}
		}
		o.Price = slip(b, c.Side, other.best().price)
	case Stop:
		if c.Trigger <= 0 || c.Trigger > maxPrice || c.Trigger%b.Tick != 0 || triggered(c.Side, c.Trigger, b.last) {
			return Result{Refusal: BadOrder}
		}
		o.Trigger, o.Price = c.Trigger, slip(b, c.Side, c.Trigger)
	default:
		return Result{Refusal: BadOrder}
	}
	if c.Side == Buy {
		sum := need(o.Price, o.Qty)
		if a.Cash < sum {
			return Result{Refusal: NoMoney}
		}
		a.Cash -= sum
		a.Held += sum
	} else {
		h := a.holding(b.Symbol)
		if h.Free < o.Qty {
			return Result{Refusal: NoShares}
		}
		h.Free -= o.Qty
		h.Held += o.Qty
	}
	o.ID = s.id()
	a.orders[o.ID] = o
	s.changed(a)
	if c.Kind == Stop {
		b.stops = append(b.stops, o)
		return Result{ID: o.ID, Resting: o.Qty}
	}
	r := s.execute(o)
	s.wake(b)
	return r
}

// execute trades the order with the book and then keeps or cancels the rest.
func (s *State) execute(o *Order) Result {
	b, a := o.market, s.accounts[o.Account]
	other := b.side(opposite(o.Side))
	r := Result{ID: o.ID}
	for o.Left > 0 && s.Time >= b.haltUntil {
		l := other.best()
		if l == nil || !crosses(o, l.price) {
			break
		}
		rest := l.first
		if rest.Account == o.Account {
			// Trading with oneself would only fake activity.
			s.drop(rest)
			continue
		}
		qty := min(o.Left, rest.Left)
		s.trade(o, rest, l.price, qty)
		r.Filled += qty
		r.Spent += qty * l.price
	}
	// If the trading stopped halfway, the order still crosses the book and
	// must not wait there.
	best := other.best()
	if o.Left > 0 && (o.Kind == Limit || o.Kind == PostOnly) && (best == nil || !crosses(o, best.price)) {
		b.side(o.Side).add(o)
		b.touch(o)
		r.Resting = o.Left
	} else {
		s.release(a, o)
	}
	return r
}

func (s *State) trade(taker, maker *Order, price, qty int64) {
	b := taker.market
	s.nextTrade++
	t := Trade{ID: s.nextTrade, Time: s.Time, Market: b.Symbol, Price: price, Qty: qty, Taker: taker.Side}
	b.touch(maker)
	maker.level.qty -= qty
	s.settle(maker, t, 0)
	s.settle(taker, t, price*qty*takerFee/feeBase)
	if maker.Left == 0 {
		b.side(maker.Side).remove(maker)
		delete(s.accounts[maker.Account].orders, maker.ID)
	}
	before := b.minuteAgo(s.Time)
	b.record(t)
	if d := price - before; max(d, -d)*100 > before*haltPercent {
		b.haltUntil = s.Time + haltFor
	}
}

// settle moves money and shares of one side of the trade.
func (s *State) settle(o *Order, t Trade, fee int64) {
	a, sum := s.accounts[o.Account], t.Price*t.Qty
	h := a.holding(t.Market)
	if o.Side == Buy {
		// The order held money for its own price and the fee; what was not
		// needed goes back. It is never negative: parts rounded down are
		// together not more than the whole rounded down.
		held := need(o.Price, o.Left) - need(o.Price, o.Left-t.Qty)
		a.Held -= held
		a.Cash += held - sum - fee
		h.Free += t.Qty
		h.Cost += sum + fee
	} else {
		h.Cost -= h.Cost * t.Qty / (h.Free + h.Held)
		h.Held -= t.Qty
		a.Cash += sum - fee
	}
	o.Left -= t.Qty
	a.Fees += fee
	a.Traded += sum
	s.fees += fee
	if len(a.Fills) >= maxFills*2 {
		a.Fills = slices.Clone(a.Fills[maxFills:])
	}
	a.Fills = append(a.Fills, Fill{t, o.Side, fee})
	s.changed(a)
}

// release returns what the order still holds and forgets it.
func (s *State) release(a *Account, o *Order) {
	if o.Side == Buy {
		sum := need(o.Price, o.Left)
		a.Held -= sum
		a.Cash += sum
	} else {
		h := a.holding(o.market.Symbol)
		h.Held -= o.Left
		h.Free += o.Left
	}
	delete(a.orders, o.ID)
	s.changed(a)
}

// drop cancels an order that waits in the book or among stops.
func (s *State) drop(o *Order) {
	b := o.market
	if o.level != nil {
		b.side(o.Side).remove(o)
		b.touch(o)
	} else if i := slices.Index(b.stops, o); i >= 0 {
		b.stops = slices.Delete(b.stops, i, i+1)
	}
	s.release(s.accounts[o.Account], o)
}

func (s *State) cancel(c *Cancel) Result {
	a := s.accounts[c.Account]
	if a == nil {
		return Result{Refusal: NoAccount}
	}
	if c.Order != 0 {
		o := a.orders[c.Order]
		if o == nil {
			return Result{Refusal: NoOrder}
		}
		s.drop(o)
		return Result{ID: c.Order, Cancelled: 1}
	}
	r := Result{}
	for _, o := range a.Orders() {
		if c.Market == "" || o.market.Symbol == c.Market {
			s.drop(o)
			r.Cancelled++
		}
	}
	return r
}

// wake runs stop orders reached by the price. One can set off another.
func (s *State) wake(b *Board) {
	for s.Time >= b.haltUntil {
		i := slices.IndexFunc(b.stops, func(o *Order) bool { return triggered(o.Side, o.Trigger, b.last) })
		if i < 0 {
			return
		}
		o := b.stops[i]
		b.stops = slices.Delete(b.stops, i, i+1)
		s.execute(o)
	}
}

func triggered(side Side, trigger, last int64) bool {
	if side == Buy {
		return last >= trigger
	}
	return last <= trigger
}

func opposite(s Side) Side {
	if s == Buy {
		return Sell
	}
	return Buy
}

func crosses(o *Order, price int64) bool {
	if o.Side == Buy {
		return price <= o.Price
	}
	return price >= o.Price
}

func slip(b *Board, side Side, price int64) int64 {
	d := price * slipPercent / 100
	d -= d % b.Tick
	if side == Buy {
		return price + d
	}
	return max(b.Tick, price-d)
}

func fillable(o *Order, other *ladder) bool {
	left := o.Left
	for rest := range other.all {
		if !crosses(o, rest.Price) {
			break
		}
		if rest.Account != o.Account {
			left -= rest.Left
		}
		if left <= 0 {
			return true
		}
	}
	return false
}
