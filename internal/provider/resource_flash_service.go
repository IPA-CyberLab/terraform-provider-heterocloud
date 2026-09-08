package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/IPA-CyberLab/terraform-provider-heterocloud/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.Resource = &flashServiceResource{}
var _ resource.ResourceWithImportState = &flashServiceResource{}
var _ resource.ResourceWithValidateConfig = &flashServiceResource{}

var flashPortAttributeTypes = map[string]attr.Type{
	"name":           types.StringType,
	"protocol":       types.StringType,
	"container_port": types.Int64Type,
	"service_port":   types.Int64Type,
}

type flashServiceResource struct {
	client *client.Client
}

type flashServiceModel struct {
	ProjectID               types.String `tfsdk:"project_id"`
	Name                    types.String `tfsdk:"name"`
	Region                  types.String `tfsdk:"region"`
	Image                   types.String `tfsdk:"image"`
	Replicas                types.Int64  `tfsdk:"replicas"`
	Autoscaling             types.Object `tfsdk:"autoscaling"`
	CPUMillis               types.Int64  `tfsdk:"cpu_millis"`
	MemoryMiB               types.Int64  `tfsdk:"memory_mib"`
	EphemeralStorageGiB     types.Int64  `tfsdk:"ephemeral_storage_gib"`
	Ports                   types.List   `tfsdk:"ports"`
	ExposureType            types.String `tfsdk:"exposure_type"`
	TrafficMode             types.String `tfsdk:"traffic_mode"`
	EndpointMode            types.String `tfsdk:"endpoint_mode"`
	AllowedSourceCIDRs      types.Set    `tfsdk:"allowed_source_cidrs"`
	DeniedSourceCIDRs       types.Set    `tfsdk:"denied_source_cidrs"`
	EgressMode              types.String `tfsdk:"egress_mode"`
	AllowSameOrganization   types.Bool   `tfsdk:"allow_same_organization"`
	AllowedDestinationCIDRs types.Set    `tfsdk:"allowed_destination_cidrs"`
	DeniedDestinationCIDRs  types.Set    `tfsdk:"denied_destination_cidrs"`
	Environment             types.Map    `tfsdk:"environment"`
	Command                 types.List   `tfsdk:"command"`
	Arguments               types.List   `tfsdk:"arguments"`
	MetadataJSON            types.String `tfsdk:"metadata_json"`
	ID                      types.String `tfsdk:"id"`
	State                   types.String `tfsdk:"state"`
	Generation              types.Int64  `tfsdk:"generation"`
	StatusJSON              types.String `tfsdk:"status_json"`
	CreatedAt               types.String `tfsdk:"created_at"`
	UpdatedAt               types.String `tfsdk:"updated_at"`
}

type flashPortModel struct {
	Name          types.String `tfsdk:"name"`
	Protocol      types.String `tfsdk:"protocol"`
	ContainerPort types.Int64  `tfsdk:"container_port"`
	ServicePort   types.Int64  `tfsdk:"service_port"`
}

type flashSpec struct {
	Region              string                     `json:"region"`
	Image               string                     `json:"image"`
	Replicas            int64                      `json:"replicas"`
	Autoscaling         *flashAutoscaling          `json:"autoscaling,omitempty"`
	CPUMillis           int64                      `json:"cpu_millis"`
	MemoryMiB           int64                      `json:"memory_mib"`
	EphemeralStorageGiB int64                      `json:"ephemeral_storage_gib"`
	Ports               []flashPort                `json:"ports"`
	Exposure            flashExposure              `json:"exposure"`
	Egress              flashEgress                `json:"egress"`
	Environment         map[string]string          `json:"env"`
	Command             []string                   `json:"command"`
	Arguments           []string                   `json:"args"`
	Metadata            map[string]json.RawMessage `json:"metadata"`
}

type flashPort struct {
	Name          string `json:"name"`
	Protocol      string `json:"protocol"`
	ContainerPort int64  `json:"container_port"`
	ServicePort   int64  `json:"service_port"`
}

type flashExposure struct {
	Type               string   `json:"type"`
	TrafficMode        string   `json:"traffic_mode"`
	EndpointMode       string   `json:"endpoint_mode"`
	AllowedSourceCIDRs []string `json:"allowed_source_cidrs"`
	DeniedSourceCIDRs  []string `json:"denied_source_cidrs"`
}

type flashEgress struct {
	Mode                    string   `json:"mode"`
	AllowSameOrganization   bool     `json:"allow_same_organization"`
	AllowedDestinationCIDRs []string `json:"allowed_destination_cidrs"`
	DeniedDestinationCIDRs  []string `json:"denied_destination_cidrs"`
}

func NewFlashServiceResource() resource.Resource {
	return &flashServiceResource{}
}

func (r *flashServiceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_flash_service"
}

func (r *flashServiceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := serviceComputedAttributes()
	attributes["project_id"] = schema.StringAttribute{
		MarkdownDescription: "Existing HeteroCloud project UUID.", Required: true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		Validators:    []validator.String{stringvalidator.RegexMatches(uuidPattern, "must be a UUID")},
	}
	attributes["name"] = schema.StringAttribute{MarkdownDescription: "Flash service display name.", Required: true, Validators: []validator.String{stringvalidator.UTF8LengthBetween(1, 128)}}
	attributes["region"] = schema.StringAttribute{MarkdownDescription: "Deployment region.", Optional: true, Computed: true, Default: stringdefault.StaticString("heteronet-global")}
	attributes["image"] = schema.StringAttribute{MarkdownDescription: "OCI image reference.", Required: true, Validators: []validator.String{stringvalidator.LengthBetween(1, 512)}}
	attributes["replicas"] = schema.Int64Attribute{MarkdownDescription: "Desired gVisor sandbox replicas.", Optional: true, Computed: true, Default: int64default.StaticInt64(1), Validators: []validator.Int64{int64validator.Between(1, 100_000)}}
	attributes["autoscaling"] = flashAutoscalingSchema()
	attributes["endpoint_mode"] = schema.StringAttribute{MarkdownDescription: "`ip` (default), `load_balancer`, or `web`. Load balancer and web modes require public, forwarded exposure. Web requires exactly one TCP port and provides an HTTPS hostname without a user-facing port.", Optional: true, Computed: true, Default: stringdefault.StaticString("ip"), Validators: []validator.String{stringvalidator.OneOf("ip", "load_balancer", "web")}}
	attributes["cpu_millis"] = schema.Int64Attribute{MarkdownDescription: "CPU limit per replica in millicores.", Optional: true, Computed: true, Default: int64default.StaticInt64(500), Validators: []validator.Int64{int64validator.Between(10, 100_000_000)}}
	attributes["memory_mib"] = schema.Int64Attribute{MarkdownDescription: "Memory limit per replica in MiB.", Optional: true, Computed: true, Default: int64default.StaticInt64(512), Validators: []validator.Int64{int64validator.Between(16, 1_048_576)}}
	attributes["ephemeral_storage_gib"] = schema.Int64Attribute{MarkdownDescription: "Ephemeral disk limit per replica, including the image, in GiB.", Optional: true, Computed: true, Default: int64default.StaticInt64(10), Validators: []validator.Int64{int64validator.Between(1, 1_000_000)}}
	attributes["ports"] = schema.ListNestedAttribute{
		MarkdownDescription: "TCP/UDP endpoints. A zero or omitted service_port is allocated by HeteroCloud.",
		Optional:            true,
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"name":           schema.StringAttribute{Required: true, MarkdownDescription: "Unique DNS-label port name."},
			"protocol":       schema.StringAttribute{Required: true, MarkdownDescription: "`tcp` or `udp`.", Validators: []validator.String{stringvalidator.OneOf("tcp", "udp")}},
			"container_port": schema.Int64Attribute{Required: true, MarkdownDescription: "Container port from 1 through 65535.", Validators: []validator.Int64{int64validator.Between(1, 65_535)}},
			"service_port": schema.Int64Attribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Public service port. Omit for automatic allocation.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
		}},
	}
	attributes["exposure_type"] = schema.StringAttribute{MarkdownDescription: "`public` or `internal`.", Optional: true, Computed: true, Default: stringdefault.StaticString("public"), Validators: []validator.String{stringvalidator.OneOf("public", "internal")}}
	attributes["traffic_mode"] = schema.StringAttribute{MarkdownDescription: "`forwarded` permits placement on private nodes; `direct` places on public nodes without an extra data hop.", Optional: true, Computed: true, Default: stringdefault.StaticString("forwarded"), Validators: []validator.String{stringvalidator.OneOf("forwarded", "direct")}}
	attributes["allowed_source_cidrs"] = schema.SetAttribute{MarkdownDescription: "Ingress allowlist. Empty permits every source not denied.", Optional: true, ElementType: types.StringType}
	attributes["denied_source_cidrs"] = schema.SetAttribute{MarkdownDescription: "Ingress denylist, evaluated before the allowlist.", Optional: true, ElementType: types.StringType}
	attributes["egress_mode"] = schema.StringAttribute{MarkdownDescription: "Outbound policy: `disabled`, `restricted`, or `internet`. Private infrastructure ranges remain denied.", Optional: true, Computed: true, Default: stringdefault.StaticString("internet"), Validators: []validator.String{stringvalidator.OneOf("disabled", "restricted", "internet")}}
	attributes["allow_same_organization"] = schema.BoolAttribute{MarkdownDescription: "Permit egress to other Flash services in the same organization.", Optional: true, Computed: true, Default: booldefault.StaticBool(false)}
	attributes["allowed_destination_cidrs"] = schema.SetAttribute{MarkdownDescription: "Destinations permitted when egress_mode is `restricted`.", Optional: true, ElementType: types.StringType}
	attributes["denied_destination_cidrs"] = schema.SetAttribute{MarkdownDescription: "Destinations denied in addition to protected infrastructure ranges.", Optional: true, ElementType: types.StringType}
	attributes["environment"] = schema.MapAttribute{MarkdownDescription: "Container environment variables.", Optional: true, ElementType: types.StringType}
	attributes["command"] = schema.ListAttribute{MarkdownDescription: "Container entrypoint override.", Optional: true, ElementType: types.StringType}
	attributes["arguments"] = schema.ListAttribute{MarkdownDescription: "Container command arguments.", Optional: true, ElementType: types.StringType}
	attributes["metadata_json"] = schema.StringAttribute{MarkdownDescription: "User metadata encoded as a JSON object.", Optional: true, Computed: true, Default: stringdefault.StaticString("{}")}
	resp.Schema = schema.Schema{MarkdownDescription: "A HeteroCloud Flash gVisor container service with explicit ingress and egress policy.", Attributes: attributes}
}

func (r *flashServiceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req, &resp.Diagnostics)
}

func (r *flashServiceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan flashServiceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	spec := flashSpecFromModel(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	service, err := r.client.Create(ctx, client.KindFlash, client.CreateRequest{ProjectID: plan.ProjectID.ValueString(), Name: plan.Name.ValueString(), Spec: spec})
	if err == nil {
		service, err = r.client.WaitReady(ctx, client.KindFlash, service.ID)
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to create Flash service", err.Error())
		return
	}
	setFlashState(ctx, &plan, service, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *flashServiceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state flashServiceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	service, err := r.client.Get(ctx, client.KindFlash, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read Flash service", err.Error())
		return
	}
	setFlashState(ctx, &state, service, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
}

func (r *flashServiceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan flashServiceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	spec := flashSpecFromModel(ctx, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	service, err := r.client.Update(ctx, client.KindFlash, plan.ID.ValueString(), client.UpdateRequest{Name: plan.Name.ValueString(), Spec: spec})
	if err == nil {
		service, err = r.client.WaitReady(ctx, client.KindFlash, service.ID)
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to update Flash service", err.Error())
		return
	}
	setFlashState(ctx, &plan, service, &resp.Diagnostics)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *flashServiceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state flashServiceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, client.KindFlash, state.ID.ValueString())
	if client.IsNotFound(err) {
		return
	}
	if err == nil {
		err = r.client.WaitDeleted(ctx, client.KindFlash, state.ID.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete Flash service", err.Error())
	}
}

func (r *flashServiceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func flashSpecFromModel(ctx context.Context, model flashServiceModel, diagnostics *diag.Diagnostics) flashSpec {
	validateFlashContract(model, diagnostics)
	var portModels []flashPortModel
	if !model.Ports.IsNull() && !model.Ports.IsUnknown() {
		diagnostics.Append(model.Ports.ElementsAs(ctx, &portModels, false)...)
	}
	ports := make([]flashPort, 0, len(portModels))
	for _, port := range portModels {
		servicePort := int64(0)
		if !port.ServicePort.IsNull() && !port.ServicePort.IsUnknown() {
			servicePort = port.ServicePort.ValueInt64()
		}
		ports = append(ports, flashPort{
			Name: port.Name.ValueString(), Protocol: port.Protocol.ValueString(),
			ContainerPort: port.ContainerPort.ValueInt64(), ServicePort: servicePort,
		})
	}
	metadataRaw, err := metadataValue(model.MetadataJSON)
	metadata := map[string]json.RawMessage{}
	if err != nil {
		diagnostics.AddError("Invalid Flash metadata_json", err.Error())
	} else if err := json.Unmarshal(metadataRaw, &metadata); err != nil {
		diagnostics.AddError("Invalid Flash metadata_json", err.Error())
	}
	return flashSpec{
		Autoscaling: flashAutoscalingFromModel(model.Autoscaling),
		Region:      model.Region.ValueString(), Image: model.Image.ValueString(), Replicas: model.Replicas.ValueInt64(),
		CPUMillis: model.CPUMillis.ValueInt64(), MemoryMiB: model.MemoryMiB.ValueInt64(),
		EphemeralStorageGiB: model.EphemeralStorageGiB.ValueInt64(), Ports: ports,
		Exposure: flashExposure{
			EndpointMode: flashEndpointMode(model.EndpointMode),
			Type:         model.ExposureType.ValueString(), TrafficMode: model.TrafficMode.ValueString(),
			AllowedSourceCIDRs: stringSliceFromSet(ctx, model.AllowedSourceCIDRs, diagnostics),
			DeniedSourceCIDRs:  stringSliceFromSet(ctx, model.DeniedSourceCIDRs, diagnostics),
		},
		Egress: flashEgress{
			Mode: model.EgressMode.ValueString(), AllowSameOrganization: model.AllowSameOrganization.ValueBool(),
			AllowedDestinationCIDRs: stringSliceFromSet(ctx, model.AllowedDestinationCIDRs, diagnostics),
			DeniedDestinationCIDRs:  stringSliceFromSet(ctx, model.DeniedDestinationCIDRs, diagnostics),
		},
		Environment: stringMapFromValue(ctx, model.Environment, diagnostics),
		Command:     stringSliceFromList(ctx, model.Command, diagnostics),
		Arguments:   stringSliceFromList(ctx, model.Arguments, diagnostics),
		Metadata:    metadata,
	}
}

func setFlashState(ctx context.Context, model *flashServiceModel, service *client.Service, diagnostics *diag.Diagnostics) {
	var spec flashSpec
	if err := json.Unmarshal(service.Spec, &spec); err != nil {
		diagnostics.AddError("Invalid Flash API response", fmt.Sprintf("Unable to decode service specification: %s", err))
		return
	}
	computed, err := computedFromService(service)
	if err != nil {
		diagnostics.AddError("Invalid Flash API response", err.Error())
		return
	}
	metadataRaw, err := json.Marshal(spec.Metadata)
	if err != nil {
		diagnostics.AddError("Invalid Flash API response", fmt.Sprintf("Unable to encode metadata: %s", err))
		return
	}
	metadata, err := canonicalJSON(metadataRaw, true)
	if err != nil {
		diagnostics.AddError("Invalid Flash API response", fmt.Sprintf("Unable to decode metadata: %s", err))
		return
	}

	portValues := make([]attr.Value, 0, len(spec.Ports))
	for _, port := range spec.Ports {
		value, returned := types.ObjectValue(flashPortAttributeTypes, map[string]attr.Value{
			"name": types.StringValue(port.Name), "protocol": types.StringValue(port.Protocol),
			"container_port": types.Int64Value(port.ContainerPort), "service_port": types.Int64Value(port.ServicePort),
		})
		diagnostics.Append(returned...)
		portValues = append(portValues, value)
	}
	if diagnostics.HasError() {
		return
	}

	model.ProjectID = types.StringValue(service.ProjectID)
	model.Name = types.StringValue(service.Name)
	model.Region = types.StringValue(spec.Region)
	model.Image = types.StringValue(spec.Image)
	model.Replicas = types.Int64Value(spec.Replicas)
	model.Autoscaling = flashAutoscalingToModel(spec.Autoscaling)
	model.CPUMillis = types.Int64Value(spec.CPUMillis)
	model.MemoryMiB = types.Int64Value(spec.MemoryMiB)
	model.EphemeralStorageGiB = types.Int64Value(spec.EphemeralStorageGiB)
	model.Ports = objectList(ctx, types.ObjectType{AttrTypes: flashPortAttributeTypes}, portValues, model.Ports)
	model.ExposureType = types.StringValue(spec.Exposure.Type)
	model.TrafficMode = types.StringValue(spec.Exposure.TrafficMode)
	if spec.Exposure.EndpointMode == "" {
		spec.Exposure.EndpointMode = "ip"
	}
	model.EndpointMode = types.StringValue(spec.Exposure.EndpointMode)
	model.AllowedSourceCIDRs = setFromStrings(ctx, model.AllowedSourceCIDRs, spec.Exposure.AllowedSourceCIDRs, diagnostics)
	model.DeniedSourceCIDRs = setFromStrings(ctx, model.DeniedSourceCIDRs, spec.Exposure.DeniedSourceCIDRs, diagnostics)
	model.EgressMode = types.StringValue(spec.Egress.Mode)
	model.AllowSameOrganization = types.BoolValue(spec.Egress.AllowSameOrganization)
	model.AllowedDestinationCIDRs = setFromStrings(ctx, model.AllowedDestinationCIDRs, spec.Egress.AllowedDestinationCIDRs, diagnostics)
	model.DeniedDestinationCIDRs = setFromStrings(ctx, model.DeniedDestinationCIDRs, spec.Egress.DeniedDestinationCIDRs, diagnostics)
	model.Environment = mapFromStrings(ctx, model.Environment, spec.Environment, diagnostics)
	model.Command = listFromStrings(ctx, model.Command, spec.Command, diagnostics)
	model.Arguments = listFromStrings(ctx, model.Arguments, spec.Arguments, diagnostics)
	model.MetadataJSON = types.StringValue(metadata)
	model.ID, model.State, model.Generation = computed.ID, computed.State, computed.Generation
	model.StatusJSON, model.CreatedAt, model.UpdatedAt = computed.StatusJSON, computed.CreatedAt, computed.UpdatedAt
}
