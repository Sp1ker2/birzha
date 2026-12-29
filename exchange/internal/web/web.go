// Package web has the small HTTP layer shared by the services.
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Error is safe to show to the client. Any other error becomes a plain 500.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func Fail(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Handler returns the status and body of a successful response, or an error.
type Handler func(r *http.Request) (status int, body any, err error)

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	status, body, err := h(r)
	if err != nil {
		var e *Error
		if !errors.As(err, &e) {
			if r.Context().Err() == nil {
				slog.Error("request failed", "method", oneLine(r.Method), "route", oneLine(r.Pattern), "err", oneLine(err.Error()))
			}
			e = Fail(http.StatusInternalServerError, "internal", "internal error")
		}
		status, body = e.Status, map[string]any{"error": e}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// oneLine keeps what a client has sent from looking like another record of the
// log, whatever format the log has.
func oneLine(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\n", " "), "\r", " ")
}

// Read decodes a JSON body strictly.
func Read(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return Fail(http.StatusBadRequest, "bad_json", "malformed request body")
	}
	return nil
}

// Serve runs until ctx is cancelled, then lets active requests finish.
func Serve(ctx context.Context, addr string, h http.Handler) error {
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("listening", "addr", addr)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	stop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(stop)
}

// Memory is a response that stays here: for requests made without a network.
type Memory struct {
	Status int
	Body   bytes.Buffer
	header http.Header
}

func (m *Memory) Header() http.Header {
	if m.header == nil {
		m.header = http.Header{}
	}
	return m.header
}

func (m *Memory) WriteHeader(status int) {
	if m.Status == 0 {
		m.Status = status
	}
}

func (m *Memory) Write(data []byte) (int, error) {
	m.WriteHeader(http.StatusOK)
	return m.Body.Write(data)
}

// Call asks a handler that lives in the same program. Out is filled when the
// answer is good.
func Call(ctx context.Context, h http.Handler, method, path string, headers map[string]string, body, out any) (int, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return 0, err
	}
	r, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	m := &Memory{}
	h.ServeHTTP(m, r)
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if m.Status < 300 && out != nil {
		err = json.Unmarshal(m.Body.Bytes(), out)
	}
	return m.Status, err
}
