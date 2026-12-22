// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/KrishivAI/terraform-provider-krishiv/internal/api"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type compute struct{ client *api.Client }

type computeModel struct {
	ID                types.String `tfsdk:"id"`
	WorkspaceID       types.String `tfsdk:"workspace_id"`
	Name              types.String `tfsdk:"name"`
	Size              types.String `tfsdk:"size"`
	Kind              types.String `tfsdk:"kind"`
	Backend           types.String `tfsdk:"backend"`
	Profile           types.String `tfsdk:"profile"`
	EngineSetting     types.String `tfsdk:"engine_setting"`
	IdleTimeout       types.Int64  `tfsdk:"idle_timeout"`
	URL               types.String `tfsdk:"url"`
	FlightSQLURL      types.String `tfsdk:"flight_sql_url"`
	TrustsInstallRoot types.Bool   `tfsdk:"trusts_install_root"`
}

func newCompute() resource.Resource { return &compute{} }

func (r *compute) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_compute"
}

func (r *compute) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	fixed := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	chosen := []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplaceIfConfigured()}
	kept := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{Description: "A compute of a workspace.", Attributes: map[string]schema.Attribute{
		"id":             idAttribute(),
		"workspace_id":   schema.StringAttribute{Required: true, PlanModifiers: fixed},
		"name":           schema.StringAttribute{Required: true, PlanModifiers: fixed},
		"size":           schema.StringAttribute{Required: true, PlanModifiers: fixed},
		"kind":           schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: chosen},
		"backend":        schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: chosen},
		"profile":        schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: kept},
		"engine_setting": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: kept},
		"idle_timeout": schema.Int64Attribute{Optional: true, Computed: true,
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}},
		// The API does not give these two back, so the configuration is what is kept.
		"url":            schema.StringAttribute{Optional: true},
		"flight_sql_url": schema.StringAttribute{Optional: true},
		"trusts_install_root": schema.BoolAttribute{Optional: true, Computed: true,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}},
	}}
}

// ModifyPlan refuses to take `url` away from a compute that stays: the API cannot
// clear it, and leaving it out of a change would keep it on the server unseen.
func (r *compute) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state computeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	replaced := !plan.WorkspaceID.Equal(state.WorkspaceID) || !plan.Name.Equal(state.Name) ||
		!plan.Size.Equal(state.Size) || !plan.Kind.Equal(state.Kind) || !plan.Backend.Equal(state.Backend)
	if !replaced && !state.URL.IsNull() && plan.URL.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "url cannot be removed",
			"The API cannot clear a compute's url. Keep it or change it. To drop it, remove the resource from the "+
				"configuration, apply, and add it back without url; -replace does not get past this error.")
	}
}

func (r *compute) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = client(req.ProviderData, &resp.Diagnostics)
}

// known gives the value to send: nothing for one that is null or not known yet.
func known(v types.String) *string {
	if v.IsUnknown() {
		return nil
	}
	return v.ValueStringPointer()
}

func (m *computeModel) read(c api.Compute) {
	m.ID = types.StringValue(c.ID)
	m.Name = types.StringValue(c.Name)
	m.Size = types.StringValue(c.Size)
	m.Kind = types.StringValue(c.Kind)
	m.Backend = types.StringValue(c.Backend)
	m.Profile = types.StringValue(c.Profile)
	m.EngineSetting = types.StringValue(c.EngineSetting)
	m.IdleTimeout = types.Int64PointerValue(c.IdleTimeout)
	m.TrustsInstallRoot = types.BoolPointerValue(c.TrustsInstallRoot)
}

func (r *compute) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan computeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := api.ComputeCreate{
		Name: plan.Name.ValueString(), Size: plan.Size.ValueString(),
		Kind: known(plan.Kind), Backend: known(plan.Backend), Profile: known(plan.Profile),
		EngineSetting: known(plan.EngineSetting), URL: known(plan.URL), FlightSQLURL: known(plan.FlightSQLURL),
	}
	if !plan.IdleTimeout.IsUnknown() {
		body.IdleTimeout = plan.IdleTimeout.ValueInt64Pointer()
	}
	if !plan.TrustsInstallRoot.IsUnknown() {
		body.TrustsInstallRoot = plan.TrustsInstallRoot.ValueBoolPointer()
	}
	list, err := api.Fill(api.PathComputes, plan.WorkspaceID.ValueString())
	var made api.Compute
	if err == nil {
		_, err = r.client.Do(ctx, http.MethodPost, list, "", body, &made)
	}
	if err != nil {
		resp.Diagnostics.AddError("Creating the compute", err.Error())
		return
	}
	plan.read(made)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// item is the compute's path. The API looks a compute up by its name.
func (r *compute) item(m computeModel) (string, error) {
	return api.Fill(api.PathComputesItem, m.WorkspaceID.ValueString(), m.Name.ValueString())
}

var errAnother = errors.New("another compute now has this name; the one in the state was deleted")

// changeSame changes or deletes the compute of the path only while it still has the
// id: a compute deleted and made again under the same name is a different object.
func (r *compute) changeSame(ctx context.Context, method, item string, id types.String, in, out any) error {
	var got api.Compute
	etag, err := r.client.Do(ctx, http.MethodGet, item, "", nil, &got)
	if err != nil {
		return err
	}
	if got.ID != id.ValueString() {
		return errAnother
	}
	_, err = r.client.Do(ctx, method, item, etag, in, out)
	return err
}

func (r *compute) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state computeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	item, err := r.item(state)
	var got api.Compute
	if err == nil {
		_, err = r.client.Do(ctx, http.MethodGet, item, "", nil, &got)
	}
	switch {
	// An imported compute has no id in the state yet.
	case api.NotFound(err):
		resp.State.RemoveResource(ctx)
	case err == nil && !state.ID.IsNull() && got.ID != state.ID.ValueString():
		resp.Diagnostics.AddWarning("The compute was replaced outside Terraform", errAnother.Error()+
			". Creating it again fails while the name is taken: import the other compute or rename this one.")
		resp.State.RemoveResource(ctx)
	case err != nil:
		resp.Diagnostics.AddError("Reading the compute", err.Error())
	default:
		state.read(got)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
}

func (r *compute) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state computeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Only what differs is sent: the API refuses a field that the compute's kind cannot have.
	var body api.ComputePatch
	if !plan.Profile.Equal(state.Profile) {
		body.Profile = known(plan.Profile)
	}
	if !plan.EngineSetting.Equal(state.EngineSetting) {
		body.EngineSetting = known(plan.EngineSetting)
	}
	if !plan.URL.Equal(state.URL) {
		body.URL = known(plan.URL)
	}
	if !plan.FlightSQLURL.Equal(state.FlightSQLURL) {
		body.FlightSQLURL = known(plan.FlightSQLURL)
	}
	if !plan.IdleTimeout.Equal(state.IdleTimeout) && !plan.IdleTimeout.IsUnknown() {
		body.IdleTimeout = plan.IdleTimeout.ValueInt64Pointer()
	}
	if !plan.TrustsInstallRoot.Equal(state.TrustsInstallRoot) && !plan.TrustsInstallRoot.IsUnknown() {
		body.TrustsInstallRoot = plan.TrustsInstallRoot.ValueBoolPointer()
	}
	item, err := r.item(plan)
	var got api.Compute
	if err == nil {
		var sent any = body
		if plan.FlightSQLURL.IsNull() && !state.FlightSQLURL.IsNull() {
			// Only an explicit null clears it, and the outer field wins over the omitted one.
			sent = struct {
				api.ComputePatch
				FlightSQLURL *string `json:"flight_sql_url"`
			}{ComputePatch: body}
		}
		err = r.changeSame(ctx, http.MethodPatch, item, state.ID, sent, &got)
	}
	if err != nil {
		resp.Diagnostics.AddError("Changing the compute", err.Error())
		return
	}
	plan.read(got)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *compute) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state computeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	item, err := r.item(state)
	if err == nil {
		err = r.changeSame(ctx, http.MethodDelete, item, state.ID, nil, nil)
	}
	if err != nil && !api.NotFound(err) && !errors.Is(err, errAnother) {
		resp.Diagnostics.AddError("Deleting the compute", err.Error())
	}
}

func (r *compute) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	workspace, name, ok := strings.Cut(req.ID, "/")
	if !ok || workspace == "" || name == "" {
		resp.Diagnostics.AddError("Importing a compute", "the id is <workspace id>/<compute name>")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace_id"), workspace)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
}
