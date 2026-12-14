package client

import (
	"context"
	"errors"
	"net/url"
	"strconv"
)

const findingsPageSize = 1000

// IssueFinding is one finding, with an id that stays the same for its whole life.
type IssueFinding struct {
	ID            string  `json:"id"`
	AggregationID string  `json:"aggregationId"`
	Module        string  `json:"module"`
	Type          string  `json:"type"`
	Category      string  `json:"category"`
	Status        string  `json:"status"`
	Criticality   string  `json:"criticality"`
	AssetName     *string `json:"assetName"`
	CreatedAt     string  `json:"createdAt"`
	UpdatedAt     string  `json:"updatedAt"`
	ClosedAt      *string `json:"closedAt"`
}

// IssueFindingsFilter narrows ListIssueFindings. Empty fields don't filter.
type IssueFindingsFilter struct {
	Module       string
	UpdatedSince string
}

type issueFindingsPage struct {
	Findings   []IssueFinding `json:"findings"`
	NextCursor string         `json:"nextCursor"`
}

// ListIssueFindings returns every finding matching filter, following all pages.
func (c *Client) ListIssueFindings(ctx context.Context, filter IssueFindingsFilter) ([]IssueFinding, error) {
	query := url.Values{"pageSize": {strconv.Itoa(findingsPageSize)}}
	if filter.Module != "" {
		query.Set("module", filter.Module)
	}
	if filter.UpdatedSince != "" {
		query.Set("updatedSince", filter.UpdatedSince)
	}

	findings := []IssueFinding{}
	for {
		var page issueFindingsPage
		if err := c.get(ctx, "/api/main/issues/findings", query, &page); err != nil {
			return nil, err
		}

		if page.Findings == nil {
			return nil, errors.New("unexpected response from the findings API: no findings list")
		}
		findings = append(findings, page.Findings...)
		if page.NextCursor == "" {
			return findings, nil
		}
		if page.NextCursor == query.Get("cursor") {
			return nil, errors.New("the API returned the same findings cursor twice")
		}
		query.Set("cursor", page.NextCursor)
	}
}
