package stream

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestServeSSE_SendsSnapshotAndPush(t *testing.T) {
	hub := NewHub()
	snapshot := BalanceEvent{
		Available: "10",
		Invested:  "20",
		Earned:    "3",
		Total:     "33",
		AsOf:      "2026-01-01T10:00:00Z",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.ServeSSE(w, r, "user-1", snapshot)
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("content type = %q, want text/event-stream", response.Header.Get("Content-Type"))
	}

	reader := bufio.NewReader(response.Body)
	readEvent := func() string {
		t.Helper()
		var lines []string
		for {
			line, readErr := reader.ReadString('\n')
			if readErr != nil {
				t.Fatalf("read event stream: %v", readErr)
			}
			if strings.TrimSpace(line) == "" {
				return strings.Join(lines, "\n")
			}
			lines = append(lines, strings.TrimSpace(line))
		}
	}

	firstEvent := readEvent()
	if !strings.Contains(firstEvent, "event: balance") ||
		!strings.Contains(firstEvent, `"available":"10"`) {
		t.Fatalf("snapshot event = %q", firstEvent)
	}

	hub.Push("user-1", BalanceEvent{
		Available: "9",
		Invested:  "21",
		Earned:    "3",
		Total:     "33",
		AsOf:      time.Date(2026, 1, 1, 10, 1, 0, 0, time.UTC).Format(time.RFC3339),
	})
	secondEvent := readEvent()
	if !strings.Contains(secondEvent, "event: balance") ||
		!strings.Contains(secondEvent, `"invested":"21"`) {
		t.Fatalf("push event = %q", secondEvent)
	}
}
