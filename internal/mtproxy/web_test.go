package mtproxy

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWEBReadinessRejectsDecoyPage(t *testing.T) {
	s, err := NewProxy(ModeWeb, 8443, "127.0.0.1", "proxy.example.com", "203.0.113.10", "")
	if err != nil {
		t.Fatal(err)
	}
	decoy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html><a href='/api/v1/session'>ordinary page</a></html>"))
	}))
	defer decoy.Close()
	if err := s.checkWebListener(context.Background(), decoy.Listener.Addr().String()); err == nil {
		t.Fatal("a page mentioning the session route passed WEB authentication")
	}
}

func TestWEBReadinessChecksTheConfiguredHostAndCapability(t *testing.T) {
	s, err := NewProxy(ModeWeb, 8443, "127.0.0.1", "proxy.example.com", "203.0.113.10", "")
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.WebHost || r.URL.Query().Get("bridge") != s.webCapability() ||
			r.Header.Get("Accept") != webBootstrapType {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", webBootstrapType)
		_ = json.NewEncoder(w).Encode(map[string]any{"v": 1, "bootstrap": strings.Repeat("A", 43)})
	}))
	defer proxy.Close()
	if err := s.checkWebListener(context.Background(), proxy.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
}

func TestForwardedWEBAuthenticatesTLSAndTheExpectedProxy(t *testing.T) {
	if os.Getenv("BACKPACK_ISOLATED_VM") != "1" {
		t.Skip("test CA is confined to the disposable VM")
	}
	s, err := NewProxy(ModeWeb, 8443, "127.0.0.1", "example.com", "203.0.113.10", "")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.TLS.ServerName != "example.com" || r.Host != "example.com" || r.URL.Query().Get("bridge") != s.webCapability() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", webBootstrapType)
		_ = json.NewEncoder(w).Encode(map[string]any{"v": 1, "bootstrap": strings.Repeat("A", 43)})
	}))
	defer server.Close()
	ca := filepath.Join(t.TempDir(), "test-ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", ca)
	addr := server.Listener.Addr().String()
	if err := s.CheckWebTLSListener(t.Context(), addr); err != nil {
		t.Fatal(err)
	}
	wrong := s
	wrong.WebHost = "wrong.example.org"
	if err := wrong.CheckWebTLSListener(t.Context(), addr); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatal("wrong hostname did not fail TLS validation", err)
	}
	wrong = s
	wrong.Secret = "dd" + strings.Repeat("a", 32)
	if err := wrong.CheckWebTLSListener(t.Context(), addr); err == nil {
		t.Fatal("accepted another proxy's secret")
	}
	if s.ForwardedTLSFrontend("0.0.0.0", 443) != "" || s.ForwardedTLSFrontend("10.0.0.2", 8443) != "" {
		t.Fatal("invalid frontend")
	}
}
