package provider

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/Bastion-Technologies/terraform-provider-bastion/internal/client"
)

var _ resource.ResourceWithImportState = &excludedDomainResource{}

// The API stores domains in this form, so any other spelling would differ from the state.
var canonicalDomain = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)

type excludedDomainResource struct {
	client *client.Client
}

type excludedDomainModel struct {
	ID        types.String `tfsdk:"id"`
	Domain    types.String `tfsdk:"domain"`
	Comment   types.String `tfsdk:"comment"`
	CreatedAt types.String `tfsdk:"created_at"`
}

func NewExcludedDomainResource() resource.Resource {
	return &excludedDomainResource{}
}

func (r *excludedDomainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_excluded_domain"
}

func (r *excludedDomainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keepAfterCreate := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}

	resp.Schema = schema.Schema{
		MarkdownDescription: "Excludes a domain, and every subdomain beneath it, from Bastion's scans. " +
			"The next scan closes the findings it no longer produces for them. " +
			"Exclusions can't be edited, so changing the domain or the comment replaces the exclusion. " +
			"A domain that is already excluded must be imported.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Id of the exclusion.",
				Computed:            true,
				PlanModifiers:       keepAfterCreate,
			},
			"domain": schema.StringAttribute{
				MarkdownDescription: "Domain to exclude, in lowercase ASCII, such as `staging.example.com`. " +
					"Write an internationalised domain in its `xn--` form.",
				Required:      true,
				PlanModifiers: replace,
				Validators: []validator.String{
					stringvalidator.RegexMatches(canonicalDomain, "must be a lowercase ASCII domain without a trailing dot, such as staging.example.com"),
				},
			},
			"comment": schema.StringAttribute{
				MarkdownDescription: "Why the domain is excluded.",
				Optional:            true,
				PlanModifiers:       replace,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the domain was excluded.",
				Computed:            true,
				PlanModifiers:       keepAfterCreate,
			},
		},
	}
}

func (r *excludedDomainResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *excludedDomainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan excludedDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Creating an excluded domain returns the existing exclusion, which Terraform must not take
	// over: destroying the resource would then remove an exclusion made elsewhere. One excluded
	// between this list and the creation is still taken over.
	existing, err := r.client.ListExcludedDomains(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the excluded domains", err.Error())
		return
	}
	for _, d := range existing {
		if d.Domain == plan.Domain.ValueString() {
			resp.Diagnostics.Append(alreadyExcluded(d))
			return
		}
	}

	created, err := r.client.CreateExcludedDomain(ctx, plan.Domain.ValueString(), plan.Comment.ValueStringPointer())
	if err != nil {
		resp.Diagnostics.AddError("Unable to exclude the domain", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, toExcludedDomainModel(*created))...)
}

func alreadyExcluded(d client.ExcludedDomain) diag.Diagnostic {
	return diag.NewAttributeErrorDiagnostic(path.Root("domain"), "Domain already excluded",
		fmt.Sprintf("%s is already excluded. Import it with id %d to manage it with Terraform.", d.Domain, d.ID))
}

func (r *excludedDomainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state excludedDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	domains, err := r.client.ListExcludedDomains(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the excluded domains", err.Error())
		return
	}

	for _, d := range domains {
		if strconv.FormatInt(d.ID, 10) == state.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, toExcludedDomainModel(d))...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *excludedDomainResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Unexpected update", "Every attribute of an excluded domain forces its replacement.")
}

func (r *excludedDomainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state excludedDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := strconv.ParseInt(state.ID.ValueString(), 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid id", fmt.Sprintf("%q is not an excluded domain id.", state.ID.ValueString()))
		return
	}

	if err := r.client.DeleteExcludedDomain(ctx, id); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unable to remove the exclusion", err.Error())
	}
}

func (r *excludedDomainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid id", fmt.Sprintf("%q is not an excluded domain id.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), strconv.FormatInt(id, 10))...)
}

func toExcludedDomainModel(d client.ExcludedDomain) *excludedDomainModel {
	return &excludedDomainModel{
		ID:        types.StringValue(strconv.FormatInt(d.ID, 10)),
		Domain:    types.StringValue(d.Domain),
		Comment:   types.StringPointerValue(d.Comment),
		CreatedAt: types.StringValue(d.CreatedAt),
	}
}
