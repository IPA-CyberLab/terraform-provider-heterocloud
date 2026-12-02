package provider

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/IPA-CyberLab/terraform-provider-heterocloud/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ provider.Provider = &HeteroCloudProvider{}

type HeteroCloudProvider struct {
	version string
}

type providerModel struct {
	Endpoint                types.String `tfsdk:"endpoint"`
	APIKey                  types.String `tfsdk:"api_key"`
	OrganizationID          types.String `tfsdk:"organization_id"`
	AllowInsecureHTTP       types.Bool   `tfsdk:"allow_insecure_http"`
	OperationTimeoutSeconds types.Int64  `tfsdk:"operation_timeout_seconds"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &HeteroCloudProvider{version: version}
	}
}

func (p *HeteroCloudProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "heterocloud"
	resp.Version = p.version
}

func (p *HeteroCloudProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage HeteroCloud Flow, Flash, and Syouyu resources through the public control-plane API.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "HeteroCloud API origin. Required unless set with `HETEROCLOUD_ENDPOINT`.",
				Optional:            true,
			},
			"api_key": schema.StringAttribute{
				MarkdownDescription: "HeteroCloud service-account API key. Prefer `HETEROCLOUD_API_KEY`.",
				Optional:            true,
				Sensitive:           true,
			},
			"organization_id": schema.StringAttribute{
				MarkdownDescription: "Organization UUID managed by the API key. May also be set with `HETEROCLOUD_ORGANIZATION_ID`.",
				Optional:            true,
			},
			"allow_insecure_http": schema.BoolAttribute{
				MarkdownDescription: "Allow a plain HTTP endpoint for a private development environment.",
				Optional:            true,
			},
			"operation_timeout_seconds": schema.Int64Attribute{
				MarkdownDescription: "Maximum time to wait for an asynchronous create, update, or delete operation. Defaults to 600 seconds.",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.Between(1, 7200)},
			},
		},
	}
}

func (p *HeteroCloudProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := configuredString(config.Endpoint, "HETEROCLOUD_ENDPOINT", "", &resp.Diagnostics)
	apiKey := configuredString(config.APIKey, "HETEROCLOUD_API_KEY", "", &resp.Diagnostics)
	organizationID := configuredString(config.OrganizationID, "HETEROCLOUD_ORGANIZATION_ID", "", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if endpoint == "" {
		resp.Diagnostics.AddError("Missing HeteroCloud endpoint", "Set endpoint or HETEROCLOUD_ENDPOINT.")
	}
	if apiKey == "" {
		resp.Diagnostics.AddError("Missing HeteroCloud API key", "Set api_key or HETEROCLOUD_API_KEY to a service-account API key.")
	}
	if organizationID == "" {
		resp.Diagnostics.AddError("Missing HeteroCloud organization", "Set organization_id or HETEROCLOUD_ORGANIZATION_ID.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	allowInsecureHTTP := false
	if !config.AllowInsecureHTTP.IsNull() && !config.AllowInsecureHTTP.IsUnknown() {
		allowInsecureHTTP = config.AllowInsecureHTTP.ValueBool()
	}
	timeoutSeconds := int64(600)
	if !config.OperationTimeoutSeconds.IsNull() && !config.OperationTimeoutSeconds.IsUnknown() {
		timeoutSeconds = config.OperationTimeoutSeconds.ValueInt64()
	}
	if timeoutSeconds < 1 || timeoutSeconds > 7200 {
		resp.Diagnostics.AddError("Invalid operation timeout", "operation_timeout_seconds must be between 1 and 7200.")
		return
	}

	api, err := client.New(client.Config{
		Endpoint:          endpoint,
		APIKey:            apiKey,
		OrganizationID:    organizationID,
		AllowInsecureHTTP: allowInsecureHTTP,
		OperationTimeout:  time.Duration(timeoutSeconds) * time.Second,
		UserAgent:         fmt.Sprintf("terraform-provider-heterocloud/%s", p.version),
	})
	if err != nil {
		resp.Diagnostics.AddError("Invalid HeteroCloud provider configuration", err.Error())
		return
	}
	resp.ResourceData = api
	resp.DataSourceData = api
}

func configuredString(value types.String, environment, fallback string, diagnostics *diag.Diagnostics) string {
	if value.IsUnknown() {
		diagnostics.AddError("Unknown provider configuration", fmt.Sprintf("%s cannot be unknown during provider configuration.", environment))
		return ""
	}
	if !value.IsNull() {
		return strings.TrimSpace(value.ValueString())
	}
	if fromEnvironment := strings.TrimSpace(os.Getenv(environment)); fromEnvironment != "" {
		return fromEnvironment
	}
	return fallback
}

func (p *HeteroCloudProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewFlowServiceResource,
		NewFlashServiceResource,
		NewSyouyuBucketResource,
	}
}

func (p *HeteroCloudProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}
