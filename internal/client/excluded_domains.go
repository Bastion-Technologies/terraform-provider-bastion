package client

import (
	"context"
	"net/http"
	"strconv"
)

const excludedDomainsPath = "/api/scan/excluded-domains"

// ExcludedDomain is a domain, and every subdomain beneath it, left out of the scans.
type ExcludedDomain struct {
	ID        int64   `json:"excludedDomainId"`
	Domain    string  `json:"domain"`
	Comment   *string `json:"comment"`
	CreatedAt string  `json:"createdAt"`
}

func (c *Client) ListExcludedDomains(ctx context.Context) ([]ExcludedDomain, error) {
	var domains []ExcludedDomain
	err := c.get(ctx, excludedDomainsPath, nil, &domains)
	return domains, err
}

// CreateExcludedDomain excludes domain. Excluding an already excluded domain returns the
// existing exclusion, with its original comment.
func (c *Client) CreateExcludedDomain(ctx context.Context, domain string, comment *string) (*ExcludedDomain, error) {
	body := struct {
		Domain  string  `json:"domain"`
		Comment *string `json:"comment,omitempty"`
	}{domain, comment}

	var created ExcludedDomain
	if err := c.do(ctx, http.MethodPost, excludedDomainsPath, nil, body, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

func (c *Client) DeleteExcludedDomain(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, excludedDomainsPath+"/"+strconv.FormatInt(id, 10), nil, nil, nil)
}
