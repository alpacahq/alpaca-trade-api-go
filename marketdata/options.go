package marketdata

import (
	"time"

	"cloud.google.com/go/civil"
)

// GetOptionTradesRequest contains optional parameters for getting option trades.
type GetOptionTradesRequest struct {
	// Start is the inclusive beginning of the interval
	Start time.Time
	// End is the inclusive end of the interval
	End time.Time
	// TotalLimit is the limit of the total number of the returned trades.
	// If missing, all trades between start end end will be returned.
	TotalLimit int
	// PageLimit is the pagination size. If empty, the default page size will be used.
	PageLimit int
	// Sort is the sort direction of the data
	Sort Sort
}

// GetOptionTrades returns the option trades for the given symbol.
func (c *Client) GetOptionTrades(symbol string, req GetOptionTradesRequest) ([]OptionTrade, error) {
	resp, err := c.GetOptionMultiTrades([]string{symbol}, req)
	if err != nil {
		return nil, err
	}
	return resp[symbol], nil
}

// GetOptionMultiTrades returns option trades for the given symbols.
func (c *Client) GetOptionMultiTrades(symbols []string, req GetOptionTradesRequest) (map[string][]OptionTrade, error) {
	return c.getOptionMultiTradesGenerated(symbols, req)
}

// GetOptionBarsRequest contains optional parameters for getting bars
type GetOptionBarsRequest struct {
	// TimeFrame is the aggregation size of the bars
	TimeFrame TimeFrame
	// Start is the inclusive beginning of the interval
	Start time.Time
	// End is the inclusive end of the interval
	End time.Time
	// TotalLimit is the limit of the total number of the returned bars.
	// If missing, all bars between start end end will be returned.
	TotalLimit int
	// PageLimit is the pagination size. If empty, the default page size will be used.
	PageLimit int
	// Sort is the sort direction of the data
	Sort Sort
}

// GetOptionBars returns a slice of bars for the given symbol.
func (c *Client) GetOptionBars(symbol string, req GetOptionBarsRequest) ([]OptionBar, error) {
	resp, err := c.GetMultiOptionBars([]string{symbol}, req)
	if err != nil {
		return nil, err
	}
	return resp[symbol], nil
}

// GetMultiOptionBars returns bars for the given symbols.
func (c *Client) GetMultiOptionBars(symbols []string, req GetOptionBarsRequest) (map[string][]OptionBar, error) {
	return c.getMultiOptionBarsGenerated(symbols, req)
}

type GetLatestOptionTradeRequest struct {
	Feed OptionFeed
}

// GetLatestOptionTrade returns the latest option trade for a given symbol
func (c *Client) GetLatestOptionTrade(symbol string, req GetLatestOptionTradeRequest) (*OptionTrade, error) {
	resp, err := c.GetLatestOptionTrades([]string{symbol}, req)
	if err != nil {
		return nil, err
	}
	trade, ok := resp[symbol]
	if !ok {
		return nil, nil
	}
	return &trade, nil
}

// GetLatestOptionTrades returns the latest option trades for the given symbols
func (c *Client) GetLatestOptionTrades(
	symbols []string, req GetLatestOptionTradeRequest,
) (map[string]OptionTrade, error) {
	return c.getLatestOptionTradesGenerated(symbols, req)
}

type GetLatestOptionQuoteRequest struct {
	Feed OptionFeed
}

// GetLatestOptionQuote returns the latest option quote for a given symbol
func (c *Client) GetLatestOptionQuote(symbol string, req GetLatestOptionQuoteRequest) (*OptionQuote, error) {
	resp, err := c.GetLatestOptionQuotes([]string{symbol}, req)
	if err != nil {
		return nil, err
	}
	quote, ok := resp[symbol]
	if !ok {
		return nil, nil
	}
	return &quote, nil
}

// GetLatestOptionQuotes returns the latest option quotes for the given symbols
func (c *Client) GetLatestOptionQuotes(
	symbols []string, req GetLatestOptionQuoteRequest,
) (map[string]OptionQuote, error) {
	return c.getLatestOptionQuotesGenerated(symbols, req)
}

type GetOptionSnapshotRequest struct {
	// Feed is the source of the data: opra or indicative.
	Feed OptionFeed
	// TotalLimit is the limit of the total number of the returned snapshots.
	// If missing, all snapshots will be returned.
	TotalLimit int
	// PageLimit is the pagination size. If empty, the default page size will be used.
	PageLimit int
}

// GetOptionSnapshot returns the snapshot for a given symbol
func (c *Client) GetOptionSnapshot(symbol string, req GetOptionSnapshotRequest) (*OptionSnapshot, error) {
	resp, err := c.GetOptionSnapshots([]string{symbol}, req)
	if err != nil {
		return nil, err
	}
	snapshot, ok := resp[symbol]
	if !ok {
		return nil, nil
	}
	return &snapshot, nil
}

// GetOptionSnapshots returns the snapshots for multiple symbols
func (c *Client) GetOptionSnapshots(symbols []string, req GetOptionSnapshotRequest) (map[string]OptionSnapshot, error) {
	return c.getOptionSnapshotsGenerated(symbols, req)
}

type GetOptionChainRequest struct {
	// Feed is the source of the data: opra or indicative.
	Feed OptionFeed
	// TotalLimit is the limit of the total number of the returned snapshots.
	// If missing, all snapshots will be returned.
	TotalLimit int
	// PageLimit is the pagination size. If empty, the default page size will be used.
	PageLimit int
	// Type filters contracts by the type (call or put).
	Type OptionType
	// StrikePriceGte filters contracts with strike price greater than or equal to the specified value.
	StrikePriceGte float64
	// StrikePriceLte filters contracts with strike price less than or equal to the specified value.
	StrikePriceLte float64
	// ExpirationDate filters contracts by the exact expiration date
	ExpirationDate civil.Date
	// ExpirationDateGte filters contracts with expiration date greater than or equal to the specified date.
	ExpirationDateGte civil.Date
	// ExpirationDateLte filters contracts with expiration date less than or equal to the specified date.
	ExpirationDateLte civil.Date
	// RootSymbol filters contracts by the root symbol (e.g. AAPL1)
	RootSymbol string
}

// GetOptionChain returns the snapshot chain for an underlying symbol (e.g. AAPL)
func (c *Client) GetOptionChain(underlyingSymbol string, req GetOptionChainRequest) (map[string]OptionSnapshot, error) {
	return c.getOptionChainGenerated(underlyingSymbol, req)
}

// GetOptionTrades returns the option trades for the given symbol.
func GetOptionTrades(symbol string, req GetOptionTradesRequest) ([]OptionTrade, error) {
	return DefaultClient.GetOptionTrades(symbol, req)
}

// GetOptionMultiTrades returns option trades for the given symbols.
func GetOptionMultiTrades(symbols []string, req GetOptionTradesRequest) (map[string][]OptionTrade, error) {
	return DefaultClient.GetOptionMultiTrades(symbols, req)
}

// GetOptionBars returns a slice of bars for the given symbol.
func GetOptionBars(symbol string, req GetOptionBarsRequest) ([]OptionBar, error) {
	return DefaultClient.GetOptionBars(symbol, req)
}

// GetMultiOptionBars returns bars for the given symbols.
func GetMultiOptionBars(symbols []string, req GetOptionBarsRequest) (map[string][]OptionBar, error) {
	return DefaultClient.GetMultiOptionBars(symbols, req)
}

// GetLatestOptionTrade returns the latest option trade for a given symbol
func GetLatestOptionTrade(symbol string, req GetLatestOptionTradeRequest) (*OptionTrade, error) {
	return DefaultClient.GetLatestOptionTrade(symbol, req)
}

// GetLatestOptionTrades returns the latest option trades for the given symbols
func GetLatestOptionTrades(symbols []string, req GetLatestOptionTradeRequest) (map[string]OptionTrade, error) {
	return DefaultClient.GetLatestOptionTrades(symbols, req)
}

// GetLatestOptionQuote returns the latest option quote for a given symbol
func GetLatestOptionQuote(symbol string, req GetLatestOptionQuoteRequest) (*OptionQuote, error) {
	return DefaultClient.GetLatestOptionQuote(symbol, req)
}

// GetLatestOptionQuotes returns the latest option quotes for the given symbols
func GetLatestOptionQuotes(symbols []string, req GetLatestOptionQuoteRequest) (map[string]OptionQuote, error) {
	return DefaultClient.GetLatestOptionQuotes(symbols, req)
}

// GetOptionSnapshot returns the snapshot for a given symbol
func GetOptionSnapshot(symbol string, req GetOptionSnapshotRequest) (*OptionSnapshot, error) {
	return DefaultClient.GetOptionSnapshot(symbol, req)
}

// GetOptionSnapshots returns the snapshots for multiple symbols
func GetOptionSnapshots(symbols []string, req GetOptionSnapshotRequest) (map[string]OptionSnapshot, error) {
	return DefaultClient.GetOptionSnapshots(symbols, req)
}

// GetOptionChain returns the snapshot chain for an underlying symbol (e.g. AAPL)
func GetOptionChain(underlyingSymbol string, req GetOptionChainRequest) (map[string]OptionSnapshot, error) {
	return DefaultClient.GetOptionChain(underlyingSymbol, req)
}
