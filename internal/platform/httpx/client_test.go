package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientInfo(t *testing.T) {
	var got Client
	h := Chain(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = ClientFrom(r.Context()) }),
		RealIP([]string{"10.0.0.1"}), ClientInfo())

	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.0.0.1:5000"
	req.Header.Set("X-Forwarded-For", "41.202.219.14, 10.0.0.1")
	req.Header.Set("User-Agent", strings.Repeat("a", 400))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got.IP != "41.202.219.14" || len(got.UserAgent) != 300 {
		t.Fatalf("behind a trusted proxy: %+v", got)
	}

	req = httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.0.2.7:5000"
	req.Header.Set("X-Forwarded-For", "1.2.3.4") // not from a trusted proxy: ignored
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got.IP != "192.0.2.7" {
		t.Fatalf("direct: %+v", got)
	}
	if (ClientFrom(req.Context()) != Client{}) {
		t.Fatal("outside a request: zero")
	}
}
