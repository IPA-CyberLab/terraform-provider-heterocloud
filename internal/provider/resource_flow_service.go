package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/IPA-CyberLab/terraform-provider-heterocloud/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &flowServiceResource{}
var _ resource.ResourceWithImportState = &flowServiceResource{}

type flowServiceResource struct {
	client *client.Client
}

type flowServiceModel struct {
	ProjectID                  types.String `tfsdk:"project_id"`
	Name                       types.String `tfsdk:"name"`
	Region                     types.String `tfsdk:"region"`
	MaxParticipants            types.Int64  `tfsdk:"max_participants"`
	MaxRooms                   types.Int64  `tfsdk:"max_rooms"`
	RateLimitRequestsPerSecond types.Int64  `tfsdk:"rate_limit_requests_per_second"`
	RateLimitBurst             types.Int64  `tfsdk:"rate_limit_burst"`
	MetadataJSON               types.String `tfsdk:"metadata_json"`
	ID                         types.String `tfsdk:"id"`
	State                      types.String `tfsdk:"state"`
	Generation                 types.Int64  `tfsdk:"generation"`
	StatusJSON                 types.String `tfsdk:"status_json"`
	CreatedAt                  types.String `tfsdk:"created_at"`
	UpdatedAt                  types.String `tfsdk:"updated_at"`
}

type flowSpec struct {
	Region          string          `json:"region"`
	MaxParticipants int64           `json:"max_participants"`
	MaxRooms        int64           `json:"max_rooms"`
	RateLimit       flowRateLimit   `json:"rate_limit"`
	Metadata        json.RawMessage `json:"metadata"`
}

type flowRateLimit struct {
	RequestsPerSecond int64 `json:"requests_per_second"`
	Burst             int64 `json:"burst"`
}

func NewFlowServiceResource() resource.Resource {
	return &flowServiceResource{}
}

func (r *flowServiceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_flow_service"
}

func (r *flowServiceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := serviceComputedAttributes()
	attributes["project_id"] = schema.StringAttribute{
		MarkdownDescription: "Existing HeteroCloud project UUID.", Required: true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		Validators:    []validator.String{stringvalidator.RegexMatches(uuidPattern, "must be a UUID")},
	}
	attributes["name"] = schema.StringAttribute{MarkdownDescription: "Flow service display name.", Required: true, Validators: []validator.String{stringvalidator.UTF8LengthBetween(1, 128)}}
	attributes["region"] = schema.StringAttribute{MarkdownDescription: "Deployment region.", Optional: true, Computed: true, Default: stringdefault.StaticString("heteronet-global")}
	attributes["max_participants"] = schema.Int64Attribute{MarkdownDescription: "Maximum concurrent participants.", Optional: true, Computed: true, Default: int64default.StaticInt64(100), Validators: []validator.Int64{int64validator.Between(1, 100_000)}}
	attributes["max_rooms"] = schema.Int64Attribute{MarkdownDescription: "Maximum active rooms.", Optional: true, Computed: true, Default: int64default.StaticInt64(100), Validators: []validator.Int64{int64validator.Between(1, 1_000_000)}}
	attributes["rate_limit_requests_per_second"] = schema.Int64Attribute{MarkdownDescription: "Per-source-IP sustained request rate.", Optional: true, Computed: true, Default: int64default.StaticInt64(20), Validators: []validator.Int64{int64validator.Between(1, 1_000)}}
	attributes["rate_limit_burst"] = schema.Int64Attribute{MarkdownDescription: "Per-source-IP request burst.", Optional: true, Computed: true, Default: int64default.StaticInt64(40), Validators: []validator.Int64{int64validator.Between(1, 5_000)}}
	attributes["metadata_json"] = schema.StringAttribute{MarkdownDescription: "User metadata encoded as a JSON object.", Optional: true, Computed: true, Default: stringdefault.StaticString("{}")}
	resp.Schema = schema.Schema{MarkdownDescription: "A HeteroCloud Flow real-time communication service.", Attributes: attributes}
}

func (r *flowServiceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, &resp.Diagnostics)
}

func (r *flowServiceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan flowServiceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	spec, err := flowSpecFromModel(plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Flow service configuration", err.Error())
		return
	}
	service, err := r.client.Create(ctx, client.KindFlow, client.CreateRequest{ProjectID: plan.ProjectID.ValueString(), Name: plan.Name.ValueString(), Spec: spec})
	if err == nil {
		service, err = r.client.WaitReady(ctx, client.KindFlow, service.ID)
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to create Flow service", err.Error())
		return
	}
	setFlowState(ctx, &plan, service, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *flowServiceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state flowServiceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	service, err := r.client.Get(ctx, client.KindFlow, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read Flow service", err.Error())
		return
	}
	setFlowState(ctx, &state, service, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
}

func (r *flowServiceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan flowServiceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	spec, err := flowSpecFromModel(plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Flow service configuration", err.Error())
		return
	}
	service, err := r.client.Update(ctx, client.KindFlow, plan.ID.ValueString(), client.UpdateRequest{Name: plan.Name.ValueString(), Spec: spec})
	if err == nil {
		service, err = r.client.WaitReady(ctx, client.KindFlow, service.ID)
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to update Flow service", err.Error())
		return
	}
	setFlowState(ctx, &plan, service, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *flowServiceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state flowServiceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, client.KindFlow, state.ID.ValueString())
	if client.IsNotFound(err) {
		return
	}
	if err == nil {
		err = r.client.WaitDeleted(ctx, client.KindFlow, state.ID.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete Flow service", err.Error())
	}
}

func (r *flowServiceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func flowSpecFromModel(model flowServiceModel) (flowSpec, error) {
	metadata, err := metadataValue(model.MetadataJSON)
	if err != nil {
		return flowSpec{}, fmt.Errorf("metadata_json: %w", err)
	}
	return flowSpec{
		Region: model.Region.ValueString(), MaxParticipants: model.MaxParticipants.ValueInt64(), MaxRooms: model.MaxRooms.ValueInt64(),
		RateLimit: flowRateLimit{RequestsPerSecond: model.RateLimitRequestsPerSecond.ValueInt64(), Burst: model.RateLimitBurst.ValueInt64()},
		Metadata:  metadata,
	}, nil
}

func setFlowState(_ context.Context, model *flowServiceModel, service *client.Service, diagnostics interface{ AddError(string, string) }) {
	var spec flowSpec
	if err := json.Unmarshal(service.Spec, &spec); err != nil {
		diagnostics.AddError("Invalid Flow API response", fmt.Sprintf("Unable to decode service specification: %s", err))
		return
	}
	computed, err := computedFromService(service)
	if err != nil {
		diagnostics.AddError("Invalid Flow API response", err.Error())
		return
	}
	metadata, err := canonicalJSON(spec.Metadata, true)
	if err != nil {
		diagnostics.AddError("Invalid Flow API response", fmt.Sprintf("Unable to decode metadata: %s", err))
		return
	}
	model.ProjectID = types.StringValue(service.ProjectID)
	model.Name = types.StringValue(service.Name)
	model.Region = types.StringValue(spec.Region)
	model.MaxParticipants = types.Int64Value(spec.MaxParticipants)
	model.MaxRooms = types.Int64Value(spec.MaxRooms)
	model.RateLimitRequestsPerSecond = types.Int64Value(spec.RateLimit.RequestsPerSecond)
	model.RateLimitBurst = types.Int64Value(spec.RateLimit.Burst)
	model.MetadataJSON = types.StringValue(metadata)
	model.ID, model.State, model.Generation = computed.ID, computed.State, computed.Generation
	model.StatusJSON, model.CreatedAt, model.UpdatedAt = computed.StatusJSON, computed.CreatedAt, computed.UpdatedAt
}
