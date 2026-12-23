package alpaca

import (
	"math"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetAccountActivitiesPreservesUTCNanosecondQueriesAndOmitsOpenAPIDefaults(t *testing.T) {
	location := time.FixedZone("offset", 2*60*60)
	value := time.Date(2026, 1, 2, 3, 4, 5, 123456789, location)
	c := NewClient(ClientOpts{BaseURL: "https://example.com"})
	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "date=2026-01-02T01%3A04%3A05.123456789Z", request.URL.RawQuery)
		return &http.Response{Body: genBody([]AccountActivity{})}, nil
	}

	_, err := c.GetAccountActivities(GetAccountActivitiesRequest{Date: value})
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Empty(t, request.URL.RawQuery)
		return &http.Response{Body: genBody([]AccountActivity{})}, nil
	}
	_, err = c.GetAccountActivities(GetAccountActivitiesRequest{})
	require.NoError(t, err)
}

func TestGetPortfolioHistoryPreservesLegacyDateEndQueryAndOmitsOpenAPIDefaults(t *testing.T) {
	c := NewClient(ClientOpts{BaseURL: "https://example.com"})
	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "date_end=2026-01-02&extended_hours=false", request.URL.RawQuery)
		return &http.Response{Body: genBody(PortfolioHistory{})}, nil
	}

	_, err := c.GetPortfolioHistory(GetPortfolioHistoryRequest{
		DateEnd: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	})
	require.NoError(t, err)
}

func TestGetAnnouncementsCalendarAndCSVQueriesPreserveLegacyOmissionRules(t *testing.T) {
	c := NewClient(ClientOpts{BaseURL: "https://example.com"})

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Empty(t, request.URL.RawQuery)
		return &http.Response{Body: genBody([]Announcement{})}, nil
	}
	_, err := c.GetAnnouncements(GetAnnouncementsRequest{})
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "ca_types=", request.URL.RawQuery)
		return &http.Response{Body: genBody([]Announcement{})}, nil
	}
	_, err = c.GetAnnouncements(GetAnnouncementsRequest{CATypes: []string{""}})
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Empty(t, request.URL.RawQuery)
		return &http.Response{Body: genBody([]CalendarDay{})}, nil
	}
	_, err = c.GetCalendar(GetCalendarRequest{})
	require.NoError(t, err)
}

func TestGeneratedIntegerQueryBoundsPreserveLegacyFormatting(t *testing.T) {
	values := []int{-5, 0, math.MaxInt32}
	if math.MaxInt > math.MaxInt32 {
		aboveMax := math.MaxInt32
		aboveMax++
		values = append(values, aboveMax)
	}

	c := NewClient(ClientOpts{BaseURL: "https://example.com"})
	for _, value := range values {
		expectedOrders := "nested=false"
		expectedActivities := ""
		if value != 0 {
			formatted := strconv.Itoa(value)
			expectedOrders = "limit=" + formatted + "&nested=false"
			expectedActivities = "page_size=" + formatted
		}

		c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			assert.Equal(t, expectedOrders, request.URL.RawQuery)
			return &http.Response{Body: genBody([]Order{})}, nil
		}
		_, err := c.GetOrders(GetOrdersRequest{Limit: value})
		require.NoError(t, err)

		c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			assert.Equal(t, expectedActivities, request.URL.RawQuery)
			return &http.Response{Body: genBody([]AccountActivity{})}, nil
		}
		_, err = c.GetAccountActivities(GetAccountActivitiesRequest{PageSize: value})
		require.NoError(t, err)
	}
}

func TestGeneratedReadQueryBuildersEncodePopulatedParameters(t *testing.T) {
	c := NewClient(ClientOpts{BaseURL: "https://example.com"})
	location := time.FixedZone("offset", -5*60*60)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		expected := "activity_types=FILL%2CDIV" +
			"&after=2026-01-02T14%3A30%3A00.123456789Z" +
			"&category=trade_activity" +
			"&date=2026-01-02T05%3A00%3A00Z" +
			"&direction=asc" +
			"&page_size=25" +
			"&page_token=20260102000000000%3A%3Atoken" +
			"&until=2026-01-03T21%3A00%3A00.987654321Z"
		assert.Equal(t, expected, request.URL.RawQuery)
		return &http.Response{Body: genBody([]AccountActivity{})}, nil
	}
	_, err := c.GetAccountActivities(GetAccountActivitiesRequest{
		ActivityTypes: []string{"FILL", "DIV"},
		Category:      "trade_activity",
		Date:          time.Date(2026, 1, 2, 0, 0, 0, 0, location),
		After:         time.Date(2026, 1, 2, 9, 30, 0, 123456789, location),
		Until:         time.Date(2026, 1, 3, 16, 0, 0, 987654321, location),
		Direction:     "asc",
		PageSize:      25,
		PageToken:     "20260102000000000::token",
	})
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(
			t,
			"date_end=2026-04-09&extended_hours=true&period=1W&timeframe=15Min",
			request.URL.RawQuery,
		)
		return &http.Response{Body: genBody(PortfolioHistory{})}, nil
	}
	_, err = c.GetPortfolioHistory(GetPortfolioHistoryRequest{
		Period:        "1W",
		TimeFrame:     Min15,
		DateEnd:       time.Date(2026, 4, 9, 0, 0, 0, 0, location),
		ExtendedHours: true,
	})
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(
			t,
			"asset_class=us_equity&exchange=NYSE%2CNASDAQ&status=active",
			request.URL.RawQuery,
		)
		assert.False(t, request.URL.Query().Has("attributes"))
		return &http.Response{Body: genBody([]Asset{})}, nil
	}
	_, err = c.GetAssets(GetAssetsRequest{
		Status:     "active",
		AssetClass: string(USEquity),
		Exchange:   "NYSE,NASDAQ",
	})
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "end=2026-04-30&start=2026-04-01", request.URL.RawQuery)
		return &http.Response{Body: genBody([]CalendarDay{})}, nil
	}
	_, err = c.GetCalendar(GetCalendarRequest{
		Start: time.Date(2026, 4, 1, 9, 30, 0, 0, location),
		End:   time.Date(2026, 4, 30, 16, 0, 0, 0, location),
	})
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(
			t,
			"ca_types=dividend%2Csplit&cusip=037833100&date_type=ex_date&since=2026-04-01&symbol=AAPL&until=2026-04-30",
			request.URL.RawQuery,
		)
		return &http.Response{Body: genBody([]Announcement{})}, nil
	}
	_, err = c.GetAnnouncements(GetAnnouncementsRequest{
		CATypes:  []string{"dividend", "split"},
		Since:    time.Date(2026, 4, 1, 0, 0, 0, 0, location),
		Until:    time.Date(2026, 4, 30, 0, 0, 0, 0, location),
		Symbol:   "AAPL",
		Cusip:    "037833100",
		DateType: ExDate,
	})
	require.NoError(t, err)
}

func TestGeneratedOrderAndAssetQueriesPreserveLegacyDefaultsAndOffsets(t *testing.T) {
	c := NewClient(ClientOpts{BaseURL: "https://example.com"})

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v2/assets", request.URL.Path)
		assert.Empty(t, request.URL.RawQuery)
		return &http.Response{Body: genBody([]Asset{})}, nil
	}
	_, err := c.GetAssets(GetAssetsRequest{})
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v2/orders/order-123", request.URL.Path)
		assert.Empty(t, request.URL.RawQuery)
		return &http.Response{Body: genBody(Order{})}, nil
	}
	_, err = c.GetOrder("order-123")
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v2/orders:by_client_order_id", request.URL.Path)
		assert.Equal(t, "client_order_id=client-123", request.URL.RawQuery)
		return &http.Response{Body: genBody(Order{})}, nil
	}
	_, err = c.GetOrderByClientOrderID("client-123")
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v2/orders:by_client_order_id", request.URL.Path)
		assert.Equal(t, "client_order_id=", request.URL.RawQuery)
		return &http.Response{Body: genBody(Order{})}, nil
	}
	_, err = c.GetOrderByClientOrderID("")
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v2/orders:by_client_order_id", request.URL.Path)
		assert.Equal(t, "client_order_id=client%2F1%2B2%3D3%26a%3Db", request.URL.RawQuery)
		return &http.Response{Body: genBody(Order{})}, nil
	}
	_, err = c.GetOrderByClientOrderID("client/1+2=3&a=b")
	require.NoError(t, err)

	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v2/orders", request.URL.Path)
		assert.Equal(t, "nested=false", request.URL.RawQuery)
		return &http.Response{Body: genBody([]Order{})}, nil
	}
	_, err = c.GetOrders(GetOrdersRequest{})
	require.NoError(t, err)

	location := time.FixedZone("offset", 2*60*60)
	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v2/orders", request.URL.Path)
		assert.Equal(
			t,
			"after=2026-01-02T03%3A04%3A05%2B02%3A00&nested=false&until=2026-01-03T04%3A05%3A06%2B02%3A00",
			request.URL.RawQuery,
		)
		return &http.Response{Body: genBody([]Order{})}, nil
	}
	_, err = c.GetOrders(GetOrdersRequest{
		After: time.Date(2026, 1, 2, 3, 4, 5, 987654321, location),
		Until: time.Date(2026, 1, 3, 4, 5, 6, 123456789, location),
	})
	require.NoError(t, err)
}
