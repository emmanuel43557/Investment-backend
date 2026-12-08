package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/emmanuel43557/Investment-backend/internal/service"
)

func TestAuthCookiesUseSameSiteBasedOnSecureTransport(t *testing.T) {
	tests := []struct {
		name     string
		secure   bool
		sameSite http.SameSite
	}{
		{name: "local", secure: false, sameSite: http.SameSiteLaxMode},
		{name: "production", secure: true, sameSite: http.SameSiteNoneMode},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := &Handlers{services: &service.Services{CookieSecure: tt.secure}}
			response := httptest.NewRecorder()
			h.setAuthCookies(response, &service.AuthResult{
				AccessToken:  "access",
				RefreshToken: "refresh",
			})

			cookies := response.Result().Cookies()
			if len(cookies) != 2 {
				t.Fatalf("got %d auth cookies, want 2", len(cookies))
			}
			for _, cookie := range cookies {
				if cookie.Secure != tt.secure {
					t.Errorf("%s Secure = %t, want %t", cookie.Name, cookie.Secure, tt.secure)
				}
				if cookie.SameSite != tt.sameSite {
					t.Errorf("%s SameSite = %v, want %v", cookie.Name, cookie.SameSite, tt.sameSite)
				}
			}

			clearResponse := httptest.NewRecorder()
			clearAuthCookies(clearResponse, tt.secure)
			for _, cookie := range clearResponse.Result().Cookies() {
				if cookie.Secure != tt.secure || cookie.SameSite != tt.sameSite {
					t.Errorf("cleared %s cookie has Secure=%t SameSite=%v, want Secure=%t SameSite=%v",
						cookie.Name, cookie.Secure, cookie.SameSite, tt.secure, tt.sameSite)
				}
			}
		})
	}
}
