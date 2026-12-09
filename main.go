package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/Bastion-Technologies/terraform-provider-bastion/internal/provider"
)

//go:generate go tool tfplugindocs generate --provider-name bastion

// Set by GoReleaser.
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run the provider with support for debuggers like delve")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/bastion-technologies/bastion",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err)
	}
}
