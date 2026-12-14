package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var testProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"bastion": providerserver.NewProtocol6WithError(New("test")()),
}

func TestProviderRequiresAnAPIKey(t *testing.T) {
	t.Setenv("BASTION_API_KEY", "")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      `data "bastion_issue_findings" "all" {}`,
			ExpectError: regexp.MustCompile("Missing API key"),
		}},
	})
}

func TestProviderRejectsARelativeEndpoint(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
provider "bastion" {
  api_key  = "ak_test"
  endpoint = "app.bastion.tech"
}

data "bastion_issue_findings" "all" {}
`,
			ExpectError: regexp.MustCompile("Invalid endpoint"),
		}},
	})
}

func TestProviderReadsItsConfigurationFromTheEnvironment(t *testing.T) {
	var gotKey atomic.Value
	endpoint := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey.Store(r.Header.Get("Authorization"))
		writeJSON(w, http.StatusOK, map[string]any{"findings": []any{}})
	})
	t.Setenv("BASTION_API_KEY", "ak_from_env")
	t.Setenv("BASTION_ENDPOINT", endpoint)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `data "bastion_issue_findings" "all" {}`,
			Check: func(_ *terraform.State) error {
				if got := gotKey.Load(); got != "Bearer ak_from_env" {
					return fmt.Errorf("unexpected Authorization %v", got)
				}
				return nil
			},
		}},
	})
}

func TestProviderPrefersItsConfigurationToTheEnvironment(t *testing.T) {
	t.Setenv("BASTION_API_KEY", "ak_from_env")
	t.Setenv("BASTION_ENDPOINT", "https://unreachable.invalid")
	endpoint := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer ak_test" {
			t.Errorf("unexpected Authorization %q", got)
		}
		writeJSON(w, http.StatusOK, map[string]any{"findings": []any{}})
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerConfig(endpoint) + `data "bastion_issue_findings" "all" {}`,
		}},
	})
}

func TestProviderRejectsAPlainHTTPEndpoint(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config:      providerConfig("http://app.bastion.tech") + `data "bastion_issue_findings" "all" {}`,
			ExpectError: regexp.MustCompile("Invalid endpoint"),
		}},
	})
}

func TestAccIssueFindingsDataSource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "bastion_issue_findings" "recent" {
  module        = "core"
  updated_since = "2026-01-01T00:00:00Z"
}
`,
			Check: resource.TestCheckResourceAttrSet("data.bastion_issue_findings.recent", "findings.#"),
		}},
	})
}

func TestAccExcludedDomainResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "bastion_excluded_domain" "acceptance" {
  domain  = "terraform-acceptance.example.com"
  comment = "Terraform provider acceptance test"
}
`,
				Check: resource.TestCheckResourceAttrSet("bastion_excluded_domain.acceptance", "id"),
			},
			{ResourceName: "bastion_excluded_domain.acceptance", ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestAccWebhookResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "bastion_webhook" "acceptance" {
  url     = "https://example.com/bastion-terraform-acceptance"
  events  = ["alert.created"]
  enabled = false
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("bastion_webhook.acceptance", "secret"),
					resource.TestCheckResourceAttr("bastion_webhook.acceptance", "enabled", "false"),
				),
			},
			{
				ResourceName:            "bastion_webhook.acceptance",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"secret"},
			},
		},
	})
}

func testAccPreCheck(t *testing.T) {
	if os.Getenv("BASTION_API_KEY") == "" {
		t.Fatal("BASTION_API_KEY must be set for acceptance tests")
	}
}

func newFakeAPI(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

func providerConfig(endpoint string) string {
	return fmt.Sprintf(`
provider "bastion" {
  api_key  = "ak_test"
  endpoint = %q
}
`, endpoint)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
