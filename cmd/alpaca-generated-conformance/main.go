// Command alpaca-generated-conformance is an internal loopback-only conformance
// runner over internal/generated/trading and internal/generated/marketdata. It
// is not a user-facing trading CLI and rejects non-loopback endpoints.
package main

import (
	"context"
	"os"

	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-conformance/internal/app"
	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-conformance/internal/safety"
)

func main() {
	safety.ClearProxyEnvironment()
	os.Exit(app.Run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}
