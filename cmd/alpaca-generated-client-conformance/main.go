// Command alpaca-generated-client-conformance executes loopback-only
// conformance cases against the generated clients under
// internal/generated/trading and internal/generated/marketdata. It does not
// generate conformance tests, is not a user-facing trading CLI, and rejects
// non-loopback endpoints.
package main

import (
	"context"
	"os"

	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/app"
	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/safety"
)

func main() {
	safety.ClearProxyEnvironment()
	os.Exit(app.Run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}
