package provider

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Bastion-Technologies/terraform-provider-bastion/internal/client"
)

const defaultEndpoint = "https://app.bastion.tech"

type bastionProvider struct {
	version string
}

type providerModel struct {
	APIKey   types.String `tfsdk:"api_key"`
	Endpoint types.String `tfsdk:"endpoint"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &bastionProvider{version: version}
	}
}

func (p *bastionProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "bastion"
	resp.Version = p.version
}

func (p *bastionProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage Bastion with Terraform. Authenticate with an API key created in your Bastion profile settings: " +
			"the key acts as you, with your permissions on your organisation.",
		Attributes: map[string]schema.Attribute{
			"api_key": schema.StringAttribute{
				MarkdownDescription: "Bastion API key. Can also be set with the `BASTION_API_KEY` environment variable.",
				Optional:            true,
				Sensitive:           true,
			},
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Base URL of the Bastion API. Defaults to `" + defaultEndpoint +
					"`. Can also be set with the `BASTION_ENDPOINT` environment variable.",
				Optional: true,
			},
		},
	}
}

func (p *bastionProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	for name, value := range map[string]types.String{"api_key": config.APIKey, "endpoint": config.Endpoint} {
		if value.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Unknown "+name, name+" must be known when planning.")
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	apiKey := valueOrEnv(config.APIKey, "BASTION_API_KEY", "")
	if apiKey == "" {
		resp.Diagnostics.AddAttributeError(path.Root("api_key"), "Missing API key",
			"Set api_key or the BASTION_API_KEY environment variable. Create a key in your Bastion profile settings.")
	}

	endpoint := valueOrEnv(config.Endpoint, "BASTION_ENDPOINT", defaultEndpoint)
	if !isSecureEndpoint(endpoint) {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Invalid endpoint",
			"The endpoint must be an https URL, such as "+defaultEndpoint+", so the API key is never sent in clear.")
	}

	if resp.Diagnostics.HasError() {
		return
	}

	c := client.New(endpoint, apiKey, "terraform-provider-bastion/"+p.version)
	resp.DataSourceData = c
	resp.ResourceData = c
}

func (p *bastionProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewIssueFindingsDataSource,
	}
}

func (p *bastionProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewExcludedDomainResource,
		NewWebhookResource,
	}
}

func valueOrEnv(value types.String, env, fallback string) string {
	if !value.IsNull() {
		return value.ValueString()
	}
	if fromEnv := os.Getenv(env); fromEnv != "" {
		return fromEnv
	}
	return fallback
}

func isSecureEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && isLoopback(u.Hostname()))
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// Provider data is nil until the provider is configured, which Terraform does after validating.
func clientFrom(providerData any, diags *diag.Diagnostics) *client.Client {
	if providerData == nil {
		return nil
	}

	c, ok := providerData.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T.", providerData))
	}
	return c
}
