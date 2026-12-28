package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Vitaly-02/HemaPulse/internal/bout"
)

func TestRoutes(t *testing.T) {
	store, err := bout.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	router := Router(store)
	const standard = `{"participants":12,"format":"auto","seeding":"snake","quota":"auto"}`
	for _, tc := range []struct {
		method, path, body string
		status             int
		contains           string
	}{
		{"GET", "/healthz", "", 200, "ok"},
		{"GET", "/", "", 200, "HemaPulse"},
		{"GET", "/web/app.js", "", 200, "/api/v1/preview"},
		{"GET", "/web/style.css", "", 200, ".layout"},
		{"POST", "/api/v1/preview", standard, 200, `"total":38`},
		{"POST", "/api/v1/preview", `{"participants":-1}`, 422, "error"},
		{"POST", "/api/v1/preview", "{", 400, "error"},
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
			t.Errorf("%s: %d %s", tc.path, w.Code, w.Body.String())
		}
	}
}
