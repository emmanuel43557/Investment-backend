package handler

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/emmanuel43557/Investment-backend/internal/service"
)

func TestBTCPayWebhookIgnoresManuallyMarkedInvoice(t *testing.T) {
	const secret = "test-webhook-secret"
	body := []byte(`{"type":"InvoiceSettled","invoiceId":"invoice-id","manuallyMarked":true}`)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)

	request := httptest.NewRequest(http.MethodPost, "/webhooks/btcpay", bytes.NewReader(body))
	request.Header.Set("BTCPay-Sig", hex.EncodeToString(mac.Sum(nil)))
	response := httptest.NewRecorder()
	handler := &Handlers{services: &service.Services{BTCPayWebhookSecret: secret}}

	handler.btcpayWebhook(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if !strings.Contains(response.Body.String(), "ignored_manual_settlement") {
		t.Fatalf("response = %s, want ignored manual settlement", response.Body.String())
	}
}
