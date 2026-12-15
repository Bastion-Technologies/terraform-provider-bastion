package client

import (
	"context"
	"net/http"
	"net/url"
)

const webhooksPath = "/api/main/webhooks"

// Webhook receives the events it subscribes to. Secret is only returned on creation.
type Webhook struct {
	ID        string   `json:"id"`
	URL       string   `json:"url"`
	Secret    string   `json:"secret"`
	Events    []string `json:"events"`
	Enabled   bool     `json:"enabled"`
	Status    string   `json:"status"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

type WebhookUpdate struct {
	URL     string   `json:"url"`
	Events  []string `json:"events"`
	Enabled bool     `json:"enabled"`
}

// ListWebhooks returns every webhook of the organisation, without their secrets.
func (c *Client) ListWebhooks(ctx context.Context) ([]Webhook, error) {
	var resp struct {
		Webhooks []Webhook `json:"webhooks"`
	}
	err := c.get(ctx, webhooksPath, nil, &resp)
	return resp.Webhooks, err
}

// CreateWebhook creates an enabled webhook.
func (c *Client) CreateWebhook(ctx context.Context, webhookURL string, events []string) (*Webhook, error) {
	body := struct {
		URL    string   `json:"url"`
		Events []string `json:"events"`
	}{webhookURL, events}

	var created Webhook
	if err := c.do(ctx, http.MethodPost, webhooksPath, nil, body, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

// UpdateWebhook replaces a webhook's URL, events and enabled flag. A new URL must answer
// the verification challenge.
func (c *Client) UpdateWebhook(ctx context.Context, id string, update WebhookUpdate) (*Webhook, error) {
	var updated Webhook
	if err := c.do(ctx, http.MethodPut, webhooksPath+"/"+url.PathEscape(id), nil, update, &updated); err != nil {
		return nil, err
	}
	return &updated, nil
}

// DeleteWebhook deletes a webhook. Deleting a missing webhook succeeds.
func (c *Client) DeleteWebhook(ctx context.Context, id string) error {
	body := struct {
		WebhookIDs []string `json:"webhookIds"`
	}{[]string{id}}

	return c.do(ctx, http.MethodDelete, webhooksPath, nil, body, nil)
}
