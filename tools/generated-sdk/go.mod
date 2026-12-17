module github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk

go 1.26.10

require (
	github.com/alpacahq/alpaca-trade-api-go/v3 v3.0.0-00010101000000-000000000000
	github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling v0.0.0-00010101000000-000000000000
)

replace (
	github.com/alpacahq/alpaca-trade-api-go/v3 => ../..
	github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling => ./tooling
)
