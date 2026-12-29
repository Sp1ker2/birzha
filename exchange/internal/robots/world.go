// Package robots is the Python service of the same name (robots/robots) for the
// version that works inside a page: the same traders, news and laboratory.
// The laboratories of both are checked against the same file, testdata/lab.json.
package robots

import (
	"math"
	"math/rand/v2"

	"birzha/exchange/internal/market"
)

const (
	sigma = 1.6e-4 // per square root of a second
	pull  = 2e-6   // back to the first price, so that in a month it is not zero
)

var good = map[string][]string{
	"SMVR": {"Чайники «Смачновар» навчилися мовчати вранці", "«Смачновар» відкрив завод у Полтаві"},
	"RKTA": {"Ракета долетіла й повернулася", "«Ракета» продала квитки на рік уперед"},
	"MEDV": {"«Медовик» виграв конкурс тортів", "Черга по медовик розтяглася на квартал"},
	"PARS": {"Кораблі «Паруса» дійшли раніше строку", "«Парус» отримав велике замовлення на перевезення"},
}
var bad = map[string][]string{
	"SMVR": {"Чайники «Смачновар» закипають самі собою", "«Смачновар» відкликає партію чайників"},
	"RKTA": {"Старт ракети знову перенесли", "Ракета полетіла не туди"},
	"MEDV": {"У «Медовика» закінчився мед", "«Медовик» переплутав сіль і цукор"},
	"PARS": {"Корабель «Паруса» сів на мілину", "«Парус» застряг: на морі штиль"},
}

// company has a real value that nobody sees: it moves the robots, and the
// robots move the price.
type company struct {
	start, value float64
	waiting      float64 // part of the news not yet in the value
}

func (c *company) step(dt float64, rng *rand.Rand) {
	digest := c.waiting * min(1, dt/12)
	c.waiting -= digest
	drift := pull * dt * math.Log(c.start/c.value)
	c.value *= math.Exp(drift + digest + sigma*math.Sqrt(dt)*rng.NormFloat64())
}

type News struct {
	ID      int64  `json:"id"`
	Time    int64  `json:"time"`
	Market  string `json:"market"`
	Good    bool   `json:"good"`
	Text    string `json:"text"`
	Visitor bool   `json:"visitor"`
}

type world struct {
	companies map[string]*company
	rng       *rand.Rand
	news      []News // the last 30
}

func (w *world) step(dt float64) {
	for _, l := range market.Listings { // not over the map: the dice must fall the same way
		if c := w.companies[l.Symbol]; c != nil {
			c.step(dt, w.rng)
		}
	}
}

func (w *world) happen(symbol string, isGood bool, strength float64, now int64, visitor bool) News {
	texts := good
	if !isGood {
		texts, strength = bad, -strength
	}
	w.companies[symbol].waiting += strength
	n := News{1, now, symbol, isGood, texts[symbol][w.rng.IntN(len(texts[symbol]))], visitor}
	if len(w.news) > 0 {
		n.ID = w.news[len(w.news)-1].ID + 1
	}
	w.news = append(w.news[max(0, len(w.news)-29):], n)
	return n
}

// history makes candles of the days before the opening by the same rules.
// usual is how many shares change hands in 10 seconds.
func history(start, tick, now int64, days float64, seed uint64, usual float64) map[int][]market.Candle {
	const trades = 5 // in every 10 seconds
	rng := rand.New(rand.NewPCG(seed, 0))
	n := int(days * 8640)
	jumps := make([]float64, n)
	var fade [12]float64 // news come into the price in about half a minute
	sum := 0.0
	for i := range fade {
		fade[i] = math.Exp(-float64(i) / 1.5)
		sum += fade[i]
	}
	for i := range n {
		if rng.Float64() < 1.0/600 {
			jump := rng.NormFloat64() * 0.012
			for k := 0; k < len(fade) && i+k < n; k++ {
				jumps[i+k] += jump * fade[k] / sum
			}
		}
	}
	path, turnover := make([]float64, n*trades), make([]float64, n)
	at := 0.0
	for i := range n {
		before := at
		for k := range trades {
			at += rng.NormFloat64()*sigma*math.Sqrt2 + jumps[i]/trades
			path[i*trades+k] = at
		}
		turnover[i] = usual * math.Exp(0.7*rng.NormFloat64()) * (1 + 400*math.Abs(at-before))
	}
	steps := map[int][]market.Candle{}
	end := now - now%10_000
	for i := range n {
		time := end - int64(n-i)*10_000
		for k := range trades {
			j := i*trades + k
			p := path[j] - at*float64(j)/float64(len(path)-1) // ends at the opening price
			price := int64(math.RoundToEven(float64(start)*math.Exp(p)/float64(tick))) * tick
			volume := int64(0)
			if k == 0 {
				volume = int64(turnover[i]) + 1
			}
			for _, step := range market.Steps {
				list, begin := steps[step], time-time%int64(step*1000)
				if len(list) == 0 || list[len(list)-1].Time != begin {
					list = append(list, market.Candle{Time: begin, Open: price, High: price, Low: price})
				}
				c := &list[len(list)-1]
				c.High, c.Low, c.Close, c.Volume = max(c.High, price), min(c.Low, price), price, c.Volume+volume
				steps[step] = list
			}
		}
	}
	for step, list := range steps {
		steps[step] = list[max(0, len(list)-3000):]
	}
	return steps
}
