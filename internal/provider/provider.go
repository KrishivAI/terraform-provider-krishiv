// SPDX-License-Identifier: Apache-2.0

// Package provider is the Krishiv provider for OpenTofu and Terraform.
package provider

import (
	"context"
	"os"

	"github.com/KrishivAI/terraform-provider-krishiv/internal/api"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type krishiv struct{ version string }

// New returns the provider.
func New(version string) func() provider.Provider {
	return func() provider.Provider { return &krishiv{version} }
}

func (p *krishiv) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName, resp.Version = "krishiv", p.version
}

func (p *krishiv) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{Attributes: map[string]schema.Attribute{
		"endpoint": schema.StringAttribute{Optional: true, Description: "URL of the installation. Default: KRISHIV_ENDPOINT."},
		"token":    schema.StringAttribute{Optional: true, Sensitive: true, Description: "API token. Default: KRISHIV_TOKEN."},
	}}
}

func (p *krishiv) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config struct {
		Endpoint types.String `tfsdk:"endpoint"`
		Token    types.String `tfsdk:"token"`
	}
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.Endpoint.IsUnknown() || config.Token.IsUnknown() {
		resp.Diagnostics.AddError("Krishiv provider", "endpoint and token must be known before resources can be planned")
		return
	}
	endpoint, token := config.Endpoint.ValueString(), config.Token.ValueString()
	if endpoint == "" {
		endpoint = os.Getenv("KRISHIV_ENDPOINT")
	}
	if token == "" {
		token = os.Getenv("KRISHIV_TOKEN")
	}
	if token == "" {
		resp.Diagnostics.AddError("Krishiv provider", "set token or KRISHIV_TOKEN")
		return
	}
	client, err := api.New(endpoint, token)
	if err != nil {
		resp.Diagnostics.AddError("Krishiv provider", err.Error())
		return
	}
	resp.ResourceData = client
}

func (p *krishiv) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{newWorkspace, newTeam, newServicePrincipal, newCompute}
}

func (p *krishiv) DataSources(context.Context) []func() datasource.DataSource { return nil }
