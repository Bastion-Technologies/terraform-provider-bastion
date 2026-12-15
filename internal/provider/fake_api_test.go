package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Bastion-Technologies/terraform-provider-bastion/internal/client"
)

type fakeAPI struct {
	mu              sync.Mutex
	URL             string
	nextID          int64
	excludedDomains map[int64]client.ExcludedDomain
	webhooks        map[string]client.Webhook
	calls           []string
	failNextUpdate  bool
}

func newFakeAPIServer(t *testing.T) *fakeAPI {
	t.Helper()
	api := &fakeAPI{excludedDomains: map[int64]client.ExcludedDomain{}, webhooks: map[string]client.Webhook{}}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/scan/excluded-domains", api.listExcludedDomains)
	mux.HandleFunc("POST /api/scan/excluded-domains", api.createExcludedDomain)
	mux.HandleFunc("DELETE /api/scan/excluded-domains/{id}", api.deleteExcludedDomain)
	mux.HandleFunc("GET /api/main/webhooks", api.listWebhooks)
	mux.HandleFunc("POST /api/main/webhooks", api.createWebhook)
	mux.HandleFunc("PUT /api/main/webhooks/{id}", api.updateWebhook)
	mux.HandleFunc("DELETE /api/main/webhooks", api.deleteWebhooks)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.mu.Lock()
		defer api.mu.Unlock()
		if r.Method != http.MethodGet {
			api.calls = append(api.calls, r.Method+" "+r.URL.Path)
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	api.URL = server.URL
	return api
}

func (api *fakeAPI) newID() int64 {
	api.nextID++
	return api.nextID
}

func (api *fakeAPI) writeCalls() []string {
	api.mu.Lock()
	defer api.mu.Unlock()
	return append([]string(nil), api.calls...)
}

func (api *fakeAPI) listExcludedDomains(w http.ResponseWriter, _ *http.Request) {
	domains := []client.ExcludedDomain{}
	for _, d := range api.excludedDomains {
		domains = append(domains, d)
	}
	writeJSON(w, http.StatusOK, domains)
}

func (api *fakeAPI) createExcludedDomain(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Domain  string  `json:"domain"`
		Comment *string `json:"comment"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	domain := strings.ToLower(strings.TrimSpace(body.Domain))

	for _, d := range api.excludedDomains {
		if d.Domain == domain {
			writeJSON(w, http.StatusCreated, d)
			return
		}
	}

	created := client.ExcludedDomain{ID: api.newID(), Domain: domain, Comment: body.Comment, CreatedAt: "2026-12-03T10:00:00.000Z"}
	api.excludedDomains[created.ID] = created
	writeJSON(w, http.StatusCreated, created)
}

func (api *fakeAPI) deleteExcludedDomain(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if _, ok := api.excludedDomains[id]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Excluded domain not found"})
		return
	}
	delete(api.excludedDomains, id)
	w.WriteHeader(http.StatusNoContent)
}

func (api *fakeAPI) listWebhooks(w http.ResponseWriter, _ *http.Request) {
	webhooks := []client.Webhook{}
	for _, webhook := range api.webhooks {
		webhook.Secret = ""
		webhooks = append(webhooks, webhook)
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhooks": webhooks})
}

func (api *fakeAPI) createWebhook(w http.ResponseWriter, r *http.Request) {
	var body client.WebhookUpdate
	_ = json.NewDecoder(r.Body).Decode(&body)

	id := api.newID()
	created := client.Webhook{
		ID: fmt.Sprintf("00000000-0000-0000-0000-%012d", id), URL: body.URL, Secret: fmt.Sprintf("whsec_%d", id),
		Events: body.Events, Enabled: true, Status: "TO_VERIFY",
		CreatedAt: "2026-12-03T10:00:00.000Z", UpdatedAt: "2026-12-03T10:00:00.000Z",
	}
	api.webhooks[created.ID] = created
	writeJSON(w, http.StatusOK, created)
}

func (api *fakeAPI) updateWebhook(w http.ResponseWriter, r *http.Request) {
	webhook, ok := api.webhooks[r.PathValue("id")]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Webhook not found"})
		return
	}

	var body client.WebhookUpdate
	_ = json.NewDecoder(r.Body).Decode(&body)
	if api.failNextUpdate || strings.Contains(body.URL, "unverifiable") {
		api.failNextUpdate = false
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "URL verification failed: challenge failed"})
		return
	}
	if body.URL != webhook.URL {
		webhook.Status = "ACTIVE"
	}
	webhook.URL, webhook.Events, webhook.Enabled = body.URL, body.Events, body.Enabled
	webhook.UpdatedAt = "2026-12-03T11:00:00.000Z"
	api.webhooks[webhook.ID] = webhook

	webhook.Secret = ""
	writeJSON(w, http.StatusOK, webhook)
}

func (api *fakeAPI) deleteWebhooks(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WebhookIDs []string `json:"webhookIds"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	for _, id := range body.WebhookIDs {
		delete(api.webhooks, id)
	}
	w.WriteHeader(http.StatusNoContent)
}
