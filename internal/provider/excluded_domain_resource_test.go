package provider

import (
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/Bastion-Technologies/terraform-provider-bastion/internal/client"
)

func TestExcludedDomainResource(t *testing.T) {
	api := newFakeAPIServer(t)
	const name = "bastion_excluded_domain.staging"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		CheckDestroy:             api.checkNoExcludedDomain,
		Steps: []resource.TestStep{
			{
				Config: providerConfig(api.URL) + `
resource "bastion_excluded_domain" "staging" {
  domain  = "staging.example.com"
  comment = "Pre-production"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "1"),
					resource.TestCheckResourceAttr(name, "domain", "staging.example.com"),
					resource.TestCheckResourceAttr(name, "comment", "Pre-production"),
					resource.TestCheckResourceAttr(name, "created_at", "2026-12-03T10:00:00.000Z"),
				),
			},
			{
				Config: providerConfig(api.URL) + `
resource "bastion_excluded_domain" "staging" {
  domain  = "staging.example.com"
  comment = "Pre-production, owned by the platform team"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "2"),
					resource.TestCheckResourceAttr(name, "comment", "Pre-production, owned by the platform team"),
					api.checkExcludedDomainIDs(2),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateId:     "02",
				ImportStateVerify: true,
			},
		},
	})
}

func TestExcludedDomainResourceRequiresTheCanonicalSpelling(t *testing.T) {
	for _, domain := range []string{"Staging.example.com", " staging.example.com", "staging.example.com.", "localhost"} {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviderFactories,
			Steps: []resource.TestStep{{
				Config:      providerConfig("https://app.bastion.tech") + fmt.Sprintf(`resource "bastion_excluded_domain" "x" { domain = %q }`, domain),
				ExpectError: regexp.MustCompile("must be a lowercase ASCII domain"),
			}},
		})
	}
}

func TestExcludedDomainResourceRecreatesAnExclusionRemovedOutsideTerraform(t *testing.T) {
	api := newFakeAPIServer(t)
	config := providerConfig(api.URL) + `
resource "bastion_excluded_domain" "staging" {
  domain = "staging.example.com"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					api.mu.Lock()
					defer api.mu.Unlock()
					clear(api.excludedDomains)
				},
				Config: config,
				Check:  resource.TestCheckResourceAttr("bastion_excluded_domain.staging", "id", "2"),
			},
		},
	})
}

func TestExcludedDomainResourceRefusesADomainAlreadyExcluded(t *testing.T) {
	for _, comment := range []string{"", "Pre-production"} {
		api := newFakeAPIServer(t)
		api.excludedDomains[7] = client.ExcludedDomain{ID: 7, Domain: "staging.example.com"}
		commentAttribute := ""
		if comment != "" {
			commentAttribute = fmt.Sprintf("comment = %q", comment)
		}

		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviderFactories,
			Steps: []resource.TestStep{{
				Config: providerConfig(api.URL) + fmt.Sprintf(`
resource "bastion_excluded_domain" "staging" {
  domain = "staging.example.com"
  %s
}
`, commentAttribute),
				ExpectError: regexp.MustCompile(`(?s)Domain already excluded.*with\s+id\s+7`),
			}},
		})

		if calls := api.writeCalls(); len(calls) != 0 {
			t.Errorf("expected no write to the API, got %v", calls)
		}
	}
}

func (api *fakeAPI) checkNoExcludedDomain(_ *terraform.State) error {
	return api.checkExcludedDomainIDs()(nil)
}

func (api *fakeAPI) checkExcludedDomainIDs(want ...int64) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		api.mu.Lock()
		defer api.mu.Unlock()
		if len(api.excludedDomains) != len(want) {
			return errors.New("unexpected excluded domains in the API")
		}
		for _, id := range want {
			if _, ok := api.excludedDomains[id]; !ok {
				return errors.New("unexpected excluded domains in the API")
			}
		}
		return nil
	}
}
