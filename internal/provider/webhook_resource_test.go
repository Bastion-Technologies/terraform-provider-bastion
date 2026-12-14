package provider

import (
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestWebhookResource(t *testing.T) {
	api := newFakeAPIServer(t)
	const name = "bastion_webhook.alerts"
	const id = "00000000-0000-0000-0000-000000000001"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		CheckDestroy:             api.checkWebhookCount(0),
		Steps: []resource.TestStep{
			{
				Config: providerConfig(api.URL) + `
resource "bastion_webhook" "alerts" {
  url     = "https://hooks.example.com/bastion"
  events  = ["alert.created"]
  enabled = false
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", id),
					resource.TestCheckResourceAttr(name, "enabled", "false"),
					resource.TestCheckResourceAttr(name, "secret", "whsec_1"),
					resource.TestCheckResourceAttr(name, "status", "TO_VERIFY"),
					api.checkWriteCalls("POST /api/main/webhooks", "PUT /api/main/webhooks/"+id),
				),
			},
			{
				Config: providerConfig(api.URL) + `
resource "bastion_webhook" "alerts" {
  url    = "https://hooks.example.com/bastion/v2"
  events = ["alert.created", "alert.status_changed"]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", id),
					resource.TestCheckResourceAttr(name, "url", "https://hooks.example.com/bastion/v2"),
					resource.TestCheckResourceAttr(name, "events.#", "2"),
					resource.TestCheckResourceAttr(name, "enabled", "true"),
					resource.TestCheckResourceAttr(name, "secret", "whsec_1"),
					resource.TestCheckResourceAttr(name, "status", "ACTIVE"),
				),
			},
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"secret"},
			},
		},
	})
}

func TestWebhookResourceCreatesAnEnabledWebhookInOneCall(t *testing.T) {
	api := newFakeAPIServer(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{{
			Config: providerConfig(api.URL) + `
resource "bastion_webhook" "alerts" {
  url    = "https://hooks.example.com/bastion"
  events = ["alert.created"]
}
`,
			Check: api.checkWriteCalls("POST /api/main/webhooks"),
		}},
	})
}

func TestWebhookResourceReplacesAWebhookItCouldNotDisable(t *testing.T) {
	api := newFakeAPIServer(t)
	config := providerConfig(api.URL) + `
resource "bastion_webhook" "alerts" {
  url     = "https://hooks.example.com/bastion"
  events  = ["alert.created"]
  enabled = false
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					api.mu.Lock()
					defer api.mu.Unlock()
					api.failNextUpdate = true
				},
				Config:      config,
				ExpectError: regexp.MustCompile("Unable to disable the new webhook"),
			},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("bastion_webhook.alerts", "id", "00000000-0000-0000-0000-000000000002"),
					resource.TestCheckResourceAttr("bastion_webhook.alerts", "enabled", "false"),
					api.checkWebhookCount(1),
				),
			},
		},
	})
}

func TestWebhookResourceKeepsItsStateWhenANewURLFailsVerification(t *testing.T) {
	api := newFakeAPIServer(t)
	config := func(url string) string {
		return providerConfig(api.URL) + fmt.Sprintf(`
resource "bastion_webhook" "alerts" {
  url    = %q
  events = ["alert.created"]
}
`, url)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("https://hooks.example.com/bastion")},
			{
				Config:      config("https://unverifiable.example.com/bastion"),
				ExpectError: regexp.MustCompile("URL verification failed"),
			},
			{Config: config("https://hooks.example.com/bastion"), PlanOnly: true},
		},
	})
}

func TestWebhookResourceRevertsAChangeMadeOutsideTerraform(t *testing.T) {
	api := newFakeAPIServer(t)
	const id = "00000000-0000-0000-0000-000000000001"
	config := providerConfig(api.URL) + `
resource "bastion_webhook" "alerts" {
  url     = "https://hooks.example.com/bastion"
  events  = ["alert.created"]
  enabled = false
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
					webhook := api.webhooks[id]
					webhook.Enabled = true
					api.webhooks[id] = webhook
				},
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("bastion_webhook.alerts", "enabled", "false"),
					api.checkWriteCalls("POST /api/main/webhooks", "PUT /api/main/webhooks/"+id, "PUT /api/main/webhooks/"+id),
				),
			},
		},
	})
}

func TestWebhookResourceValidatesTheEvents(t *testing.T) {
	for events, message := range map[string]string{`[]`: "at least 1", `["alert.create"]`: "alert.created"} {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProviderFactories,
			Steps: []resource.TestStep{{
				Config: providerConfig("https://app.bastion.tech") + `
resource "bastion_webhook" "alerts" {
  url    = "https://hooks.example.com/bastion"
  events = ` + events + `
}
`,
				ExpectError: regexp.MustCompile(message),
			}},
		})
	}
}

func (api *fakeAPI) checkWebhookCount(want int) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		api.mu.Lock()
		defer api.mu.Unlock()
		if len(api.webhooks) != want {
			return fmt.Errorf("expected %d webhooks in the API, got %d", want, len(api.webhooks))
		}
		return nil
	}
}

func (api *fakeAPI) checkWriteCalls(want ...string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if got := api.writeCalls(); !slices.Equal(got, want) {
			return fmt.Errorf("unexpected API writes %v, want %v", got, want)
		}
		return nil
	}
}
