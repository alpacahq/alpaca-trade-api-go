package alpaca

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/civil"
	"github.com/mailru/easyjson"
	"github.com/shopspring/decimal"

	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/httptransport"
)

// ClientOpts contains options for the alpaca client
type ClientOpts struct {
	APIKey       string
	APISecret    string
	BrokerKey    string
	BrokerSecret string
	OAuth        string
	// BaseURL is the base URL of the Alpaca Trading API. Configure the final
	// HTTPS endpoint directly because cross-origin redirects (including HTTP to
	// HTTPS or host changes) strip SDK credentials.
	BaseURL    string
	RetryLimit int
	RetryDelay time.Duration
	// HTTPClient to be used for each HTTP request. Its configuration is
	// shallow-cloned by NewClient to enforce credential-safe redirects.
	// Configure its fields before calling NewClient; later field assignments
	// on the original client are not observed.
	HTTPClient *http.Client
}

// Client is the alpaca trading client
type Client struct {
	opts       ClientOpts
	httpClient *http.Client

	do func(c *Client, req *http.Request) (*http.Response, error)
}

// NewClient creates a new Alpaca trading client using the given opts.
func NewClient(opts ClientOpts) *Client {
	if opts.APIKey == "" {
		opts.APIKey = os.Getenv("APCA_API_KEY_ID")
	}
	if opts.APISecret == "" {
		opts.APISecret = os.Getenv("APCA_API_SECRET_KEY")
	}
	if opts.OAuth == "" {
		opts.OAuth = os.Getenv("APCA_API_OAUTH")
	}
	if opts.BaseURL == "" {
		if s := os.Getenv("APCA_API_BASE_URL"); s != "" {
			opts.BaseURL = s
		} else {
			opts.BaseURL = "https://api.alpaca.markets"
		}
	}
	if opts.RetryLimit == 0 {
		opts.RetryLimit = 3
	}
	if opts.RetryDelay == 0 {
		opts.RetryDelay = time.Second
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: 10 * time.Second,
		}
	}
	httpClient = httptransport.CloneWithSafeRedirects(httpClient)
	return &Client{
		opts:       opts,
		httpClient: httpClient,

		do: defaultDo,
	}
}

// DefaultClient uses options from environment variables, or the defaults.
var DefaultClient = NewClient(ClientOpts{})

const (
	apiVersion = "v2"
)

func defaultDo(c *Client, req *http.Request) (*http.Response, error) {
	req.Header.Set("User-Agent", Version())

	switch {
	case c.opts.OAuth != "":
		req.Header.Set("Authorization", "Bearer "+c.opts.OAuth)
	case c.opts.BrokerKey != "":
		req.SetBasicAuth(c.opts.BrokerKey, c.opts.BrokerSecret)
	default:
		req.Header.Set("APCA-API-KEY-ID", c.opts.APIKey)
		req.Header.Set("APCA-API-SECRET-KEY", c.opts.APISecret)
	}

	var resp *http.Response
	var err error
RetryLoop:
	for i := 0; ; i++ {
		resp, err = c.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusTooManyRequests {
			break
		}
		if i >= c.opts.RetryLimit {
			break
		}
		switch req.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		default:
			break RetryLoop
		}
		closeResp(resp)
		time.Sleep(c.opts.RetryDelay)
	}

	if err = httptransport.NormalizeResponseEncoding(resp); err != nil {
		if resp.StatusCode >= http.StatusMultipleChoices {
			defer resp.Body.Close()
			return nil, APIErrorFromResponse(resp)
		}
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, err
	}
	if err = verify(resp); err != nil {
		return nil, err
	}

	return resp, nil
}

// GetAccount returns the user's account information.
func (c *Client) GetAccount() (*Account, error) {
	return c.getAccountGenerated()
}

// GetAccountConfigurations returns the current account configurations
func (c *Client) GetAccountConfigurations() (*AccountConfigurations, error) {
	return c.getAccountConfigurationsGenerated()
}

type UpdateAccountConfigurationsRequest struct {
	DtbpCheck         string `json:"dtbp_check"`
	TradeConfirmEmail string `json:"trade_confirm_email"`
	SuspendTrade      bool   `json:"suspend_trade"`
	NoShorting        bool   `json:"no_shorting"`
	FractionalTrading bool   `json:"fractional_trading"`
}

// UpdateAccountConfigurations updates the account configs.
func (c *Client) UpdateAccountConfigurations(req UpdateAccountConfigurationsRequest) (*AccountConfigurations, error) {
	u, err := url.Parse(fmt.Sprintf("%s/%s/account/configurations", c.opts.BaseURL, apiVersion))
	if err != nil {
		return nil, err
	}

	resp, err := c.patch(u, req)
	if err != nil {
		return nil, err
	}
	defer closeResp(resp)

	var configs AccountConfigurations
	if err = unmarshal(resp, &configs); err != nil {
		return nil, err
	}
	return &configs, nil
}

type GetAccountActivitiesRequest struct {
	ActivityTypes []string  `json:"activity_types"`
	Date          time.Time `json:"date"`
	Until         time.Time `json:"until"`
	After         time.Time `json:"after"`
	Direction     string    `json:"direction"`
	PageSize      int       `json:"page_size"`
	PageToken     string    `json:"page_token"`
	Category      string    `json:"category"`
}

// GetAccountActivities returns the account activities.
func (c *Client) GetAccountActivities(req GetAccountActivitiesRequest) ([]AccountActivity, error) {
	return c.getAccountActivitiesGenerated(req)
}

type GetPortfolioHistoryRequest struct {
	Period        string
	TimeFrame     TimeFrame
	DateEnd       time.Time
	ExtendedHours bool
}

// GetPortfolioHistory returns the portfolio history.
func (c *Client) GetPortfolioHistory(req GetPortfolioHistoryRequest) (*PortfolioHistory, error) {
	return c.getPortfolioHistoryGenerated(req)
}

// GetPositions returns the account's open positions.
func (c *Client) GetPositions() ([]Position, error) {
	return c.getPositionsGenerated()
}

// GetPosition returns the account's position for the provided symbol.
func (c *Client) GetPosition(symbol string) (*Position, error) {
	return c.getPositionGenerated(symbol)
}

type CloseAllPositionsRequest struct {
	CancelOrders bool
}

// CloseAllPositions liquidates all open positions at market price.
// It returns the list of orders that were created to close the positions.
// If errors occur while closing some of the positions, the errors will also be returned (possibly among orders)
func (c *Client) CloseAllPositions(req CloseAllPositionsRequest) ([]Order, error) {
	u, err := url.Parse(fmt.Sprintf("%s/%s/positions", c.opts.BaseURL, apiVersion))
	if err != nil {
		return nil, err
	}

	q := u.Query()
	q.Set("cancel_orders", strconv.FormatBool(req.CancelOrders))
	u.RawQuery = q.Encode()

	resp, err := c.delete(u)
	if err != nil {
		return nil, err
	}
	defer closeResp(resp)

	var closeAllPositions closeAllPositionsSlice
	if err = unmarshal(resp, &closeAllPositions); err != nil {
		return nil, err
	}

	var (
		orders = make([]Order, 0, len(closeAllPositions))
		errs   = make([]error, 0, len(closeAllPositions))
	)
	for _, capr := range closeAllPositions {
		if capr.Status == http.StatusOK {
			var order Order
			if err := easyjson.Unmarshal(capr.Body, &order); err != nil {
				return nil, err
			}
			orders = append(orders, order)
			continue
		}
		var apiErr APIError
		if err := easyjson.Unmarshal(capr.Body, &apiErr); err != nil {
			return nil, err
		}
		apiErr.StatusCode = capr.Status
		apiErr.RequestID = resp.Header.Get("X-Request-ID")
		errs = append(errs, &apiErr)
	}

	return orders, errors.Join(errs...)
}

type ClosePositionRequest struct {
	// Qty is the number of shares to liquidate. Can accept up to 9 decimal points.
	// Cannot work with percentage.
	Qty decimal.Decimal
	// Percentage of position to liquidate. Must be between 0 and 100.
	// Would only sell fractional if position is originally fractional.
	// Can accept up to 9 decimal points. Cannot work with qty.
	Percentage decimal.Decimal
}

// ClosePosition liquidates the position for the given symbol at market price.
func (c *Client) ClosePosition(symbol string, req ClosePositionRequest) (*Order, error) {
	u, err := url.Parse(fmt.Sprintf("%s/%s/positions/%s", c.opts.BaseURL, apiVersion, symbol))
	if err != nil {
		return nil, err
	}

	q := u.Query()
	if !req.Qty.IsZero() {
		q.Set("qty", req.Qty.String())
	}
	if !req.Percentage.IsZero() {
		q.Set("percentage", req.Percentage.String())
	}
	u.RawQuery = q.Encode()

	resp, err := c.delete(u)
	if err != nil {
		return nil, err
	}
	defer closeResp(resp)

	var order Order
	if err = unmarshal(resp, &order); err != nil {
		return nil, err
	}
	return &order, nil
}

// GetClock returns the current market clock.
func (c *Client) GetClock() (*Clock, error) {
	return c.getClockGenerated()
}

type GetCalendarRequest struct {
	Start time.Time
	End   time.Time
}

// GetCalendar returns the market calendar.
func (c *Client) GetCalendar(req GetCalendarRequest) ([]CalendarDay, error) {
	return c.getCalendarGenerated(req)
}

type GetOrdersRequest struct {
	// Status to be queried. Possible values: open, closed, all. Defaults to open.
	Status    string    `json:"status"`
	Limit     int       `json:"limit"`
	After     time.Time `json:"after"`
	Until     time.Time `json:"until"`
	Direction string    `json:"direction"`
	Nested    bool      `json:"nested"`
	Side      string    `json:"side"`
	Symbols   []string  `json:"symbols"`
}

// GetOrders returns the list of orders for an account.
func (c *Client) GetOrders(req GetOrdersRequest) ([]Order, error) {
	return c.getOrdersGenerated(req)
}

type Leg struct {
	Side           Side            `json:"side"`
	PositionIntent PositionIntent  `json:"position_intent"`
	Symbol         string          `json:"symbol"`
	RatioQty       decimal.Decimal `json:"ratio_qty"`
}

type PlaceOrderRequest struct {
	Symbol         string           `json:"symbol"`
	Qty            *decimal.Decimal `json:"qty"`
	Notional       *decimal.Decimal `json:"notional"`
	Side           Side             `json:"side"`
	Type           OrderType        `json:"type"`
	TimeInForce    TimeInForce      `json:"time_in_force"`
	LimitPrice     *decimal.Decimal `json:"limit_price"`
	ExtendedHours  bool             `json:"extended_hours"`
	StopPrice      *decimal.Decimal `json:"stop_price"`
	ClientOrderID  string           `json:"client_order_id"`
	OrderClass     OrderClass       `json:"order_class"`
	TakeProfit     *TakeProfit      `json:"take_profit"`
	StopLoss       *StopLoss        `json:"stop_loss"`
	TrailPrice     *decimal.Decimal `json:"trail_price"`
	TrailPercent   *decimal.Decimal `json:"trail_percent"`
	PositionIntent PositionIntent   `json:"position_intent,omitempty"`
	Legs           []Leg            `json:"legs"` // mleg order legs
}

type TakeProfit struct {
	LimitPrice *decimal.Decimal `json:"limit_price"`
}

type StopLoss struct {
	LimitPrice *decimal.Decimal `json:"limit_price"`
	StopPrice  *decimal.Decimal `json:"stop_price"`
}

// PlaceOrder submits an order request to buy or sell an asset.
func (c *Client) PlaceOrder(req PlaceOrderRequest) (*Order, error) {
	u, err := url.Parse(fmt.Sprintf("%s/%s/orders", c.opts.BaseURL, apiVersion))
	if err != nil {
		return nil, err
	}

	resp, err := c.post(u, req)
	if err != nil {
		return nil, err
	}
	defer closeResp(resp)

	var order Order
	if err = unmarshal(resp, &order); err != nil {
		return nil, err
	}
	return &order, nil
}

// GetOrder submits a request to get an order by the order ID.
func (c *Client) GetOrder(orderID string) (*Order, error) {
	return c.getOrderGenerated(orderID)
}

// GetOrderByClientOrderID submits a request to get an order by the client order ID.
func (c *Client) GetOrderByClientOrderID(clientOrderID string) (*Order, error) {
	return c.getOrderByClientIDGenerated(clientOrderID)
}

type ReplaceOrderRequest struct {
	Qty           *decimal.Decimal `json:"qty"`
	LimitPrice    *decimal.Decimal `json:"limit_price"`
	StopPrice     *decimal.Decimal `json:"stop_price"`
	Trail         *decimal.Decimal `json:"trail"`
	TimeInForce   TimeInForce      `json:"time_in_force"`
	ClientOrderID string           `json:"client_order_id"`
}

// ReplaceOrder submits a request to replace an order by id
func (c *Client) ReplaceOrder(orderID string, req ReplaceOrderRequest) (*Order, error) {
	u, err := url.Parse(fmt.Sprintf("%s/%s/orders/%s", c.opts.BaseURL, apiVersion, orderID))
	if err != nil {
		return nil, err
	}

	resp, err := c.patch(u, req)
	if err != nil {
		return nil, err
	}
	defer closeResp(resp)

	var order Order
	if err = unmarshal(resp, &order); err != nil {
		return nil, err
	}
	return &order, nil
}

// CancelOrder submits a request to cancel an open order.
func (c *Client) CancelOrder(orderID string) error {
	u, err := url.Parse(fmt.Sprintf("%s/%s/orders/%s", c.opts.BaseURL, apiVersion, orderID))
	if err != nil {
		return err
	}

	resp, err := c.delete(u)
	if err != nil {
		return err
	}

	if err = verify(resp); err != nil {
		return err
	}
	closeResp(resp)
	return nil
}

// CancelAllOrders submits a request to cancel all orders.
func (c *Client) CancelAllOrders() error {
	u, err := url.Parse(fmt.Sprintf("%s/%s/orders", c.opts.BaseURL, apiVersion))
	if err != nil {
		return err
	}

	resp, err := c.delete(u)
	if err != nil {
		return err
	}
	if err = verify(resp); err != nil {
		return err
	}
	closeResp(resp)
	return nil
}

type GetAssetsRequest struct {
	Status     string
	AssetClass string
	Exchange   string
}

// GetAssets returns the list of assets.
func (c *Client) GetAssets(req GetAssetsRequest) ([]Asset, error) {
	return c.getAssetsGenerated(req)
}

// GetAsset returns an asset for the given symbol.
func (c *Client) GetAsset(symbol string) (*Asset, error) {
	return c.getAssetGenerated(symbol)
}

const (
	optionContractsRequestsMaxLimit = 10000
)

func setQueryLimit(q url.Values, totalLimit, pageLimit, received, maxLimit int) {
	limit := 0 // use server side default if unset
	if pageLimit != 0 {
		limit = pageLimit
	}
	if totalLimit != 0 {
		remaining := totalLimit - received
		if remaining <= 0 { // this should never happen
			return
		}
		if (limit == 0 || limit > remaining) && remaining <= maxLimit {
			limit = remaining
		}
	}

	if limit != 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
}

type GetOptionContractsRequest struct {
	UnderlyingSymbols     string
	ShowDeliverable       bool
	Status                OptionStatus
	ExpirationDate        civil.Date
	ExpirationDateGTE     civil.Date
	ExpirationDateLTE     civil.Date
	RootSymbol            string
	Type                  OptionType
	Style                 OptionStyle
	StrikePriceGTE        decimal.Decimal
	StrikePriceLTE        decimal.Decimal
	PennyProgramIndicator bool
	PageLimit             int
	TotalLimit            int
}

// GetOptionContracts returns the list of Option Contracts.
func (c *Client) GetOptionContracts(req GetOptionContractsRequest) ([]OptionContract, error) {
	u, err := url.Parse(fmt.Sprintf("%s/%s/options/contracts", c.opts.BaseURL, apiVersion))
	if err != nil {
		return nil, err
	}

	q := u.Query()

	if req.UnderlyingSymbols != "" {
		q.Set("underlying_symbols", req.UnderlyingSymbols)
	}

	q.Set("show_deliverables", strconv.FormatBool(req.ShowDeliverable))

	if req.Status != "" {
		q.Set("status", string(req.Status))
	}

	if !req.ExpirationDate.IsZero() {
		q.Set("expiration_date", req.ExpirationDate.String())
	}

	if !req.ExpirationDateGTE.IsZero() {
		q.Set("expiration_date_gte", req.ExpirationDateGTE.String())
	}

	if !req.ExpirationDateLTE.IsZero() {
		q.Set("expiration_date_lte", req.ExpirationDateLTE.String())
	}

	if req.RootSymbol != "" {
		q.Set("root_symbol", req.RootSymbol)
	}

	if req.Type != "" {
		q.Set("type", string(req.Type))
	}

	if req.Style != "" {
		q.Set("style", string(req.Style))
	}

	if !req.StrikePriceLTE.IsZero() {
		q.Set("strike_price_lte", req.StrikePriceLTE.String())
	}

	if !req.StrikePriceGTE.IsZero() {
		q.Set("strike_price_gte", req.StrikePriceGTE.String())
	}

	if req.PennyProgramIndicator {
		q.Set("ppind", "true")
	}

	optionContracts := make([]OptionContract, 0)
	for req.TotalLimit == 0 || len(optionContracts) < req.TotalLimit {
		setQueryLimit(q,
			req.TotalLimit,
			req.PageLimit,
			len(optionContracts),
			optionContractsRequestsMaxLimit)

		u.RawQuery = q.Encode()

		resp, err := c.get(u)
		if err != nil {
			return nil, err
		}

		var response optionContractsResponse
		decodeErr := unmarshal(resp, &response)
		closeResp(resp)
		if decodeErr != nil {
			err = decodeErr
			return nil, err
		}

		optionContracts = append(optionContracts, response.OptionContracts...)

		if response.NextPageToken == nil {
			break
		}

		q.Set("page_token", *response.NextPageToken)
	}

	return optionContracts, nil
}

// GetOptionContract returns an option contract by symbol or contract ID.
func (c *Client) GetOptionContract(symbolOrID string) (*OptionContract, error) {
	return c.getOptionContractGenerated(symbolOrID)
}

type GetAnnouncementsRequest struct {
	CATypes  []string  `json:"ca_types"`
	Since    time.Time `json:"since"`
	Until    time.Time `json:"until"`
	Symbol   string    `json:"symbol"`
	Cusip    string    `json:"cusip"`
	DateType DateType  `json:"date_type"`
}

func (c *Client) GetAnnouncements(req GetAnnouncementsRequest) ([]Announcement, error) {
	return c.getAnnouncementsGenerated(req)
}

func (c *Client) GetAnnouncement(announcementID string) (*Announcement, error) {
	return c.getAnnouncementGenerated(announcementID)
}

// GetAccount returns the user's account information.
func (c *Client) GetWatchlists() ([]Watchlist, error) {
	return c.getWatchlistsGenerated()
}

func (c *Client) CreateWatchlist(req CreateWatchlistRequest) (*Watchlist, error) {
	u, err := url.Parse(fmt.Sprintf("%s/%s/watchlists", c.opts.BaseURL, apiVersion))
	if err != nil {
		return nil, err
	}

	resp, err := c.post(u, req)
	if err != nil {
		return nil, err
	}
	defer closeResp(resp)

	watchlist := &Watchlist{}
	if err = unmarshal(resp, watchlist); err != nil {
		return nil, err
	}
	return watchlist, nil
}

func (c *Client) GetWatchlist(watchlistID string) (*Watchlist, error) {
	return c.getWatchlistGenerated(watchlistID)
}

func (c *Client) UpdateWatchlist(watchlistID string, req UpdateWatchlistRequest) (*Watchlist, error) {
	u, err := url.Parse(fmt.Sprintf("%s/%s/watchlists/%s", c.opts.BaseURL, apiVersion, watchlistID))
	if err != nil {
		return nil, err
	}

	resp, err := c.put(u, req)
	if err != nil {
		return nil, err
	}
	defer closeResp(resp)

	watchlist := &Watchlist{}
	if err = unmarshal(resp, watchlist); err != nil {
		return nil, err
	}
	return watchlist, nil
}

var ErrSymbolMissing = errors.New("symbol missing from request")

func (c *Client) AddSymbolToWatchlist(watchlistID string, req AddSymbolToWatchlistRequest) (*Watchlist, error) {
	if req.Symbol == "" {
		return nil, ErrSymbolMissing
	}

	u, err := url.Parse(fmt.Sprintf("%s/%s/watchlists/%s", c.opts.BaseURL, apiVersion, watchlistID))
	if err != nil {
		return nil, err
	}

	resp, err := c.post(u, req)
	if err != nil {
		return nil, err
	}
	defer closeResp(resp)

	watchlist := &Watchlist{}
	if err = unmarshal(resp, watchlist); err != nil {
		return nil, err
	}
	return watchlist, nil
}

func (c *Client) RemoveSymbolFromWatchlist(watchlistID string, req RemoveSymbolFromWatchlistRequest) error {
	if req.Symbol == "" {
		return ErrSymbolMissing
	}

	u, err := url.Parse(fmt.Sprintf("%s/%s/watchlists/%s/%s", c.opts.BaseURL, apiVersion, watchlistID, req.Symbol))
	if err != nil {
		return err
	}

	resp, err := c.delete(u)
	if err != nil {
		return err
	}
	closeResp(resp)
	return nil
}

func (c *Client) DeleteWatchlist(watchlistID string) error {
	u, err := url.Parse(fmt.Sprintf("%s/%s/watchlists/%s", c.opts.BaseURL, apiVersion, watchlistID))
	if err != nil {
		return err
	}

	resp, err := c.delete(u)
	if err != nil {
		return err
	}
	closeResp(resp)
	return nil
}

// GetAccount returns the user's account information
// using the default Alpaca client.
func GetAccount() (*Account, error) {
	return DefaultClient.GetAccount()
}

// GetAccountConfigurations returns the current account configurations
func GetAccountConfigurations() (*AccountConfigurations, error) {
	return DefaultClient.GetAccountConfigurations()
}

// UpdateAccountConfigurations updates the account configs.
func UpdateAccountConfigurations(req UpdateAccountConfigurationsRequest) (*AccountConfigurations, error) {
	return DefaultClient.UpdateAccountConfigurations(req)
}

// GetAccountActivities returns the account activities.
func GetAccountActivities(req GetAccountActivitiesRequest) ([]AccountActivity, error) {
	return DefaultClient.GetAccountActivities(req)
}

// GetPortfolioHistory returns the portfolio history.
func GetPortfolioHistory(req GetPortfolioHistoryRequest) (*PortfolioHistory, error) {
	return DefaultClient.GetPortfolioHistory(req)
}

// GetPositions lists the account's open positions.
func GetPositions() ([]Position, error) {
	return DefaultClient.GetPositions()
}

// GetPosition returns the account's position for the provided symbol.
func GetPosition(symbol string) (*Position, error) {
	return DefaultClient.GetPosition(symbol)
}

// CloseAllPositions liquidates all open positions at market price.
func CloseAllPositions(req CloseAllPositionsRequest) ([]Order, error) {
	return DefaultClient.CloseAllPositions(req)
}

// ClosePosition liquidates the position for the given symbol at market price.
func ClosePosition(symbol string, req ClosePositionRequest) (*Order, error) {
	return DefaultClient.ClosePosition(symbol, req)
}

// GetClock returns the current market clock.
func GetClock() (*Clock, error) {
	return DefaultClient.GetClock()
}

// GetCalendar returns the market calendar.
func GetCalendar(req GetCalendarRequest) ([]CalendarDay, error) {
	return DefaultClient.GetCalendar(req)
}

// GetOrders returns the list of orders for an account.
func GetOrders(req GetOrdersRequest) ([]Order, error) {
	return DefaultClient.GetOrders(req)
}

// PlaceOrder submits an order request to buy or sell an asset.
func PlaceOrder(req PlaceOrderRequest) (*Order, error) {
	return DefaultClient.PlaceOrder(req)
}

// GetOrder submits a request to get an order by the order ID.
func GetOrder(orderID string) (*Order, error) {
	return DefaultClient.GetOrder(orderID)
}

// GetOrderByClientOrderID submits a request to get an order by the client order ID.
func GetOrderByClientOrderID(clientOrderID string) (*Order, error) {
	return DefaultClient.GetOrderByClientOrderID(clientOrderID)
}

// ReplaceOrder submits a request to replace an order by id
func ReplaceOrder(orderID string, req ReplaceOrderRequest) (*Order, error) {
	return DefaultClient.ReplaceOrder(orderID, req)
}

// CancelOrder submits a request to cancel an open order.
func CancelOrder(orderID string) error {
	return DefaultClient.CancelOrder(orderID)
}

// CancelAllOrders submits a request to cancel all orders.
func CancelAllOrders() error {
	return DefaultClient.CancelAllOrders()
}

// GetAssets returns the list of assets.
func GetAssets(req GetAssetsRequest) ([]Asset, error) {
	return DefaultClient.GetAssets(req)
}

// GetAsset returns an asset for the given symbol.
func GetAsset(symbol string) (*Asset, error) {
	return DefaultClient.GetAsset(symbol)
}

// GetOptionContracts returns the list of Option Contracts.
func GetOptionContracts(req GetOptionContractsRequest) ([]OptionContract, error) {
	return DefaultClient.GetOptionContracts(req)
}

// GetOptionContract returns an option contract by symbol or contract ID.
func GetOptionContract(symbolOrID string) (*OptionContract, error) {
	return DefaultClient.GetOptionContract(symbolOrID)
}

// GetAnnouncements returns a list of announcements
// with the default Alpaca client.
func GetAnnouncements(req GetAnnouncementsRequest) ([]Announcement, error) {
	return DefaultClient.GetAnnouncements(req)
}

// GetAnnouncement returns a single announcement
// with the default Alpaca client.
func GetAnnouncement(announcementID string) (*Announcement, error) {
	return DefaultClient.GetAnnouncement(announcementID)
}

// GetWatchlists returns a list of watchlists
// with the default Alpaca client.
func GetWatchlists() ([]Watchlist, error) {
	return DefaultClient.GetWatchlists()
}

// CreateWatchlist creates a new watchlist
// with the default Alpaca client.
func CreateWatchlist(req CreateWatchlistRequest) (*Watchlist, error) {
	return DefaultClient.CreateWatchlist(req)
}

// GetWatchlist returns a single watchlist by getting the watchlist id
// with the default Alpaca client.
func GetWatchlist(watchlistID string) (*Watchlist, error) {
	return DefaultClient.GetWatchlist(watchlistID)
}

// UpdateWatchlist updates a watchlist by getting the watchlist id
// with the default Alpaca client.
func UpdateWatchlist(watchlistID string, req UpdateWatchlistRequest) (*Watchlist, error) {
	return DefaultClient.UpdateWatchlist(watchlistID, req)
}

// DeleteWatchlist deletes a watchlist by getting the watchlist id
// with the default Alpaca client.
func DeleteWatchlist(watchlistID string) error {
	return DefaultClient.DeleteWatchlist(watchlistID)
}

// AddSymbolToWatchlist adds an asset to a watchlist by getting the watchlist id
// with the default Alpaca client.
func AddSymbolToWatchlist(watchlistID string, req AddSymbolToWatchlistRequest) (*Watchlist, error) {
	return DefaultClient.AddSymbolToWatchlist(watchlistID, req)
}

// RemoveSymbolFromWatchlist removes an asset from a watchlist by getting the watchlist id
// with the default Alpaca client.
func RemoveSymbolFromWatchlist(watchlistID string, req RemoveSymbolFromWatchlistRequest) error {
	return DefaultClient.RemoveSymbolFromWatchlist(watchlistID, req)
}

// GetUSTreasuries returns the available US Treasury securities.
func GetUSTreasuries(req GetUSTreasuriesRequest) ([]USTreasury, error) {
	return DefaultClient.GetUSTreasuries(req)
}

// GetUSCorporates returns the available US Corporate bonds.
func GetUSCorporates(req GetUSCorporatesRequest) ([]USCorporate, error) {
	return DefaultClient.GetUSCorporates(req)
}

type GetUSTreasuriesRequest struct {
	Subtype    TreasurySubtype
	BondStatus BondStatus
	CUSIPs     []string
	ISINs      []string
}

// GetUSTreasuries returns the available US Treasury securities.
func (c *Client) GetUSTreasuries(req GetUSTreasuriesRequest) ([]USTreasury, error) {
	u, err := url.Parse(fmt.Sprintf("%s/%s/assets/fixed_income/us_treasuries", c.opts.BaseURL, apiVersion))
	if err != nil {
		return nil, err
	}

	q := u.Query()
	if req.Subtype != "" {
		q.Set("subtype", string(req.Subtype))
	}
	if req.BondStatus != "" {
		q.Set("bond_status", string(req.BondStatus))
	}
	if len(req.CUSIPs) > 0 {
		q.Set("cusips", strings.Join(req.CUSIPs, ","))
	}
	if len(req.ISINs) > 0 {
		q.Set("isins", strings.Join(req.ISINs, ","))
	}
	u.RawQuery = q.Encode()

	resp, err := c.get(u)
	if err != nil {
		return nil, err
	}
	defer closeResp(resp)

	var result usTreasuriesResponse
	if err = unmarshal(resp, &result); err != nil {
		return nil, err
	}
	return result.USTreasuries, nil
}

type GetUSCorporatesRequest struct {
	BondStatus BondStatus
	ISINs      []string
	CUSIPs     []string
	Tickers    []string
}

// GetUSCorporates returns the available US Corporate bonds.
func (c *Client) GetUSCorporates(req GetUSCorporatesRequest) ([]USCorporate, error) {
	u, err := url.Parse(fmt.Sprintf("%s/%s/assets/fixed_income/us_corporates", c.opts.BaseURL, apiVersion))
	if err != nil {
		return nil, err
	}

	q := u.Query()
	if req.BondStatus != "" {
		q.Set("bond_status", string(req.BondStatus))
	}
	if len(req.ISINs) > 0 {
		q.Set("isins", strings.Join(req.ISINs, ","))
	}
	if len(req.CUSIPs) > 0 {
		q.Set("cusips", strings.Join(req.CUSIPs, ","))
	}
	if len(req.Tickers) > 0 {
		q.Set("tickers", strings.Join(req.Tickers, ","))
	}
	u.RawQuery = q.Encode()

	resp, err := c.get(u)
	if err != nil {
		return nil, err
	}
	defer closeResp(resp)

	var result usCorporatesResponse
	if err = unmarshal(resp, &result); err != nil {
		return nil, err
	}
	return result.USCorporates, nil
}

func (c *Client) get(u *url.URL) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}

	return c.do(c, req)
}

func (c *Client) post(u *url.URL, data interface{}) (*http.Response, error) {
	buf, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPost, u.String(), bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}

	return c.do(c, req)
}

func (c *Client) put(u *url.URL, data interface{}) (*http.Response, error) {
	buf, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPut, u.String(), bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}

	return c.do(c, req)
}

func (c *Client) patch(u *url.URL, data interface{}) (*http.Response, error) {
	buf, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPatch, u.String(), bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}

	return c.do(c, req)
}

func (c *Client) delete(u *url.URL) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodDelete, u.String(), nil)
	if err != nil {
		return nil, err
	}

	return c.do(c, req)
}

func verify(resp *http.Response) error {
	if resp.StatusCode >= http.StatusMultipleChoices {
		defer resp.Body.Close()
		return APIErrorFromResponse(resp)
	}
	return nil
}

func unmarshal(resp *http.Response, v easyjson.Unmarshaler) error {
	return easyjson.UnmarshalFromReader(resp.Body, v)
}

func closeResp(resp *http.Response) {
	// The underlying TCP connection can not be reused if the body is not fully read
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
}
