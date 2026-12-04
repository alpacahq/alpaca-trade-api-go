package alpaca

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getAccountActivitiesGenerated(
	request GetAccountActivitiesRequest,
) ([]AccountActivity, error) {
	activityTypes := make([]generated.ActivityTypeFilter, len(request.ActivityTypes))
	for index, value := range request.ActivityTypes {
		activityTypes[index] = generated.ActivityTypeFilter(value)
	}
	pageSize, applyPageSize := boundedPositiveInt32(request.PageSize)
	response, err := c.invokeGeneratedTrading(
		"getAccountActivities",
		func(raw *http.Request) {
			query := raw.URL.Query()
			setCSV(query, "activity_types", request.ActivityTypes)
			setUTCNanoTime(query, "date", request.Date)
			setUTCNanoTime(query, "until", request.Until)
			setUTCNanoTime(query, "after", request.After)
			if request.Direction == "" {
				query.Del("direction")
			}
			setInt(query, "page_size", request.PageSize)
			raw.URL.RawQuery = query.Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.AccountActivitiesAPI.GetAccountActivities(ctx)
			if len(activityTypes) > 0 {
				req = req.ActivityTypes(activityTypes)
			}
			if request.Category != "" {
				req = req.Category(request.Category)
			}
			if !request.Date.IsZero() {
				req = req.Date(request.Date)
			}
			if !request.Until.IsZero() {
				req = req.Until(request.Until)
			}
			if !request.After.IsZero() {
				req = req.After(request.After)
			}
			if request.Direction != "" {
				req = req.Direction(request.Direction)
			}
			if applyPageSize {
				req = req.PageSize(pageSize)
			}
			if request.PageToken != "" {
				req = req.PageToken(request.PageToken)
			}
			return generatedruntime.Exec(req.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeAccountActivitiesGeneratedResponse(response)
}

func (c *Client) getPortfolioHistoryGenerated(
	request GetPortfolioHistoryRequest,
) (*PortfolioHistory, error) {
	response, err := c.invokeGeneratedTrading(
		"getAccountPortfolioHistory",
		func(raw *http.Request) {
			query := raw.URL.Query()
			setDate(query, "date_end", request.DateEnd)
			query.Del("end")
			query.Del("intraday_reporting")
			query.Del("pnl_reset")
			raw.URL.RawQuery = query.Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.PortfolioHistoryAPI.GetAccountPortfolioHistory(ctx).
				ExtendedHours(strconv.FormatBool(request.ExtendedHours))
			if request.Period != "" {
				req = req.Period(request.Period)
			}
			if request.TimeFrame != "" {
				req = req.Timeframe(generated.PortfolioHistoryTimeframe(request.TimeFrame))
			}
			if !request.DateEnd.IsZero() {
				req = req.End(request.DateEnd.Format("2006-01-02"))
			}
			return generatedruntime.Exec(req.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodePortfolioHistoryGeneratedResponse(response)
}

func (c *Client) getCalendarGenerated(request GetCalendarRequest) ([]CalendarDay, error) {
	response, err := c.invokeGeneratedTrading(
		"LegacyCalendar",
		func(raw *http.Request) {
			if request.Start.IsZero() && request.End.IsZero() {
				return
			}
			query := raw.URL.Query()
			setDate(query, "start", request.Start)
			setDate(query, "end", request.End)
			raw.URL.RawQuery = query.Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.CalendarAPI.LegacyCalendar(ctx)
			if !request.Start.IsZero() {
				req = req.Start(request.Start)
			}
			if !request.End.IsZero() {
				req = req.End(request.End)
			}
			return generatedruntime.Exec(req.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeCalendarGeneratedResponse(response)
}

func (c *Client) getOrdersGenerated(request GetOrdersRequest) ([]Order, error) {
	limit, applyLimit := boundedPositiveInt32(request.Limit)
	var before func(*http.Request)
	if request.Limit != 0 && !applyLimit {
		before = func(raw *http.Request) {
			query := raw.URL.Query()
			setInt(query, "limit", request.Limit)
			raw.URL.RawQuery = query.Encode()
		}
	}
	response, err := c.invokeGeneratedTrading(
		"getAllOrders",
		before,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.OrdersAPI.GetAllOrders(ctx).Nested(request.Nested)
			if request.Status != "" {
				req = req.Status(request.Status)
			}
			if applyLimit {
				req = req.Limit(limit)
			}
			if !request.After.IsZero() {
				req = req.After(request.After.Format(time.RFC3339))
			}
			if !request.Until.IsZero() {
				req = req.Until(request.Until.Format(time.RFC3339))
			}
			if request.Direction != "" {
				req = req.Direction(request.Direction)
			}
			if len(request.Symbols) > 0 {
				req = req.Symbols(strings.Join(request.Symbols, ","))
			}
			if request.Side != "" {
				req = req.Side(request.Side)
			}
			return generatedruntime.Exec(req.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeOrdersGeneratedResponse(response)
}

func (c *Client) getAnnouncementsGenerated(
	request GetAnnouncementsRequest,
) ([]Announcement, error) {
	caTypes := make([]generated.CorporateActionCaType, len(request.CATypes))
	for index, value := range request.CATypes {
		caTypes[index] = generated.CorporateActionCaType(value)
	}
	response, err := c.invokeGeneratedTrading(
		"get-v2-corporate_actions-announcements",
		func(raw *http.Request) {
			query := raw.URL.Query()
			setCSV(query, "ca_types", request.CATypes)
			setDate(query, "since", request.Since)
			setDate(query, "until", request.Until)
			if request.DateType == "" {
				query.Del("date_type")
			}
			raw.URL.RawQuery = query.Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.CorporateActionsAPI.GetV2CorporateActionsAnnouncements(ctx).
				CaTypes(caTypes).
				Since(request.Since.Format("2006-01-02")).
				Until(request.Until.Format("2006-01-02"))
			if request.Symbol != "" {
				req = req.Symbol(request.Symbol)
			}
			if request.Cusip != "" {
				req = req.Cusip(request.Cusip)
			}
			if request.DateType != "" {
				req = req.DateType(string(request.DateType))
			}
			return generatedruntime.Exec(req.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeAnnouncementsGeneratedResponse(response)
}

func boundedPositiveInt32(value int) (int32, bool) {
	if value <= 0 || value > math.MaxInt32 {
		return 0, false
	}
	return int32(value), true
}

type mapValues interface {
	Set(string, string)
	Del(string)
}

func setCSV(query mapValues, key string, values []string) {
	if len(values) == 0 {
		query.Del(key)
		return
	}
	query.Set(key, strings.Join(values, ","))
}

func setInt(query mapValues, key string, value int) {
	if value == 0 {
		query.Del(key)
		return
	}
	query.Set(key, strconv.Itoa(value))
}

func setUTCNanoTime(query mapValues, key string, value time.Time) {
	if value.IsZero() {
		query.Del(key)
		return
	}
	query.Set(key, value.UTC().Format(time.RFC3339Nano))
}

func setDate(query mapValues, key string, value time.Time) {
	if value.IsZero() {
		query.Del(key)
		return
	}
	query.Set(key, value.Format("2006-01-02"))
}

func decodeAccountActivitiesGeneratedResponse(response *http.Response) ([]AccountActivity, error) {
	if response == nil {
		return nil, nil
	}
	var result accountSlice
	if err := decodeGeneratedTradingResponse(response, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func decodePortfolioHistoryGeneratedResponse(response *http.Response) (*PortfolioHistory, error) {
	if response == nil {
		return nil, nil
	}
	var result PortfolioHistory
	if err := decodeGeneratedTradingResponse(response, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func decodeCalendarGeneratedResponse(response *http.Response) ([]CalendarDay, error) {
	if response == nil {
		return nil, nil
	}
	var result calendarDaySlice
	if err := decodeGeneratedTradingResponse(response, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func decodeOrdersGeneratedResponse(response *http.Response) ([]Order, error) {
	if response == nil {
		return nil, nil
	}
	var result orderSlice
	if err := decodeGeneratedTradingResponse(response, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func decodeAnnouncementsGeneratedResponse(response *http.Response) ([]Announcement, error) {
	if response == nil {
		return nil, nil
	}
	var result announcementSlice
	if err := decodeGeneratedTradingResponse(response, &result); err != nil {
		return nil, err
	}
	return result, nil
}
