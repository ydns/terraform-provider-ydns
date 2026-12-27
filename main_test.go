package main

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestProviderEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name      string
		endpoint  types.String
		env, want string
	}{
		{"production default", types.StringNull(), "", "https://ydns.io"},
		{"environment override", types.StringNull(), "https://env.example", "https://env.example"},
		{"explicit override", types.StringValue("https://config.example"), "https://env.example", "https://config.example"},
		{"explicit empty endpoint", types.StringValue(""), "https://env.example", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("YDNS_ENDPOINT", tc.env)
			t.Setenv("YDNS_API_KEY", "env-key")
			ctx := t.Context()
			p := &ydnsProvider{}
			var schema provider.SchemaResponse
			p.Schema(ctx, provider.SchemaRequest{}, &schema)
			state := tfsdk.State{Schema: schema.Schema}
			config := struct {
				Endpoint types.String `tfsdk:"endpoint"`
				APIKey   types.String `tfsdk:"api_key"`
			}{tc.endpoint, types.StringValue("config-key")}
			if diags := state.Set(ctx, config); diags.HasError() {
				t.Fatal(diags)
			}
			var resp provider.ConfigureResponse
			p.Configure(ctx, provider.ConfigureRequest{Config: tfsdk.Config{Schema: schema.Schema, Raw: state.Raw}}, &resp)
			if tc.want == "" {
				if !resp.Diagnostics.HasError() {
					t.Fatal("expected invalid endpoint")
				}
				return
			}
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			c := resp.ResourceData.(*client)
			if c.base != tc.want+"/api/v2/zones/" || c.key != "config-key" {
				t.Errorf("unexpected provider configuration for %s", c.base)
			}
		})
	}
}
