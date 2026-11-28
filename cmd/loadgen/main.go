// loadgen is a closed-loop HTTP load generator: N workers, each sends the next
// request as soon as the previous one finishes. Latencies go into HDR histograms.
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HdrHistogram/hdrhistogram-go"
)

type result struct {
	hist   *hdrhistogram.Histogram
	ok     int64
	non2xx int64
	errs   int64
}

func main() {
	url := flag.String("url", "http://127.0.0.1:8080/healthz", "target URL")
	conc := flag.Int("c", 32, "concurrent workers")
	dur := flag.Duration("d", 10*time.Second, "test duration")
	warm := flag.Duration("warmup", 2*time.Second, "warmup (not measured)")
	flag.Parse()

	client := &http.Client{Transport: &http.Transport{
		MaxIdleConns:        *conc,
		MaxIdleConnsPerHost: *conc,
		MaxConnsPerHost:     *conc,
		DisableCompression:  true,
	}}

	var measuring atomic.Bool
	var stop atomic.Bool
	results := make([]*result, *conc)
	var wg sync.WaitGroup
	for i := range results {
		r := &result{hist: hdrhistogram.New(1, 60_000_000, 3)} // 1us..60s
		results[i] = r
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				start := time.Now()
				resp, err := client.Get(*url)
				if err == nil {
					_, _ = io.Copy(io.Discard, resp.Body) // drain so the conn is reused
					resp.Body.Close()
				}
				lat := time.Since(start)
				if !measuring.Load() {
					continue
				}
				switch {
				case err != nil:
					r.errs++
				case resp.StatusCode/100 != 2:
					r.non2xx++
				default:
					r.ok++
				}
				if err == nil {
					_ = r.hist.RecordValue(lat.Microseconds())
				}
			}
		}()
	}

	time.Sleep(*warm)
	t0 := time.Now()
	measuring.Store(true)
	time.Sleep(*dur)
	measuring.Store(false)
	elapsed := time.Since(t0)
	stop.Store(true)
	wg.Wait()

	total := hdrhistogram.New(1, 60_000_000, 3)
	var ok, non2xx, errs int64
	for _, r := range results {
		total.Merge(r.hist)
		ok += r.ok
		non2xx += r.non2xx
		errs += r.errs
	}
	fmt.Printf("target      %s\n", *url)
	fmt.Printf("workers     %d, duration %s\n", *conc, elapsed.Round(time.Millisecond))
	fmt.Printf("requests    %d ok, %d non-2xx, %d errors\n", ok, non2xx, errs)
	fmt.Printf("throughput  %.0f req/s\n", float64(ok+non2xx)/elapsed.Seconds())
	for _, q := range []float64{50, 90, 99, 99.9} {
		fmt.Printf("p%-5v      %d us\n", q, total.ValueAtQuantile(q))
	}
	fmt.Printf("max         %d us\n", total.Max())
	if errs > 0 {
		os.Exit(1)
	}
}
