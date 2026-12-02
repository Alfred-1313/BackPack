package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPahlaviFormRefusesInvalidInputBeforeInstallation(t *testing.T) {
	for _, body := range []string{`{"name":"bad/name"}`, `{"name":"test","port":"invalid"}`, `{"name":"test","setupFamily":"ipv6","port":7000,"syncPort":7001}`} {
		s := &server{}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/pahlavi", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		s.handlePahlavi(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid Pahlavi form accepted: %d %s", w.Code, w.Body)
		}
	}
}
