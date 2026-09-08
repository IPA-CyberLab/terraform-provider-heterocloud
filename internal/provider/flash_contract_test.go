package provider

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/IPA-CyberLab/terraform-provider-heterocloud/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func autoscalingObject(min, max, cpu, memory types.Int64) types.Object {
	return types.ObjectValueMust(flashAutoscalingAttributeTypes, map[string]attr.Value{
		"min_replicas": min, "max_replicas": max,
		"target_cpu_utilization_percent": cpu, "target_memory_utilization_percent": memory,
	})
}

func TestFlashAutoscalingValidation(t *testing.T) {
	v, null, unknown := types.Int64Value, types.Int64Null(), types.Int64Unknown()
	for _, tc := range []struct {
		name                            string
		min, max, cpu, memory, replicas types.Int64
		wantError                       bool
	}{
		{"cpu only", v(1), v(4), v(60), null, v(2), false},
		{"memory only", v(1), v(4), null, v(70), v(2), false},
		{"both boundary targets", v(1), v(4), v(1), v(100), v(4), false},
		{"equal bounds", v(2), v(2), v(60), null, v(2), false},
		{"no target", v(1), v(4), null, null, v(2), true},
		{"zero cpu", v(1), v(4), v(0), null, v(2), true},
		{"high cpu", v(1), v(4), v(101), null, v(2), true},
		{"zero memory", v(1), v(4), null, v(0), v(2), true},
		{"high memory", v(1), v(4), null, v(101), v(2), true},
		{"zero min", v(0), v(4), v(60), null, v(2), true},
		{"negative min", v(-1), v(4), v(60), null, v(2), true},
		{"reversed bounds", v(4), v(2), v(60), null, v(2), true},
		{"below min", v(2), v(4), v(60), null, v(1), true},
		{"above max", v(1), v(4), v(60), null, v(5), true},
		{"default replicas valid", v(1), v(4), v(60), null, null, false},
		{"default replicas invalid", v(2), v(4), v(60), null, null, true},
		{"unknown target", v(1), v(4), unknown, null, v(2), false},
		{"unknown bounds", unknown, unknown, v(60), null, v(2), false},
		{"unknown replicas", v(2), v(4), v(60), null, unknown, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := flashServiceModel{Autoscaling: autoscalingObject(tc.min, tc.max, tc.cpu, tc.memory), Replicas: tc.replicas}
			var diagnostics diag.Diagnostics
			validateFlashContract(model, &diagnostics)
			if diagnostics.HasError() != tc.wantError {
				t.Fatalf("want error %v, got %v", tc.wantError, diagnostics)
			}
		})
	}
	for _, value := range []types.Object{types.ObjectNull(flashAutoscalingAttributeTypes), types.ObjectUnknown(flashAutoscalingAttributeTypes)} {
		var diagnostics diag.Diagnostics
		validateFlashContract(flashServiceModel{Autoscaling: value}, &diagnostics)
		if diagnostics.HasError() {
			t.Fatal(diagnostics)
		}
	}
}

func TestFlashLoadBalancerValidation(t *testing.T) {
	for _, exposure := range []string{"public", "internal"} {
		for _, traffic := range []string{"forwarded", "direct"} {
			for _, endpoint := range []string{"ip", "load_balancer"} {
				t.Run(exposure+"/"+traffic+"/"+endpoint, func(t *testing.T) {
					model := flashServiceModel{ExposureType: types.StringValue(exposure), TrafficMode: types.StringValue(traffic), EndpointMode: types.StringValue(endpoint)}
					var diagnostics diag.Diagnostics
					flashSpecFromModel(context.Background(), model, &diagnostics)
					wantError := endpoint == "load_balancer" && (exposure != "public" || traffic != "forwarded")
					if diagnostics.HasError() != wantError {
						t.Fatalf("want error %v, got %v", wantError, diagnostics)
					}
				})
			}
		}
	}
	for _, value := range []types.String{types.StringNull(), types.StringUnknown()} {
		var diagnostics diag.Diagnostics
		validateFlashContract(flashServiceModel{EndpointMode: types.StringValue("load_balancer"), ExposureType: value, TrafficMode: value}, &diagnostics)
		if diagnostics.HasError() {
			t.Fatal(diagnostics)
		}
	}
}

func TestFlashContractRoundTrip(t *testing.T) {
	for _, target := range []string{"cpu", "memory", "both"} {
		t.Run(target, func(t *testing.T) {
			cpu, memory := types.Int64Null(), types.Int64Null()
			if target != "memory" {
				cpu = types.Int64Value(60)
			}
			if target != "cpu" {
				memory = types.Int64Value(70)
			}
			original := flashServiceModel{
				Replicas: types.Int64Value(2), Autoscaling: autoscalingObject(types.Int64Value(1), types.Int64Value(5), cpu, memory),
				EndpointMode: types.StringValue("load_balancer"), ExposureType: types.StringValue("public"), TrafficMode: types.StringValue("forwarded"),
			}
			var diagnostics diag.Diagnostics
			spec := flashSpecFromModel(context.Background(), original, &diagnostics)
			raw, err := json.Marshal(spec)
			if err != nil {
				t.Fatal(err)
			}
			var wire map[string]json.RawMessage
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			var policy map[string]json.RawMessage
			if err := json.Unmarshal(wire["autoscaling"], &policy); err != nil {
				t.Fatal(err)
			}
			if _, ok := policy["target_cpu_utilization_percent"]; ok != !cpu.IsNull() {
				t.Fatal("CPU omission mismatch")
			}
			if _, ok := policy["target_memory_utilization_percent"]; ok != !memory.IsNull() {
				t.Fatal("memory omission mismatch")
			}
			// Decode only the endpoint field; exposure also contains CIDR arrays.
			var endpoint struct {
				Mode string `json:"endpoint_mode"`
			}
			if err := json.Unmarshal(wire["exposure"], &endpoint); err != nil {
				t.Fatal(err)
			}
			if endpoint.Mode != "load_balancer" {
				t.Fatal("missing nested endpoint mode")
			}
			for _, prior := range []flashServiceModel{{}, original} {
				setFlashState(context.Background(), &prior, &client.Service{ID: "imported-id", Spec: raw}, &diagnostics)
				if diagnostics.HasError() {
					t.Fatal(diagnostics)
				}
				if !prior.Autoscaling.Equal(original.Autoscaling) || !prior.EndpointMode.Equal(original.EndpointMode) {
					t.Fatalf("round trip mismatch: %#v", prior)
				}
			}
		})
	}
}

func TestFlashContractLegacyAndNullNormalization(t *testing.T) {
	for _, fields := range []string{"", `,"autoscaling":null`, `,"autoscaling":null,"exposure":{"endpoint_mode":null}`, `,"exposure":{"endpoint_mode":"ip"}`} {
		model := flashServiceModel{Autoscaling: autoscalingObject(types.Int64Value(1), types.Int64Value(5), types.Int64Value(60), types.Int64Null())}
		var diagnostics diag.Diagnostics
		setFlashState(context.Background(), &model, &client.Service{Spec: json.RawMessage(`{"metadata":{},"replicas":1` + fields + `}`)}, &diagnostics)
		if diagnostics.HasError() {
			t.Fatal(diagnostics)
		}
		if !model.Autoscaling.IsNull() || model.EndpointMode.ValueString() != "ip" {
			t.Fatalf("normalization failed: %#v", model)
		}
		raw, err := json.Marshal(flashSpecFromModel(context.Background(), model, &diagnostics))
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]json.RawMessage
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if _, ok := wire["autoscaling"]; ok {
			t.Fatal("disabled autoscaling must be omitted")
		}
	}
}

func TestFlashValidateConfigDecodesNestedModel(t *testing.T) {
	ctx := context.Background()
	r := &flashServiceResource{}
	var schemaResponse resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResponse)
	model := flashServiceModel{Replicas: types.Int64Value(2), Autoscaling: autoscalingObject(types.Int64Value(1), types.Int64Value(5), types.Int64Null(), types.Int64Null())}
	configType := schemaResponse.Schema.Type().TerraformType(ctx).(tftypes.Object)
	values := make(map[string]tftypes.Value, len(configType.AttributeTypes))
	for name, valueType := range configType.AttributeTypes {
		values[name] = tftypes.NewValue(valueType, nil)
	}
	var err error
	values["autoscaling"], err = model.Autoscaling.ToTerraformValue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	values["replicas"], err = model.Replicas.ToTerraformValue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var response resource.ValidateConfigResponse
	r.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: schemaResponse.Schema, Raw: tftypes.NewValue(configType, values)}}, &response)
	if !response.Diagnostics.HasError() {
		t.Fatal("expected missing-target error from config validation")
	}
	if response.Diagnostics[0].Summary() != "Invalid Flash autoscaling" {
		t.Fatal(response.Diagnostics)
	}
}

func TestFlashImportPassthrough(t *testing.T) {
	ctx := context.Background()
	r := &flashServiceResource{}
	var schemaResponse resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResponse)
	response := resource.ImportStateResponse{State: tfsdk.State{
		Schema: schemaResponse.Schema,
		Raw:    tftypes.NewValue(schemaResponse.Schema.Type().TerraformType(ctx), nil),
	}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "00000000-0000-4000-8000-000000000001"}, &response)
	var model flashServiceModel
	response.Diagnostics.Append(response.State.Get(ctx, &model)...)
	if response.Diagnostics.HasError() {
		t.Fatal(response.Diagnostics)
	}
	if model.ID.ValueString() != "00000000-0000-4000-8000-000000000001" || !model.Autoscaling.IsNull() {
		t.Fatalf("invalid imported state: %#v", model)
	}
}
