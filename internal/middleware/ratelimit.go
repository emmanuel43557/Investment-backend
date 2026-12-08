package middleware

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"

	"github.com/go-redis/redis_rate/v10"
)

func RateLimit(limiter *redis_rate.Limiter, key string, limit redis_rate.Limit) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				host = r.RemoteAddr
			}
			result, err := limiter.Allow(r.Context(), key+":"+host, limit)
			if err != nil {
				writeRateLimitError(w, http.StatusServiceUnavailable, "rate_limiter_unavailable", "request rate limiter is unavailable")
				return
			}
			if result.Allowed == 0 {
				retryAfter := int(result.RetryAfter.Seconds())
				if retryAfter < 1 {
					retryAfter = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
				writeRateLimitError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func writeRateLimitError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
