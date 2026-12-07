package main

import (
	"log"
	"net/http"
	"os"

	"example.com/helloapi"
)

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Fatal(http.ListenAndServe(addr, helloapi.NewHandler()))
}
