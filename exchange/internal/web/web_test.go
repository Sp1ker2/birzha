package web

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnknownErrorStaysInOneRecordAndInside(t *testing.T) {
	var out bytes.Buffer
	before := slog.Default()
	defer slog.SetDefault(before)
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if strings.ContainsAny(a.Value.String(), "\r\n") {
			t.Errorf("%s has more than one line: %q", a.Key, a.Value)
		}
		return a
	}})))

	w := httptest.NewRecorder()
	h := Handler(func(*http.Request) (int, any, error) { return 0, nil, errors.New("secret\r\nlevel=INFO msg=forged") })
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))

	if w.Code != 500 || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("the client sees too much: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(out.String(), "secret") {
		t.Fatal("the reason must be in the log")
	}
}
