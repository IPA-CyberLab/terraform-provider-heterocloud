package provider

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/IPA-CyberLab/terraform-provider-heterocloud/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func webTestPort(protocol types.String) types.Object {
	return types.ObjectValueMust(flashPortAttributeTypes, map[string]attr.Value{
		"name": types.StringValue("http"), "protocol": protocol,
		"container_port": types.Int64Value(8080), "service_port": types.Int64Unknown(),
	})
}

func TestFlashEndpointModeSchema(t *testing.T) {
	ctx := context.Background()
	var response resource.SchemaResponse
	(&flashServiceResource{}).Schema(ctx, resource.SchemaRequest{}, &response)
	attribute := response.Schema.Attributes["endpoint_mode"].(schema.StringAttribute)
	for _, mode := range []string{"ip", "load_balancer", "web", "https", ""} {
		t.Run(mode, func(t *testing.T) {
			var diagnostics diag.Diagnostics
			for _, check := range attribute.Validators {
				var result validator.StringResponse
				check.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(mode)}, &result)
				diagnostics.Append(result.Diagnostics...)
			}
			if diagnostics.HasError() != (mode == "https" || mode == "") {
				t.Fatalf("unexpected validation for %q: %v", mode, diagnostics)
			}
		})
	}
}

func TestFlashWebPortsValidation(t *testing.T) {
	portType := types.ObjectType{AttrTypes: flashPortAttributeTypes}
	tcp, udp := webTestPort(types.StringValue("tcp")), webTestPort(types.StringValue("udp"))
	list := func(ports ...attr.Value) types.List { return types.ListValueMust(portType, ports) }
	for _, tc := range []struct {
		name      string
		ports     types.List
		wantError bool
	}{
		{"one TCP", list(tcp), false},
		{"UDP", list(udp), true},
		{"two TCP", list(tcp, tcp), true},
		{"mixed protocols", list(tcp, udp), true},
		{"empty", list(), true},
		{"omitted", types.ListNull(portType), true},
		{"unknown list", types.ListUnknown(portType), false},
		{"unknown port", list(types.ObjectUnknown(flashPortAttributeTypes)), false},
		{"null port", list(types.ObjectNull(flashPortAttributeTypes)), true},
		{"unknown protocol", list(webTestPort(types.StringUnknown())), false},
		{"null protocol", list(webTestPort(types.StringNull())), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var diagnostics diag.Diagnostics
			validateFlashContract(flashServiceModel{EndpointMode: types.StringValue("web"), Ports: tc.ports}, &diagnostics)
			if diagnostics.HasError() != tc.wantError {
				t.Fatalf("want error %v, got %v", tc.wantError, diagnostics)
			}
		})
	}
	for _, mode := range []string{"ip", "load_balancer"} {
		var diagnostics diag.Diagnostics
		validateFlashContract(flashServiceModel{EndpointMode: types.StringValue(mode), Ports: list(tcp, udp)}, &diagnostics)
		if diagnostics.HasError() {
			t.Fatalf("%s regressed: %v", mode, diagnostics)
		}
	}
}

func TestFlashWebExposureAndWriteValidation(t *testing.T) {
	for _, exposure := range []types.String{types.StringValue("public"), types.StringValue("internal"), types.StringNull(), types.StringUnknown()} {
		for _, traffic := range []types.String{types.StringValue("forwarded"), types.StringValue("direct"), types.StringNull(), types.StringUnknown()} {
			model := flashServiceModel{
				EndpointMode: types.StringValue("web"), ExposureType: exposure, TrafficMode: traffic,
				Ports: types.ListValueMust(types.ObjectType{AttrTypes: flashPortAttributeTypes}, []attr.Value{webTestPort(types.StringValue("tcp"))}),
			}
			var diagnostics diag.Diagnostics
			flashSpecFromModel(context.Background(), model, &diagnostics)
			wantError := exposure.ValueString() == "internal" || traffic.ValueString() == "direct"
			if diagnostics.HasError() != wantError {
				t.Fatalf("exposure %s traffic %s: %v", exposure, traffic, diagnostics)
			}
		}
	}
	var diagnostics diag.Diagnostics
	flashSpecFromModel(context.Background(), flashServiceModel{EndpointMode: types.StringValue("web")}, &diagnostics)
	if !diagnostics.HasError() {
		t.Fatal("missing web ports must fail before API writes")
	}
}

func TestFlashWebRoundTripAndImportRead(t *testing.T) {
	ctx := context.Background()
	original := flashServiceModel{
		EndpointMode: types.StringValue("web"), ExposureType: types.StringValue("public"), TrafficMode: types.StringValue("forwarded"),
		Replicas: types.Int64Value(1),
		Ports:    types.ListValueMust(types.ObjectType{AttrTypes: flashPortAttributeTypes}, []attr.Value{webTestPort(types.StringValue("tcp"))}),
	}
	var diagnostics diag.Diagnostics
	spec := flashSpecFromModel(ctx, original, &diagnostics)
	if diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Exposure struct {
			EndpointMode string `json:"endpoint_mode"`
		} `json:"exposure"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Exposure.EndpointMode != "web" {
		t.Fatalf("wrong API endpoint mode: %s", raw)
	}
	for _, prior := range []flashServiceModel{{}, original} {
		setFlashState(ctx, &prior, &client.Service{ID: "imported-id", Spec: raw}, &diagnostics)
		if diagnostics.HasError() {
			t.Fatal(diagnostics)
		}
		if prior.EndpointMode.ValueString() != "web" || !prior.Autoscaling.IsNull() {
			t.Fatalf("incorrect read state: %#v", prior)
		}
		refreshed := flashSpecFromModel(ctx, prior, &diagnostics)
		if diagnostics.HasError() {
			t.Fatal(diagnostics)
		}
		if refreshed.Exposure.EndpointMode != "web" || len(refreshed.Ports) != 1 || refreshed.Ports[0].ContainerPort != 8080 || refreshed.Ports[0].Protocol != "tcp" {
			t.Fatalf("web round trip mismatch: %#v", refreshed)
		}
	}
}

func TestFlashWebSourceCIDRConfigValidation(t *testing.T) {
	ctx := context.Background()
	r := &flashServiceResource{}
	var schemaResponse resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResponse)
	configType := schemaResponse.Schema.Type().TerraformType(ctx).(tftypes.Object)
	null := types.SetNull(types.StringType)
	empty := types.SetValueMust(types.StringType, []attr.Value{})
	unknown := types.SetUnknown(types.StringType)
	nonempty := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("203.0.113.0/24")})
	for _, tc := range []struct {
		name            string
		mode            types.String
		allowed, denied types.Set
		wantPaths       []string
	}{
		{"null", types.StringValue("web"), null, null, nil},
		{"empty", types.StringValue("web"), empty, empty, nil},
		{"unknown", types.StringValue("web"), unknown, unknown, nil},
		{"allowed", types.StringValue("web"), nonempty, null, []string{"allowed_source_cidrs"}},
		{"denied", types.StringValue("web"), empty, nonempty, []string{"denied_source_cidrs"}},
		{"both", types.StringValue("web"), nonempty, nonempty, []string{"allowed_source_cidrs", "denied_source_cidrs"}},
		{"unknown allowed known denied", types.StringValue("web"), unknown, nonempty, []string{"denied_source_cidrs"}},
		{"known allowed unknown denied", types.StringValue("web"), nonempty, unknown, []string{"allowed_source_cidrs"}},
		{"unknown mode", types.StringUnknown(), nonempty, nonempty, nil},
		{"default mode", types.StringNull(), nonempty, nonempty, nil},
		{"ip", types.StringValue("ip"), nonempty, nonempty, nil},
		{"load balancer", types.StringValue("load_balancer"), nonempty, nonempty, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := make(map[string]tftypes.Value, len(configType.AttributeTypes))
			for name, valueType := range configType.AttributeTypes {
				values[name] = tftypes.NewValue(valueType, nil)
			}
			for name, value := range map[string]attr.Value{
				"endpoint_mode":        tc.mode,
				"allowed_source_cidrs": tc.allowed,
				"denied_source_cidrs":  tc.denied,
				"ports":                types.ListValueMust(types.ObjectType{AttrTypes: flashPortAttributeTypes}, []attr.Value{webTestPort(types.StringValue("tcp"))}),
			} {
				var err error
				values[name], err = value.ToTerraformValue(ctx)
				if err != nil {
					t.Fatal(err)
				}
			}
			var response resource.ValidateConfigResponse
			r.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: schemaResponse.Schema, Raw: tftypes.NewValue(configType, values)}}, &response)
			if len(response.Diagnostics) != len(tc.wantPaths) {
				t.Fatalf("want paths %v, got %v", tc.wantPaths, response.Diagnostics)
			}
			for i, name := range tc.wantPaths {
				diagnostic, ok := response.Diagnostics[i].(diag.DiagnosticWithPath)
				if !ok || !diagnostic.Path().Equal(path.Root(name)) || diagnostic.Severity() != diag.SeverityError {
					t.Fatalf("expected error at %s, got %v", name, response.Diagnostics[i])
				}
				if diagnostic.Summary() != "Invalid Flash web source CIDRs" {
					t.Fatal(diagnostic)
				}
			}
		})
	}
}
