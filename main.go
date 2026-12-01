package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/brimblehq/terraform-provider-brimble/internal/provider"
)

var version = "dev"

func main() {
	debug := flag.Bool("debug", false, "run the provider with support for debuggers")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/brimblehq/brimble",
		Debug:   *debug,
	})
	if err != nil {
		log.Fatal(err)
	}
}
