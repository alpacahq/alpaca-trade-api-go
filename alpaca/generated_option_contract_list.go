package alpaca

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/pagination"
)

const optionContractsRequestsMaxLimit = 10000

func setOptionContractsLimit(q url.Values, totalLimit, pageLimit, received int) {
	limit := 0 // use server side default if unset
	if pageLimit != 0 {
		limit = pageLimit
	}
	if totalLimit != 0 {
		remaining := totalLimit - received
		if remaining <= 0 { // this should never happen
			return
		}
		if (limit == 0 || limit > remaining) && remaining <= optionContractsRequestsMaxLimit {
			limit = remaining
		}
	}

	if limit != 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
}

func (c *Client) fetchOptionContractsPage(rawQuery string) (*optionContractsResponse, error) {
	response, err := c.invokeGeneratedTrading(
		"get-options-contracts",
		func(raw *http.Request) {
			raw.URL.RawQuery = rawQuery
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.AssetsAPI.GetOptionsContracts(ctx).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingValue[optionContractsResponse](response)
}

func (c *Client) getOptionContractsGenerated(req GetOptionContractsRequest) ([]OptionContract, error) {
	optionContracts := make([]OptionContract, 0)
	pageToken := ""
	hasPageToken := false
	var pages pagination.State

	for req.TotalLimit == 0 || len(optionContracts) < req.TotalLimit {
		page, err := c.fetchOptionContractsPage(
			optionContractsQuery(req, len(optionContracts), pageToken, hasPageToken).Encode(),
		)
		if err != nil {
			return nil, err
		}

		optionContracts = append(optionContracts, page.OptionContracts...)
		if req.TotalLimit != 0 && len(optionContracts) >= req.TotalLimit {
			break
		}

		var more bool
		pageToken, more, err = pages.Advance(page.NextPageToken)
		if err != nil {
			return nil, err
		}
		if !more {
			break
		}
		hasPageToken = true
	}

	return optionContracts, nil
}

func optionContractsQuery(
	req GetOptionContractsRequest,
	received int,
	pageToken string,
	hasPageToken bool,
) url.Values {
	q := url.Values{}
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
	setOptionContractsLimit(q, req.TotalLimit, req.PageLimit, received)
	if hasPageToken {
		q.Set("page_token", pageToken)
	}
	return q
}
