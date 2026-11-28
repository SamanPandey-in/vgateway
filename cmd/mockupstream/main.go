// mockupstream starts N tiny HTTP servers on consecutive ports. It is the
// "backend" every benchmark in this project talks to.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"
)

func main() {
	base := flag.Int("port", 9001, "first port")
	n := flag.Int("n", 3, "number of instances (ports port..port+n-1)")
	delay := flag.Duration("delay", 0, "artificial response delay")
	flag.Parse()

	for i := 0; i < *n; i++ {
		port := *base + i
		id := strconv.Itoa(port)
		body := []byte(`{"ok":true,"upstream":"` + id + `"}`)
		mux := http.NewServeMux()
		mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
			if *delay > 0 {
				time.Sleep(*delay)
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Upstream", id)
			_, _ = w.Write(body)
		})
		go func() {
			log.Fatal(http.ListenAndServe(fmt.Sprintf("127.0.0.1:%d", port), mux))
		}()
	}
	log.Printf("mock upstreams on 127.0.0.1:%d-%d", *base, *base+*n-1)
	select {}
}
