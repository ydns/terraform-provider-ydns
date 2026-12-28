package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type recordResource struct{ client *client }

var recordTypes = strings.Fields("A AAAA AFSDB CAA CNAME DNAME DNSKEY DS HINFO LOC MX NAPTR NS PTR RP SPF SRV SSHFP TLSA TXT")

var (
	_ resource.ResourceWithConfigure      = (*recordResource)(nil)
	_ resource.ResourceWithImportState    = (*recordResource)(nil)
	_ resource.ResourceWithValidateConfig = (*recordResource)(nil)
)

type recordModel struct {
	ID               types.String `tfsdk:"id"`
	ZoneID           types.String `tfsdk:"zone_id"`
	Name             types.String `tfsdk:"name"`
	Type             types.String `tfsdk:"type"`
	TTL              types.Int64  `tfsdk:"ttl"`
	Content          types.String `tfsdk:"content"`
	FQDN             types.String `tfsdk:"fqdn"`
	CanonicalContent types.String `tfsdk:"canonical_content"`
	Inactive         types.Bool   `tfsdk:"inactive"`
}

func (*recordResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_record"
}

func (*recordResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "One DNS record in a primary YDNS zone.", Attributes: map[string]schema.Attribute{
		"id":                schema.StringAttribute{Computed: true, Description: "YDNS record ID.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		"zone_id":           schema.StringAttribute{Required: true, Description: "Existing zone ID. Changing this replaces the record.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
		"name":              schema.StringAttribute{Required: true, Description: "Relative owner, @ for the apex, or an absolute name in this zone."},
		"type":              schema.StringAttribute{Required: true, Description: "DNS record type, e.g. A, AAAA or TXT."},
		"ttl":               schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(300), Description: "RRset cache lifetime in seconds. Defaults to 300."},
		"content":           schema.StringAttribute{Required: true, Description: "DNS RDATA including any priority."},
		"fqdn":              schema.StringAttribute{Computed: true, Description: "Canonical absolute owner name."},
		"canonical_content": schema.StringAttribute{Computed: true, Description: "Canonical RDATA returned by YDNS."},
		"inactive":          schema.BoolAttribute{Computed: true, Description: "Whether YDNS has marked this record inactive."},
	}}
}

func (*recordResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m recordModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !m.ZoneID.IsUnknown() && !validID(m.ZoneID.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("zone_id"), "Invalid zone ID", "Provide a single YDNS zone ID.")
	}
	if !m.Name.IsUnknown() && strings.TrimSpace(m.Name.ValueString()) == "" {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Empty DNS name", "Use @ for the zone apex.")
	}
	if !m.Type.IsUnknown() && !slices.Contains(recordTypes, strings.ToUpper(m.Type.ValueString())) {
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Unsupported record type", "Use a writable DNS type supported by YDNS API v2.")
	}
	if ttl := m.TTL.ValueInt64(); ttl < 0 || ttl > 2147483647 {
		resp.Diagnostics.AddAttributeError(path.Root("ttl"), "Invalid TTL", "Specify 0 to 2147483647 seconds.")
	}
	if !m.Content.IsUnknown() && (m.Content.ValueString() == "" || len(m.Content.ValueString()) > 4096) {
		resp.Diagnostics.AddAttributeError(path.Root("content"), "Invalid DNS content", "Specify 1 to 4096 bytes of DNS RDATA.")
	}
}

func (r *recordResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", "Expected a YDNS client.")
		return
	}
	r.client = c
}

func (m *recordModel) setComputed(rec record) {
	m.ID = types.StringValue(rec.ID)
	m.FQDN = types.StringValue(rec.Name)
	m.CanonicalContent = types.StringValue(rec.Content)
	m.Inactive = types.BoolValue(rec.Inactive)
}

// Preserve the user's spelling until the corresponding canonical value changes.
// On import there is no previous canonical value, so adopt the API representation.
func (m *recordModel) refresh(rec record) {
	if rec.Name != m.FQDN.ValueString() {
		m.Name = types.StringValue(rec.Name)
	}
	if rec.Content != m.CanonicalContent.ValueString() {
		m.Content = types.StringValue(rec.Content)
	}
	if !strings.EqualFold(rec.Type, m.Type.ValueString()) {
		m.Type = types.StringValue(rec.Type)
	}
	m.TTL = types.Int64Value(rec.TTL)
	m.setComputed(rec)
}

func (r *recordResource) save(ctx context.Context, method string, plan tfsdk.Plan, state *tfsdk.State, d *diag.Diagnostics) {
	var m recordModel
	d.Append(plan.Get(ctx, &m)...)
	if d.HasError() {
		return
	}
	input := recordInput{Name: m.Name.ValueString(), Type: m.Type.ValueString(), Content: m.Content.ValueString(), TTL: m.TTL.ValueInt64()}
	rec, err := r.client.request(ctx, method, m.ZoneID.ValueString(), m.ID.ValueString(), &input)
	if err != nil {
		d.AddError("Cannot save YDNS record", err.Error())
		return
	}
	m.setComputed(rec)
	d.Append(state.Set(ctx, &m)...)
}

func (r *recordResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.save(ctx, http.MethodPost, req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *recordResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.save(ctx, http.MethodPut, req.Plan, &resp.State, &resp.Diagnostics)
}

func (r *recordResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m recordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rec, err := r.client.request(ctx, http.MethodGet, m.ZoneID.ValueString(), m.ID.ValueString(), nil)
	if errors.Is(err, errMissing) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read YDNS record", err.Error())
		return
	}
	if rec.HostID != "" || rec.Type == "SOA" {
		resp.Diagnostics.AddError("Managed YDNS record", "Host records and SOA records cannot be managed through this resource.")
		return
	}
	m.refresh(rec)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *recordResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m recordModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.request(ctx, http.MethodDelete, m.ZoneID.ValueString(), m.ID.ValueString(), nil)
	if err != nil && !errors.Is(err, errMissing) {
		resp.Diagnostics.AddError("Cannot delete YDNS record", err.Error())
	}
}

func (r *recordResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	zone, id, ok := strings.Cut(req.ID, "/")
	if !ok || !validID(zone) || !validID(id) {
		resp.Diagnostics.AddError("Invalid import ID", "Use <domain>/<record_id> or <zone_id>/<record_id>.")
		return
	}
	zoneID, err := r.client.resolveZoneID(ctx, zone)
	if err != nil {
		resp.Diagnostics.AddError("Cannot resolve record zone", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("zone_id"), zoneID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
