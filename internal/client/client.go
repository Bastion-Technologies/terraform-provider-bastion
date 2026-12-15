package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

const maxRetryWait = time.Minute

type Client struct {
	endpoint     string
	apiKey       string
	userAgent    string
	httpClient   *http.Client
	maxRetries   int
	minRetryWait time.Duration
}

// New returns a client for the API served at endpoint, such as https://app.bastion.tech.
func New(endpoint, apiKey, userAgent string) *Client {
	return &Client{
		endpoint:     strings.TrimRight(endpoint, "/"),
		apiKey:       apiKey,
		userAgent:    userAgent,
		httpClient:   &http.Client{Timeout: time.Minute},
		maxRetries:   4,
		minRetryWait: time.Second,
	}
}

type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Bastion API returned %d: %s", e.StatusCode, e.Message)
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	return c.do(ctx, http.MethodGet, path, query, nil, out)
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}

	for attempt := 0; ; attempt++ {
		resp, err := c.send(ctx, method, path, query, payload)
		if err != nil {
			if ctx.Err() != nil || method == http.MethodPost || attempt == c.maxRetries {
				return err
			}
			if err := c.waitBeforeRetry(ctx, attempt, nil, err.Error()); err != nil {
				return err
			}
			continue
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			defer func() { _ = resp.Body.Close() }()
			if out == nil {
				return nil
			}
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				return fmt.Errorf("unexpected response from %s %s: %w", method, path, err)
			}
			return nil
		}

		apiErr := readAPIError(resp)
		if !isRetryable(method, resp.StatusCode) || attempt == c.maxRetries {
			return apiErr
		}

		if err := c.waitBeforeRetry(ctx, attempt, resp.Header, apiErr.Error()); err != nil {
			return err
		}
	}
}

func (c *Client) waitBeforeRetry(ctx context.Context, attempt int, header http.Header, reason string) error {
	wait := c.retryWait(attempt, header)
	tflog.Warn(ctx, "Retrying a Bastion API request", map[string]any{
		"attempt": attempt + 1,
		"wait":    wait.String(),
		"reason":  reason,
	})
	return sleep(ctx, wait)
}

func (c *Client) send(ctx context.Context, method, path string, query url.Values, payload []byte) (*http.Response, error) {
	target := c.endpoint + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}

	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.httpClient.Do(req)
}

func readAPIError(resp *http.Response) *APIError {
	defer func() { _ = resp.Body.Close() }()

	var body struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
	if body.Message == "" {
		body.Message = http.StatusText(resp.StatusCode)
	}

	return &APIError{StatusCode: resp.StatusCode, Message: body.Message}
}

// A 429 comes from the WAF before the API runs, so even a POST is safe to resend. A 5xx or a
// network error may come after a POST took effect, and resending it could create a duplicate.
func isRetryable(method string, statusCode int) bool {
	if statusCode == http.StatusTooManyRequests {
		return true
	}
	return statusCode >= http.StatusInternalServerError && method != http.MethodPost
}

func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

func (c *Client) retryWait(attempt int, header http.Header) time.Duration {
	if seconds, err := strconv.Atoi(header.Get("Retry-After")); err == nil && seconds >= 0 {
		return min(time.Duration(seconds)*time.Second, maxRetryWait)
	}

	return min(c.minRetryWait<<attempt, maxRetryWait)
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
