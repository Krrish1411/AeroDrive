package api

import (
	"net/http"
	"net/url"
	"testing"
)

func TestLoopbackOriginPortRestriction(t *testing.T) {
	if !isLoopbackOriginForPort("http://127.0.0.1:18420", 18420) {
		t.Fatalf("expected matching port allowed")
	}
	if isLoopbackOriginForPort("http://localhost:9999", 18420) {
		t.Fatalf("expected different loopback port rejected")
	}
	if !isLoopbackOriginForPort("wails://wails.localhost", 18420) {
		t.Fatalf("expected native wails origin allowed")
	}
	if !isLoopbackOriginForPort("capacitor://localhost", 18420) {
		t.Fatalf("expected native capacitor origin allowed")
	}
	if isLoopbackOriginForPort("https://evil.example.com", 18420) {
		t.Fatalf("expected external origin rejected")
	}
}

func TestUpdateHTTPClientBlocksUntrustedAndHTTPRedirects(t *testing.T) {
	client := newUpdateHTTPClient()
	check := client.CheckRedirect
	if check == nil {
		t.Fatalf("expected CheckRedirect policy to be set")
	}
	uHTTP, _ := url.Parse("http://github.com/krrish1411/AeroDrive")
	if err := check(&http.Request{URL: uHTTP}, nil); err == nil {
		t.Fatalf("expected non-HTTPS redirect rejected")
	}
	uEvil, _ := url.Parse("https://127.0.0.1:18420/api/v1/health")
	if err := check(&http.Request{URL: uEvil}, nil); err == nil {
		t.Fatalf("expected untrusted host redirect rejected")
	}
	uOK, _ := url.Parse("https://github.com/krrish1411/AeroDrive/releases")
	if err := check(&http.Request{URL: uOK}, []*http.Request{{}}); err != nil {
		t.Fatalf("expected trusted GitHub HTTPS redirect allowed, got %v", err)
	}
	if err := check(&http.Request{URL: uOK}, make([]*http.Request, 4)); err == nil {
		t.Fatalf("expected >3 redirects rejected")
	}
}
