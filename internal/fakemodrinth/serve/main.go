// Command serve runs the fake Modrinth for end-to-end tests:
//
//	go run ./internal/fakemodrinth/serve -addr 0.0.0.0:8097
//
// Listen where both Warden and its server containers reach it (the Docker
// bridge, 172.17.0.1, from a container). Every request is logged, and a route
// the fake does not know is logged as such, so a missing one is easy to spot.
package main

import (
	"flag"
	"log"
	"net/http"

	"warden/internal/fakemodrinth"
)

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8097", "listen address")
	flag.Parse()
	h := fakemodrinth.Default().Handler()
	log.Printf("fake Modrinth listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { //nolint:gosec // test server
		rec := &recorder{ResponseWriter: w, status: http.StatusOK}
		h.ServeHTTP(rec, r)
		log.Printf("%d %s %s", rec.status, r.Method, r.URL.RequestURI())
	})))
}
