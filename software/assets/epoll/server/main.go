package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func fakeHandler(w http.ResponseWriter, r *http.Request) {
	secStr := strings.TrimPrefix(r.URL.Path, "/fake1/")
	sec, err := strconv.ParseFloat(secStr, 64)
	if err != nil || !(sec >= 0 && sec <= 60) {
		http.Error(w, "invalid seconds (expected 0..60)", http.StatusBadRequest)
		return
	}

	d := time.Duration(sec * float64(time.Second))
	time.Sleep(d)

	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Connection", "close")
	_, _ = fmt.Fprintf(w, "ok path=%s slept=%v\n", r.URL.Path, d)
}

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/fake1/", fakeHandler)
	return mux
}

func main() {
	addr := "127.0.0.1:18080"
	if len(os.Args) > 1 {
		addr = os.Args[1]
	}
	log.Printf("listening on http://%s", addr)
	if err := http.ListenAndServe(addr, newMux()); err != nil {
		log.Fatal(err)
	}
}
