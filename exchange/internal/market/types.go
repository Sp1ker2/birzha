// Package market is the exchange itself: accounts, order books and trades.
//
// It is a pure state machine. It never looks at the clock, reads a file or
// rolls dice: everything it needs comes in a Command. So the same commands
// always give the same state, and the exchange can be rebuilt from its journal.
// All amounts are whole kopecks and all quantities are whole shares.
package market

type Side string

const (
	Buy  Side = "buy"
	Sell Side = "sell"
)

type Kind string

const (
	Limit    Kind = "limit"     // stays in the book until filled or cancelled
	PostOnly Kind = "post_only" // refused if it would trade at once
	IOC      Kind = "ioc"       // trades what it can, the rest is cancelled
	FOK      Kind = "fok"       // all or nothing
	Market   Kind = "market"    // at the best prices, but not worse than 5 %
	Stop     Kind = "stop"      // sleeps until the price reaches Trigger, then market
)

// Command is the only way to change the state. Exactly one field is set.
type Command struct {
	Time    int64    `json:"t"` // milliseconds; never goes back
	Open    *Open    `json:"open,omitempty"`
	Rename  *Rename  `json:"rename,omitempty"`
	Key     *Key     `json:"key,omitempty"`
	Place   *Place   `json:"place,omitempty"`
	Cancel  *Cancel  `json:"cancel,omitempty"`
	History *History `json:"history,omitempty"`
}

// Open creates an account and gives it money and shares.
type Open struct {
	Token  string           `json:"token"` // SHA-256 of the secret
	Name   string           `json:"name"`
	Robot  bool             `json:"robot,omitempty"`
	Cash   int64            `json:"cash"`
	Shares map[string]int64 `json:"shares,omitempty"`
}

type Rename struct {
	Account int64  `json:"account"`
	Name    string `json:"name"`
}

// Key lets a robot trade for the account; an empty token takes the right back.
type Key struct {
	Account int64  `json:"account"`
	Token   string `json:"token"`
}

type Place struct {
	Account int64  `json:"account"`
	Market  string `json:"market"`
	Side    Side   `json:"side"`
	Kind    Kind   `json:"kind"`
	Price   int64  `json:"price,omitempty"`
	Trigger int64  `json:"trigger,omitempty"`
	Qty     int64  `json:"qty"`
	// Ref is a name that the client gives to the order. When the answer is lost,
	// the client sends the same again and gets the first answer, not a second order.
	Ref string `json:"ref,omitempty"`
}

// Answered is an accepted order that can be asked about again.
type Answered struct {
	Place  Place  `json:"place"`
	Result Result `json:"result"`
}

// Cancel removes one order, or with Order == 0 all orders of the account in
// the market (in all markets if Market is empty).
type Cancel struct {
	Account int64  `json:"account"`
	Order   int64  `json:"order,omitempty"`
	Market  string `json:"market,omitempty"`
}

// History fills the chart of a market that has not traded yet.
type History struct {
	Market  string           `json:"market"`
	Candles map[int][]Candle `json:"candles"` // by step in seconds
}

// Refusal is a reason that can be shown to a person.
type Refusal string

const (
	BadOrder     Refusal = "bad_order"
	NoMarket     Refusal = "no_market"
	NoAccount    Refusal = "no_account"
	NoOrder      Refusal = "no_order"
	NoMoney      Refusal = "no_money"
	NoShares     Refusal = "no_shares"
	NoLiquidity  Refusal = "no_liquidity"
	WouldTrade   Refusal = "would_trade"
	Halted       Refusal = "halted"
	TooMany      Refusal = "too_many_orders"
	TooFar       Refusal = "price_too_far"
	NameTaken    Refusal = "exists"
	TooManyUsers Refusal = "too_many_accounts"
	RefTaken     Refusal = "ref_taken" // the same name, but another order
)

type Result struct {
	Refusal   Refusal `json:"refusal,omitempty"`
	ID        int64   `json:"id,omitempty"`     // account or order
	Filled    int64   `json:"filled,omitempty"` // shares traded at once
	Spent     int64   `json:"spent,omitempty"`  // money for them, without the fee
	Resting   int64   `json:"resting,omitempty"`
	Cancelled int     `json:"cancelled,omitempty"`
}

type Trade struct {
	ID     int64  `json:"id"`
	Time   int64  `json:"time"`
	Market string `json:"market"`
	Price  int64  `json:"price"`
	Qty    int64  `json:"qty"`
	Taker  Side   `json:"taker"`
}

// Fill is a trade as one of its two sides sees it.
type Fill struct {
	Trade
	Side Side  `json:"side"`
	Fee  int64 `json:"fee"`
}

type Candle struct {
	Time   int64 `json:"t"`
	Open   int64 `json:"o"`
	High   int64 `json:"h"`
	Low    int64 `json:"l"`
	Close  int64 `json:"c"`
	Volume int64 `json:"v"`
}

type Listing struct {
	Symbol string `json:"symbol"`
	Name   string `json:"name"`
	About  string `json:"about"`
	Start  int64  `json:"start"`
	Tick   int64  `json:"tick"`
}

// Listings are the companies. None of them exists.
var Listings = []Listing{
	{"SMVR", "Смачновар", "Розумні чайники", 184_20, 5},
	{"RKTA", "Ракета", "Приватний космос", 2_410_00, 50},
	{"MEDV", "Медовик", "Кондитерські", 56_40, 2},
	{"PARS", "Парус", "Вантажі морем", 742_50, 10},
}

const (
	feeBase     = 10_000
	takerFee    = 5 // 0.05 %; who waits in the book pays nothing
	maxQty      = 1_000_000
	maxPrice    = 100_000_00
	maxOrders   = 200 // open orders of one account
	maxAccounts = 50_000
	maxFills    = 100 // remembered per account
	maxAnswers  = 200 // too; twice as many as orders in one request
	maxRef      = 40
	maxCandles  = 3_000
	haltPercent = 10 // a move this big within a minute stops the trading
	haltFor     = 20_000
	bandPercent = 50 // an order further from the last price is surely a mistake
	slipPercent = 5
)

var Steps = []int{10, 60, 300, 3600}
