package marketdata

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/mailru/easyjson"

	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/pagination"
)

type generatedPageInvoker func(before func(*http.Request)) (*http.Response, error)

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
	if response == nil {
		return errors.New("generated marketdata page response is nil")
	}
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
	added := 0
	for symbol, item := range page {
		dst[symbol] = item
		added++
	}
	return added
}

func setGeneratedPaginatedQuery(
	setQuery func(url.Values),
	totalLimit int,
	pageLimit int,
	received int,
	pageToken string,
	hasPageToken bool,
) func(*http.Request) {
	return func(raw *http.Request) {
		query := url.Values{}
		setQuery(query)
		setQueryLimit(query, totalLimit, pageLimit, received, v2MaxLimit)
		if hasPageToken {
			query.Set("page_token", pageToken)
		}
		raw.URL.RawQuery = query.Encode()
	}
}

func paginateGeneratedMultiMap[T any, P any, PP interface {
	*P
	easyjson.Unmarshaler
}](
	symbolCount int,
	totalLimit int,
	pageLimit int,
	setQuery func(url.Values),
	invokePage generatedPageInvoker,
	extract func(*P) (map[string][]T, *string),
) (map[string][]T, error) {
	result := make(map[string][]T, symbolCount)
	received := 0
	pageToken := ""
	hasPageToken := false
	var pages pagination.State
	for totalLimit == 0 || received < totalLimit {
		var page P
		err := fetchGeneratedMarketDataPage(
			invokePage,
			setGeneratedPaginatedQuery(
				setQuery,
				totalLimit,
				pageLimit,
				received,
				pageToken,
				hasPageToken,
			),
			PP(&page),
		)
		if err != nil {
			return nil, err
		}
		items, nextPageToken := extract(&page)
		received += appendGeneratedMultiPage(result, items)
		if totalLimit != 0 && received >= totalLimit {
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

func paginateGeneratedSnapshotMap[T any, P any, PP interface {
	*P
	easyjson.Unmarshaler
}](
	symbolCount int,
	totalLimit int,
	pageLimit int,
	setQuery func(url.Values),
	invokePage generatedPageInvoker,
	extract func(*P) (map[string]T, *string),
) (map[string]T, error) {
	result := make(map[string]T, symbolCount)
	received := 0
	pageToken := ""
	hasPageToken := false
	var pages pagination.State
	for totalLimit == 0 || received < totalLimit {
		var page P
		err := fetchGeneratedMarketDataPage(
			invokePage,
			setGeneratedPaginatedQuery(
				setQuery,
				totalLimit,
				pageLimit,
				received,
				pageToken,
				hasPageToken,
			),
			PP(&page),
		)
		if err != nil {
			return nil, err
		}
		items, nextPageToken := extract(&page)
		received += appendGeneratedSnapshotPage(result, items)
		if totalLimit != 0 && received >= totalLimit {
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
