package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/Bastion-Technologies/terraform-provider-bastion/internal/client"
)

func TestProviderConfiguresAClient(t *testing.T) {
	for _, endpoint := range []tftypes.Value{
		tftypes.NewValue(tftypes.String, nil),
		tftypes.NewValue(tftypes.String, "https://app.bastion.tech"),
		tftypes.NewValue(tftypes.String, "http://localhost:3000"),
		tftypes.NewValue(tftypes.String, "http://127.0.0.1:3000"),
	} {
		resp := configure(t, tftypes.NewValue(tftypes.String, "ak_test"), endpoint)

		if resp.Diagnostics.HasError() {
			t.Fatalf("endpoint %s: unexpected diagnostics %v", endpoint, resp.Diagnostics)
		}
		if _, ok := resp.ResourceData.(*client.Client); !ok {
			t.Errorf("endpoint %s: expected a client, got %T", endpoint, resp.ResourceData)
		}
	}
}

func TestProviderRequiresAnAPIKey(t *testing.T) {
	t.Setenv("BASTION_API_KEY", "")

	resp := configure(t, tftypes.NewValue(tftypes.String, nil), tftypes.NewValue(tftypes.String, nil))

	expectError(t, resp, "Missing API key")
}

func TestProviderRejectsAnInsecureEndpoint(t *testing.T) {
	for _, endpoint := range []string{"app.bastion.tech", "http://app.bastion.tech", "ftp://app.bastion.tech"} {
		resp := configure(t, tftypes.NewValue(tftypes.String, "ak_test"), tftypes.NewValue(tftypes.String, endpoint))

		expectError(t, resp, "Invalid endpoint")
	}
}

func TestProviderRejectsUnknownValues(t *testing.T) {
	resp := configure(t, tftypes.NewValue(tftypes.String, tftypes.UnknownValue), tftypes.NewValue(tftypes.String, nil))

	expectError(t, resp, "Unknown api_key")
}

func TestValueOrEnvPrefersTheConfiguration(t *testing.T) {
	t.Setenv("BASTION_TEST", "from_env")

	cases := []struct {
		value types.String
		env   string
		want  string
	}{
		{types.StringValue("from_config"), "BASTION_TEST", "from_config"},
		{types.StringNull(), "BASTION_TEST", "from_env"},
		{types.StringNull(), "BASTION_UNSET", "fallback"},
	}

	for _, tc := range cases {
		if got := valueOrEnv(tc.value, tc.env, "fallback"); got != tc.want {
			t.Errorf("valueOrEnv(%s, %s) = %q, want %q", tc.value, tc.env, got, tc.want)
		}
	}
}

func configure(t *testing.T, apiKey, endpoint tftypes.Value) *provider.ConfigureResponse {
	t.Helper()
	ctx := context.Background()
	p := New("test")()

	var schemaResp provider.SchemaResponse
	p.Schema(ctx, provider.SchemaRequest{}, &schemaResp)

	config := tfsdk.Config{
		Schema: schemaResp.Schema,
		Raw: tftypes.NewValue(
			tftypes.Object{AttributeTypes: map[string]tftypes.Type{"api_key": tftypes.String, "endpoint": tftypes.String}},
			map[string]tftypes.Value{"api_key": apiKey, "endpoint": endpoint},
		),
	}

	var resp provider.ConfigureResponse
	p.Configure(ctx, provider.ConfigureRequest{Config: config}, &resp)
	return &resp
}

func expectError(t *testing.T, resp *provider.ConfigureResponse, summary string) {
	t.Helper()
	for _, d := range resp.Diagnostics.Errors() {
		if d.Summary() == summary {
			return
		}
	}
	t.Errorf("expected the %q error, got %v", summary, resp.Diagnostics)
}
