package robots

import (
	"sync"

	"birzha/exchange/internal/market"
)

const maxJobs = 200

// Job is a robot that a visitor runs on his own account.
type Job struct {
	Plan
	Key    string `json:"key"`
	Money  int64  `json:"money"`  // kopecks it may keep in shares
	Shares int64  `json:"shares"` // bought by it, not by the person
	Candle int64  `json:"candle"` // the last one it has looked at
}

// decide leaves the last candle out: it is not finished yet.
func (j *Job) decide(candles []market.Candle) *order {
	if len(candles) < 2 || candles[len(candles)-2].Time == j.Candle {
		return nil
	}
	done := candles[:len(candles)-1]
	j.Candle = done[len(done)-1].Time
	closes := make([]float64, len(done))
	for i, c := range done {
		closes[i] = float64(c.Close)
	}
	wish, err := target(j.Strategy, j.Params, closes)
	if err != nil {
		return nil
	}
	want := wish[len(wish)-1]
	if want && j.Shares == 0 {
		// A reserve for the slip and the fee.
		if qty := j.Money / (candles[len(candles)-1].Close * 106 / 100); qty > 0 {
			return &order{j.Market, market.Buy, market.Market, 0, qty}
		}
	}
	if !want && j.Shares > 0 {
		return &order{j.Market, market.Sell, market.Market, 0, j.Shares}
	}
	return nil
}

// agency remembers who works.
type agency struct {
	mu   sync.Mutex
	jobs map[string]*Job
}

func (a *agency) hire(j *Job) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.jobs) >= maxJobs || a.jobs[j.Key] != nil {
		return false
	}
	a.jobs[j.Key] = j
	return true
}

func (a *agency) fire(j *Job) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.jobs, j.Key)
}

func (a *agency) list() []Job {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Job, 0, len(a.jobs))
	for _, j := range a.jobs {
		out = append(out, *j)
	}
	return out
}
