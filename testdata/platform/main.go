package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"
)

type resource struct {
	ID        string `json:"id"`
	Available bool   `json:"available"`
}

func handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /resources", func(w http.ResponseWriter, r *http.Request) {
		items := []resource{{"resource-001", true}, {"resource-002", false}}
		if r.URL.Query().Get("order") == "reverse" {
			items[0], items[1] = items[1], items[0]
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string][]resource{"resources": items}); err != nil {
			log.Print(err)
		}
	})
	return mux
}

func main() {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("http://" + ln.Addr().String())
	server := &http.Server{Handler: handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.Serve(ln))
}
