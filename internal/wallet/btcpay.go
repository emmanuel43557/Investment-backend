package wallet

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Provider is the interface any payment provider must satisfy.
type Provider interface {
	// CreateDepositAddress returns a new on-chain address for the given asset/network.
	CreateDepositAddress(ctx context.Context, userID, asset, network, amountUSD string) (address, providerRef, cryptoAmount string, err error)
}

// BTCPayClient talks to a BTCPay Server instance.
type BTCPayClient struct {
	baseURL     string
	storeID     string
	apiKey      string
	environment string
	http        *http.Client
}

func NewBTCPayClient(baseURL, storeID, apiKey, environment string) *BTCPayClient {
	return &BTCPayClient{
		baseURL:     baseURL,
		storeID:     storeID,
		apiKey:      apiKey,
		environment: environment,
		http:        &http.Client{Timeout: 15 * time.Second},
	}
}

type btcpayInvoiceReq struct {
	Amount   string                `json:"amount"`
	Currency string                `json:"currency"`
	Checkout btcpayCheckoutOptions `json:"checkout"`
}

type btcpayCheckoutOptions struct {
	PaymentMethods     []string `json:"paymentMethods"`
	LazyPaymentMethods bool     `json:"lazyPaymentMethods"`
}

type btcpayInvoiceResp struct {
	ID string `json:"id"`
}

type btcpayPaymentMethod struct {
	PaymentMethodID string `json:"paymentMethodId"`
	Destination     string `json:"destination"`
	Amount          string `json:"amount"`
	Activated       bool   `json:"activated"`
}

func (c *BTCPayClient) CreateDepositAddress(ctx context.Context, userID, asset, network, amountUSD string) (string, string, string, error) {
	var method string
	switch {
	case c.environment == "local" && asset == "tBTC" && network == "bitcoin-testnet":
		method = "BTC"
	case c.environment == "production" && asset == "BTC" && network == "bitcoin":
		method = "BTC"
	case asset == "USDT" && network == "tron":
		method = "USDT_Tron"
	default:
		return "", "", "", fmt.Errorf("unsupported deposit asset/network for %s: %s/%s", c.environment, asset, network)
	}

	body, err := json.Marshal(btcpayInvoiceReq{
		Amount:   amountUSD,
		Currency: "USD",
		Checkout: btcpayCheckoutOptions{
			PaymentMethods:     []string{method},
			LazyPaymentMethods: false,
		},
	})
	if err != nil {
		return "", "", "", fmt.Errorf("encode btcpay request: %w", err)
	}
	baseURL := strings.TrimRight(c.baseURL, "/")
	invoiceURL := fmt.Sprintf("%s/api/v1/stores/%s/invoices", baseURL, url.PathEscape(c.storeID))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, invoiceURL, bytes.NewReader(body))
	if err != nil {
		return "", "", "", fmt.Errorf("build btcpay invoice request: %w", err)
	}
	req.Header.Set("Authorization", "token "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("btcpay invoice request: %w", err)
	}
	if resp.StatusCode >= 300 {
		err := btcpayResponseError(resp, "create invoice")
		resp.Body.Close()
		return "", "", "", err
	}

	var invoice btcpayInvoiceResp
	if err := json.NewDecoder(resp.Body).Decode(&invoice); err != nil {
		resp.Body.Close()
		return "", "", "", fmt.Errorf("decode btcpay invoice response: %w", err)
	}
	resp.Body.Close()
	if invoice.ID == "" {
		return "", "", "", fmt.Errorf("btcpay invoice response has no ID")
	}

	paymentMethodsURL := fmt.Sprintf("%s/api/v1/invoices/%s/payment-methods", baseURL, url.PathEscape(invoice.ID))
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, paymentMethodsURL, nil)
	if err != nil {
		return "", "", "", fmt.Errorf("build btcpay payment-method request: %w", err)
	}
	req.Header.Set("Authorization", "token "+c.apiKey)
	resp, err = c.http.Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("btcpay payment-method request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return "", "", "", btcpayResponseError(resp, "get invoice payment methods")
	}

	var paymentMethods []btcpayPaymentMethod
	if err := json.NewDecoder(resp.Body).Decode(&paymentMethods); err != nil {
		return "", "", "", fmt.Errorf("decode btcpay payment-method response: %w", err)
	}
	availableMethods := make([]string, 0, len(paymentMethods))
	for _, paymentMethod := range paymentMethods {
		availableMethods = append(availableMethods, fmt.Sprintf("%s (activated=%t)", paymentMethod.PaymentMethodID, paymentMethod.Activated))
		matchesMethod := paymentMethod.PaymentMethodID == method ||
			(method == "BTC" && paymentMethod.PaymentMethodID == "BTC-CHAIN")
		if matchesMethod && paymentMethod.Destination != "" && paymentMethod.Amount != "" {
			return paymentMethod.Destination, invoice.ID, paymentMethod.Amount, nil
		}
	}
	if len(availableMethods) == 0 {
		availableMethods = append(availableMethods, "none")
	}
	return "", "", "", fmt.Errorf("btcpay invoice %s has no complete destination for payment method %s; available methods: %s", invoice.ID, method, strings.Join(availableMethods, ", "))
}

func btcpayResponseError(resp *http.Response, operation string) error {
	var providerError struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return fmt.Errorf("btcpay %s failed with HTTP %d (could not read provider error: %v)", operation, resp.StatusCode, err)
	}
	if err := json.Unmarshal(body, &providerError); err != nil {
		return fmt.Errorf("btcpay %s failed with HTTP %d (provider error response was not valid JSON)", operation, resp.StatusCode)
	}

	details := make([]string, 0, 2)
	if providerError.Code != "" {
		details = append(details, "code="+safeLogValue(providerError.Code))
	}
	if providerError.Message != "" {
		details = append(details, "message="+safeLogValue(providerError.Message))
	}
	if len(details) == 0 {
		return fmt.Errorf("btcpay %s failed with HTTP %d (provider returned no error details)", operation, resp.StatusCode)
	}
	return fmt.Errorf("btcpay %s failed with HTTP %d (%s)", operation, resp.StatusCode, strings.Join(details, ", "))
}

func safeLogValue(value string) string {
	value = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, value)
	if len(value) > 300 {
		return value[:300] + "..."
	}
	return value
}

type BTCPayWebhookEvent struct {
	Type           string `json:"type"`
	EventType      string `json:"eventType"`
	InvoiceID      string `json:"invoiceId"`
	ManuallyMarked bool   `json:"manuallyMarked"`
	Data           struct {
		ID string `json:"id"`
	} `json:"data"`
}

func ParseBTCPayWebhookEvent(body []byte) (BTCPayWebhookEvent, error) {
	var event BTCPayWebhookEvent
	if err := json.Unmarshal(body, &event); err != nil {
		return BTCPayWebhookEvent{}, fmt.Errorf("decode btcpay webhook: %w", err)
	}
	if event.Type == "" {
		event.Type = event.EventType
	}
	if event.InvoiceID == "" {
		event.InvoiceID = event.Data.ID
	}
	if event.Type == "" {
		return BTCPayWebhookEvent{}, fmt.Errorf("btcpay webhook has no event type")
	}
	if event.Type == "InvoiceSettled" && event.InvoiceID == "" {
		return BTCPayWebhookEvent{}, fmt.Errorf("settled invoice webhook has no invoice ID")
	}
	return event, nil
}

func VerifyBTCPayWebhookSignature(body []byte, signature, secret string) bool {
	if secret == "" || signature == "" {
		return false
	}
	signature = strings.TrimPrefix(signature, "sha256=")
	provided, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hmac.Equal(provided, mac.Sum(nil))
}
