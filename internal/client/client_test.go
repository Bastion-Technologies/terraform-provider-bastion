package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDoSendsAnAuthenticatedRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/things" || r.URL.RawQuery != "since=2026-11-20T00%3A00%3A00Z" {
			t.Errorf("unexpected URL %s", r.URL)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer ak_test" {
			t.Errorf("unexpected Authorization %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != "terraform-provider-bastion/test" {
			t.Errorf("unexpected User-Agent %q", got)
		}
		writeJSON(w, http.StatusOK, map[string]any{"name": "a"})
	}))
	defer server.Close()

	var out struct {
		Name string `json:"name"`
	}
	c := New(server.URL+"/", "ak_test", "terraform-provider-bastion/test")
	err := c.do(context.Background(), http.MethodGet, "/api/things", url.Values{"since": {"2026-11-20T00:00:00Z"}}, nil, &out)

	if err != nil || out.Name != "a" {
		t.Errorf("unexpected result %+v, %v", out, err)
	}
}

func TestDoRetriesThrottledAndFailedRequests(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusBadGateway} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			if calls.Load() == 1 {
				w.Header().Set("Retry-After", "0")
				writeJSON(w, status, map[string]any{"message": "try again"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{})
		}))

		err := get(newTestClient(server.URL))
		server.Close()

		if err != nil || calls.Load() != 2 {
			t.Errorf("status %d: expected a successful retry, got %d calls and %v", status, calls.Load(), err)
		}
	}
}

func TestDoGivesUpAfterMaxRetries(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{})
	}))
	defer server.Close()

	err := get(newTestClient(server.URL))

	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusServiceUnavailable || apiErr.Message != "Service Unavailable" {
		t.Errorf("unexpected error %v", err)
	}
	if calls.Load() != 5 {
		t.Errorf("expected 5 calls, got %d", calls.Load())
	}
}

func TestDoDoesNotRetryClientErrors(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Unknown module: nope."})
	}))
	defer server.Close()

	err := get(newTestClient(server.URL))

	if err == nil || err.Error() != "Bastion API returned 400: Unknown module: nope." || calls.Load() != 1 {
		t.Errorf("expected one call and the API message, got %d calls and %v", calls.Load(), err)
	}
}

func TestDoOnlyRetriesAPostWhenThrottled(t *testing.T) {
	for status, wantCalls := range map[int]int32{http.StatusTooManyRequests: 2, http.StatusBadGateway: 1} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("unexpected request %s %s", r.Method, r.Header.Get("Content-Type"))
			}
			if calls.Load() == 1 {
				w.Header().Set("Retry-After", "0")
				writeJSON(w, status, map[string]any{})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{})
		}))

		_ = post(newTestClient(server.URL))
		server.Close()

		if calls.Load() != wantCalls {
			t.Errorf("status %d: expected %d calls, got %d", status, wantCalls, calls.Load())
		}
	}
}

func TestDoRetriesNetworkErrorsExceptForAPost(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		if calls.Load() == 1 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{})
	}))
	defer server.Close()

	if err := get(newTestClient(server.URL)); err != nil || calls.Load() != 2 {
		t.Errorf("expected a GET to be retried once, got %d calls and %v", calls.Load(), err)
	}

	calls.Store(0)
	if err := post(newTestClient(server.URL)); err == nil || calls.Load() != 1 {
		t.Errorf("expected a POST not to be retried, got %d calls and %v", calls.Load(), err)
	}
}

func TestDoStopsWaitingWhenTheContextIsCancelled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "60")
		writeJSON(w, http.StatusTooManyRequests, map[string]any{})
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := newTestClient(server.URL).do(ctx, http.MethodGet, "/api/things", nil, nil, &struct{}{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected the deadline error, got %v", err)
	}
}

func TestDoReportsAnUnexpectedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html>"))
	}))
	defer server.Close()

	err := get(newTestClient(server.URL))

	if err == nil || !strings.Contains(err.Error(), "unexpected response from GET /api/things") {
		t.Errorf("unexpected error %v", err)
	}
}

func TestRetryWait(t *testing.T) {
	c := New("https://app.bastion.tech", "ak_test", "test")
	cases := []struct {
		attempt    int
		retryAfter string
		want       time.Duration
	}{
		{0, "", time.Second},
		{2, "", 4 * time.Second},
		{10, "", time.Minute},
		{0, "30", 30 * time.Second},
		{0, "3600", time.Minute},
		{1, "soon", 2 * time.Second},
	}

	for _, tc := range cases {
		header := http.Header{}
		if tc.retryAfter != "" {
			header.Set("Retry-After", tc.retryAfter)
		}
		if got := c.retryWait(tc.attempt, header); got != tc.want {
			t.Errorf("retryWait(%d, %q) = %s, want %s", tc.attempt, tc.retryAfter, got, tc.want)
		}
	}
}

func newTestClient(endpoint string) *Client {
	c := New(endpoint, "ak_test", "test")
	c.minRetryWait = time.Millisecond
	return c
}

func get(c *Client) error {
	return c.do(context.Background(), http.MethodGet, "/api/things", nil, nil, &struct{}{})
}

func post(c *Client) error {
	return c.do(context.Background(), http.MethodPost, "/api/things", nil, map[string]string{"name": "a"}, &struct{}{})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
