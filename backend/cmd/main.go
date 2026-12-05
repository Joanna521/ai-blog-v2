package main

import (
	"fmt"
	"net/http"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "Hello from %s!", "ai-blog-v2")
	})
	fmt.Printf("%s listening on :8080\n", "ai-blog-v2")
	http.ListenAndServe(":8080", nil)
}
