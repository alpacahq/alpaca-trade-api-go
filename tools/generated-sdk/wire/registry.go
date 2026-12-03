//nolint:lll // Exact generated type identities are kept on one line for auditability.
package wire

import (
	"reflect"

	marketdata "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	trading "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
)

// modelTypes is the compile-time bridge from generated inventory type identities to the exact
// generated declarations. registryArtifact content-addresses this mapping.
var modelTypes = map[string]reflect.Type{
	"market_data.CaEventCashDividend":                          reflect.TypeOf(marketdata.CaEventCashDividend{}),
	"market_data.CaEventEquityPartialCall":                     reflect.TypeOf(marketdata.CaEventEquityPartialCall{}),
	"market_data.CashDividend":                                 reflect.TypeOf(marketdata.CashDividend{}),
	"market_data.CorporateActionEventCapitalGainsDistribution": reflect.TypeOf(marketdata.CorporateActionEventCapitalGainsDistribution{}),
	"market_data.CorporateActionEventCashDividend":             reflect.TypeOf(marketdata.CorporateActionEventCashDividend{}),
	"market_data.CorporateActionEventCashMerger":               reflect.TypeOf(marketdata.CorporateActionEventCashMerger{}),
	"market_data.CorporateActionEventEquityPartialCall":        reflect.TypeOf(marketdata.CorporateActionEventEquityPartialCall{}),
	"market_data.CorporateActionEventForwardSplit":             reflect.TypeOf(marketdata.CorporateActionEventForwardSplit{}),
	"market_data.CorporateActionEventNameChange":               reflect.TypeOf(marketdata.CorporateActionEventNameChange{}),
	"market_data.CorporateActionEventRedemption":               reflect.TypeOf(marketdata.CorporateActionEventRedemption{}),
	"market_data.CorporateActionEventReorganization":           reflect.TypeOf(marketdata.CorporateActionEventReorganization{}),
	"market_data.CorporateActionEventReverseSplit":             reflect.TypeOf(marketdata.CorporateActionEventReverseSplit{}),
	"market_data.CorporateActionEventRightsDistribution":       reflect.TypeOf(marketdata.CorporateActionEventRightsDistribution{}),
	"market_data.CorporateActionEventSpinOff":                  reflect.TypeOf(marketdata.CorporateActionEventSpinOff{}),
	"market_data.CorporateActionEventStockAndCashMerger":       reflect.TypeOf(marketdata.CorporateActionEventStockAndCashMerger{}),
	"market_data.CorporateActionEventStockDividend":            reflect.TypeOf(marketdata.CorporateActionEventStockDividend{}),
	"market_data.CorporateActionEventStockMerger":              reflect.TypeOf(marketdata.CorporateActionEventStockMerger{}),
	"market_data.CorporateActionEventUnitSplit":                reflect.TypeOf(marketdata.CorporateActionEventUnitSplit{}),
	"market_data.CorporateActionEventWorthlessRemoval":         reflect.TypeOf(marketdata.CorporateActionEventWorthlessRemoval{}),
	"market_data.NewsImage":                                    reflect.TypeOf(marketdata.NewsImage{}),
	"market_data.PartialCall":                                  reflect.TypeOf(marketdata.PartialCall{}),
	"trading.Account":                                          reflect.TypeOf(trading.Account{}),
	"trading.AccountConfigurations":                            reflect.TypeOf(trading.AccountConfigurations{}),
	"trading.ActivityV2DetailTRD":                              reflect.TypeOf(trading.ActivityV2DetailTRD{}),
	"trading.AdvancedInstructions":                             reflect.TypeOf(trading.AdvancedInstructions{}),
	"trading.Assets":                                           reflect.TypeOf(trading.Assets{}),
	"trading.CommonCDIVActivityV2":                             reflect.TypeOf(trading.CommonCDIVActivityV2{}),
	"trading.DIVSPDActivityV2":                                 reflect.TypeOf(trading.DIVSPDActivityV2{}),
	"trading.LocateError":                                      reflect.TypeOf(trading.LocateError{}),
	"trading.LocateQuoteError":                                 reflect.TypeOf(trading.LocateQuoteError{}),
	"trading.NonTradeActivities":                               reflect.TypeOf(trading.NonTradeActivities{}),
	"trading.OptionContract":                                   reflect.TypeOf(trading.OptionContract{}),
	"trading.OptionDeliverable":                                reflect.TypeOf(trading.OptionDeliverable{}),
	"trading.Order":                                            reflect.TypeOf(trading.Order{}),
	"trading.OrderLeg":                                         reflect.TypeOf(trading.OrderLeg{}),
	"trading.Position":                                         reflect.TypeOf(trading.Position{}),
	"trading.TradingActivities":                                reflect.TypeOf(trading.TradingActivities{}),
	"trading.TravelRuleNextAction":                             reflect.TypeOf(trading.TravelRuleNextAction{}),
	"trading.TravelRuleRequiredField":                          reflect.TypeOf(trading.TravelRuleRequiredField{}),
	"trading.WhitelistedAddress":                               reflect.TypeOf(trading.WhitelistedAddress{}),
}
