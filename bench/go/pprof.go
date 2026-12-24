package main

import (
	"log"
	"net/http"
	"net/http/pprof"
	"os"
)

// init starts a pprof listener when BENCH_PPROF_ADDR is set (for example
// 127.0.0.1:39999). scripts/bench-compare profile uses it to take a CPU
// profile of the server while it is under load. It is off by default, so a
// normal measurement runs without it.
func init() {
	addr := os.Getenv("BENCH_PPROF_ADDR")
	if addr == "" {
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/heap", pprof.Handler("heap").ServeHTTP)
	mux.HandleFunc("/debug/pprof/allocs", pprof.Handler("allocs").ServeHTTP)
	go func() {
		srv := &http.Server{Addr: addr, Handler: mux}
		if err := srv.ListenAndServe(); err != nil {
			log.Printf("bench: pprof listener: %v", err)
		}
	}()
}
