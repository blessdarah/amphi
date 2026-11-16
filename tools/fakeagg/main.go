// Command fakeagg simulates the MoMo / Orange payment aggregator for local dev and e2e:
// accept, decline, and delayed / duplicate / missing callbacks.
//
// Behaviour is chosen by the payer number's last digit:
//
//	…0 accept · …1 decline · …2 delayed callback · …3 duplicate callback · …4 no callback
//
// TODO(M18): match the real aggregator's request/response shapes and signing.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
)

func main() {
	addr := os.Getenv("FAKEAGG_ADDR")
	if addr == "" {
		addr = ":9090"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("POST /collect", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "pending"})
	})
	log.Printf("fake aggregator on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
