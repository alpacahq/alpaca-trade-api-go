package alpaca

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getAccountActivitiesGenerated(
	req GetAccountActivitiesRequest,
) ([]AccountActivity, error) {
	response, err := c.invokeGeneratedTrading(
		"getAccountActivities",
		func(request *http.Request) {
			request.URL.RawQuery = accountActivitiesQuery(req).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.AccountActivitiesAPI.GetAccountActivities(ctx).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingSlice[accountSlice](response)
}

func (c *Client) getPortfolioHistoryGenerated(
	req GetPortfolioHistoryRequest,
) (*PortfolioHistory, error) {
	response, err := c.invokeGeneratedTrading(
		"getAccountPortfolioHistory",
		func(request *http.Request) {
			request.URL.RawQuery = portfolioHistoryQuery(req).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.PortfolioHistoryAPI.GetAccountPortfolioHistory(ctx).Execute(),
			)
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingValue[PortfolioHistory](response)
}

func (c *Client) getCalendarGenerated(req GetCalendarRequest) ([]CalendarDay, error) {
	response, err := c.invokeGeneratedTrading(
		"LegacyCalendar",
		func(request *http.Request) {
			request.URL.RawQuery = calendarQuery(req).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.CalendarAPI.LegacyCalendar(ctx).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingSlice[calendarDaySlice](response)
}

func (c *Client) getOrdersGenerated(req GetOrdersRequest) ([]Order, error) {
	response, err := c.invokeGeneratedTrading(
		"getAllOrders",
		func(request *http.Request) {
			request.URL.RawQuery = ordersQuery(req).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.OrdersAPI.GetAllOrders(ctx).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingSlice[orderSlice](response)
}

func (c *Client) getAnnouncementsGenerated(
	req GetAnnouncementsRequest,
) ([]Announcement, error) {
	response, err := c.invokeGeneratedTrading(
		"get-v2-corporate_actions-announcements",
		func(request *http.Request) {
			request.URL.RawQuery = announcementsQuery(req).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			// Satisfy generated required-parameter checks; before replaces RawQuery with the v3 query allowlist.
			return generatedruntime.Exec(
				gen.CorporateActionsAPI.GetV2CorporateActionsAnnouncements(ctx).
					CaTypes([]generated.CorporateActionCaType{}).
					Since("").
					Until("").
					Execute(),
			)
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingSlice[announcementSlice](response)
}

func accountActivitiesQuery(req GetAccountActivitiesRequest) url.Values {
	query := url.Values{}
	setCSV(query, "activity_types", req.ActivityTypes)
	setUTCNanoTime(query, "date", req.Date)
	setUTCNanoTime(query, "until", req.Until)
	setUTCNanoTime(query, "after", req.After)
	if req.Direction != "" {
		query.Set("direction", req.Direction)
	}
	setInt(query, "page_size", req.PageSize)
	if req.PageToken != "" {
		query.Set("page_token", req.PageToken)
	}
	if req.Category != "" {
		query.Set("category", req.Category)
	}
	return query
}

func portfolioHistoryQuery(req GetPortfolioHistoryRequest) url.Values {
	query := url.Values{}
	if req.Period != "" {
		query.Set("period", req.Period)
	}
	if req.TimeFrame != "" {
		query.Set("timeframe", string(req.TimeFrame))
	}
	setDate(query, "date_end", req.DateEnd)
	query.Set("extended_hours", strconv.FormatBool(req.ExtendedHours))
	return query
}

func calendarQuery(req GetCalendarRequest) url.Values {
	query := url.Values{}
	setDate(query, "start", req.Start)
	setDate(query, "end", req.End)
	return query
}

func ordersQuery(req GetOrdersRequest) url.Values {
	query := url.Values{}
	if req.Status != "" {
		query.Set("status", req.Status)
	}
	setInt(query, "limit", req.Limit)
	if !req.After.IsZero() {
		query.Set("after", req.After.Format(time.RFC3339))
	}
	if !req.Until.IsZero() {
		query.Set("until", req.Until.Format(time.RFC3339))
	}
	if req.Direction != "" {
		query.Set("direction", req.Direction)
	}
	if req.Side != "" {
		query.Set("side", req.Side)
	}
	query.Set("nested", strconv.FormatBool(req.Nested))
	setCSV(query, "symbols", req.Symbols)
	return query
}

func announcementsQuery(req GetAnnouncementsRequest) url.Values {
	query := url.Values{}
	setCSV(query, "ca_types", req.CATypes)
	setDate(query, "since", req.Since)
	setDate(query, "until", req.Until)
	if req.Symbol != "" {
		query.Set("symbol", req.Symbol)
	}
	if req.Cusip != "" {
		query.Set("cusip", req.Cusip)
	}
	if req.DateType != "" {
		query.Set("date_type", string(req.DateType))
	}
	return query
}

func setCSV(query url.Values, key string, values []string) {
	if len(values) == 0 {
		return
	}
	query.Set(key, strings.Join(values, ","))
}

func setInt(query url.Values, key string, value int) {
	if value == 0 {
		return
	}
	query.Set(key, strconv.Itoa(value))
}

func setUTCNanoTime(query url.Values, key string, value time.Time) {
	if value.IsZero() {
		return
	}
	query.Set(key, value.UTC().Format(time.RFC3339Nano))
}

func setDate(query url.Values, key string, value time.Time) {
	if value.IsZero() {
		return
	}
	query.Set(key, value.Format("2006-01-02"))
}
