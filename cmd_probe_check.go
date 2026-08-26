package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"

	"github.com/openpaw/openpaw/internal/handlers"
)

func main() {
	h := handlers.NewCanvasHandler()
	for _, u := range os.Args[1:] {
		rr := httptest.NewRecorder()
		h.Probe(rr, httptest.NewRequest(http.MethodGet, "/probe?url="+u, nil))
		fmt.Printf("%-34s %s\n", u, rr.Body.String())
	}
}
