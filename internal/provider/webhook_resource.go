package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Bastion-Technologies/terraform-provider-bastion/internal/client"
)

var _ resource.ResourceWithImportState = &webhookResource{}

type webhookResource struct {
	client *client.Client
}

type webhookModel struct {
	ID        types.String `tfsdk:"id"`
	URL       types.String `tfsdk:"url"`
	Events    types.Set    `tfsdk:"events"`
	Enabled   types.Bool   `tfsdk:"enabled"`
	Secret    types.String `tfsdk:"secret"`
	Status    types.String `tfsdk:"status"`
	CreatedAt types.String `tfsdk:"created_at"`
	UpdatedAt types.String `tfsdk:"updated_at"`
}

func NewWebhookResource() resource.Resource {
	return &webhookResource{}
}

func (r *webhookResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook"
}

func (r *webhookResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keepAfterCreate := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}

	resp.Schema = schema.Schema{
		MarkdownDescription: "A webhook that receives Bastion events, signed with its secret.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Id of the webhook.",
				Computed:            true,
				PlanModifiers:       keepAfterCreate,
			},
			"url": schema.StringAttribute{
				MarkdownDescription: "HTTPS URL the events are posted to. Changing it sends a verification challenge " +
					"to the new URL, which must answer it for the change to apply.",
				Required: true,
			},
			"events": schema.SetAttribute{
				MarkdownDescription: "Events to receive: `alert.created`, `alert.status_changed`.",
				ElementType:         types.StringType,
				Required:            true,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf("alert.created", "alert.status_changed")),
				},
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether events are sent. Defaults to `true`. The API creates webhooks enabled, " +
					"so a webhook created with `false` is enabled for the moment it takes to disable it.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"secret": schema.StringAttribute{
				MarkdownDescription: "Secret that signs the events. Only known for a webhook created by Terraform: " +
					"the API returns it once, at creation. It is stored in plain text in the Terraform state, " +
					"so keep the state in an encrypted backend. To rotate it, replace the webhook.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: keepAfterCreate,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "`TO_VERIFY`, `ACTIVE` or `ERROR`.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the webhook was created.",
				Computed:            true,
				PlanModifiers:       keepAfterCreate,
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "When the webhook was last updated.",
				Computed:            true,
			},
		},
	}
}

func (r *webhookResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *webhookResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan webhookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	update := toWebhookUpdate(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateWebhook(ctx, update.URL, update.Events)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create the webhook", err.Error())
		return
	}
	secret := created.Secret

	if !update.Enabled {
		disabled, err := r.client.UpdateWebhook(ctx, created.ID, update)
		if err != nil {
			// Saving the enabled webhook taints it, so the next apply replaces it rather than leaving it orphaned.
			resp.Diagnostics.AddError("Unable to disable the new webhook", err.Error())
		} else {
			created = disabled
		}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, toWebhookModel(ctx, *created, secret, &resp.Diagnostics))...)
}

func (r *webhookResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state webhookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	webhooks, err := r.client.ListWebhooks(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the webhooks", err.Error())
		return
	}

	for _, w := range webhooks {
		if w.ID == state.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, toWebhookModel(ctx, w, state.Secret.ValueString(), &resp.Diagnostics))...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *webhookResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state webhookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	update := toWebhookUpdate(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateWebhook(ctx, state.ID.ValueString(), update)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update the webhook", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, toWebhookModel(ctx, *updated, state.Secret.ValueString(), &resp.Diagnostics))...)
}

func (r *webhookResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state webhookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteWebhook(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Unable to delete the webhook", err.Error())
	}
}

func (r *webhookResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func toWebhookUpdate(ctx context.Context, plan webhookModel, diags *diag.Diagnostics) client.WebhookUpdate {
	update := client.WebhookUpdate{URL: plan.URL.ValueString(), Enabled: plan.Enabled.ValueBool()}
	diags.Append(plan.Events.ElementsAs(ctx, &update.Events, false)...)
	return update
}

func toWebhookModel(ctx context.Context, w client.Webhook, secret string, diags *diag.Diagnostics) *webhookModel {
	events, d := types.SetValueFrom(ctx, types.StringType, w.Events)
	diags.Append(d...)

	model := &webhookModel{
		ID:        types.StringValue(w.ID),
		URL:       types.StringValue(w.URL),
		Events:    events,
		Enabled:   types.BoolValue(w.Enabled),
		Secret:    types.StringNull(),
		Status:    types.StringValue(w.Status),
		CreatedAt: types.StringValue(w.CreatedAt),
		UpdatedAt: types.StringValue(w.UpdatedAt),
	}
	if secret != "" {
		model.Secret = types.StringValue(secret)
	}
	return model
}
