package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

func TestProviderProtocol6Schema(t *testing.T) {
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, diagnostic := range response.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("provider schema error: %s: %s", diagnostic.Summary, diagnostic.Detail)
		}
	}
	for _, name := range []string{
		"heterocloud_flow_service",
		"heterocloud_flash_service",
		"heterocloud_syouyu_bucket",
	} {
		if response.ResourceSchemas[name] == nil {
			t.Errorf("missing resource schema %s", name)
		}
	}
}

func TestFlashSpecIncludesNetworkPolicyAndAutomaticPort(t *testing.T) {
	port := types.ObjectValueMust(flashPortAttributeTypes, map[string]attr.Value{
		"name": types.StringValue("game-udp"), "protocol": types.StringValue("udp"),
		"container_port": types.Int64Value(7777), "service_port": types.Int64Unknown(),
	})
	model := flashServiceModel{
		Region: types.StringValue("heteronet-global"), Image: types.StringValue("example/game:latest"),
		Replicas: types.Int64Value(2), CPUMillis: types.Int64Value(1000), MemoryMiB: types.Int64Value(2048),
		EphemeralStorageGiB: types.Int64Value(10),
		Ports:               types.ListValueMust(types.ObjectType{AttrTypes: flashPortAttributeTypes}, []attr.Value{port}),
		ExposureType:        types.StringValue("public"), TrafficMode: types.StringValue("forwarded"),
		AllowedSourceCIDRs: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("203.0.113.0/24")}),
		DeniedSourceCIDRs:  types.SetValueMust(types.StringType, []attr.Value{types.StringValue("198.51.100.4/32")}),
		EgressMode:         types.StringValue("restricted"), AllowSameOrganization: types.BoolValue(true),
		AllowedDestinationCIDRs: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("203.0.113.0/24")}),
		DeniedDestinationCIDRs:  types.SetValueMust(types.StringType, []attr.Value{types.StringValue("203.0.113.9/32")}),
		Environment:             types.MapValueMust(types.StringType, map[string]attr.Value{"MODE": types.StringValue("test")}),
		Command:                 types.ListNull(types.StringType), Arguments: types.ListNull(types.StringType),
		MetadataJSON: types.StringValue(`{"owner":"platform"}`),
	}
	var diagnostics diag.Diagnostics
	spec := flashSpecFromModel(context.Background(), model, &diagnostics)
	if diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diagnostics)
	}
	if len(spec.Ports) != 1 || spec.Ports[0].ServicePort != 0 {
		t.Fatalf("expected one automatically allocated service port, got %#v", spec.Ports)
	}
	if spec.Exposure.TrafficMode != "forwarded" || len(spec.Exposure.AllowedSourceCIDRs) != 1 {
		t.Fatalf("ingress policy was not preserved: %#v", spec.Exposure)
	}
	if spec.Egress.Mode != "restricted" || !spec.Egress.AllowSameOrganization || len(spec.Egress.DeniedDestinationCIDRs) != 1 {
		t.Fatalf("egress policy was not preserved: %#v", spec.Egress)
	}
}
