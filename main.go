// SPDX-License-Identifier: Apache-2.0

// Command terraform-provider-krishiv serves the provider to OpenTofu or Terraform.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/KrishivAI/terraform-provider-krishiv/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
)

var version = "dev"

func main() {
	debug := flag.Bool("debug", false, "run with support for debuggers")
	flag.Parse()
	err := providerserver.Serve(context.Background(), provider.New(version),
		providerserver.ServeOpts{Address: "registry.terraform.io/KrishivAI/krishiv", Debug: *debug})
	if err != nil {
		log.Fatal(err)
	}
}
