package marketdata

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/pagination"
)

func validateNewsRequest(baseURL string, req GetNewsRequest) error {
	if req.TotalLimit < 0 {
		return errors.New("negative total limit")
	}
	if req.PageLimit < 0 {
		return errors.New("negative page limit")
	}
	if req.NoTotalLimit && req.TotalLimit != 0 {
		return errors.New("both NoTotalLimit and non-zero TotalLimit specified")
	}
	if _, err := url.Parse(baseURL + "/v1beta1/news"); err != nil {
		return fmt.Errorf("invalid news url: %w", err)
	}
	return nil
}

func fetchGeneratedNewsPage(
	invokePage generatedPageInvoker,
	before func(*http.Request),
	target *newsResponse,
) error {
	response, err := invokePage(before)
	if err != nil {
		return fmt.Errorf("failed to get news: %w", err)
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	if err = decodeGeneratedMarketDataResponse(response, target); err != nil {
		return fmt.Errorf("failed to unmarshal news: %w", err)
	}
	return nil
}

func (c *Client) getNewsGenerated(req GetNewsRequest) ([]News, error) {
	if err := validateNewsRequest(c.opts.BaseURL, req); err != nil {
		return nil, err
	}

	totalLimit := req.TotalLimit
	if totalLimit == 0 && !req.NoTotalLimit {
		totalLimit = newsMaxLimit
	}

	result := make([]News, 0, totalLimit)
	received := 0
	pageToken := ""
	hasPageToken := false
	var pages pagination.State

	for totalLimit == 0 || received < totalLimit {
		var page newsResponse
		err := fetchGeneratedNewsPage(
			func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"News",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						return generatedruntime.Exec(gen.NewsAPI.News(ctx).Execute())
					},
				)
			},
			buildGeneratedPaginatedQuery(
				func(query url.Values) {
					c.setNewsQuery(query, req)
				},
				generatedPageParams{
					totalLimit:   totalLimit,
					pageLimit:    req.PageLimit,
					maxLimit:     newsMaxLimit,
					received:     received,
					pageToken:    pageToken,
					hasPageToken: hasPageToken,
				},
			),
			&page,
		)
		if err != nil {
			return nil, err
		}

		result = append(result, page.News...)
		received += len(page.News)
		if totalLimit != 0 && received >= totalLimit {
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

	return result, nil
}

func setCorporateActionsQuery(query url.Values, req GetCorporateActionsRequest) {
	if len(req.Symbols) > 0 {
		query.Set("symbols", strings.Join(req.Symbols, ","))
	}
	if len(req.Cusips) > 0 {
		query.Set("cusips", strings.Join(req.Cusips, ","))
	}
	if !req.Start.IsZero() {
		query.Set("start", req.Start.String())
	}
	if !req.End.IsZero() {
		query.Set("end", req.End.String())
	}
	if req.Sort != "" {
		query.Set("sort", string(req.Sort))
	}
	if len(req.Types) > 0 {
		query.Set("types", strings.Join(req.Types, ","))
	}
	if len(req.IDs) > 0 {
		query.Set("ids", strings.Join(req.IDs, ","))
	}
}

func appendCorporateActionsPage(dst *CorporateActions, page CorporateActions) int {
	dst.ReverseSplits = append(dst.ReverseSplits, page.ReverseSplits...)
	dst.ForwardSplits = append(dst.ForwardSplits, page.ForwardSplits...)
	dst.UnitSplits = append(dst.UnitSplits, page.UnitSplits...)
	dst.CashDividends = append(dst.CashDividends, page.CashDividends...)
	dst.CashMergers = append(dst.CashMergers, page.CashMergers...)
	dst.StockMergers = append(dst.StockMergers, page.StockMergers...)
	dst.StockAndCashMergers = append(dst.StockAndCashMergers, page.StockAndCashMergers...)
	dst.StockDividends = append(dst.StockDividends, page.StockDividends...)
	dst.Redemptions = append(dst.Redemptions, page.Redemptions...)
	dst.SpinOffs = append(dst.SpinOffs, page.SpinOffs...)
	dst.NameChanges = append(dst.NameChanges, page.NameChanges...)
	dst.WorthlessRemovals = append(dst.WorthlessRemovals, page.WorthlessRemovals...)
	dst.RightsDistributions = append(dst.RightsDistributions, page.RightsDistributions...)
	dst.PartialCalls = append(dst.PartialCalls, page.PartialCalls...)
	dst.Reorganizations = append(dst.Reorganizations, page.Reorganizations...)
	return len(page.ReverseSplits) + len(page.ForwardSplits) + len(page.UnitSplits) +
		len(page.CashDividends) + len(page.StockDividends) +
		len(page.CashMergers) + len(page.StockMergers) + len(page.StockAndCashMergers) +
		len(page.Redemptions) + len(page.SpinOffs) + len(page.NameChanges) +
		len(page.WorthlessRemovals) + len(page.RightsDistributions) +
		len(page.PartialCalls) + len(page.Reorganizations)
}

func (c *Client) getCorporateActionsGenerated(
	req GetCorporateActionsRequest,
) (CorporateActions, error) {
	result := CorporateActions{}
	received := 0
	pageToken := ""
	hasPageToken := false
	var pages pagination.State

	for req.TotalLimit == 0 || received < req.TotalLimit {
		var page corporateActionsResponse
		err := fetchGeneratedMarketDataPage(
			func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"CorporateActions",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						return generatedruntime.Exec(
							gen.CorporateActionsAPI.CorporateActions(ctx).Execute(),
						)
					},
				)
			},
			buildGeneratedPaginatedQuery(
				func(query url.Values) {
					setCorporateActionsQuery(query, req)
				},
				generatedPageParams{
					totalLimit:   req.TotalLimit,
					pageLimit:    req.PageLimit,
					maxLimit:     v2MaxLimit,
					received:     received,
					pageToken:    pageToken,
					hasPageToken: hasPageToken,
				},
			),
			&page,
		)
		if err != nil {
			return result, err
		}

		received += appendCorporateActionsPage(&result, page.CorporateActions)
		if req.TotalLimit != 0 && received >= req.TotalLimit {
			break
		}

		var more bool
		pageToken, more, err = pages.Advance(page.NextPageToken)
		if err != nil {
			return result, err
		}
		if !more {
			break
		}
		hasPageToken = true
	}

	return result, nil
}
