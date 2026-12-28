package main

import (
	"context"
	"net/http"
	"net/netip"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type zoneResource struct{ client *client }

var (
	_ resource.ResourceWithConfigure      = (*zoneResource)(nil)
	_ resource.ResourceWithImportState    = (*zoneResource)(nil)
	_ resource.ResourceWithValidateConfig = (*zoneResource)(nil)
)

type zoneModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Mode         types.String `tfsdk:"mode"`
	Primaries    types.Set    `tfsdk:"primaries"`
	DNSSEC       types.Bool   `tfsdk:"dnssec"`
	AuditEnabled types.Bool   `tfsdk:"audit_enabled"`
	Public       types.Bool   `tfsdk:"public"`
	Status       types.String `tfsdk:"status"`
}

func (*zoneResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_zone"
}

func (*zoneResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "Manage a YDNS zone. Deletion also removes unmanaged records, host reservations and delegates.", Attributes: map[string]schema.Attribute{
		"id":            schema.StringAttribute{Computed: true, Description: "Zone ID for ydns_record.zone_id.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		"name":          schema.StringAttribute{Required: true, Description: "Domain name. Changing it replaces the zone.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(zoneNameChanged, "Changing the domain replaces the zone.", "Changing the domain replaces the zone.")}},
		"mode":          schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("primary"), Description: "primary (default) or secondary. Changing it replaces the zone.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
		"primaries":     schema.SetAttribute{Optional: true, ElementType: types.StringType, Description: "Secondary zones only. One to eight public primary IP addresses. Changes replace the zone.", PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplace()}},
		"dnssec":        schema.BoolAttribute{Computed: true, Description: "Whether YDNS reports DNSSEC signing enabled."},
		"audit_enabled": schema.BoolAttribute{Computed: true, Description: "Whether the zone audit log is enabled."},
		"public":        schema.BoolAttribute{Computed: true, Description: "Whether other users can reserve hosts in this zone."},
		"status":        schema.StringAttribute{Computed: true, Description: "Latest zone check status reported by YDNS."},
	}}
}

func zoneNameChanged(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	oldName, oldErr := canonicalZoneName(req.StateValue.ValueString())
	newName, newErr := canonicalZoneName(req.PlanValue.ValueString())
	resp.RequiresReplace = oldErr != nil || newErr != nil || oldName != newName
}

func (r *zoneResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (*zoneResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m zoneModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !m.Name.IsUnknown() {
		if _, err := canonicalZoneName(m.Name.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Invalid zone name", err.Error())
		}
	}
	if m.Mode.IsUnknown() {
		return
	}
	switch {
	case m.Mode.IsNull() || m.Mode.ValueString() == "primary":
		if !m.Primaries.IsNull() && !m.Primaries.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root("primaries"), "Invalid primary zone", "Only secondary zones accept primaries.")
		}
	case m.Mode.ValueString() == "secondary":
		if n := len(m.Primaries.Elements()); !m.Primaries.IsUnknown() && (n < 1 || n > 8) {
			resp.Diagnostics.AddAttributeError(path.Root("primaries"), "Invalid secondary zone", "Provide one to eight public primary IP addresses.")
		}
		for _, item := range m.Primaries.Elements() {
			if item.IsUnknown() {
				continue
			}
			ip, err := netip.ParseAddr(item.(types.String).ValueString())
			if err != nil || ip.Zone() != "" || !ip.Unmap().IsGlobalUnicast() || ip.Unmap().IsPrivate() {
				resp.Diagnostics.AddAttributeError(path.Root("primaries"), "Invalid primary address", "Use public IPv4 or IPv6 addresses without ports.")
				break
			}
		}
	default:
		resp.Diagnostics.AddAttributeError(path.Root("mode"), "Invalid zone mode", "Use primary or secondary.")
	}
}

func (m *zoneModel) refresh(z zone) {
	// Preserve equivalent spelling, including Unicode names and trailing dots.
	if name, err := canonicalZoneName(m.Name.ValueString()); err != nil || name != z.Name {
		m.Name = types.StringValue(z.Name)
	}
	m.ID = types.StringValue(z.ID)
	m.Mode = types.StringValue(z.Mode)
	m.Status = types.StringValue(z.Status)
	m.DNSSEC = types.BoolPointerValue(z.DNSSEC)
	m.AuditEnabled = types.BoolPointerValue(z.AuditEnabled)
	m.Public = types.BoolPointerValue(z.Public)
}

func (r *zoneResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan zoneModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	input := zoneCreate{Name: plan.Name.ValueString(), Mode: plan.Mode.ValueString()}
	if !plan.Primaries.IsNull() {
		resp.Diagnostics.Append(plan.Primaries.ElementsAs(ctx, &input.Primaries, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	z, err := r.client.zoneRequest(ctx, http.MethodPost, "", input)
	if err != nil {
		resp.Diagnostics.AddError("Cannot create YDNS zone", err.Error())
		return
	}
	plan.refresh(z)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *zoneResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m zoneModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	z, err := r.client.zoneRequest(ctx, http.MethodGet, m.ID.ValueString(), nil)
	if err != nil {
		// API v2 returns 403 for both lost access and missing zones.
		resp.Diagnostics.AddError("Cannot read YDNS zone", err.Error())
		return
	}
	if z.Role != "owner" {
		resp.Diagnostics.AddError("Zone ownership required", "Use the ydns_zone data source for delegated zones.")
		return
	}
	if z.Mode == "secondary" && m.Primaries.IsNull() {
		resp.Diagnostics.AddError("Cannot import secondary zone", "API v2 does not return the primary IP addresses required to manage a secondary zone.")
		return
	}
	m.refresh(z)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *zoneResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, current zoneModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &current)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Only equivalent spellings of the same domain can change in place.
	current.Name = plan.Name
	resp.Diagnostics.Append(resp.State.Set(ctx, &current)...)
}

func (r *zoneResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.zoneRequest(ctx, http.MethodDelete, id.ValueString(), nil); err != nil {
		resp.Diagnostics.AddError("Cannot delete YDNS zone", err.Error())
	}
}

func (r *zoneResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := r.client.resolveZoneID(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Cannot import YDNS zone", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
