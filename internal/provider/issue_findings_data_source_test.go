package provider

import (
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestIssueFindingsDataSource(t *testing.T) {
	endpoint := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("module") != "core" || r.URL.Query().Get("updatedSince") != "2026-11-20T00:00:00Z" {
			t.Errorf("unexpected query %s", r.URL.RawQuery)
		}

		writeJSON(w, http.StatusOK, map[string]any{"findings": []map[string]any{
			{
				"id": "f-1", "aggregationId": "agg-1", "module": "core", "type": "SPF_MISSING", "category": "EMAIL",
				"status": "open", "criticality": "high", "assetName": "bastion.tech",
				"createdAt": "2026-11-20T10:00:00.000Z", "updatedAt": "2026-11-21T10:00:00.000Z",
			},
			{
				"id": "f-2", "aggregationId": "agg-2", "module": "core", "type": "DMARC_MISSING", "category": "EMAIL",
				"status": "close_automatically", "criticality": "medium",
				"createdAt": "2026-11-20T10:00:00.000Z", "updatedAt": "2026-11-22T10:00:00.000Z",
				"closedAt": "2026-11-22T10:00:00.000Z",
			},
		}})
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerConfig(endpoint) + `
data "bastion_issue_findings" "core" {
  module        = "core"
  updated_since = "2026-11-20T00:00:00Z"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.bastion_issue_findings.core", "findings.#", "2"),
				resource.TestCheckResourceAttr("data.bastion_issue_findings.core", "findings.0.id", "f-1"),
				resource.TestCheckResourceAttr("data.bastion_issue_findings.core", "findings.0.asset_name", "bastion.tech"),
				resource.TestCheckNoResourceAttr("data.bastion_issue_findings.core", "findings.0.closed_at"),
				resource.TestCheckResourceAttr("data.bastion_issue_findings.core", "findings.1.status", "close_automatically"),
				resource.TestCheckResourceAttr("data.bastion_issue_findings.core", "findings.1.closed_at", "2026-11-22T10:00:00.000Z"),
				resource.TestCheckNoResourceAttr("data.bastion_issue_findings.core", "findings.1.asset_name"),
			),
		}},
	})
}

func TestIssueFindingsDataSourceRejectsAnInvalidDate(t *testing.T) {
	endpoint := newFakeAPI(t, func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("the API must not be called")
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerConfig(endpoint) + `
data "bastion_issue_findings" "core" {
  updated_since = "yesterday"
}
`,
			ExpectError: regexp.MustCompile("Invalid date-time"),
		}},
	})
}

func TestIssueFindingsDataSourceReportsAPIErrors(t *testing.T) {
	endpoint := newFakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Unknown module: nope."})
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerConfig(endpoint) + `
data "bastion_issue_findings" "core" {
  module = "nope"
}
`,
			ExpectError: regexp.MustCompile("Unknown module: nope."),
		}},
	})
}
