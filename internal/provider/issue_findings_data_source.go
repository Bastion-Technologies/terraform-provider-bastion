package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Bastion-Technologies/terraform-provider-bastion/internal/client"
)

var _ datasource.DataSourceWithValidateConfig = &issueFindingsDataSource{}

type issueFindingsDataSource struct {
	client *client.Client
}

type issueFindingsModel struct {
	Module       types.String        `tfsdk:"module"`
	UpdatedSince types.String        `tfsdk:"updated_since"`
	Findings     []issueFindingModel `tfsdk:"findings"`
}

type issueFindingModel struct {
	ID            types.String `tfsdk:"id"`
	AggregationID types.String `tfsdk:"aggregation_id"`
	Module        types.String `tfsdk:"module"`
	Type          types.String `tfsdk:"type"`
	Category      types.String `tfsdk:"category"`
	Status        types.String `tfsdk:"status"`
	Criticality   types.String `tfsdk:"criticality"`
	AssetName     types.String `tfsdk:"asset_name"`
	CreatedAt     types.String `tfsdk:"created_at"`
	UpdatedAt     types.String `tfsdk:"updated_at"`
	ClosedAt      types.String `tfsdk:"closed_at"`
}

func NewIssueFindingsDataSource() datasource.DataSource {
	return &issueFindingsDataSource{}
}

func (d *issueFindingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_issue_findings"
}

func (d *issueFindingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists your organisation's findings, one entry per finding, with an id that stays the same for its whole life. " +
			"Every page is read on each plan, so narrow the query with `module` and `updated_since`. " +
			"To synchronise all findings into another tool, call the API directly.",
		Attributes: map[string]schema.Attribute{
			"module": schema.StringAttribute{
				MarkdownDescription: "Only return findings of this module, such as `core`, `compliance`, `endpoint` or `leak`.",
				Optional:            true,
			},
			"updated_since": schema.StringAttribute{
				MarkdownDescription: "Only return findings updated at or after this RFC 3339 date-time, such as `2026-11-20T00:00:00Z`.",
				Optional:            true,
			},
			"findings": schema.ListNestedAttribute{
				MarkdownDescription: "The findings, sorted by last update, then id.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":             computedString("Id of the finding, stable for its whole life."),
						"aggregation_id": computedString("Id shared by the findings of the same issue."),
						"module":         computedString("Module that raised the finding."),
						"type":           computedString("Type of the finding."),
						"category":       computedString("Category of the finding."),
						"status":         computedString("`open`, `close_automatically`, `close_manually`, `false_positive` or `accepted_risk`."),
						"criticality":    computedString("`low`, `medium`, `high` or `critical`."),
						"asset_name":     computedString("Name of the affected asset, when it has one."),
						"created_at":     computedString("When the finding was created."),
						"updated_at":     computedString("When the finding was last updated."),
						"closed_at":      computedString("When the finding was closed, if it is closed."),
					},
				},
			},
		},
	}
}

func computedString(description string) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: description, Computed: true}
}

func (d *issueFindingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *issueFindingsDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var config issueFindingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.UpdatedSince.IsNull() || config.UpdatedSince.IsUnknown() {
		return
	}

	if _, err := time.Parse(time.RFC3339, config.UpdatedSince.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("updated_since"), "Invalid date-time",
			"updated_since must be an RFC 3339 date-time, such as 2026-11-20T00:00:00Z.")
	}
}

func (d *issueFindingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state issueFindingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	findings, err := d.client.ListIssueFindings(ctx, client.IssueFindingsFilter{
		Module:       state.Module.ValueString(),
		UpdatedSince: state.UpdatedSince.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to list findings", err.Error())
		return
	}

	state.Findings = make([]issueFindingModel, 0, len(findings))
	for _, f := range findings {
		state.Findings = append(state.Findings, issueFindingModel{
			ID:            types.StringValue(f.ID),
			AggregationID: types.StringValue(f.AggregationID),
			Module:        types.StringValue(f.Module),
			Type:          types.StringValue(f.Type),
			Category:      types.StringValue(f.Category),
			Status:        types.StringValue(f.Status),
			Criticality:   types.StringValue(f.Criticality),
			AssetName:     types.StringPointerValue(f.AssetName),
			CreatedAt:     types.StringValue(f.CreatedAt),
			UpdatedAt:     types.StringValue(f.UpdatedAt),
			ClosedAt:      types.StringPointerValue(f.ClosedAt),
		})
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
