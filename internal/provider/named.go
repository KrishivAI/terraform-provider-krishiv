// SPDX-License-Identifier: Apache-2.0

package provider

import (
	"context"
	"net/http"

	"github.com/KrishivAI/terraform-provider-krishiv/internal/api"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// named is a resource of the organization whose only argument is its name.
type named struct {
	client               *api.Client
	kind, list, item     string
	description          string
	createsByAnOperation bool
}

type namedModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

// namedObject is what a workspace, a team and a service principal share.
type namedObject struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
}

func newWorkspace() resource.Resource {
	return &named{kind: "workspace", list: api.PathWorkspaces, item: api.PathWorkspacesItem,
		description: "A workspace. Destroying it deletes the workspace; it can be restored until it is purged.", createsByAnOperation: true}
}

func newTeam() resource.Resource {
	return &named{kind: "team", list: api.PathTeams, item: api.PathTeamsItem, description: "A team of the organization."}
}

func newServicePrincipal() resource.Resource {
	return &named{kind: "service_principal", list: api.PathServicePrincipals, item: api.PathServicePrincipalsItem,
		description: "A service principal of the organization."}
}

func (r *named) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind
}

func (r *named) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: r.description, Attributes: map[string]schema.Attribute{
		"id":   idAttribute(),
		"name": schema.StringAttribute{Required: true},
	}}
}

func idAttribute() schema.StringAttribute {
	return schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
}

func client(data any, diags *diag.Diagnostics) *api.Client {
	if data == nil { // the provider is not configured yet
		return nil
	}
	c, ok := data.(*api.Client)
	if !ok {
		diags.AddError("Krishiv provider", "the provider gave no API client")
	}
	return c
}

func (r *named) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = client(req.ProviderData, &resp.Diagnostics)
}

// change calls an item's operation with the ETag the object has now.
func change(ctx context.Context, c *api.Client, method, item string, in, out any) error {
	etag, err := c.Do(ctx, http.MethodGet, item, "", nil, nil)
	if err != nil {
		return err
	}
	_, err = c.Do(ctx, method, item, etag, in, out)
	return err
}

func (r *named) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan namedModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := api.Named{Name: plan.Name.ValueString()}
	var err error
	if r.createsByAnOperation {
		var op api.Operation
		if _, err = r.client.Do(ctx, http.MethodPost, r.list, "", body, &op); err == nil {
			// The id is kept before the wait, so a failed creation is still tracked.
			plan.ID = types.StringValue(op.Target.ID)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			err = r.client.Wait(ctx, op)
		}
	} else {
		var made namedObject
		if _, err = r.client.Do(ctx, http.MethodPost, r.list, "", body, &made); err == nil {
			plan.ID = types.StringValue(made.ID)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Creating the "+r.kind, err.Error())
	}
}

func (r *named) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state namedModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	item, err := api.Fill(r.item, state.ID.ValueString())
	var got namedObject
	if err == nil {
		_, err = r.client.Do(ctx, http.MethodGet, item, "", nil, &got)
	}
	switch {
	case api.NotFound(err) || err == nil && got.State == "deleted":
		resp.State.RemoveResource(ctx)
	case err != nil:
		resp.Diagnostics.AddError("Reading the "+r.kind, err.Error())
	default:
		state.Name = types.StringValue(got.Name)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
}

func (r *named) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan namedModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	item, err := api.Fill(r.item, plan.ID.ValueString())
	if err == nil {
		err = change(ctx, r.client, http.MethodPatch, item, api.Named{Name: plan.Name.ValueString()}, nil)
	}
	if err != nil {
		resp.Diagnostics.AddError("Changing the "+r.kind, err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *named) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state namedModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	item, err := api.Fill(r.item, state.ID.ValueString())
	if err == nil {
		err = change(ctx, r.client, http.MethodDelete, item, nil, nil)
	}
	if err != nil && !api.NotFound(err) {
		resp.Diagnostics.AddError("Deleting the "+r.kind, err.Error())
	}
}

func (r *named) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
