package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/emmanuel43557/Investment-backend/internal/auth"
	appmiddleware "github.com/emmanuel43557/Investment-backend/internal/middleware"
	"github.com/emmanuel43557/Investment-backend/internal/repository"
	"github.com/emmanuel43557/Investment-backend/internal/server"
	"github.com/emmanuel43557/Investment-backend/internal/service"
	"github.com/emmanuel43557/Investment-backend/internal/wallet"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"
	"github.com/go-redis/redis_rate/v10"
	"github.com/justinas/nosurf"
)

type Handlers struct {
	server   *server.Server
	services *service.Services
}

func NewHandlers(s *server.Server, services *service.Services) (*Handlers, error) {
	h := &Handlers{server: s, services: services}
	router := chi.NewRouter()
	router.Use(cors.Handler(cors.Options{
		AllowedOrigins:   services.CORSAllowedOrigins,
		AllowedMethods:   []string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodOptions},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "Idempotency-Key", "Last-Event-ID", "X-CSRF-Token"},
		ExposedHeaders:   []string{"Content-Type"},
		AllowCredentials: true,
		MaxAge:           300,
	}))
	router.Use(appmiddleware.RateLimit(
		redis_rate.NewLimiter(services.Redis),
		"api",
		redis_rate.PerMinute(120),
	))

	router.Get("/healthz", h.health)
	router.Get("/readyz", h.ready)
	router.Get("/csrf", h.csrfToken)
	router.Post("/webhooks/btcpay", h.btcpayWebhook)

	router.Route("/v1", func(v1 chi.Router) {
		v1.Route("/auth", func(r chi.Router) {
			r.Use(appmiddleware.RateLimit(
				redis_rate.NewLimiter(services.Redis),
				"auth",
				redis_rate.PerMinute(10),
			))
			r.Post("/nonce", h.issueNonce)
			r.Post("/verify", h.verifyWallet)
			r.Post("/refresh", h.refresh)
			r.Group(func(protected chi.Router) {
				protected.Use(appmiddleware.Authenticate(services.JWTSecret))
				protected.Post("/logout", h.logout)
				protected.Post("/logout-all", h.logoutAll)
				protected.Get("/sessions", h.listSessions)
				protected.Delete("/sessions/{id}", h.revokeSession)
			})
		})

		v1.Get("/plans", h.listPlans)
		v1.Group(func(protected chi.Router) {
			protected.Use(appmiddleware.Authenticate(services.JWTSecret))
			protected.Get("/me", h.me)
			protected.Get("/balance/stream", h.balanceStream)
			protected.Post("/investments", h.createInvestment)
			protected.Get("/investments", h.listInvestments)
			protected.Get("/investments/{id}", h.getInvestment)
			protected.Post("/deposits", h.createDepositAddress)
			protected.Get("/deposits", h.listDeposits)
			protected.Get("/deposits/{id}", h.getDeposit)
		})
	})

	csrf, err := newCSRFMiddleware(router, services.CORSAllowedOrigins, services.CookieSecure)
	if err != nil {
		return nil, err
	}
	s.SetHandler(csrf)
	return h, nil
}

func newCSRFMiddleware(next http.Handler, allowedOrigins []string, cookieSecure bool) (http.Handler, error) {
	csrf := nosurf.New(next)
	csrf.SetBaseCookie(http.Cookie{
		Name:     nosurf.CookieName,
		Path:     "/",
		HttpOnly: true,
		Secure:   cookieSecure,
		SameSite: cookieSameSite(cookieSecure),
	})
	originValidator, err := nosurf.StaticOrigins(allowedOrigins...)
	if err != nil {
		return nil, fmt.Errorf("configure CSRF allowed origins: %w", err)
	}
	csrf.SetIsAllowedOriginFunc(originValidator)
	csrf.SetFailureHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Allow the CORS origin header through on CSRF failures so the browser
		// can read the 403 response body instead of getting a network error.
		if origin := r.Header.Get("Origin"); origin != "" {
			for _, allowed := range allowedOrigins {
				if allowed == origin || allowed == "*" {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					break
				}
			}
		}
		writeError(w, http.StatusForbidden, "csrf_failed", "CSRF token is missing or invalid")
	}))
	// Auth endpoints use wallet signatures as CSRF protection.
	// Refresh uses an HttpOnly cookie — no CSRF risk.
	// Webhooks are HMAC-verified.
	csrf.ExemptPath("/webhooks/wallet")
	csrf.ExemptPath("/webhooks/btcpay")
	csrf.ExemptGlob("/v1/auth/*")
	return csrf, nil
}

func (h *Handlers) balanceStream(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	events, err := h.services.Investment.BalanceEvents(
		r.Context(),
		[]string{claims.UserID},
		time.Now().UTC(),
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "balance_unavailable", "could not load balance")
		return
	}
	h.services.StreamHub.ServeSSE(w, r, claims.UserID, events[claims.UserID])
}

func (h *Handlers) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handlers) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.server.DB.Pool.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "not_ready", "database is unavailable")
		return
	}
	if err := h.services.Redis.Ping(ctx).Err(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "not_ready", "Redis is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (h *Handlers) csrfToken(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"csrf_token": nosurf.Token(r)})
}

func (h *Handlers) issueNonce(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Address string `json:"address"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	message, err := h.services.Auth.IssueNonce(r.Context(), request.Address)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_address", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": message})
}

func (h *Handlers) verifyWallet(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Message   string `json:"message"`
		Signature string `json:"signature"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	result, err := h.services.Auth.Verify(r.Context(), request.Message, request.Signature, r.RemoteAddr, r.UserAgent())
	if err != nil {
		writeError(w, http.StatusUnauthorized, "wallet_verification_failed", err.Error())
		return
	}
	h.setAuthCookies(w, result)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": userResponse{
			ID:           result.User.ID,
			SessionID:    result.Session.ID,
			Address:      result.User.WalletAddress,
			Status:       result.User.Status,
			TotalBalance: result.User.TotalBalance,
			CreatedAt:    result.User.CreatedAt,
		},
	})
}

func (h *Handlers) refresh(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("refresh_token")
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "refresh token is missing")
		return
	}
	result, err := h.services.Auth.Refresh(r.Context(), cookie.Value)
	if err != nil {
		clearAuthCookies(w, h.services.CookieSecure)
		writeError(w, http.StatusUnauthorized, "refresh_failed", "refresh token is invalid or expired")
		return
	}
	h.setAuthCookies(w, result)
	writeJSON(w, http.StatusOK, map[string]string{"status": "refreshed"})
}

func (h *Handlers) logout(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if err := h.services.Auth.Logout(r.Context(), claims.SessionID, claims.UserID); err != nil {
		writeError(w, http.StatusInternalServerError, "logout_failed", "could not revoke session")
		return
	}
	clearAuthCookies(w, h.services.CookieSecure)
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (h *Handlers) logoutAll(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if err := h.services.Auth.LogoutAll(r.Context(), claims.UserID); err != nil {
		writeError(w, http.StatusInternalServerError, "logout_failed", "could not revoke sessions")
		return
	}
	clearAuthCookies(w, h.services.CookieSecure)
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (h *Handlers) listSessions(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	sessions, err := h.services.Auth.ListSessions(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "session_list_failed", "could not list sessions")
		return
	}
	response := make([]sessionResponse, 0, len(sessions))
	for _, session := range sessions {
		response = append(response, sessionResponse{
			ID:        session.ID,
			IP:        session.IP,
			UserAgent: session.UserAgent,
			CreatedAt: session.CreatedAt,
			ExpiresAt: session.ExpiresAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": response})
}

func (h *Handlers) revokeSession(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if err := h.services.Auth.RevokeSession(r.Context(), chi.URLParam(r, "id"), claims.UserID); err != nil {
		writeError(w, http.StatusInternalServerError, "session_revoke_failed", "could not revoke session")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) me(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	user, err := h.services.Auth.GetUser(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user_not_found", "user profile not found")
		return
	}
	writeJSON(w, http.StatusOK, userResponse{
		ID:           user.ID,
		SessionID:    claims.SessionID,
		Address:      user.WalletAddress,
		Status:       user.Status,
		TotalBalance: user.TotalBalance,
		CreatedAt:    user.CreatedAt,
	})
}

func (h *Handlers) listPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := h.services.Plans.ListActive(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "plans_unavailable", "could not load plans")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plans": plans})
}

func (h *Handlers) createInvestment(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	idempotencyKey := r.Header.Get("Idempotency-Key")
	if idempotencyKey == "" || len(idempotencyKey) > 100 {
		writeError(w, http.StatusBadRequest, "invalid_idempotency_key", "Idempotency-Key is required and must be at most 100 characters")
		return
	}
	var request struct {
		PlanID string `json:"plan_id"`
		Amount string `json:"amount"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	investment, err := h.services.Investment.Create(
		r.Context(), claims.UserID, request.PlanID, request.Amount, idempotencyKey,
	)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrInsufficientBalance):
			writeError(w, http.StatusConflict, "insufficient_balance", "available balance is insufficient")
		case errors.Is(err, repository.ErrInvalidInvestment):
			writeError(w, http.StatusBadRequest, "invalid_investment", "plan or amount is invalid")
		case errors.Is(err, repository.ErrIdempotencyConflict):
			writeError(w, http.StatusConflict, "idempotency_conflict", "Idempotency-Key was already used for a different request")
		case errors.Is(err, repository.ErrIdempotencyInProgress):
			writeError(w, http.StatusConflict, "request_in_progress", "a request with this Idempotency-Key is still in progress")
		default:
			log.Printf("[Investments] create for user %s failed: %v", claims.UserID, err)
			writeError(w, http.StatusInternalServerError, "investment_failed", "could not create investment")
		}
		return
	}
	h.pushBalanceUpdate(r.Context(), claims.UserID)
	writeJSON(w, http.StatusCreated, investment)
}

func (h *Handlers) listInvestments(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 100")
			return
		}
		limit = parsed
	}
	investments, err := h.services.Investment.List(
		r.Context(), claims.UserID, r.URL.Query().Get("status"),
		r.URL.Query().Get("cursor"), limit,
	)
	if err != nil {
		if errors.Is(err, service.ErrInvalidInvestmentStatus) {
			writeError(w, http.StatusBadRequest, "invalid_status", err.Error())
			return
		}
		log.Printf("[Investments] list for user %s failed: %v", claims.UserID, err)
		writeError(w, http.StatusInternalServerError, "investments_unavailable", "could not load investments")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"investments": investments})
}

func (h *Handlers) getInvestment(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	investment, err := h.services.Investment.Get(r.Context(), claims.UserID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "investment_not_found", "investment not found")
		return
	}
	writeJSON(w, http.StatusOK, investment)
}

func (h *Handlers) createDepositAddress(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	var request struct {
		Asset     string `json:"asset"`
		Network   string `json:"network"`
		AmountUSD string `json:"amount_usd"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if request.Asset == "" || request.Network == "" || request.AmountUSD == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "asset, network, and amount_usd are required")
		return
	}
	address, err := h.services.Deposits.CreateAddress(
		r.Context(),
		claims.UserID,
		request.Asset,
		request.Network,
		request.AmountUSD,
	)
	if err != nil {
		if errors.Is(err, service.ErrInvalidDepositAmount) {
			writeError(w, http.StatusBadRequest, "invalid_deposit_amount", "deposit amount must be positive and have at most 18 decimal places")
			return
		}
		log.Printf(
			"[Deposits] create address failed: environment=%s asset=%s network=%s error=%v",
			h.services.Environment,
			request.Asset,
			request.Network,
			err,
		)
		writeError(w, http.StatusServiceUnavailable, "deposit_provider_unavailable", "could not create deposit address")
		return
	}
	writeJSON(w, http.StatusOK, address)
}

func (h *Handlers) btcpayWebhook(w http.ResponseWriter, r *http.Request) {
	if h.services.BTCPayWebhookSecret == "" {
		writeError(w, http.StatusServiceUnavailable, "webhook_not_configured", "BTCPay webhook is not configured")
		return
	}
	const maxWebhookBody = 1 << 20
	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_webhook", "could not read webhook body")
		return
	}
	if len(body) > maxWebhookBody {
		writeError(w, http.StatusRequestEntityTooLarge, "webhook_too_large", "webhook body exceeds the allowed size")
		return
	}
	if !wallet.VerifyBTCPayWebhookSignature(
		body,
		r.Header.Get("BTCPay-Sig"),
		h.services.BTCPayWebhookSecret,
	) {
		writeError(w, http.StatusUnauthorized, "invalid_webhook_signature", "BTCPay webhook signature is invalid")
		return
	}
	event, err := wallet.ParseBTCPayWebhookEvent(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_webhook", "webhook event is malformed")
		return
	}
	if event.Type != "InvoiceSettled" {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
		return
	}
	if event.ManuallyMarked {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored_manual_settlement"})
		return
	}
	userID, credited, err := h.services.Deposits.ProcessBTCPayInvoiceSettled(r.Context(), event.InvoiceID, body)
	if err != nil {
		log.Printf("[Deposits] process BTCPay invoice %s failed: %v", event.InvoiceID, err)
		writeError(w, http.StatusInternalServerError, "deposit_credit_failed", "could not process confirmed deposit")
		return
	}
	if credited {
		h.pushBalanceUpdate(r.Context(), userID)
		writeJSON(w, http.StatusOK, map[string]string{"status": "credited"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "duplicate"})
}

func (h *Handlers) listDeposits(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit must be between 1 and 100")
			return
		}
		limit = parsed
	}
	deposits, err := h.services.Deposits.ListDeposits(r.Context(), claims.UserID, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "deposits_unavailable", "could not load deposits")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deposits": deposits})
}

func (h *Handlers) getDeposit(w http.ResponseWriter, r *http.Request) {
	claims, ok := appmiddleware.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	deposit, err := h.services.Deposits.GetDeposit(r.Context(), claims.UserID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "deposit_not_found", "deposit not found")
		return
	}
	writeJSON(w, http.StatusOK, deposit)
}

func (h *Handlers) pushBalanceUpdate(ctx context.Context, userID string) {
	events, err := h.services.Investment.BalanceEvents(ctx, []string{userID}, time.Now().UTC())
	if err != nil {
		log.Printf("[SSE] Build balance update for user %s: %v", userID, err)
		return
	}
	h.services.StreamHub.Push(userID, events[userID])
}

type userResponse struct {
	ID           string    `json:"id"`
	SessionID    string    `json:"session_id"`
	Address      string    `json:"address"`
	Status       string    `json:"status"`
	TotalBalance string    `json:"total_balance"`
	CreatedAt    time.Time `json:"created_at"`
}

type sessionResponse struct {
	ID        string    `json:"id"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (h *Handlers) setAuthCookies(w http.ResponseWriter, result *service.AuthResult) {
	sameSite := cookieSameSite(h.services.CookieSecure)
	http.SetCookie(w, &http.Cookie{
		Name: "access_token", Value: result.AccessToken, Path: "/", HttpOnly: true,
		Secure: h.services.CookieSecure, SameSite: sameSite,
		MaxAge: int(auth.AccessTokenTTL.Seconds()),
	})
	http.SetCookie(w, &http.Cookie{
		Name: "refresh_token", Value: result.RefreshToken, Path: "/v1/auth", HttpOnly: true,
		Secure: h.services.CookieSecure, SameSite: sameSite,
		MaxAge: int(auth.RefreshTokenTTL.Seconds()),
	})
}

func cookieSameSite(secure bool) http.SameSite {
	if secure {
		return http.SameSiteNoneMode
	}
	return http.SameSiteLaxMode
}

func clearAuthCookies(w http.ResponseWriter, secure bool) {
	for _, cookie := range []http.Cookie{
		{Name: "access_token", Path: "/"},
		{Name: "refresh_token", Path: "/v1/auth"},
	} {
		cookie.Value = ""
		cookie.HttpOnly = true
		cookie.Secure = secure
		cookie.SameSite = cookieSameSite(secure)
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(1, 0)
		http.SetCookie(w, &cookie)
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body is invalid")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
