package marketdata

import (
	"maps"
	"net/http"
	"net/url"

	"github.com/mailru/easyjson"

	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/pagination"
)

type generatedMarketDataTargetPtr[T any] interface {
	*T
	easyjson.Unmarshaler
}

type generatedPageInvoker func(before func(*http.Request)) (*http.Response, error)

type generatedPageParams struct {
	totalLimit   int
	pageLimit    int
	maxLimit     int
	received     int
	pageToken    string
	hasPageToken bool
}

type generatedMapPageConfig struct {
	initialCapacity int
	totalLimit      int
	pageLimit       int
	setQuery        func(url.Values)
	invokePage      generatedPageInvoker
}

func fetchGeneratedMarketDataPage(
	invokePage generatedPageInvoker,
	before func(*http.Request),
	target easyjson.Unmarshaler,
) error {
	response, err := invokePage(before)
	if err != nil {
		return err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedMarketDataResponse(response, target)
}

func appendGeneratedMultiPage[T any](
	dst map[string][]T,
	page map[string][]T,
) int {
	added := 0
	for symbol, items := range page {
		dst[symbol] = append(dst[symbol], items...)
		added += len(items)
	}
	return added
}

func appendGeneratedSnapshotPage[T any](
	dst map[string]T,
	page map[string]T,
) int {
	maps.Copy(dst, page)
	return len(page)
}

func buildGeneratedPaginatedQuery(
	setQuery func(url.Values),
	params generatedPageParams,
) func(*http.Request) {
	maxLimit := params.maxLimit
	if maxLimit <= 0 {
		maxLimit = v2MaxLimit
	}
	return func(raw *http.Request) {
		query := url.Values{}
		if setQuery != nil {
			setQuery(query)
		}
		setQueryLimit(query, params.totalLimit, params.pageLimit, params.received, maxLimit)
		if params.hasPageToken {
			query.Set("page_token", params.pageToken)
		}
		raw.URL.RawQuery = query.Encode()
	}
}

func paginateGeneratedMap[V any, P any, PP generatedMarketDataTargetPtr[P]](
	cfg generatedMapPageConfig,
	extract func(*P) (map[string]V, *string),
	merge func(dst, page map[string]V) int,
) (map[string]V, error) {
	result := make(map[string]V, cfg.initialCapacity)
	received := 0
	pageToken := ""
	hasPageToken := false
	var pages pagination.State
	for cfg.totalLimit == 0 || received < cfg.totalLimit {
		var page P
		err := fetchGeneratedMarketDataPage(
			cfg.invokePage,
			buildGeneratedPaginatedQuery(
				cfg.setQuery,
				generatedPageParams{
					totalLimit:   cfg.totalLimit,
					pageLimit:    cfg.pageLimit,
					maxLimit:     v2MaxLimit,
					received:     received,
					pageToken:    pageToken,
					hasPageToken: hasPageToken,
				},
			),
			PP(&page),
		)
		if err != nil {
			return nil, err
		}
		items, nextPageToken := extract(&page)
		received += merge(result, items)
		if cfg.totalLimit != 0 && received >= cfg.totalLimit {
			break
		}
		var more bool
		pageToken, more, err = pages.Advance(nextPageToken)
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

func paginateGeneratedMultiMap[T any, P any, PP generatedMarketDataTargetPtr[P]](
	cfg generatedMapPageConfig,
	extract func(*P) (map[string][]T, *string),
) (map[string][]T, error) {
	return paginateGeneratedMap[[]T, P, PP](cfg, extract, appendGeneratedMultiPage[T])
}

func paginateGeneratedSnapshotMap[T any, P any, PP generatedMarketDataTargetPtr[P]](
	cfg generatedMapPageConfig,
	extract func(*P) (map[string]T, *string),
) (map[string]T, error) {
	return paginateGeneratedMap[T, P, PP](cfg, extract, appendGeneratedSnapshotPage[T])
}
