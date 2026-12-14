package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestListIssueFindingsFollowsPages(t *testing.T) {
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		if r.URL.Path != "/api/main/issues/findings" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer ak_test" {
			t.Errorf("unexpected Authorization %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != "terraform-provider-bastion/test" {
			t.Errorf("unexpected User-Agent %q", got)
		}

		if r.URL.Query().Get("cursor") == "" {
			writeJSON(w, http.StatusOK, map[string]any{"findings": []map[string]any{{"id": "a"}}, "nextCursor": "next"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"findings": []map[string]any{{"id": "b"}}})
	}))
	defer server.Close()

	findings, err := New(server.URL+"/", "ak_test", "terraform-provider-bastion/test").ListIssueFindings(
		context.Background(),
		IssueFindingsFilter{Module: "core", UpdatedSince: "2026-11-20T00:00:00Z"},
	)

	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 || findings[0].ID != "a" || findings[1].ID != "b" {
		t.Errorf("unexpected findings %+v", findings)
	}
	want := []string{
		"module=core&pageSize=1000&updatedSince=2026-11-20T00%3A00%3A00Z",
		"cursor=next&module=core&pageSize=1000&updatedSince=2026-11-20T00%3A00%3A00Z",
	}
	if len(queries) != len(want) || queries[0] != want[0] || queries[1] != want[1] {
		t.Errorf("unexpected queries %v", queries)
	}
}

func TestListIssueFindingsReturnsAnEmptyList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"findings": []any{}})
	}))
	defer server.Close()

	findings, err := newTestClient(server.URL).ListIssueFindings(context.Background(), IssueFindingsFilter{})

	if err != nil || findings == nil || len(findings) != 0 {
		t.Errorf("expected an empty list, got %v, %v", findings, err)
	}
}

func TestGetRetriesThrottledAndFailedRequests(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusBadGateway} {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			if calls.Load() == 1 {
				w.Header().Set("Retry-After", "0")
				writeJSON(w, status, map[string]any{"message": "try again"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"findings": []any{}})
		}))

		_, err := newTestClient(server.URL).ListIssueFindings(context.Background(), IssueFindingsFilter{})
		server.Close()

		if err != nil || calls.Load() != 2 {
			t.Errorf("status %d: expected a successful retry, got %d calls and %v", status, calls.Load(), err)
		}
	}
}

func TestGetGivesUpAfterMaxRetries(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{})
	}))
	defer server.Close()

	_, err := newTestClient(server.URL).ListIssueFindings(context.Background(), IssueFindingsFilter{})

	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusServiceUnavailable || apiErr.Message != "Service Unavailable" {
		t.Errorf("unexpected error %v", err)
	}
	if calls.Load() != 5 {
		t.Errorf("expected 5 calls, got %d", calls.Load())
	}
}

func TestGetDoesNotRetryClientErrors(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Unknown module: nope."})
	}))
	defer server.Close()

	_, err := newTestClient(server.URL).ListIssueFindings(context.Background(), IssueFindingsFilter{Module: "nope"})

	if err == nil || err.Error() != "Bastion API returned 400: Unknown module: nope." || calls.Load() != 1 {
		t.Errorf("expected one call and the API message, got %d calls and %v", calls.Load(), err)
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

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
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
			writeJSON(w, http.StatusOK, map[string]any{"id": "w-1"})
		}))

		_, _ = newTestClient(server.URL).CreateWebhook(context.Background(), "https://hooks.example.com", []string{"alert.created"})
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
		writeJSON(w, http.StatusOK, map[string]any{"webhooks": []any{}})
	}))
	defer server.Close()

	if _, err := newTestClient(server.URL).ListWebhooks(context.Background()); err != nil || calls.Load() != 2 {
		t.Errorf("expected a GET to be retried once, got %d calls and %v", calls.Load(), err)
	}

	calls.Store(0)
	if _, err := newTestClient(server.URL).CreateWebhook(context.Background(), "https://hooks.example.com", nil); err == nil || calls.Load() != 1 {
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

	if _, err := newTestClient(server.URL).ListWebhooks(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected the deadline error, got %v", err)
	}
}

func TestDoReportsAnUnexpectedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html>"))
	}))
	defer server.Close()

	_, err := newTestClient(server.URL).ListExcludedDomains(context.Background())

	if err == nil || !strings.Contains(err.Error(), "unexpected response from GET /api/scan/excluded-domains") {
		t.Errorf("unexpected error %v", err)
	}
}

func TestDeleteSendsTheIDs(t *testing.T) {
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/api/main/webhooks" {
			body, _ := io.ReadAll(r.Body)
			got = append(got, string(body))
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	c := newTestClient(server.URL)

	if err := c.DeleteWebhook(context.Background(), "w-1"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteExcludedDomain(context.Background(), 7); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"DELETE /api/main/webhooks", `{"webhookIds":["w-1"]}`,
		"DELETE /api/scan/excluded-domains/7",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("unexpected requests %v", got)
	}
}

func TestListIssueFindingsStopsOnARepeatedCursor(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"findings": []any{}, "nextCursor": "same"})
	}))
	defer server.Close()

	if _, err := newTestClient(server.URL).ListIssueFindings(context.Background(), IssueFindingsFilter{}); err == nil {
		t.Error("expected an error on a repeated cursor")
	}
}

func TestListIssueFindingsRejectsAResponseWithoutFindings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{})
	}))
	defer server.Close()

	if _, err := newTestClient(server.URL).ListIssueFindings(context.Background(), IssueFindingsFilter{}); err == nil {
		t.Error("expected an error for a response without findings")
	}
}
