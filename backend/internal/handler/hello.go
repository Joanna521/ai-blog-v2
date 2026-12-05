package handler

import (
	"net/http"
	"backend/internal/service"
)

func HelloHandler(w http.ResponseWriter, r *http.Request) {
	msg := service.SayHello()
	w.Write([]byte(msg))
}
