package handler

import (
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"time"
)

const (
	healthServiceName    = "ai-blog-v2"
	healthServiceVersion = "2.0.0"
	healthStatusOK       = "ok"
	healthStatusReady    = "ready"
)

// healthStartTime 记录当前进程启动时间，用于计算 uptime。
var healthStartTime = time.Now()

// HealthPayload 是健康检查接口的响应结构体。
type HealthPayload struct {
	Status      string `json:"status"`
	Service     string `json:"service"`
	Version     string `json:"version"`
	UptimeSec   int64  `json:"uptime_seconds"`
	GoVersion   string `json:"go_version"`
	NumGoroutine int   `json:"goroutine_count"`
	Timestamp   string `json:"timestamp"`
}

// Health 返回服务的基础健康信息。
// GET /health
func Health(w http.ResponseWriter, r *http.Request) {
	if !allowHealthMethod(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	writeHealthJSON(w, r, http.StatusOK, buildHealthPayload(healthStatusOK))
}

// Liveness 是存活探针，只要进程能响应即视为存活。
// GET /health/live
func Liveness(w http.ResponseWriter, r *http.Request) {
	if !allowHealthMethod(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	writeHealthJSON(w, r, http.StatusOK, buildHealthPayload(healthStatusOK))
}

// Readiness 是就绪探针，供容器编排或网关判断服务是否可接流量。
// GET /health/ready
func Readiness(w http.ResponseWriter, r *http.Request) {
	if !allowHealthMethod(w, r, http.MethodGet, http.MethodHead) {
		return
	}
	writeHealthJSON(w, r, http.StatusOK, buildHealthPayload(healthStatusReady))
}

// HealthHandler 返回可直接注册到路由上的 http.HandlerFunc。
func HealthHandler() http.HandlerFunc {
	return Health
}

func buildHealthPayload(status string) HealthPayload {
	return HealthPayload{
		Status:        status,
		Service:       healthServiceName,
		Version:       healthServiceVersion,
		UptimeSec:     int64(time.Since(healthStartTime).Seconds()),
		GoVersion:     runtime.Version(),
		NumGoroutine:  runtime.NumGoroutine(),
		Timestamp:     time.Now().Format(time.RFC3339),
	}
}

func allowHealthMethod(w http.ResponseWriter, r *http.Request, methods ...string) bool {
	for _, m := range methods {
		if r.Method == m {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(methods, ", "))
	writeHealthJSON(w, r, http.StatusMethodNotAllowed, map[string]string{
		"error": "method not allowed",
	})
	return false
}

func writeHealthJSON(w http.ResponseWriter, r *http.Request, statusCode int, payload interface{}) {
	body, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(statusCode)

	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}
