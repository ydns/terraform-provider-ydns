package main

import (
	"cmp"
	"context"
	"log"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const address = "registry.terraform.io/ydns/ydns"
const defaultEndpoint = "https://ydns.io"

var version = "dev"

func main() {
	err := providerserver.Serve(context.Background(), func() provider.Provider { return &ydnsProvider{} }, providerserver.ServeOpts{Address: address})
	if err != nil {
		log.Fatal(err)
	}
}

type ydnsProvider struct{}

func (*ydnsProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "ydns"
	resp.Version = version
}

func (*ydnsProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "Manage YDNS zones and DNS records using API v2.", Attributes: map[string]schema.Attribute{
		"endpoint": schema.StringAttribute{Optional: true, Description: "YDNS instance URL without /api/v2. Uses YDNS_ENDPOINT if set, otherwise " + defaultEndpoint + "."},
		"api_key":  schema.StringAttribute{Optional: true, Sensitive: true, Description: "Regular YDNS bearer key. Defaults to YDNS_API_KEY."},
	}}
}

func (*ydnsProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config struct {
		Endpoint types.String `tfsdk:"endpoint"`
		APIKey   types.String `tfsdk:"api_key"`
	}
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.Endpoint.IsUnknown() || config.APIKey.IsUnknown() {
		resp.Diagnostics.AddError("Unknown YDNS configuration", "The endpoint and API key must be known before planning.")
		return
	}
	endpoint, key := config.Endpoint.ValueString(), config.APIKey.ValueString()
	if config.Endpoint.IsNull() {
		endpoint = cmp.Or(os.Getenv("YDNS_ENDPOINT"), defaultEndpoint)
	}
	if config.APIKey.IsNull() {
		key = os.Getenv("YDNS_API_KEY")
	}
	c, err := newClient(endpoint, key)
	if err != nil {
		resp.Diagnostics.AddError("Invalid YDNS configuration", err.Error())
		return
	}
	resp.ResourceData = c
	resp.DataSourceData = c
}

func (*ydnsProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		func() resource.Resource { return &zoneResource{} },
		func() resource.Resource { return &recordResource{} },
	}
}

func (*ydnsProvider) DataSources(context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{func() datasource.DataSource { return &zoneDataSource{} }}
}
