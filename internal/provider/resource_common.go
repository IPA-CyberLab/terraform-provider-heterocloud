package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/IPA-CyberLab/terraform-provider-heterocloud/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type serviceComputedModel struct {
	ID         types.String
	State      types.String
	Generation types.Int64
	StatusJSON types.String
	CreatedAt  types.String
	UpdatedAt  types.String
}

func serviceComputedAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			MarkdownDescription: "Service instance UUID.",
			Computed:            true,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"state": schema.StringAttribute{
			MarkdownDescription: "Current asynchronous service state.",
			Computed:            true,
		},
		"generation": schema.Int64Attribute{
			MarkdownDescription: "Control-plane reconciliation generation.",
			Computed:            true,
		},
		"status_json": schema.StringAttribute{
			MarkdownDescription: "Provider status as canonical JSON.",
			Computed:            true,
		},
		"created_at": schema.StringAttribute{
			MarkdownDescription: "Creation time in RFC 3339 format.",
			Computed:            true,
		},
		"updated_at": schema.StringAttribute{
			MarkdownDescription: "Last update time in RFC 3339 format.",
			Computed:            true,
		},
	}
}

func configureClient(req resource.ConfigureRequest, diagnostics *diag.Diagnostics) *client.Client {
	if req.ProviderData == nil {
		return nil
	}
	api, ok := req.ProviderData.(*client.Client)
	if !ok {
		diagnostics.AddError("Unexpected provider client", fmt.Sprintf("Expected *client.Client, got %T.", req.ProviderData))
		return nil
	}
	return api
}

func computedFromService(service *client.Service) (serviceComputedModel, error) {
	status, err := canonicalJSON(service.Status, false)
	if err != nil {
		return serviceComputedModel{}, fmt.Errorf("decode service status: %w", err)
	}
	return serviceComputedModel{
		ID:         types.StringValue(service.ID),
		State:      types.StringValue(service.State),
		Generation: types.Int64Value(service.Generation),
		StatusJSON: types.StringValue(status),
		CreatedAt:  types.StringValue(service.CreatedAt),
		UpdatedAt:  types.StringValue(service.UpdatedAt),
	}, nil
}

func canonicalJSON(raw []byte, requireObject bool) (string, error) {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	if requireObject {
		if _, ok := value.(map[string]any); !ok {
			return "", errorsNewJSONMustBeObject()
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func metadataValue(value types.String) (json.RawMessage, error) {
	if value.IsNull() || value.IsUnknown() || value.ValueString() == "" {
		return json.RawMessage(`{}`), nil
	}
	canonical, err := canonicalJSON([]byte(value.ValueString()), true)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(canonical), nil
}

func errorsNewJSONMustBeObject() error {
	return fmt.Errorf("JSON value must be an object")
}

func stringSliceFromList(ctx context.Context, value types.List, diagnostics *diag.Diagnostics) []string {
	if value.IsNull() || value.IsUnknown() {
		return []string{}
	}
	var result []string
	diagnostics.Append(value.ElementsAs(ctx, &result, false)...)
	return result
}

func stringSliceFromSet(ctx context.Context, value types.Set, diagnostics *diag.Diagnostics) []string {
	if value.IsNull() || value.IsUnknown() {
		return []string{}
	}
	var result []string
	diagnostics.Append(value.ElementsAs(ctx, &result, false)...)
	return result
}

func stringMapFromValue(ctx context.Context, value types.Map, diagnostics *diag.Diagnostics) map[string]string {
	if value.IsNull() || value.IsUnknown() {
		return map[string]string{}
	}
	result := map[string]string{}
	diagnostics.Append(value.ElementsAs(ctx, &result, false)...)
	return result
}

func listFromStrings(ctx context.Context, current types.List, values []string, diagnostics *diag.Diagnostics) types.List {
	if len(values) == 0 && current.IsNull() {
		return current
	}
	result, returned := types.ListValueFrom(ctx, types.StringType, values)
	diagnostics.Append(returned...)
	return result
}

func setFromStrings(ctx context.Context, current types.Set, values []string, diagnostics *diag.Diagnostics) types.Set {
	if len(values) == 0 && current.IsNull() {
		return current
	}
	result, returned := types.SetValueFrom(ctx, types.StringType, values)
	diagnostics.Append(returned...)
	return result
}

func mapFromStrings(ctx context.Context, current types.Map, values map[string]string, diagnostics *diag.Diagnostics) types.Map {
	if len(values) == 0 && current.IsNull() {
		return current
	}
	result, returned := types.MapValueFrom(ctx, types.StringType, values)
	diagnostics.Append(returned...)
	return result
}

func objectList(ctx context.Context, objectType types.ObjectType, values []attr.Value, current types.List) types.List {
	if len(values) == 0 && current.IsNull() {
		return current
	}
	return types.ListValueMust(objectType, values)
}
