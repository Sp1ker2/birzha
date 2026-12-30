package server

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Documentation that lies is worse than none: every address open to the outside is described, and nothing else is.
// The addresses of the robots are compared in robots/tests/test_docs.py.
func TestEveryAddressIsDescribed(t *testing.T) {
	code, err := os.ReadFile("http.go")
	if err != nil {
		t.Fatal(err)
	}
	served := map[string]bool{}
	for _, m := range regexp.MustCompile(`"([A-Z]+ /api/[^"]*)"`).FindAllStringSubmatch(string(code), -1) {
		served[m[1]] = true
	}
	b, err := os.ReadFile("../../../web/public/docs/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]any
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for path, all := range doc.Paths {
		if strings.HasPrefix(path, "/robots/") {
			continue
		}
		for verb := range all {
			name := strings.ToUpper(verb) + " " + path
			if !served[name] {
				t.Errorf("%s is described but not served", name)
			}
			delete(served, name)
		}
	}
	for name := range served {
		t.Errorf("%s is served but not described", name)
	}
}
