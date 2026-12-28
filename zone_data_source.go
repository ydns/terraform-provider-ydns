package main

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type zoneDataSource struct{ client *client }

func (*zoneDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_zone"
}

func (*zoneDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "Find an accessible YDNS zone by its exact domain name.", Attributes: map[string]schema.Attribute{
		"name": schema.StringAttribute{Required: true, Description: "Zone domain name."},
		"id":   schema.StringAttribute{Computed: true, Description: "Zone ID for ydns_record.zone_id."},
		"mode": schema.StringAttribute{Computed: true, Description: "Primary or secondary zone."},
		"role": schema.StringAttribute{Computed: true, Description: "Account role in this zone."},
	}}
}

func (d *zoneDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", "Expected a YDNS client.")
		return
	}
	d.client = c
}

func (d *zoneDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m struct {
		Name types.String `tfsdk:"name"`
		ID   types.String `tfsdk:"id"`
		Mode types.String `tfsdk:"mode"`
		Role types.String `tfsdk:"role"`
	}
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	z, err := d.client.zoneByName(ctx, m.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Cannot find YDNS zone", err.Error())
		return
	}
	m.ID = types.StringValue(z.ID)
	m.Mode = types.StringValue(z.Mode)
	m.Role = types.StringValue(z.Role)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
