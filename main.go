package main

import (
	"flag"
	"log"

	"github.com/Scholdan/terraform-provider-logicmonitor/internal/provider"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6/tf6server"
)

var version = "dev" // set by goreleaser

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run the provider with support for debuggers like delve")
	flag.Parse()

	var opts []tf6server.ServeOpt
	if debug {
		opts = append(opts, tf6server.WithManagedDebug())
	}
	if err := tf6server.Serve("registry.terraform.io/scholdan/logicmonitor", provider.Server(version), opts...); err != nil {
		log.Fatal(err)
	}
}
