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

var _ resource.Resource = &syouyuBucketResource{}
var _ resource.ResourceWithImportState = &syouyuBucketResource{}

type syouyuBucketResource struct {
	client *client.Client
}

type syouyuBucketModel struct {
	ProjectID    types.String `tfsdk:"project_id"`
	Name         types.String `tfsdk:"name"`
	Region       types.String `tfsdk:"region"`
	BucketName   types.String `tfsdk:"bucket_name"`
	QuotaBytes   types.Int64  `tfsdk:"quota_bytes"`
	QuotaObjects types.Int64  `tfsdk:"quota_objects"`
	MetadataJSON types.String `tfsdk:"metadata_json"`
	ID           types.String `tfsdk:"id"`
	State        types.String `tfsdk:"state"`
	Generation   types.Int64  `tfsdk:"generation"`
	StatusJSON   types.String `tfsdk:"status_json"`
	CreatedAt    types.String `tfsdk:"created_at"`
	UpdatedAt    types.String `tfsdk:"updated_at"`
}

type syouyuSpec struct {
	Region       string          `json:"region"`
	BucketName   string          `json:"bucket_name"`
	QuotaBytes   int64           `json:"quota_bytes"`
	QuotaObjects int64           `json:"quota_objects"`
	Metadata     json.RawMessage `json:"metadata"`
}

func NewSyouyuBucketResource() resource.Resource {
	return &syouyuBucketResource{}
}

func (r *syouyuBucketResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_syouyu_bucket"
}

func (r *syouyuBucketResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := serviceComputedAttributes()
	attributes["project_id"] = schema.StringAttribute{
		MarkdownDescription: "Existing HeteroCloud project UUID.", Required: true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		Validators:    []validator.String{stringvalidator.RegexMatches(uuidPattern, "must be a UUID")},
	}
	attributes["name"] = schema.StringAttribute{MarkdownDescription: "Syouyu resource display name.", Required: true, Validators: []validator.String{stringvalidator.UTF8LengthBetween(1, 128)}}
	attributes["region"] = schema.StringAttribute{MarkdownDescription: "Deployment region.", Optional: true, Computed: true, Default: stringdefault.StaticString("heteronet-global")}
	attributes["bucket_name"] = schema.StringAttribute{MarkdownDescription: "S3-compatible bucket name.", Required: true}
	attributes["quota_bytes"] = schema.Int64Attribute{MarkdownDescription: "Maximum stored bytes.", Optional: true, Computed: true, Default: int64default.StaticInt64(10 * 1024 * 1024 * 1024), Validators: []validator.Int64{int64validator.Between(1_048_576, 10*1024*1024*1024*1024)}}
	attributes["quota_objects"] = schema.Int64Attribute{MarkdownDescription: "Maximum object count.", Optional: true, Computed: true, Default: int64default.StaticInt64(1_000_000), Validators: []validator.Int64{int64validator.Between(1, 1_000_000_000)}}
	attributes["metadata_json"] = schema.StringAttribute{MarkdownDescription: "User metadata encoded as a JSON object.", Optional: true, Computed: true, Default: stringdefault.StaticString("{}")}
	resp.Schema = schema.Schema{MarkdownDescription: "A HeteroCloud Syouyu S3-compatible bucket.", Attributes: attributes}
}

func (r *syouyuBucketResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, &resp.Diagnostics)
}

func (r *syouyuBucketResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan syouyuBucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	spec, err := syouyuSpecFromModel(plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Syouyu bucket configuration", err.Error())
		return
	}
	service, err := r.client.Create(ctx, client.KindSyouyu, client.CreateRequest{ProjectID: plan.ProjectID.ValueString(), Name: plan.Name.ValueString(), Spec: spec})
	if err == nil {
		service, err = r.client.WaitReady(ctx, client.KindSyouyu, service.ID)
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to create Syouyu bucket", err.Error())
		return
	}
	setSyouyuState(&plan, service, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *syouyuBucketResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state syouyuBucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	service, err := r.client.Get(ctx, client.KindSyouyu, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read Syouyu bucket", err.Error())
		return
	}
	setSyouyuState(&state, service, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
}

func (r *syouyuBucketResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan syouyuBucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	spec, err := syouyuSpecFromModel(plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Syouyu bucket configuration", err.Error())
		return
	}
	service, err := r.client.Update(ctx, client.KindSyouyu, plan.ID.ValueString(), client.UpdateRequest{Name: plan.Name.ValueString(), Spec: spec})
	if err == nil {
		service, err = r.client.WaitReady(ctx, client.KindSyouyu, service.ID)
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to update Syouyu bucket", err.Error())
		return
	}
	setSyouyuState(&plan, service, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *syouyuBucketResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state syouyuBucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, client.KindSyouyu, state.ID.ValueString())
	if client.IsNotFound(err) {
		return
	}
	if err == nil {
		err = r.client.WaitDeleted(ctx, client.KindSyouyu, state.ID.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete Syouyu bucket", err.Error())
	}
}

func (r *syouyuBucketResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func syouyuSpecFromModel(model syouyuBucketModel) (syouyuSpec, error) {
	metadata, err := metadataValue(model.MetadataJSON)
	if err != nil {
		return syouyuSpec{}, fmt.Errorf("metadata_json: %w", err)
	}
	return syouyuSpec{
		Region: model.Region.ValueString(), BucketName: model.BucketName.ValueString(),
		QuotaBytes: model.QuotaBytes.ValueInt64(), QuotaObjects: model.QuotaObjects.ValueInt64(), Metadata: metadata,
	}, nil
}

func setSyouyuState(model *syouyuBucketModel, service *client.Service, diagnostics interface{ AddError(string, string) }) {
	var spec syouyuSpec
	if err := json.Unmarshal(service.Spec, &spec); err != nil {
		diagnostics.AddError("Invalid Syouyu API response", fmt.Sprintf("Unable to decode bucket specification: %s", err))
		return
	}
	computed, err := computedFromService(service)
	if err != nil {
		diagnostics.AddError("Invalid Syouyu API response", err.Error())
		return
	}
	metadata, err := canonicalJSON(spec.Metadata, true)
	if err != nil {
		diagnostics.AddError("Invalid Syouyu API response", fmt.Sprintf("Unable to decode metadata: %s", err))
		return
	}
	model.ProjectID = types.StringValue(service.ProjectID)
	model.Name = types.StringValue(service.Name)
	model.Region = types.StringValue(spec.Region)
	model.BucketName = types.StringValue(spec.BucketName)
	model.QuotaBytes = types.Int64Value(spec.QuotaBytes)
	model.QuotaObjects = types.Int64Value(spec.QuotaObjects)
	model.MetadataJSON = types.StringValue(metadata)
	model.ID, model.State, model.Generation = computed.ID, computed.State, computed.Generation
	model.StatusJSON, model.CreatedAt, model.UpdatedAt = computed.StatusJSON, computed.CreatedAt, computed.UpdatedAt
}
