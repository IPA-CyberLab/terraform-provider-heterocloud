package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var flashAutoscalingAttributeTypes = map[string]attr.Type{
	"min_replicas":                      types.Int64Type,
	"max_replicas":                      types.Int64Type,
	"target_cpu_utilization_percent":    types.Int64Type,
	"target_memory_utilization_percent": types.Int64Type,
}

type flashAutoscaling struct {
	MinReplicas  int64  `json:"min_replicas"`
	MaxReplicas  int64  `json:"max_replicas"`
	TargetCPU    *int64 `json:"target_cpu_utilization_percent,omitempty"`
	TargetMemory *int64 `json:"target_memory_utilization_percent,omitempty"`
}

func flashAutoscalingSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: "Optional autoscaling policy. Requires at least one utilization target and min_replicas <= replicas <= max_replicas.",
		Attributes: map[string]schema.Attribute{
			"min_replicas":                      schema.Int64Attribute{Required: true, MarkdownDescription: "Minimum replicas, at least 1."},
			"max_replicas":                      schema.Int64Attribute{Required: true, MarkdownDescription: "Maximum replicas, at least min_replicas."},
			"target_cpu_utilization_percent":    schema.Int64Attribute{Optional: true, MarkdownDescription: "CPU utilization target from 1 through 100."},
			"target_memory_utilization_percent": schema.Int64Attribute{Optional: true, MarkdownDescription: "Memory utilization target from 1 through 100."},
		},
	}
}

func (r *flashServiceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var model flashServiceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if !resp.Diagnostics.HasError() {
		validateFlashContract(model, &resp.Diagnostics)
	}
}

func flashEndpointMode(value types.String) string {
	if value.IsNull() {
		return "ip"
	}
	return value.ValueString()
}

func validateFlashContract(model flashServiceModel, diagnostics *diag.Diagnostics) {
	endpointMode := model.EndpointMode.ValueString()
	if endpointMode == "load_balancer" || endpointMode == "web" {
		for name, value := range map[string]types.String{"exposure_type": model.ExposureType, "traffic_mode": model.TrafficMode} {
			expected := "public"
			if name == "traffic_mode" {
				expected = "forwarded"
			}
			if !value.IsNull() && !value.IsUnknown() && value.ValueString() != expected {
				diagnostics.AddAttributeError(path.Root(name), "Invalid Flash endpoint exposure", fmt.Sprintf("endpoint_mode %s requires exposure_type public and traffic_mode forwarded.", endpointMode))
			}
		}
	}
	if endpointMode == "web" {
		validateFlashWebPorts(model.Ports, diagnostics)
		for _, rule := range []struct {
			name  string
			value types.Set
		}{
			{"allowed_source_cidrs", model.AllowedSourceCIDRs},
			{"denied_source_cidrs", model.DeniedSourceCIDRs},
		} {
			if !rule.value.IsNull() && !rule.value.IsUnknown() && len(rule.value.Elements()) > 0 {
				diagnostics.AddAttributeError(path.Root(rule.name), "Invalid Flash web source CIDRs", fmt.Sprintf("endpoint_mode web does not support %s; omit it or use an empty set.", rule.name))
			}
		}
	}
	if model.Autoscaling.IsNull() || model.Autoscaling.IsUnknown() {
		return
	}
	values := model.Autoscaling.Attributes()
	min, max := values["min_replicas"].(types.Int64), values["max_replicas"].(types.Int64)
	cpu, memory := values["target_cpu_utilization_percent"].(types.Int64), values["target_memory_utilization_percent"].(types.Int64)
	known := func(v types.Int64) bool { return !v.IsNull() && !v.IsUnknown() }
	invalid := func(name, detail string) {
		diagnostics.AddAttributeError(path.Root("autoscaling").AtName(name), "Invalid Flash autoscaling", detail)
	}
	if known(min) && min.ValueInt64() < 1 {
		invalid("min_replicas", "min_replicas must be at least 1.")
	}
	if known(max) && (max.ValueInt64() < 1 || (known(min) && max.ValueInt64() < min.ValueInt64())) {
		invalid("max_replicas", "max_replicas must be at least min_replicas and at least 1.")
	}
	if cpu.IsNull() && memory.IsNull() {
		invalid("target_cpu_utilization_percent", "At least one CPU or memory utilization target is required.")
	}
	for name, value := range map[string]types.Int64{"target_cpu_utilization_percent": cpu, "target_memory_utilization_percent": memory} {
		if known(value) && (value.ValueInt64() < 1 || value.ValueInt64() > 100) {
			invalid(name, "Utilization targets must be between 1 and 100.")
		}
	}
	// Configuration validation precedes schema defaults; omitted replicas defaults to 1.
	replicas := model.Replicas
	if replicas.IsNull() {
		replicas = types.Int64Value(1)
	}
	if known(replicas) && ((known(min) && replicas.ValueInt64() < min.ValueInt64()) || (known(max) && replicas.ValueInt64() > max.ValueInt64())) {
		diagnostics.AddAttributeError(path.Root("replicas"), "Invalid Flash replicas", "replicas must be within the autoscaling min_replicas and max_replicas bounds.")
	}
}

func validateFlashWebPorts(ports types.List, diagnostics *diag.Diagnostics) {
	if ports.IsUnknown() {
		return
	}
	if ports.IsNull() || len(ports.Elements()) != 1 {
		diagnostics.AddAttributeError(path.Root("ports"), "Invalid Flash web ports", "endpoint_mode web requires exactly one TCP port.")
		return
	}
	port := ports.Elements()[0].(types.Object)
	if port.IsUnknown() {
		return
	}
	if port.IsNull() {
		diagnostics.AddAttributeError(path.Root("ports").AtListIndex(0), "Invalid Flash web port", "endpoint_mode web requires a non-null TCP port.")
		return
	}
	protocol := port.Attributes()["protocol"].(types.String)
	if !protocol.IsUnknown() && protocol.ValueString() != "tcp" {
		diagnostics.AddAttributeError(path.Root("ports").AtListIndex(0).AtName("protocol"), "Invalid Flash web protocol", "endpoint_mode web requires protocol tcp.")
	}
}

func flashAutoscalingFromModel(value types.Object) *flashAutoscaling {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}
	values := value.Attributes()
	optional := func(name string) *int64 {
		v := values[name].(types.Int64)
		if v.IsNull() || v.IsUnknown() {
			return nil
		}
		n := v.ValueInt64()
		return &n
	}
	return &flashAutoscaling{
		MinReplicas:  values["min_replicas"].(types.Int64).ValueInt64(),
		MaxReplicas:  values["max_replicas"].(types.Int64).ValueInt64(),
		TargetCPU:    optional("target_cpu_utilization_percent"),
		TargetMemory: optional("target_memory_utilization_percent"),
	}
}

func flashAutoscalingToModel(value *flashAutoscaling) types.Object {
	if value == nil {
		return types.ObjectNull(flashAutoscalingAttributeTypes)
	}
	return types.ObjectValueMust(flashAutoscalingAttributeTypes, map[string]attr.Value{
		"min_replicas":                      types.Int64Value(value.MinReplicas),
		"max_replicas":                      types.Int64Value(value.MaxReplicas),
		"target_cpu_utilization_percent":    types.Int64PointerValue(value.TargetCPU),
		"target_memory_utilization_percent": types.Int64PointerValue(value.TargetMemory),
	})
}
