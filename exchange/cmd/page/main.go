//go:build js && wasm

// The whole exchange inside a page: the same engine, API and live messages as
// on the server. It works in a worker, so the page never waits for it.
//
// There is no disk: the worker keeps a copy of the state in the browser, and
// the last moments before the page is closed may be missing in it.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"syscall/js"

	"birzha/exchange/internal/market"
	"birzha/exchange/internal/robots"
	"birzha/exchange/internal/server"
	"birzha/exchange/internal/web"
)

// The page is the only visitor, so this key guards nothing. It tells our own
// robots, who have no limits, from the visitor's one.
const internalKey = "page"

// kept is what survives between visits.
type kept struct {
	State  json.RawMessage
	Jobs   []robots.Job
	Cookie string
}

type page struct {
	desk   *server.Desk
	api    http.Handler
	floor  *robots.Floor
	cookie atomic.Value // the browser would keep it, but it never sees the answers
}

func main() {
	p := &page{desk: server.NewDesk()}
	p.cookie.Store("")
	js.Global().Set("birzha", map[string]any{
		"start": promise(func(args []js.Value) (any, error) { return nil, p.start(args[0]) }),
		"ask":   promise(p.ask),
		"live":  js.FuncOf(p.live),
		"save":  promise(func([]js.Value) (any, error) { return p.save() }),
	})
	js.Global().Call("birzhaReady")
	select {}
}

func (p *page) start(saved js.Value) error {
	state, was := market.New(), kept{}
	if saved.Truthy() {
		err := json.Unmarshal(bytesOf(saved), &was)
		if err == nil {
			state, err = market.Load(robots.Renamed(was.State))
		}
		if err == nil {
			err = state.Audit()
		}
		if err != nil {
			fmt.Println("the saved exchange cannot be read, a new one is opened:", err)
			state, was = market.New(), kept{}
		}
	}
	p.cookie.Store(was.Cookie)
	ctx := context.Background()
	go func() { fmt.Println("the exchange has stopped:", p.desk.RunOn(ctx, state, server.NoLog{})) }()
	api := server.Handler(p.desk, internalKey)
	p.floor = robots.New(p.desk, api, internalKey)
	if err := p.floor.Open(ctx); err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	mux.Handle("/robots/", p.floor.Handler(ctx))
	p.api = mux
	go p.floor.Run(ctx, was.Jobs)
	return nil
}

func (p *page) save() (any, error) {
	k := kept{Jobs: p.floor.Jobs(), Cookie: p.cookie.Load().(string)}
	var err error
	if e := p.desk.View(context.Background(), func(s *market.State) { k.State, err = s.Save() }); e != nil || err != nil {
		return nil, fmt.Errorf("cannot save: %v %v", e, err)
	}
	data, err := json.Marshal(k)
	if err != nil {
		return nil, err
	}
	array := js.Global().Get("Uint8Array").New(len(data))
	js.CopyBytesToJS(array, data)
	return array, nil
}

// ask(method, path, body) gives {status, body}.
func (p *page) ask(args []js.Value) (any, error) {
	r, err := http.NewRequest(args[0].String(), args[1].String(), strings.NewReader(args[2].String()))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Cookie", p.cookie.Load().(string))
	w := &web.Memory{}
	p.api.ServeHTTP(w, r)
	if set, _, ok := strings.Cut(w.Header().Get("Set-Cookie"), ";"); ok {
		p.cookie.Store(set)
	}
	return map[string]any{"status": w.Status, "body": w.Body.String()}, nil
}

// live(market, onmessage) gives a function that takes what the page says, or
// ends the connection when called with nothing.
func (p *page) live(_ js.Value, args []js.Value) any {
	symbol, tell := args[0].String(), args[1]
	said := make(chan []byte, 16)
	ctx, stop := context.WithCancel(context.Background())
	go func() {
		defer stop()
		var own struct{ ID int64 }
		_, _ = web.Call(ctx, p.api, "GET", "/api/account", map[string]string{"Cookie": p.cookie.Load().(string)}, nil, &own)
		p.desk.Follow(ctx, own.ID, symbol, server.Pipe{
			Read: func() ([]byte, error) {
				select {
				case data := <-said:
					return data, nil
				case <-ctx.Done():
					return nil, io.EOF
				}
			},
			Write: func(data []byte) error { tell.Invoke(string(data)); return nil },
			Ping:  func() error { return nil },
		})
		tell.Invoke(js.Null())
	}()
	return js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 {
			stop()
			return nil
		}
		select {
		case said <- []byte(args[0].String()):
		default: // nobody clicks this fast
		}
		return nil
	})
}

func promise(do func([]js.Value) (any, error)) js.Func {
	return js.FuncOf(func(_ js.Value, args []js.Value) any {
		run := js.FuncOf(func(_ js.Value, then []js.Value) any {
			go func() {
				if out, err := do(args); err != nil {
					then[1].Invoke(err.Error())
				} else {
					then[0].Invoke(out)
				}
			}()
			return nil
		})
		defer run.Release() // a promise calls it at once
		return js.Global().Get("Promise").New(run)
	})
}

func bytesOf(array js.Value) []byte {
	data := make([]byte, array.Length())
	js.CopyBytesToGo(data, array)
	return data
}
