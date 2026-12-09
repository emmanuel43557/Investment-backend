package wallet

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBTCPayClientUsesSupportedPaymentMethods(t *testing.T) {
	tests := []struct {
		name          string
		environment   string
		asset         string
		network       string
		paymentMethod string
		returnedID    string
	}{
		{name: "bitcoin testnet", environment: "local", asset: "tBTC", network: "bitcoin-testnet", paymentMethod: "BTC", returnedID: "BTC-CHAIN"},
		{name: "bitcoin mainnet", environment: "production", asset: "BTC", network: "bitcoin", paymentMethod: "BTC", returnedID: "BTC-CHAIN"},
		{name: "tether tron", environment: "production", asset: "USDT", network: "tron", paymentMethod: "USDT_Tron", returnedID: "USDT_Tron"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("Authorization"); got != "token api-key" {
					t.Errorf("Authorization = %q, want token api-key", got)
				}

				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/api/v1/stores/store-id/invoices":
					var request struct {
						Amount   string `json:"amount"`
						Currency string `json:"currency"`
						Checkout struct {
							PaymentMethods     []string `json:"paymentMethods"`
							LazyPaymentMethods *bool    `json:"lazyPaymentMethods"`
						} `json:"checkout"`
					}
					if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
						t.Errorf("decode invoice request: %v", err)
					} else {
						if request.Amount != "25" || request.Currency != "USD" {
							t.Errorf("invoice amount/currency = %s/%s, want 25/USD", request.Amount, request.Currency)
						}
						if len(request.Checkout.PaymentMethods) != 1 || request.Checkout.PaymentMethods[0] != tt.paymentMethod {
							t.Errorf("paymentMethods = %v, want [%s]", request.Checkout.PaymentMethods, tt.paymentMethod)
						}
						if request.Checkout.LazyPaymentMethods == nil || *request.Checkout.LazyPaymentMethods {
							t.Error("lazyPaymentMethods must be explicitly disabled")
						}
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"id":"invoice-id"}`))
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/invoices/invoice-id/payment-methods":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`[{"paymentMethodId":"` + tt.returnedID + `","destination":"deposit-address","amount":"0.00025","activated":true}]`))
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			client := NewBTCPayClient(server.URL+"/", "store-id", "api-key", tt.environment)
			address, providerRef, cryptoAmount, err := client.CreateDepositAddress(
				context.Background(), "user-id", tt.asset, tt.network, "25",
			)
			if err != nil {
				t.Fatal(err)
			}
			if address != "deposit-address" || providerRef != "invoice-id" || cryptoAmount != "0.00025" {
				t.Fatalf("got address %q, provider ref %q, crypto amount %q", address, providerRef, cryptoAmount)
			}
		})
	}
}

func TestBTCPayClientRejectsWrongBitcoinNetworkForEnvironment(t *testing.T) {
	tests := []struct {
		name        string
		environment string
		asset       string
		network     string
	}{
		{name: "production refuses testnet", environment: "production", asset: "tBTC", network: "bitcoin-testnet"},
		{name: "local refuses mainnet", environment: "local", asset: "BTC", network: "bitcoin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := NewBTCPayClient("http://example.invalid", "store-id", "api-key", tt.environment)
			if _, _, _, err := client.CreateDepositAddress(
				context.Background(), "user-id", tt.asset, tt.network, "25",
			); err == nil {
				t.Fatal("expected wrong environment/network pair to be rejected")
			}
		})
	}
}

func TestBTCPayClientRejectsUnsupportedPaymentMethod(t *testing.T) {
	client := NewBTCPayClient("http://example.invalid", "store-id", "api-key", "production")
	if _, _, _, err := client.CreateDepositAddress(context.Background(), "user-id", "USDT", "bitcoin", "25"); err == nil {
		t.Fatal("expected unsupported asset/network error")
	}
}

func TestBTCPayClientIncludesProviderErrorDetails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"unauthorized","message":"API key lacks invoice permission","token":"must-not-be-logged"}`))
	}))
	defer server.Close()

	client := NewBTCPayClient(server.URL, "store-id", "api-key", "production")
	_, _, _, err := client.CreateDepositAddress(
		context.Background(), "user-id", "BTC", "bitcoin", "25",
	)
	if err == nil {
		t.Fatal("expected BTCPay authorization failure")
	}
	if !strings.Contains(err.Error(), "HTTP 401") ||
		!strings.Contains(err.Error(), "code=unauthorized") ||
		!strings.Contains(err.Error(), "API key lacks invoice permission") {
		t.Fatalf("error does not include provider diagnostics: %v", err)
	}
	if strings.Contains(err.Error(), "must-not-be-logged") {
		t.Fatalf("error included an unapproved provider response field: %v", err)
	}
}

func TestBTCPayWebhookSignature(t *testing.T) {
	body := []byte(`{"type":"InvoiceSettled","invoiceId":"invoice-id"}`)
	mac := hmac.New(sha256.New, []byte("webhook-secret"))
	_, _ = mac.Write(body)
	signature := hex.EncodeToString(mac.Sum(nil))

	if !VerifyBTCPayWebhookSignature(body, "sha256="+signature, "webhook-secret") {
		t.Fatal("expected valid signature to pass")
	}
	if VerifyBTCPayWebhookSignature(body, signature, "wrong-secret") {
		t.Fatal("expected invalid signature to fail")
	}
	if VerifyBTCPayWebhookSignature(body, "not-hex", "webhook-secret") {
		t.Fatal("expected malformed signature to fail")
	}
}

func TestParseBTCPayWebhookEvent(t *testing.T) {
	event, err := ParseBTCPayWebhookEvent([]byte(`{"type":"InvoiceSettled","invoiceId":"invoice-id"}`))
	if err != nil {
		t.Fatal(err)
	}
	if event.Type != "InvoiceSettled" || event.InvoiceID != "invoice-id" {
		t.Fatalf("unexpected event: %+v", event)
	}

	manualEvent, err := ParseBTCPayWebhookEvent([]byte(`{"type":"InvoiceSettled","invoiceId":"invoice-id","manuallyMarked":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if !manualEvent.ManuallyMarked {
		t.Fatal("expected manually marked flag to be parsed")
	}

	if _, err := ParseBTCPayWebhookEvent([]byte(`{"type":"InvoiceSettled"}`)); err == nil {
		t.Fatal("expected settled event without invoice ID to fail")
	}
}
