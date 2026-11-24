// Command fakeagg simulates the MoMo / Orange payment aggregator for local dev and e2e. It speaks
// the contract of payment.Aggregator: POST /collect, GET /status/{merchantRef}, and callbacks
// signed with HMAC-SHA256 of "<timestamp>.<body>" using PAYMENT_CALLBACK_SECRET.
//
// Behaviour is chosen by the payer number's last digit:
//
//	…0 accept · …1 decline · …2 delayed callback · …3 duplicate callback · …4 no callback
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

type collect struct {
	MerchantRef string `json:"merchantRef"`
	Amount      int64  `json:"amount"`
	MSISDN      string `json:"msisdn"`
	CallbackURL string `json:"callbackUrl"`
}

type result struct {
	MerchantRef string `json:"merchantRef"`
	ProviderRef string `json:"providerRef"`
	State       string `json:"state"`
	FailureCode string `json:"failureCode,omitempty"`
	Amount      int64  `json:"amount"`
}

type server struct {
	secret string
	mu     sync.Mutex
	byRef  map[string]result
}

func main() {
	addr := os.Getenv("FAKEAGG_ADDR")
	if addr == "" {
		addr = ":9090"
	}
	secret := os.Getenv("PAYMENT_CALLBACK_SECRET")
	if secret == "" {
		secret = "local-callback-secret"
	}
	s := &server{secret: secret, byRef: map[string]result{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("POST /collect", s.collect)
	mux.HandleFunc("GET /status/{ref}", s.status)
	log.Printf("fake aggregator on %s", addr)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func (s *server) collect(w http.ResponseWriter, r *http.Request) {
	var in collect
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || in.MSISDN == "" || in.MerchantRef == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	last := in.MSISDN[len(in.MSISDN)-1]
	if last == '1' {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]string{"code": "declined"})
		return
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	res := result{MerchantRef: in.MerchantRef, ProviderRef: "FAKE-" + hex.EncodeToString(b), State: "successful", Amount: in.Amount}
	s.mu.Lock()
	s.byRef[in.MerchantRef] = res
	s.mu.Unlock()
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"providerRef": res.ProviderRef, "status": "pending"})
	switch last {
	case '2':
		go s.send(in.CallbackURL, res, 30*time.Second, 1)
	case '3':
		go s.send(in.CallbackURL, res, 2*time.Second, 2)
	case '4': // no callback: the status check finds it
	default:
		go s.send(in.CallbackURL, res, 2*time.Second, 1)
	}
}

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	res, ok := s.byRef[r.PathValue("ref")]
	s.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}

func (s *server) send(url string, res result, after time.Duration, times int) {
	time.Sleep(after)
	body, err := json.Marshal(res)
	if err != nil || url == "" {
		return
	}
	for range times {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		m := hmac.New(sha256.New, []byte(s.secret))
		m.Write([]byte(ts + "."))
		m.Write(body)
		req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Timestamp", ts)
		req.Header.Set("X-Signature", hex.EncodeToString(m.Sum(nil)))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			log.Printf("callback failed: %v", err)
			return
		}
		_ = res.Body.Close()
	}
}
