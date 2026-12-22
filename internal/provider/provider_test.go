// SPDX-License-Identifier: Apache-2.0

package provider_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/KrishivAI/terraform-provider-krishiv/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// fake answers as the API does for the four resources: ids, ETags checked on every
// change, a workspace made by an operation and kept as `deleted`.
type fake struct {
	mu      sync.Mutex
	objects map[string]map[string]any // by item path
	next    int
	patches []map[string]any
	// swapAfterGet names an item that becomes another object after it is next read.
	swapAfterGet string
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	answer := func(status int, body any) {
		w.WriteHeader(status)
		if body != nil {
			_ = json.NewEncoder(w).Encode(body)
		}
	}
	refuse := func(status int, code string) {
		answer(status, map[string]any{"error": map[string]string{"code": code, "message": r.Method + " " + r.URL.Path}})
	}
	if r.Header.Get("Authorization") != "Bearer secret" {
		refuse(401, "unauthenticated")
		return
	}
	var sent map[string]any
	_ = json.NewDecoder(r.Body).Decode(&sent)
	if strings.HasPrefix(r.URL.Path, "/api/v1/org/operations/") {
		answer(200, map[string]any{"id": "op_1", "state": "succeeded"})
		return
	}
	if r.Method == http.MethodPost {
		if r.Header.Get("Idempotency-Key") == "" {
			refuse(400, "no_key")
			return
		}
		f.next++
		id := fmt.Sprintf("id_%d", f.next)
		object := map[string]any{"id": id, "version": 1}
		key := id
		if strings.HasSuffix(r.URL.Path, "/computes") {
			key = sent["name"].(string) // the API looks a compute up by name, not by id
			for k, v := range map[string]any{"kind": "shared", "backend": "docker", "profile": "sql",
				"engine_setting": "stable", "idle_timeout": 600, "trusts_install_root": false} {
				object[k] = v
			}
		}
		for k, v := range sent {
			if k != "url" && k != "flight_sql_url" {
				object[k] = v
			}
		}
		f.objects[r.URL.Path+"/"+key] = object
		if strings.HasSuffix(r.URL.Path, "/workspaces") {
			object["state"] = "active"
			answer(202, map[string]any{"id": "op_1", "state": "running", "target": map[string]string{"id": id}})
			return
		}
		answer(201, object)
		return
	}
	object, ok := f.objects[r.URL.Path]
	if !ok {
		refuse(404, "not_found")
		return
	}
	etag := fmt.Sprintf("%q", fmt.Sprint(object["version"]))
	if r.Method != http.MethodGet && r.Header.Get("If-Match") != etag {
		refuse(412, "version_mismatch")
		return
	}
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("ETag", etag)
		answer(200, object)
		if r.URL.Path == f.swapAfterGet {
			object["id"], f.swapAfterGet = "id_other", ""
		}
	case http.MethodPatch:
		f.patches = append(f.patches, sent)
		for k, v := range sent {
			object[k] = v
		}
		object["version"] = object["version"].(int) + 1
		answer(200, object)
	case http.MethodDelete:
		if _, ws := object["state"]; ws {
			object["state"] = "deleted"
		} else {
			delete(f.objects, r.URL.Path)
		}
		answer(204, nil)
	}
}

func TestResources(t *testing.T) {
	api := &fake{objects: map[string]map[string]any{}}
	server := httptest.NewServer(api)
	defer server.Close()
	config := func(name string, idle int) string {
		return fmt.Sprintf(`
provider "krishiv" {
  endpoint = %q
  token    = "secret"
}
resource "krishiv_workspace" "w" { name = "%[2]s" }
resource "krishiv_team" "t" { name = "%[2]s" }
resource "krishiv_service_principal" "s" { name = "%[2]s" }
resource "krishiv_compute" "c" {
  workspace_id = krishiv_workspace.w.id
  name         = "main"
  size         = "small"
  idle_timeout = %[3]d
}`, server.URL, name, idle)
	}
	steps := []resource.TestStep{
		{Config: config("one", 600), Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttrSet("krishiv_workspace.w", "id"),
			resource.TestCheckResourceAttr("krishiv_compute.c", "kind", "shared"),
		)},
		{Config: config("two", 900), Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("krishiv_team.t", "name", "two"),
			resource.TestCheckResourceAttr("krishiv_compute.c", "idle_timeout", "900"),
		)},
	}
	for _, name := range []string{"krishiv_workspace.w", "krishiv_team.t", "krishiv_service_principal.s"} {
		steps = append(steps, resource.TestStep{ResourceName: name, ImportState: true, ImportStateVerify: true})
	}
	steps = append(steps, resource.TestStep{ResourceName: "krishiv_compute.c", ImportState: true, ImportStateVerify: true,
		ImportStateIdFunc: func(s *terraform.State) (string, error) {
			c := s.RootModule().Resources["krishiv_compute.c"]
			return c.Primary.Attributes["workspace_id"] + "/" + c.Primary.Attributes["name"], nil
		}})
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"krishiv": providerserver.NewProtocol6WithError(provider.New("test")()),
		},
		Steps: steps,
	})
	for path, object := range api.objects {
		if object["state"] != "deleted" {
			t.Errorf("%s is left after destroy", path)
		}
	}
}

// A compute deleted and made again under the same name is not the one in the state.
func TestReplacedCompute(t *testing.T) {
	api := &fake{objects: map[string]map[string]any{}}
	server := httptest.NewServer(api)
	defer server.Close()
	config := fmt.Sprintf(`
provider "krishiv" {
  endpoint = %q
  token    = "secret"
}
resource "krishiv_compute" "c" {
  workspace_id = "ws_1"
  name         = "main"
  size         = "small"
}`, server.URL)
	const item = "/api/v1/w/ws_1/computes/main"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"krishiv": providerserver.NewProtocol6WithError(provider.New("test")()),
		},
		Steps: []resource.TestStep{
			{Config: config},
			{Config: config, PlanOnly: true, ExpectNonEmptyPlan: true, PreConfig: func() {
				api.mu.Lock()
				defer api.mu.Unlock()
				api.objects[item]["id"] = "id_other"
			}},
		},
	})
	if api.objects[item]["id"] != "id_other" {
		t.Errorf("the other compute was touched: %v", api.objects[item])
	}
}

// The refresh of a replaced compute says why it leaves the state. The testing
// library has no check for warnings, so the provider is asked directly.
func TestReplacedComputeWarns(t *testing.T) {
	api := &fake{objects: map[string]map[string]any{"/api/v1/w/ws_1/computes/main": {"id": "id_other", "version": 1}}}
	server := httptest.NewServer(api)
	defer server.Close()
	t.Setenv("KRISHIV_ENDPOINT", server.URL)
	t.Setenv("KRISHIV_TOKEN", "secret")
	ctx := context.Background()
	p, err := providerserver.NewProtocol6WithError(provider.New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := p.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	// An object of the schema's type with the given strings and every other value null.
	value := func(of *tfprotov6.Schema, set map[string]string) *tfprotov6.DynamicValue {
		typ := of.ValueType().(tftypes.Object)
		values := map[string]tftypes.Value{}
		for name, at := range typ.AttributeTypes {
			values[name] = tftypes.NewValue(at, nil)
			if v, ok := set[name]; ok {
				values[name] = tftypes.NewValue(at, v)
			}
		}
		made, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, values))
		if err != nil {
			t.Fatal(err)
		}
		return &made
	}
	configured, err := p.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: value(schemas.Provider, nil)})
	if err != nil || len(configured.Diagnostics) != 0 {
		t.Fatalf("configure: %v %v", err, configured)
	}
	read, err := p.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
		TypeName: "krishiv_compute",
		CurrentState: value(schemas.ResourceSchemas["krishiv_compute"],
			map[string]string{"id": "id_1", "workspace_id": "ws_1", "name": "main"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Diagnostics) != 1 || read.Diagnostics[0].Severity != tfprotov6.DiagnosticSeverityWarning ||
		read.Diagnostics[0].Summary != "The compute was replaced outside Terraform" {
		t.Fatalf("want the one warning, got %v", read.Diagnostics)
	}
}

// The compute is replaced between the refresh and the delete of a destroy.
func TestDestroyLeavesAReplacedCompute(t *testing.T) {
	api := &fake{objects: map[string]map[string]any{}}
	server := httptest.NewServer(api)
	defer server.Close()
	config := fmt.Sprintf(`
provider "krishiv" {
  endpoint = %q
  token    = "secret"
}
resource "krishiv_compute" "c" {
  workspace_id = "ws_1"
  name         = "main"
  size         = "small"
}`, server.URL)
	const item = "/api/v1/w/ws_1/computes/main"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"krishiv": providerserver.NewProtocol6WithError(provider.New("test")()),
		},
		Steps: []resource.TestStep{
			{Config: config},
			{Config: config, Destroy: true, PreConfig: func() {
				api.mu.Lock()
				defer api.mu.Unlock()
				api.swapAfterGet = item
			}},
		},
	})
	if object := api.objects[item]; object == nil || object["id"] != "id_other" {
		t.Errorf("the other compute was touched: %v", object)
	}
}

func TestRemovingAnAddress(t *testing.T) {
	api := &fake{objects: map[string]map[string]any{}}
	server := httptest.NewServer(api)
	defer server.Close()
	config := func(addresses string) string {
		return fmt.Sprintf(`
provider "krishiv" {
  endpoint = %q
  token    = "secret"
}
resource "krishiv_compute" "c" {
  workspace_id = "ws_1"
  name         = "main"
  size         = "small"
  %s
}`, server.URL, addresses)
	}
	url := `url = "sc://one"`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"krishiv": providerserver.NewProtocol6WithError(provider.New("test")()),
		},
		Steps: []resource.TestStep{
			{Config: config(url + "\n  flight_sql_url = \"grpc://two\"")},
			{Config: config(url), Check: func(*terraform.State) error {
				api.mu.Lock()
				defer api.mu.Unlock()
				if len(api.patches) == 0 {
					return fmt.Errorf("no change was sent")
				}
				last := api.patches[len(api.patches)-1]
				if v, sent := last["flight_sql_url"]; !sent || v != nil {
					return fmt.Errorf("want flight_sql_url sent as null, got %v", last)
				}
				return nil
			}},
			{Config: config(""), ExpectError: regexp.MustCompile("url cannot be removed")},
		},
	})
}
