package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/justinas/nosurf"
)

func TestCSRFMiddlewareAllowsConfiguredFrontendOrigin(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/csrf" {
			_ = json.NewEncoder(w).Encode(map[string]string{"csrf_token": nosurf.Token(r)})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	handler, err := newCSRFMiddleware(next, []string{"http://localhost:3000"}, false)
	if err != nil {
		t.Fatal(err)
	}

	tokenRequest := httptest.NewRequest(http.MethodGet, "http://localhost:8080/csrf", nil)
	tokenRequest.Header.Set("Origin", "http://localhost:3000")
	tokenResponse := httptest.NewRecorder()
	handler.ServeHTTP(tokenResponse, tokenRequest)
	if tokenResponse.Code != http.StatusOK {
		t.Fatalf("GET /csrf status = %d, want %d", tokenResponse.Code, http.StatusOK)
	}

	var tokenResponseBody struct {
		Token string `json:"csrf_token"`
	}
	if err := json.Unmarshal(tokenResponse.Body.Bytes(), &tokenResponseBody); err != nil {
		t.Fatal(err)
	}
	if tokenResponseBody.Token == "" {
		t.Fatal("GET /csrf returned an empty token")
	}

	request := httptest.NewRequest(http.MethodPost, "http://localhost:8080/v1/deposits", nil)
	request.Header.Set("Origin", "http://localhost:3000")
	request.Header.Set(nosurf.HeaderName, tokenResponseBody.Token)
	for _, cookie := range tokenResponse.Result().Cookies() {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("POST with configured origin and CSRF token status = %d, want %d", response.Code, http.StatusNoContent)
	}
}
