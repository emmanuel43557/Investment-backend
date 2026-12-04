package wallet

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Provider is the interface any payment provider must satisfy.
type Provider interface {
	// CreateDepositAddress returns a new on-chain address for the given asset/network.
	CreateDepositAddress(ctx context.Context, userID, asset, network string) (address, providerRef string, err error)
}

// BTCPayClient talks to a BTCPay Server instance.
type BTCPayClient struct {
	baseURL  string
	storeID  string
	apiKey   string
	http     *http.Client
}

func NewBTCPayClient(baseURL, storeID, apiKey string) *BTCPayClient {
	return &BTCPayClient{
		baseURL: baseURL,
		storeID: storeID,
		apiKey:  apiKey,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

type btcpayAddressReq struct {
	PaymentMethod string `json:"paymentMethod"` // e.g. "BTC", "USDT_Tron"
}

type btcpayAddressResp struct {
	Address string `json:"address"`
	ID      string `json:"id"`
}

func (c *BTCPayClient) CreateDepositAddress(ctx context.Context, userID, asset, network string) (string, string, error) {
	method := asset
	if network != "" && network != "bitcoin" {
		method = asset + "_" + network
	}

	body, _ := json.Marshal(btcpayAddressReq{PaymentMethod: method})
	url := fmt.Sprintf("%s/api/v1/stores/%s/payment-requests", c.baseURL, c.storeID)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", "", fmt.Errorf("build btcpay request: %w", err)
	}
	req.Header.Set("Authorization", "token "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("btcpay request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("btcpay returned status %d", resp.StatusCode)
	}

	var result btcpayAddressResp
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", "", fmt.Errorf("decode btcpay response: %w", err)
	}
	return result.Address, result.ID, nil
}
