//nolint:cyclop,funlen,gocognit,goconst,gocyclo,lll,perfsprint // Literal fixtures favor direct assertions.
package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	marketdata "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	trading "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
)

func (r *runner) runFocused() error {
	if err := r.focusedModels(); err != nil {
		return err
	}
	if err := r.placeOrderBodies(); err != nil {
		return err
	}
	return r.focusedResponses()
}

func (r *runner) focusedModels() error {
	price := "9007199254740993.000000000000000001"
	order := trading.NewCreateOrderRequest(trading.TIMEINFORCE_DAY, trading.ORDERTYPE_LIMIT)
	order.SetLimitPrice(price)
	data, err := json.Marshal(order)
	if err != nil || !bytes.Contains(data, []byte(`"limit_price":"`+price+`"`)) {
		return fmt.Errorf("decimal string was not exact: %s: %w", data, err)
	}
	r.addFocused("WIRE-FOCUSED-DECIMAL-EXACT", "decimal-string", data, []string{"decimal remains a JSON string", "all digits preserved"}, string(data))

	var enum trading.OrderStatus
	if err := json.Unmarshal([]byte(`"__wire_named_unknown__"`), &enum); err != nil {
		return err
	}
	enumJSON, err := json.Marshal(enum)
	if err != nil {
		return fmt.Errorf("named enum unknown marshal failed: %w", err)
	}
	if enum.IsValid() || string(enumJSON) != `"__wire_named_unknown__"` {
		return fmt.Errorf("named enum unknown policy changed: value=%q valid=%t json=%s", enum, enum.IsValid(), enumJSON)
	}
	r.addFocused("WIRE-FOCUSED-NAMED-ENUM-UNKNOWN", "named-enum", "__wire_named_unknown__", []string{"unknown retained", "IsValid false", "round trip exact"}, map[string]interface{}{"value": enum, "is_valid": enum.IsValid(), "json": string(enumJSON)})

	unionInput := []byte(`{"side":"buy","unknown_union_key":{"n":1}}`)
	var union trading.GetAccountActivities200ResponseInner
	if err := json.Unmarshal(unionInput, &union); err != nil {
		return err
	}
	unionInput[9] = 'X'
	if string(union.RawJSON()) != `{"side":"buy","unknown_union_key":{"n":1}}` {
		return errors.New("anyOf RawJSON did not return an independent exact copy")
	}
	rawCopy := union.RawJSON()
	rawCopy[2] = 'X'
	if string(union.RawJSON()) != `{"side":"buy","unknown_union_key":{"n":1}}` {
		return errors.New("anyOf RawJSON did not return an independent exact copy")
	}
	unionJSON, err := json.Marshal(union)
	if err != nil || string(unionJSON) != string(union.RawJSON()) {
		return fmt.Errorf("anyOf raw round trip changed: %s: %w", unionJSON, err)
	}
	if union.NonTradeActivities == nil && union.TradingActivities == nil {
		return errors.New("anyOf did not discriminate a branch")
	}
	r.addFocused("WIRE-FOCUSED-ANYOF-RAW", "anyof", json.RawMessage(union.RawJSON()), []string{"raw JSON copied", "one branch discriminated", "round trip exact"}, map[string]interface{}{"raw": string(union.RawJSON()), "non_trade": union.NonTradeActivities != nil, "trading": union.TradingActivities != nil})

	positionCases := []struct {
		id           string
		payload      []byte
		requireError bool
	}{
		{
			id:      "WIRE-FOCUSED-ONEOF-POSITION-SUCCESS",
			payload: []byte(`{"asset_class":"us_equity","asset_id":"b0b6dd9d-8b9b-48a9-ba46-b9d54906e415","canceled_at":null,"client_order_id":"52f8574c-96d5-49b6-94c1-2570a268434e","created_at":"2022-02-04T16:53:29.53427917Z","expired_at":null,"extended_hours":false,"failed_at":null,"filled_at":null,"filled_avg_price":null,"filled_qty":"0","hwm":null,"id":"f7f25e89-939a-4587-aaf6-414a6b3c341d","legs":null,"limit_price":null,"notional":null,"order_class":"","order_type":"market","qty":"2","replaced_at":null,"replaced_by":null,"replaces":null,"side":"sell","status":"accepted","stop_price":null,"submitted_at":"2022-02-04T16:53:29.533738219Z","symbol":"AAPL","time_in_force":"day","trail_percent":null,"trail_price":null,"type":"market","updated_at":"2022-02-04T16:53:29.53427917Z"}`),
		},
		{
			id:           "WIRE-FOCUSED-ONEOF-POSITION-ERROR",
			payload:      []byte(`{"code":40310000,"message":"insufficient qty available for order","symbol":"AAPL","available":"0"}`),
			requireError: true,
		},
	}
	for _, test := range positionCases {
		var value trading.PositionClosedResponseBody
		if err := json.Unmarshal(test.payload, &value); err != nil {
			return fmt.Errorf("%s rejected: %w", test.id, err)
		}
		if value.Order == nil && !test.requireError {
			return fmt.Errorf("%s did not retain the Order branch", test.id)
		}
		if value.ClosePositionError == nil && test.requireError {
			return fmt.Errorf("%s did not retain the ClosePositionError branch", test.id)
		}
		if (value.Order != nil) == test.requireError || (value.ClosePositionError != nil) != test.requireError {
			return fmt.Errorf("%s retained the wrong oneOf branch set: %v", test.id, value.MatchedSchemas())
		}
		if !bytes.Equal(value.RawJSON(), test.payload) {
			return fmt.Errorf("%s did not retain exact raw JSON", test.id)
		}
		innerCopy := value.RawJSON()
		innerCopy[0] = '['
		if bytes.Equal(value.RawJSON(), innerCopy) {
			return fmt.Errorf("%s RawJSON exposed mutable storage", test.id)
		}
		encoded, err := value.MarshalJSON()
		if err != nil || !bytes.Equal(encoded, test.payload) {
			return fmt.Errorf("%s exact raw round trip changed: %s: %w", test.id, encoded, err)
		}
		if len(value.MatchedSchemas()) == 0 {
			return fmt.Errorf("%s did not expose a matched branch", test.id)
		}
		if want := len(value.MatchedSchemas()) > 1; value.IsAmbiguous() != want {
			return fmt.Errorf("%s ambiguity metadata changed", test.id)
		}
		if value.IsAmbiguous() && (value.GetActualInstance() != nil || value.GetActualInstanceValue() != nil) {
			return fmt.Errorf("%s claimed a unique branch for an ambiguous payload", test.id)
		}
		r.addFocused(test.id, "oneof-position", json.RawMessage(test.payload), []string{"stock branches and validators attempted", "one or more matches accepted", "raw JSON copied", "exact MarshalJSON round trip", "ambiguity exposed"}, map[string]interface{}{"matches": value.MatchedSchemas(), "ambiguous": value.IsAmbiguous()})
	}

	activityCases := []struct {
		id      string
		payload []byte
		trading bool
	}{
		{
			id:      "WIRE-FOCUSED-ONEOF-ACTIVITY-FILL",
			payload: []byte(`{"activity_type":"FILL","cum_qty":"2","id":"20220202135509981::2d7be4ff-d1f3-43e9-856a-0f5cf5c5088e","leaves_qty":"0","order_id":"b5abe576-6a8a-49f3-a353-46b72c1ccae9","order_status":"filled","price":"174.78","qty":"2","side":"buy","symbol":"AAPL","transaction_time":"2022-02-02T18:55:09.981482Z","type":"fill"}`),
			trading: true,
		},
		{
			id:      "WIRE-FOCUSED-ONEOF-ACTIVITY-NONTRADE",
			payload: []byte(`{"activity_sub_type":"SDIV","activity_type":"DIV","created_at":"2021-05-10T14:01:04.650275Z","currency":"USD","date":"2019-08-01T00:00:00Z","id":"20190801011955195::5f596936-6f23-4cef-bdf1-3806aae57dbf","net_amount":"1.02","per_share_amount":"0.51","qty":"2","status":"executed","symbol":"T"}`),
		},
	}
	for _, test := range activityCases {
		var value trading.GetAccountActivitiesByActivityType200ResponseInner
		if err := json.Unmarshal(test.payload, &value); err != nil {
			return fmt.Errorf("%s rejected: %w", test.id, err)
		}
		if value.NonTradeActivities == nil && value.TradingActivities == nil {
			return fmt.Errorf("%s retained no branch", test.id)
		}
		if (value.TradingActivities != nil) != test.trading || (value.NonTradeActivities != nil) == test.trading {
			return fmt.Errorf("%s selected the wrong branch: %v", test.id, value.MatchedSchemas())
		}
		if len(value.MatchedSchemas()) != 1 {
			return fmt.Errorf("%s selected %d branches, want one: %v", test.id, len(value.MatchedSchemas()), value.MatchedSchemas())
		}
		if !bytes.Equal(value.RawJSON(), test.payload) {
			return fmt.Errorf("%s did not retain exact raw JSON", test.id)
		}
		encoded, err := value.MarshalJSON()
		if err != nil || !bytes.Equal(encoded, test.payload) {
			return fmt.Errorf("%s exact raw round trip changed: %s: %w", test.id, encoded, err)
		}
		if len(value.MatchedSchemas()) == 0 {
			return fmt.Errorf("%s did not expose a matched branch", test.id)
		}
		if want := len(value.MatchedSchemas()) > 1; value.IsAmbiguous() != want {
			return fmt.Errorf("%s ambiguity metadata changed", test.id)
		}
		if value.IsAmbiguous() && (value.GetActualInstance() != nil || value.GetActualInstanceValue() != nil) {
			return fmt.Errorf("%s claimed a unique branch for an ambiguous payload", test.id)
		}
		r.addFocused(test.id, "oneof-activity", json.RawMessage(test.payload), []string{"stock branches and validators attempted", "one or more matches accepted", "raw JSON retained", "exact MarshalJSON round trip", "ambiguity exposed"}, map[string]interface{}{"matches": value.MatchedSchemas(), "ambiguous": value.IsAmbiguous()})
	}

	var zeroMatch trading.PositionClosedResponseBody
	if err := json.Unmarshal([]byte(`[]`), &zeroMatch); err == nil {
		return errors.New("WIRE-FOCUSED-ONEOF-ZERO-MATCH accepted zero matching branches")
	}
	r.addFocused("WIRE-FOCUSED-ONEOF-ZERO-MATCH", "oneof-zero", json.RawMessage(`[]`), []string{"every stock branch decode attempted", "zero matches rejected"}, "rejected")

	var directUnion trading.GetAccountActivities200ResponseInner
	if err := json.Unmarshal([]byte(`null`), &directUnion); err == nil {
		return errors.New("WIRE-FOCUSED-DIRECT-UNION-NULL accepted null")
	}
	r.addFocused("WIRE-FOCUSED-DIRECT-UNION-NULL", "anyof-null", json.RawMessage(`null`), []string{"non-nullable direct union rejects null"}, "rejected")

	var nullable trading.NullableGetAccountActivities200ResponseInner
	if err := json.Unmarshal([]byte(`null`), &nullable); err != nil {
		return fmt.Errorf("nested nullable union null state rejected: %w", err)
	}
	if !nullable.IsSet() || nullable.Get() != nil {
		return fmt.Errorf("nested nullable union null state changed: set=%t value=%v", nullable.IsSet(), nullable.Get())
	}
	if err := json.Unmarshal([]byte(`{"side":"buy"}`), &nullable); err != nil || nullable.Get() == nil {
		return fmt.Errorf("nested nullable union populated state changed: %w", err)
	}
	r.addFocused("WIRE-FOCUSED-NESTED-NULLABLE-UNION", "nullable-union", []string{"null", "object"}, []string{"explicit null is set with nil value", "object allocates union", "union discrimination runs"}, map[string]interface{}{"is_set": nullable.IsSet(), "has_value": nullable.Get() != nil})

	var account trading.Account
	if err := json.Unmarshal([]byte(`{}`), &account); err != nil {
		return fmt.Errorf("missing required response property was rejected: %w", err)
	}
	r.addFocused("WIRE-FOCUSED-MISSING-REQUIRED", "required-response", json.RawMessage(`{}`), []string{"generated response decoder remains permissive"}, "accepted")

	var withAdditional trading.CreateOrderRequest
	additionalInput := []byte(`{"time_in_force":"day","type":"market","future_key":{"exact":"value"},"future_integer":9007199254740993}`)
	if err := json.Unmarshal(additionalInput, &withAdditional); err != nil {
		return err
	}
	additionalJSON, err := json.Marshal(withAdditional)
	if err != nil ||
		!bytes.Contains(additionalJSON, []byte(`"future_key":{"exact":"value"}`)) ||
		!bytes.Contains(additionalJSON, []byte(`"future_integer":9007199254740993`)) {
		return fmt.Errorf("additional property was lost: %s: %w", additionalJSON, err)
	}
	withAdditional.AdditionalProperties["time_in_force"] = json.RawMessage(`"gtc"`)
	additionalJSON, err = json.Marshal(withAdditional)
	if err != nil || !bytes.Contains(additionalJSON, []byte(`"time_in_force":"day"`)) {
		return fmt.Errorf("additional property overrode a declared field: %s: %w", additionalJSON, err)
	}
	r.addFocused("WIRE-FOCUSED-ADDITIONAL-PROPERTIES", "additional-properties", json.RawMessage(additionalInput), []string{"unknown field retained", "unknown value round trips"}, string(additionalJSON))

	portfolioType := reflect.TypeOf(trading.PortfolioHistory{})
	for _, name := range []string{"Equity", "ProfitLoss", "ProfitLossPct"} {
		field, ok := portfolioType.FieldByName(name)
		if !ok || field.Type != reflect.TypeOf([]*float64{}) {
			return fmt.Errorf("PortfolioHistory.%s type = %v, want []*float64", name, field.Type)
		}
	}
	cashflow, _ := portfolioType.FieldByName("Cashflow")
	if cashflow.Type != reflect.TypeOf(map[string][]float64{}) {
		return fmt.Errorf("PortfolioHistory.Cashflow type = %v, want map[string][]float64", cashflow.Type)
	}
	errorCode, _ := reflect.TypeOf(trading.Error{}).FieldByName("Code")
	if errorCode.Type.Kind() != reflect.Int32 {
		return fmt.Errorf("Error.Code type = %v, want int32", errorCode.Type)
	}
	r.addFocused("WIRE-FOCUSED-NUMERIC-TYPES", "numeric-fidelity", nil, []string{"portfolio history uses float64", "error code uses integer"}, map[string]interface{}{"portfolio": "float64", "error_code": "int32"})

	cashDividend := marketdata.NewCaEventCashDividend(
		"ca-wire",
		"2026-01-02",
		"037833100",
		"2026-01-03",
		false,
		"1.25",
		false,
		"AAPL",
	)
	event := marketdata.NewCorporateActionEventCashDividend(
		marketdata.CORPORATEACTIONEVENTACTION_INSERT,
		time.Date(2026, 1, 2, 14, 0, 0, 0, time.UTC),
		"01ARZ3NDEKTSV4RRFFQ69G5FAV",
		marketdata.CORPORATEACTIONEVENTREGION_US,
		*cashDividend,
		"cash_dividend_corporateaction_event",
	)
	eventJSON, err := json.Marshal(event)
	if err != nil {
		return err
	}
	var corporateAction marketdata.CorporateActionEvent
	if err := json.Unmarshal(eventJSON, &corporateAction); err != nil {
		return fmt.Errorf("corporate action discriminator rejected cash dividend: %w", err)
	}
	if corporateAction.CorporateActionEventCashDividend == nil ||
		len(corporateAction.MatchedSchemas()) != 1 ||
		corporateAction.MatchedSchemas()[0] != "CorporateActionEventCashDividend" {
		return fmt.Errorf("corporate action discriminator selected %v", corporateAction.MatchedSchemas())
	}
	r.addFocused("WIRE-FOCUSED-CORPORATE-ACTION-DISCRIMINATOR", "oneof-discriminator", json.RawMessage(eventJSON), []string{"event_type selected exact branch", "one branch retained"}, corporateAction.MatchedSchemas())

	for _, malformed := range []struct {
		id   string
		data string
	}{
		{"WIRE-FOCUSED-MALFORMED-JSON", `{"side":`},
		{"WIRE-FOCUSED-TYPE-ERROR", `{"options_trading_level":"wrong"}`},
		{"WIRE-FOCUSED-TRAILING-JSON", `{} {}`},
	} {
		var target trading.Account
		err := json.Unmarshal([]byte(malformed.data), &target)
		if err == nil {
			return fmt.Errorf("%s did not reject %q", malformed.id, malformed.data)
		}
		r.addFocused(malformed.id, "decode-error", malformed.data, []string{"decode fails", "error type and text retained"}, err.Error())
	}

	models := []struct {
		id      string
		family  string
		value   interface{}
		fixture json.RawMessage
	}{
		{"WIRE-MODEL-ACCOUNT", "account", &trading.Account{}, json.RawMessage(
			`{"id":"acct-wire","status":"ACTIVE","currency":"USD","buying_power":"1234567890.123456789","options_trading_level":2,"wire_unknown":{"retained":true}}`,
		)},
		{"WIRE-MODEL-ORDER", "order", &trading.Order{}, json.RawMessage(
			`{"id":"order-wire","client_order_id":"client-wire","created_at":"2026-01-02T14:00:00Z","symbol":"AAPL","qty":"2.500000000000000001","side":"buy","type":"limit","time_in_force":"day","status":"accepted","legs":[],"wire_unknown":"retained"}`,
		)},
		{"WIRE-MODEL-OPTIONS", "options", &marketdata.OptionSnapshot{}, json.RawMessage(
			`{"impliedVolatility":0.2345,"latestTrade":{"t":"2026-01-02T14:00:00.123456789Z","p":12.345678901,"s":7},"greeks":{"delta":0.51,"gamma":0.02},"wire_unknown":{"retained":true}}`,
		)},
		{"WIRE-MODEL-STOCK", "stock", &marketdata.StockSnapshot{}, json.RawMessage(
			`{"latestTrade":{"t":"2026-01-02T14:00:00.123456789Z","p":189.12,"s":100,"i":42,"x":"V"},"dailyBar":{"t":"2026-01-02T05:00:00Z","o":188.1,"h":190.2,"l":187.9,"c":189.12,"v":123456},"wire_unknown":"retained"}`,
		)},
		{"WIRE-MODEL-CRYPTO", "crypto", &marketdata.CryptoSnapshot{}, json.RawMessage(
			`{"latestTrade":{"t":"2026-01-02T14:00:00.123456789Z","p":98765.432109876,"s":0.00012345,"tks":"B"},"latestQuote":{"t":"2026-01-02T14:00:00.123456789Z","bp":98765.1,"bs":1.2,"ap":98766.2,"as":2.3},"wire_unknown":true}`,
		)},
		{"WIRE-MODEL-NEWS", "news", &marketdata.News{}, json.RawMessage(
			`{"id":9007199254740991,"author":"Wire Author","content":"literal content","created_at":"2026-01-02T14:00:00Z","headline":"Wire headline","images":[{"size":"large","url":"https://example.invalid/image.png","wire_image_unknown":1}],"source":"wire-source","summary":"summary","symbols":["AAPL","MSFT"],"updated_at":"2026-01-02T14:01:00Z","url":"https://example.invalid/article","wire_unknown":{"retained":true}}`,
		)},
		{"WIRE-MODEL-CORPORATE-ACTION", "corporate-action", &marketdata.CorporateActionsResp{}, json.RawMessage(
			`{"corporate_actions":{"cash_dividends":[{"id":"ca-wire","symbol":"AAPL","sub_type":"special","cash":"1.234567890123456789","wire_nested_unknown":"retained"}],"wire_map_unknown":{"retained":true}},"next_page_token":"page-wire","wire_unknown":true}`,
		)},
		{"WIRE-MODEL-FIXED-INCOME", "fixed-income", &marketdata.FixedIncomeQuote{}, json.RawMessage(
			`{"ams":1000,"ap":99.123456789,"as":2000,"aytm":4.123456789,"aytw":4.023456789,"bms":500,"bp":98.987654321,"bs":1500,"bytm":4.223456789,"bytw":4.123456789,"t":"2026-01-02T14:00:00.123456789Z","wire_unknown":{"retained":true}}`,
		)},
	}
	for _, model := range models {
		if err := json.Unmarshal(model.fixture, model.value); err != nil {
			return fmt.Errorf("%s: %w", model.id, err)
		}
		encoded, err := json.Marshal(model.value)
		if err != nil {
			return fmt.Errorf("%s: %w", model.id, err)
		}
		var expected interface{}
		if err := json.Unmarshal(model.fixture, &expected); err != nil {
			return err
		}
		var actual interface{}
		if err := json.Unmarshal(encoded, &actual); err != nil || !jsonContains(actual, expected) {
			return fmt.Errorf("%s populated fixture fields were not preserved: %s: %w", model.id, encoded, err)
		}
		roundTrip := reflect.New(reflect.TypeOf(model.value).Elem()).Interface()
		if err := json.Unmarshal(encoded, roundTrip); err != nil {
			return err
		}
		roundJSON, err := json.Marshal(roundTrip)
		if err != nil || !jsonEquivalent(encoded, roundJSON) {
			return fmt.Errorf("%s generated round trip changed: %s -> %s: %w", model.id, encoded, roundJSON, err)
		}
		r.addFocused(model.id, "representative-model", map[string]interface{}{
			"source": "independent pinned Wire literal", "sha256": digest(model.fixture), "body": model.fixture,
		}, []string{
			"populated generated family type decoded", "nested fields and identifiers retained",
			"timestamps and numeric precision retained", "maps, slices, enums, and unknown fields retained where applicable",
			"generated round trip exact",
		}, map[string]interface{}{"family": model.family, "json": string(encoded), "round_trip": string(roundJSON)})
	}
	return nil
}

func (r *runner) addFocused(id, behavior string, fixture interface{}, assertions []string, observation interface{}) {
	r.cases = append(r.cases, CaseRecord{
		ID:          id,
		Kind:        "focused",
		Behavior:    behavior,
		Fixture:     fixture,
		Assertions:  assertions,
		Status:      "pass",
		Observation: map[string]interface{}{"behavior": behavior, "value": observation},
	})
}

func (r *runner) placeOrderBodies() error {
	fixtures := []struct {
		id   string
		path string
		make func() *trading.CreateOrderRequest
	}{
		{
			id: "MINIMAL", path: "tools/generated-sdk/wire/testdata/place-order-minimal.fixture.json",
			make: func() *trading.CreateOrderRequest {
				request := trading.NewCreateOrderRequest(trading.TIMEINFORCE_DAY, trading.ORDERTYPE_MARKET)
				request.SetSymbol("AAPL")
				request.SetQty("1")
				request.SetSide(trading.ORDERSIDE_BUY)
				request.SetClientOrderId("")
				request.SetOrderClass(trading.OrderClass(""))
				request.SetExtendedHours(false)
				return request
			},
		},
		{
			id: "POPULATED", path: "tools/generated-sdk/wire/testdata/place-order.fixture.json",
			make: func() *trading.CreateOrderRequest {
				request := trading.NewCreateOrderRequest(trading.TIMEINFORCE_DAY, trading.ORDERTYPE_LIMIT)
				request.SetSymbol("AAPL")
				request.SetQty("2.5")
				request.SetSide(trading.ORDERSIDE_BUY)
				request.SetLimitPrice("189.12")
				request.SetExtendedHours(true)
				request.SetClientOrderId("baseline-order-1")
				request.SetOrderClass(trading.ORDERCLASS_SIMPLE)
				request.SetPositionIntent(trading.POSITIONINTENT_BUY_TO_OPEN)
				return request
			},
		},
	}
	for _, fixture := range fixtures {
		data, err := os.ReadFile(r.repo + "/" + fixture.path)
		if err != nil {
			return err
		}
		var expected requestFixtureDocument
		if err := strictDecodeBytes("place-order-request-fixture", data, &expected); err != nil || len(expected.Requests) != 1 {
			return fmt.Errorf("read place-order fixture %s: requests=%d: %w", fixture.path, len(expected.Requests), err)
		}
		captured, err := executePlaceOrder(fixture.make(), expected.Result)
		if err != nil {
			return err
		}
		delta, err := compareJSONBodies([]byte(expected.Requests[0].Body), captured.Body)
		if err != nil {
			return err
		}
		if err := validatePlaceOrderDelta(fixture.id, delta); err != nil {
			return err
		}
		r.cases = append(r.cases, CaseRecord{
			ID:   "WIRE-PLACEORDER-" + fixture.id,
			Kind: "request-body-qualification", Behavior: "place-order-" + strings.ToLower(fixture.id),
			API: "trading", OperationID: "postOrder", GeneratedMethod: "OrdersAPIService.PostOrder",
			GeneratedType: "trading.CreateOrderRequest",
			Fixture: map[string]interface{}{
				"provenance": fixture.path, "fixture_sha256": digest(data),
				"expected_body": expected.Requests[0].Body, "generated_body_sha256": digest(captured.Body),
			},
			Assertions: []string{
				"exact maintained request fixture loaded", "same fixture inputs constructed",
				"actual generated PostOrder executed", "captured generated body compared key by key",
				"equal non-null, omitted null, changed, array, false, and empty-string states classified",
			},
			Status: "pass", Observation: map[string]interface{}{
				"capture": captured, "key_delta": delta,
			},
		})
	}
	return nil
}

func executePlaceOrder(request *trading.CreateOrderRequest, result json.RawMessage) (capture, error) {
	captured := capture{}
	transport := &scriptedTransport{
		fixture: responseFixture{Status: http.StatusOK, ContentType: "application/json", Body: result},
		capture: &captured,
	}
	cfg := trading.NewConfiguration()
	cfg.HTTPClient = &http.Client{Transport: transport, CheckRedirect: rejectRedirect}
	cfg.Servers = trading.ServerConfigurations{{URL: "https://trading.invalid"}}
	client := trading.NewAPIClient(cfg)
	ctx := context.WithValue(context.Background(), trading.ContextAPIKeys, map[string]trading.APIKey{
		"API_Key": {Key: "baseline-key"}, "API_Secret": {Key: "baseline-secret"},
	})
	_, response, err := client.OrdersAPI.PostOrder(ctx).CreateOrderRequest(*request).Execute()
	if err != nil {
		return capture{}, err
	}
	if response == nil {
		return capture{}, errors.New("generated PostOrder returned no response")
	}
	_ = response.Body.Close()
	if err := assertRequestCaptureEqual(captured, transport.rawHeaders, requestCaptureExpectation{
		Method: http.MethodPost,
		Path:   "/v2/orders",
	}); err != nil {
		return capture{}, fmt.Errorf("PostOrder method/path mismatch: %w", err)
	}
	return captured, nil
}

func compareJSONBodies(before, after []byte) (map[string]interface{}, error) {
	var legacy, generated map[string]interface{}
	if err := json.Unmarshal(before, &legacy); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(after, &generated); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(legacy)+len(generated))
	seen := map[string]bool{}
	for key := range legacy {
		seen[key] = true
		keys = append(keys, key)
	}
	for key := range generated {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	rows := make([]map[string]interface{}, 0, len(keys))
	counts := map[string]int{}
	for _, key := range keys {
		beforeValue, beforePresent := legacy[key]
		afterValue, afterPresent := generated[key]
		classification := "changed-value"
		switch {
		case beforePresent && beforeValue == nil && !afterPresent:
			classification = "omitted-legacy-null"
		case beforePresent && afterPresent && reflect.DeepEqual(beforeValue, afterValue):
			classification = "equal-non-null"
			if beforeValue == nil {
				classification = "equal-null"
			} else if text, textOK := beforeValue.(string); textOK && text == "" {
				classification = "equal-empty-string"
			} else if boolean, boolOK := beforeValue.(bool); boolOK && !boolean {
				classification = "equal-false"
			} else if array, arrOK := beforeValue.([]interface{}); arrOK && len(array) == 0 {
				classification = "equal-empty-array"
			}
		case !beforePresent && afterPresent:
			classification = "generated-only"
		case beforePresent && !afterPresent:
			classification = "omitted-changed"
		}
		counts[classification]++
		rows = append(rows, map[string]interface{}{
			"key": key, "classification": classification,
			"legacy_present": beforePresent, "legacy_value": beforeValue,
			"generated_present": afterPresent, "generated_value": afterValue,
		})
	}
	return map[string]interface{}{"counts": counts, "keys": rows}, nil
}

func validatePlaceOrderDelta(id string, delta map[string]interface{}) error {
	counts, ok := delta["counts"].(map[string]int)
	if !ok {
		return fmt.Errorf("place-order %s missing key delta counts", id)
	}
	for kind, count := range counts {
		if count == 0 {
			continue
		}
		switch kind {
		case "equal-non-null", "equal-null", "equal-empty-string",
			"equal-false", "equal-empty-array", "omitted-legacy-null":
		default:
			return fmt.Errorf(
				"place-order %s has %d %s field(s); only equal values and reviewed null omissions are allowed",
				id, count, kind,
			)
		}
	}
	return nil
}

func (r *runner) focusedResponses() error {
	tradingCapture := capture{}
	closeTracker := new(responseCloseTracker)
	tradingTransport := &scriptedTransport{
		fixture: responseFixture{
			Status:      http.StatusOK,
			ContentType: "application/json; charset=utf-8",
			Body:        []byte(`{}`),
			Headers:     http.Header{"X-Wire-Response": []string{"preserved"}},
		},
		capture:      &tradingCapture,
		closeTracker: closeTracker,
	}
	tradingCfg := trading.NewConfiguration()
	tradingCfg.HTTPClient = &http.Client{Transport: tradingTransport, CheckRedirect: rejectRedirect}
	tradingCfg.Servers = trading.ServerConfigurations{{URL: "https://wire.invalid"}}
	tradingClient := trading.NewAPIClient(tradingCfg)
	tradingCtx := context.WithValue(context.Background(), trading.ContextAPIKeys, map[string]trading.APIKey{
		"API_Key": {Key: "wire-nonproduction-key"}, "API_Secret": {Key: "wire-nonproduction-secret"},
	})
	account, response, err := tradingClient.AccountsAPI.GetAccount(tradingCtx).Execute()
	if err != nil {
		return fmt.Errorf("typed success fixture failed: %w", err)
	}
	if account == nil || response == nil || response.Header.Get("X-Wire-Response") != "preserved" || !closeTracker.closed.Load() {
		return fmt.Errorf("typed success fixture failed: account=%v response=%v", account, response)
	}
	replayed, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		return fmt.Errorf("response body replay failed: %q: %w", replayed, err)
	}
	if err := assertResponseStatus(response, http.StatusOK); err != nil {
		return err
	}
	if err := assertResponseMedia(response, "application/json"); err != nil {
		return err
	}
	if err := assertResponseBody(replayed, []byte(`{}`)); err != nil {
		return fmt.Errorf("response body replay failed: %w", err)
	}
	r.cases = append(r.cases, CaseRecord{
		ID: "WIRE-TRANSPORT-TYPED-SUCCESS", Kind: "transport", Behavior: "typed-success", API: "trading", OperationID: "getAccount",
		GeneratedMethod: "AccountsAPIService.GetAccount", Fixture: json.RawMessage(`{}`),
		Assertions: []string{"typed result returned", "successful JSON content type decoded", "response header retained", "response body replay retained"},
		Status:     "pass", Observation: map[string]interface{}{"capture": tradingCapture, "header": response.Header.Get("X-Wire-Response"),
			"original_response_body_closed": closeTracker.closed.Load(), "replay": string(replayed)},
	})

	positionBody := []byte(`[{"body":{"asset_class":"us_equity","asset_id":"b0b6dd9d-8b9b-48a9-ba46-b9d54906e415","canceled_at":null,"client_order_id":"52f8574c-96d5-49b6-94c1-2570a268434e","created_at":"2022-02-04T16:53:29.53427917Z","expired_at":null,"extended_hours":false,"failed_at":null,"filled_at":null,"filled_avg_price":null,"filled_qty":"0","hwm":null,"id":"f7f25e89-939a-4587-aaf6-414a6b3c341d","legs":null,"limit_price":null,"notional":null,"order_class":"","order_type":"market","qty":"2","replaced_at":null,"replaced_by":null,"replaces":null,"side":"sell","status":"accepted","stop_price":null,"submitted_at":"2022-02-04T16:53:29.533738219Z","symbol":"AAPL","time_in_force":"day","trail_percent":null,"trail_price":null,"type":"market","updated_at":"2022-02-04T16:53:29.53427917Z"},"status":200,"symbol":"AAPL"}]`)
	tradingTransport.fixture = responseFixture{Status: http.StatusMultiStatus, ContentType: "application/json", Body: positionBody}
	positions, positionResponse, err := tradingClient.PositionsAPI.DeleteAllOpenPositions(tradingCtx).CancelOrders(true).Execute()
	if err != nil {
		return fmt.Errorf("deleteAllOpenPositions oneOf operation proof failed: %w", err)
	}
	if positionResponse == nil || len(positions) != 1 || positions[0].Body.Order == nil {
		return fmt.Errorf("deleteAllOpenPositions oneOf operation proof failed: positions=%v response=%v", positions, positionResponse)
	}
	if err := assertRequestCaptureEqual(tradingCapture, tradingTransport.rawHeaders, requestCaptureExpectation{Method: http.MethodDelete, Path: "/v2/positions", RawQuery: "cancel_orders=true"}); err != nil {
		return err
	}
	var positionEnvelope []struct {
		Body json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(positionBody, &positionEnvelope); err != nil || len(positionEnvelope) != 1 ||
		!bytes.Equal(positions[0].Body.RawJSON(), positionEnvelope[0].Body) {
		return fmt.Errorf("deleteAllOpenPositions oneOf operation proof lost raw body: %w", err)
	}
	_ = positionResponse.Body.Close()
	r.cases = append(r.cases, CaseRecord{
		ID: "WIRE-TRANSPORT-ONEOF-DELETE-ALL-POSITIONS", Kind: "transport", Behavior: "oneof-overlap", API: "trading", OperationID: "deleteAllOpenPositions",
		GeneratedMethod: "PositionsAPIService.DeleteAllOpenPositions", Fixture: json.RawMessage(positionBody),
		Assertions: []string{"actual generated operation invoked", "method, path, query, and auth serialized", "overlapping oneOf decoded", "raw body retained", "no facade conversion"},
		Status:     "pass", Observation: map[string]interface{}{"capture": tradingCapture, "matches": positions[0].Body.MatchedSchemas(), "ambiguous": positions[0].Body.IsAmbiguous()},
	})

	activityBody := []byte(`[{"activity_type":"FILL","cum_qty":"2","id":"20220202135509981::2d7be4ff-d1f3-43e9-856a-0f5cf5c5088e","leaves_qty":"0","order_id":"b5abe576-6a8a-49f3-a353-46b72c1ccae9","order_status":"filled","price":"174.78","qty":"2","side":"buy","symbol":"AAPL","transaction_time":"2022-02-02T18:55:09.981482Z","type":"fill"}]`)
	tradingTransport.fixture = responseFixture{Status: http.StatusOK, ContentType: "application/json", Body: activityBody}
	activities, activityResponse, err := tradingClient.AccountActivitiesAPI.GetAccountActivitiesByActivityType(tradingCtx, trading.ACTIVITYTYPEFILTER_FILL).Execute()
	if err != nil {
		return fmt.Errorf("getAccountActivitiesByActivityType oneOf operation proof failed: %w", err)
	}
	if activityResponse == nil || len(activities) != 1 || activities[0].TradingActivities == nil {
		return fmt.Errorf("getAccountActivitiesByActivityType oneOf operation proof failed: activities=%v response=%v", activities, activityResponse)
	}
	if err := assertRequestCaptureEqual(tradingCapture, tradingTransport.rawHeaders, requestCaptureExpectation{Method: http.MethodGet, Path: "/v2/account/activities/FILL", RawQuery: "direction=desc&page_size=100"}); err != nil {
		return err
	}
	var activityEnvelope []json.RawMessage
	if err := json.Unmarshal(activityBody, &activityEnvelope); err != nil || len(activityEnvelope) != 1 ||
		!bytes.Equal(activities[0].RawJSON(), activityEnvelope[0]) {
		return fmt.Errorf("getAccountActivitiesByActivityType oneOf operation proof lost raw activity: %w", err)
	}
	_ = activityResponse.Body.Close()
	r.cases = append(r.cases, CaseRecord{
		ID: "WIRE-TRANSPORT-ONEOF-ACCOUNT-ACTIVITY", Kind: "transport", Behavior: "oneof-overlap", API: "trading", OperationID: "getAccountActivitiesByActivityType",
		GeneratedMethod: "AccountActivitiesAPIService.GetAccountActivitiesByActivityType", Fixture: json.RawMessage(activityBody),
		Assertions: []string{"actual generated operation invoked", "method, path, and auth serialized", "FILL overlapping oneOf decoded", "raw activity retained", "no facade conversion"},
		Status:     "pass", Observation: map[string]interface{}{"capture": tradingCapture, "matches": activities[0].MatchedSchemas(), "ambiguous": activities[0].IsAmbiguous()},
	})

	tradingTransport.fixture = responseFixture{Status: http.StatusNoContent, ContentType: "application/json", Body: nil}
	emptyResponse, err := tradingClient.OrdersAPI.DeleteOrderByOrderID(tradingCtx, "order-id").Execute()
	if err != nil {
		return fmt.Errorf("no-content fixture failed: %w", err)
	}
	if emptyResponse == nil || emptyResponse.StatusCode != http.StatusNoContent {
		return fmt.Errorf("no-content fixture failed: response=%v", emptyResponse)
	}
	_ = emptyResponse.Body.Close()
	r.cases = append(r.cases, CaseRecord{
		ID: "WIRE-TRANSPORT-NO-CONTENT", Kind: "transport", Behavior: "no-content", API: "trading", OperationID: "deleteOrderByOrderID",
		GeneratedMethod: "OrdersAPIService.DeleteOrderByOrderID", Fixture: http.StatusNoContent,
		Assertions: []string{"no-content status retained", "nil error returned"}, Status: "pass", Observation: tradingCapture,
	})

	errorBody := []byte(`{"code":42210000,"message":"literal wire error"}`)
	tradingTransport.fixture = responseFixture{Status: http.StatusUnprocessableEntity, ContentType: "application/problem+json", Body: errorBody}
	_, errorResponse, err := tradingClient.AccountsAPI.GetAccount(tradingCtx).Execute()
	var generic *trading.GenericOpenAPIError
	if !errors.As(err, &generic) || generic == nil || errorResponse == nil {
		var body []byte
		if generic != nil {
			body = generic.Body()
		}
		return fmt.Errorf("GenericOpenAPIError raw body lost: type=%T body=%q response=%v", err, body, errorResponse)
	}
	if err := assertResponseStatus(errorResponse, http.StatusUnprocessableEntity); err != nil {
		return err
	}
	if err := assertResponseMedia(errorResponse, "application/problem+json"); err != nil {
		return err
	}
	if err := assertResponseBody(generic.Body(), errorBody); err != nil {
		return fmt.Errorf("GenericOpenAPIError raw body lost: %w", err)
	}
	_ = errorResponse.Body.Close()
	r.cases = append(r.cases, CaseRecord{
		ID: "WIRE-TRANSPORT-GENERIC-ERROR", Kind: "transport", Behavior: "generic-openapi-error", API: "trading", OperationID: "getAccount",
		GeneratedMethod: "AccountsAPIService.GetAccount", Fixture: json.RawMessage(errorBody),
		Assertions: []string{"error content type accepted as raw error", "GenericOpenAPIError returned", "raw body exact", "response returned"},
		Status:     "pass", Observation: map[string]interface{}{"error_type": errorTypeName(err), "body": string(errorBody), "status": errorResponse.StatusCode},
	})

	marketCapture := capture{}
	marketTransport := &scriptedTransport{
		fixture: responseFixture{
			Status: http.StatusOK, ContentType: "image/png", Body: []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a},
			Headers: http.Header{"X-RateLimit-Remaining": []string{"199"}},
		},
		capture: &marketCapture,
	}
	marketCfg := marketdata.NewConfiguration()
	marketCfg.HTTPClient = &http.Client{Transport: marketTransport, CheckRedirect: rejectRedirect}
	marketCfg.Servers = marketdata.ServerConfigurations{{URL: "https://wire.invalid"}}
	marketClient := marketdata.NewAPIClient(marketCfg)
	marketCtx := context.WithValue(context.Background(), marketdata.ContextAPIKeys, map[string]marketdata.APIKey{
		"apiKey": {Key: "wire-nonproduction-key"}, "apiSecret": {Key: "wire-nonproduction-secret"},
	})
	logo, logoResponse, err := marketClient.LogosAPI.Logos(marketCtx, "AAPL").Execute()
	if err != nil {
		return fmt.Errorf("binary logo fixture failed: %w", err)
	}
	if logoResponse == nil || !bytes.Equal([]byte(logo), marketTransport.fixture.Body) ||
		headerValueFold(logoResponse.Header, "X-RateLimit-Remaining") != "199" {
		return fmt.Errorf("binary logo fixture failed: bytes=%x response=%v", []byte(logo), logoResponse)
	}
	_ = logoResponse.Body.Close()
	r.cases = append(r.cases, CaseRecord{
		ID: "WIRE-TRANSPORT-BINARY-LOGO", Kind: "transport", Behavior: "binary-logo", API: "market_data", OperationID: "Logos",
		GeneratedMethod: "LogosAPIService.Logos", Fixture: "89504e470d0a1a0a",
		Assertions: []string{
			"image/png selected", "binary bytes exact", "typed string result retained",
			"spec-declared X-RateLimit-Remaining header retained",
		}, Status: "pass",
		Observation: map[string]interface{}{
			"capture": marketCapture, "result_hex": fmt.Sprintf("%x", []byte(logo)),
			"response_header": headerValueFold(logoResponse.Header, "X-RateLimit-Remaining"),
		},
	})

	marketTransport.fixture = responseFixture{
		Status: http.StatusBadRequest, ContentType: "text/plain; charset=utf-8", Body: []byte("literal non-json error"),
	}
	basicCtx := context.WithValue(context.Background(), marketdata.ContextBasicAuth, marketdata.BasicAuth{
		UserName: "wire-basic-user", Password: "wire-basic-password",
	})
	_, basicResponse, basicErr := marketClient.LogosAPI.Logos(basicCtx, "AAPL").Execute()
	if basicErr == nil {
		return fmt.Errorf("market data BasicAuth operation coverage returned nil error: response=%v capture=%v",
			basicResponse, marketCapture)
	}
	if basicResponse == nil ||
		headerValueFold(marketTransport.rawHeaders, "Authorization") != "Basic d2lyZS1iYXNpYy11c2VyOndpcmUtYmFzaWMtcGFzc3dvcmQ=" ||
		headerValueFold(marketTransport.rawHeaders, "APCA-API-KEY-ID") != "" ||
		headerValueFold(marketTransport.rawHeaders, "APCA-API-SECRET-KEY") != "" {
		return fmt.Errorf("market data BasicAuth operation coverage failed: response=%v capture=%v err=%w",
			basicResponse, marketCapture, basicErr)
	}
	_ = basicResponse.Body.Close()
	const wantBasicErrorBody = "literal non-json error"
	basicBody, ok := genericBody(basicErr)
	if !ok || string(basicBody) != wantBasicErrorBody {
		return fmt.Errorf("market data BasicAuth non-JSON error body lost: %q", basicBody)
	}
	r.cases = append(r.cases, CaseRecord{
		ID: "WIRE-TRANSPORT-MARKETDATA-BASIC-AUTH", Kind: "transport", Behavior: "basic-auth-non-json-error",
		API: "market_data", OperationID: "Logos", GeneratedMethod: "LogosAPIService.Logos",
		Fixture: map[string]interface{}{
			"auth_alternative": "BasicAuth", "content_type": "text/plain; charset=utf-8",
			"body": wantBasicErrorBody,
		},
		Assertions: []string{
			"actual generated operation executed", "Basic Authorization header exact",
			"API key headers absent", "non-JSON error body exact", "returned response retained",
		},
		Status: "pass", Observation: map[string]interface{}{
			"capture": marketCapture, "error_type": errorTypeName(basicErr), "error_body": wantBasicErrorBody,
		},
	})

	postCapture := capture{}
	postTransport := &scriptedTransport{fixture: responseFixture{Status: http.StatusOK, ContentType: "application/json", Body: []byte(`{}`)}, capture: &postCapture}
	tradingCfg.HTTPClient = &http.Client{Transport: postTransport, CheckRedirect: rejectRedirect}
	tradingClient = trading.NewAPIClient(tradingCfg)
	postBody := trading.NewCreateOrderRequest(trading.TIMEINFORCE_DAY, trading.ORDERTYPE_MARKET)
	postBody.SetSymbol("AAPL")
	postBody.SetQty("1")
	expectedPostBody := []byte("{\"qty\":\"1\",\"symbol\":\"AAPL\",\"time_in_force\":\"day\",\"type\":\"market\"}\n")
	_, postResponse, err := tradingClient.OrdersAPI.PostOrder(tradingCtx).CreateOrderRequest(*postBody).Execute()
	if err != nil || postResponse == nil {
		return fmt.Errorf("JSON request body fixture failed: %w", err)
	}
	_ = postResponse.Body.Close()
	if err := assertRequestCaptureEqual(postCapture, postTransport.rawHeaders, requestCaptureExpectation{
		Method: http.MethodPost, Path: "/v2/orders", Body: expectedPostBody, ReplayBody: expectedPostBody,
		Headers: http.Header{"Content-Type": []string{"application/json"}},
	}); err != nil {
		return err
	}
	r.cases = append(r.cases, CaseRecord{
		ID: "WIRE-TRANSPORT-JSON-BODY", Kind: "transport", Behavior: "json-request-body", API: "trading", OperationID: "postOrder",
		GeneratedMethod: "OrdersAPIService.PostOrder", Fixture: json.RawMessage(postCapture.Body),
		Assertions: []string{"POST method exact", "application/json request media", "request bytes replayable", "typed success decoded"}, Status: "pass",
		Observation: postCapture,
	})
	return nil
}

func rejectRedirect(*http.Request, []*http.Request) error {
	return errors.New("redirects disabled by Wire")
}

func (r *runner) runTransportCoverage() error {
	for _, op := range sortedOperations(r.operations) {
		if op.OperationID == "SubscribeToCorporateActionsEventsSSE" || op.OperationID == "subscribeToActivitiesSSE" {
			r.cases = append(r.cases, CaseRecord{
				ID:   operationCoverageID("WIRE-ADR6-OPERATION-", op),
				Kind: "adr6-not-applicable", Behavior: "sse-not-executed", API: op.API,
				OperationID: op.OperationID, GeneratedMethod: op.Service + "." + op.BuilderMethod,
				Fixture: map[string]interface{}{"adr": "ADR6", "executed_transport_calls": 0},
				Assertions: []string{
					"independent spec media is text/event-stream", "ADR6 marks generated SSE execution not applicable",
					"no scripted transport call executed",
				},
				Status: "not-applicable", Observation: map[string]interface{}{"executed": false},
			})
			continue
		}
		c, rawHeaders, results, err := executeOperation(op, parameter{}, nil, responseFixture{
			Status: http.StatusBadRequest, ContentType: "application/json", Body: []byte(`{"code":"service-coverage"}`),
		})
		if err != nil {
			return fmt.Errorf("service transport %s.%s: %w", op.API, op.Service, err)
		}
		if err := r.assertSpecLiteral(op, c); err != nil {
			return fmt.Errorf("service transport %s: %w", op.Service, err)
		}
		if headerValueFold(rawHeaders, "APCA-API-KEY-ID") != "wire-nonproduction-key" || headerValueFold(rawHeaders, "APCA-API-SECRET-KEY") != "wire-nonproduction-secret" {
			return fmt.Errorf("service transport %s auth mismatch: %v", op.Service, c.PresentHeaders)
		}
		resultResponse := findHTTPResponse(results)
		if resultResponse == nil || findError(results) == nil {
			return fmt.Errorf("service transport %s did not return response and error", op.Service)
		}
		_ = resultResponse.Body.Close()
		r.cases = append(r.cases, CaseRecord{
			ID:   operationCoverageID("WIRE-OPERATION-", op),
			Kind: "transport-operation", Behavior: "operation", API: op.API, OperationID: op.OperationID, GeneratedMethod: op.Service + "." + op.BuilderMethod,
			Fixture: map[string]interface{}{
				"method": r.specLiterals[op.API+"."+op.OperationID].Method,
				"path":   r.specLiterals[op.API+"."+op.OperationID].Path,
				"status": 400,
			},
			Assertions: []string{"generated operation executed", "literal spec method exact", "literal path shape exact", "fixed auth captured", "error response returned"},
			Status:     "pass", Observation: c,
		})
	}

	selections := []struct {
		key, api, operationID, parameterName, reason string
		fixture                                      interface{}
		execute                                      bool
	}{
		{"query/form/scalar", "market_data", "CorporateActions", "cusips", "optional scalar query representative", "wire-param", true},
		{"query/form/csv", "market_data", "StockBarSingle", "adjustment", "CSV query representative", []interface{}{"raw", "split"}, true},
		{"query/form/multi", "trading", "getAllOrders", "asset_class", "repeated multi query representative", []interface{}{"us_equity", "crypto"}, true},
		{"path/simple/scalar", "market_data", "CryptoBars", "loc", "required simple path representative", "us", true},
		{"header/simple/scalar", "market_data", "SubscribeToCorporateActionsEventsSSE", "Last-Event-Id", "only header parameter is ADR6 SSE", "event-1", false},
	}
	for _, selection := range selections {
		op, ok := r.operationByID(selection.api, selection.operationID)
		if !ok {
			return fmt.Errorf("selected parameter operation %s.%s missing", selection.api, selection.operationID)
		}
		var selected parameter
		for _, candidate := range op.Parameters {
			if candidate.Name == selection.parameterName {
				selected = candidate
				break
			}
		}
		if selected.Name == "" {
			return fmt.Errorf("selected parameter %s missing from %s", selection.parameterName, selection.operationID)
		}
		if !selection.execute {
			r.cases = append(r.cases, CaseRecord{
				ID: "WIRE-ADR6-PARAM-HEADER-SIMPLE-SCALAR", Kind: "adr6-not-applicable",
				Behavior: selection.key, API: selection.api, OperationID: selection.operationID,
				GeneratedMethod: op.Service + "." + op.BuilderMethod,
				Fixture:         map[string]interface{}{"reason": selection.reason, "executed_transport_calls": 0},
				Assertions:      []string{"exact specification and generated parameter selected", "ADR6 SSE operation not executed"},
				Status:          "not-applicable", Observation: map[string]interface{}{"executed": false},
			})
			continue
		}
		c, rawHeaders, results, err := executeOperation(op, selected, selection.fixture, responseFixture{
			Status: 400, ContentType: "application/json", Body: []byte(`{}`),
		})
		if err != nil {
			return fmt.Errorf("selected parameter %s execution: %w", selection.key, err)
		}
		if err := assertCapturedParameter(c, rawHeaders, selected, selection.fixture); err != nil {
			return fmt.Errorf("selected parameter %s assertion: %w", selection.key, err)
		}
		if response := findHTTPResponse(results); response != nil {
			_ = response.Body.Close()
		} else {
			return fmt.Errorf("selected parameter %s returned no response", selection.key)
		}
		r.cases = append(r.cases, CaseRecord{
			ID:   "WIRE-PARAM-" + strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(selection.key, "/", "-"), "_", "-")),
			Kind: "transport-parameter", Behavior: selection.key, API: op.API, OperationID: op.OperationID,
			GeneratedMethod: op.Service + "." + op.BuilderMethod,
			Fixture: map[string]interface{}{
				"location": selected.In, "style": selected.Style,
				"collection_format": selected.GeneratedCollectionFormat,
				"value":             selection.fixture, "representative_reason": selection.reason,
			},
			Assertions: []string{
				"explicit specification operation and generated parameter selected", "actual generated operation executed",
				"parameter location, style, collection format, and value matched",
			},
			Status: "pass", Observation: c,
		})
	}
	return nil
}

func operationCoverageID(prefix string, op operation) string {
	identity := op.API + "-" + op.Service + "-" + op.OperationID
	return prefix + strings.ToUpper(strings.NewReplacer("_", "-", ".", "-").Replace(identity))
}

func headerValueFold(header http.Header, name string) string {
	for key, values := range header {
		if strings.EqualFold(key, name) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}

func literalPathShape(specPath, actual string) string {
	specParts := strings.Split(specPath, "/")
	actualParts := strings.Split(actual, "/")
	if len(specParts) != len(actualParts) {
		return ""
	}
	for i, part := range specParts {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			actualParts[i] = part
		}
	}
	return strings.Join(actualParts, "/")
}

type mutationResult struct {
	ID                 string `json:"id"`
	Kind               string `json:"kind"`
	Status             string `json:"status"`
	Detector           string `json:"detector"`
	AppliedInputSHA256 string `json:"applied_input_sha256"`
	Reason             string `json:"reason"`
}

func (r *runner) runMutations() ([]mutationResult, error) {
	source, err := r.qualifySourceMutations()
	if err != nil {
		return nil, err
	}
	oracles, err := r.qualifyOracleMutations()
	if err != nil {
		return nil, err
	}
	adr6, err := r.qualifyADR6Mutations()
	if err != nil {
		return nil, err
	}
	return append(append(source, oracles...), adr6...), nil
}

func (r *runner) qualifyOracleMutations() ([]mutationResult, error) {
	type oracle struct {
		id, detector string
		run          func() ([]byte, error)
	}
	oracles := []oracle{
		{"WIRE-ORACLE-REQUEST-CAPTURE", "request capture mismatch: method", func() ([]byte, error) {
			mutated := capture{
				Method: "POST", Path: "/v2/orders", RawQuery: "a=1&b=2",
				Body: []byte(`{"qty":"1"}`), ReplayBody: []byte(`{"qty":"1"}`),
			}
			mutated.Method = "GET"
			err := assertRequestCaptureEqual(mutated, nil, requestCaptureExpectation{
				Method: "POST", Path: "/v2/orders", RawQuery: "a=1&b=2",
				Body: []byte(`{"qty":"1"}`), ReplayBody: []byte(`{"qty":"1"}`),
			})
			return mustJSON(map[string]interface{}{"method": mutated.Method, "path": mutated.Path}), err
		}},
		{"WIRE-ORACLE-RESPONSE-STATUS", "response status mismatch", func() ([]byte, error) {
			mutated := &http.Response{StatusCode: http.StatusCreated}
			return mustJSON(map[string]int{"status": mutated.StatusCode}), assertResponseStatus(mutated, http.StatusOK)
		}},
		{"WIRE-ORACLE-RESPONSE-MEDIA", "response media mismatch", func() ([]byte, error) {
			mutated := &http.Response{Header: http.Header{"Content-Type": []string{"text/plain"}}}
			return mustJSON(map[string]string{"content_type": mutated.Header.Get("Content-Type")}),
				assertResponseMedia(mutated, "application/json")
		}},
		{"WIRE-ORACLE-RESPONSE-BODY", "response body mismatch", func() ([]byte, error) {
			mutated := []byte(`{"mutated":true}`)
			return mutated, assertResponseBody(mutated, []byte(`{"ok":true}`))
		}},
		{"WIRE-ORACLE-CASE-ID", "mandatory case ID set mismatch", func() ([]byte, error) {
			expected := make([]string, 0, len(r.requirements))
			for _, requirement := range r.requirements {
				expected = append(expected, requirement.ID)
			}
			mutated := append([]string(nil), expected[1:]...)
			return mustJSON(mutated), assertExactStringSet("mandatory case ID", mutated, expected)
		}},
		{"WIRE-ORACLE-ASSERTION-BRANCH", "expected non-nil empty collection", func() ([]byte, error) {
			mutated := map[string]interface{}{"nil": true, "length": 0}
			return mustJSON(mutated), assertModelState("nullable-collection-empty", mutated, json.RawMessage("[]"))
		}},
	}
	results := make([]mutationResult, 0, len(oracles))
	for _, candidate := range oracles {
		proof, err := candidate.run()
		if !detectorMatches(err, candidate.detector) {
			return nil, fmt.Errorf("%s oracle mutant used wrong detector %q: %w",
				candidate.id, candidate.detector, err)
		}
		results = append(results, mutationResult{
			ID: candidate.id, Kind: "oracle", Status: "killed",
			Detector: candidate.detector, AppliedInputSHA256: digest(proof), Reason: err.Error(),
		})
	}
	return results, nil
}

func (r *runner) qualifyADR6Mutations() ([]mutationResult, error) {
	keys := make([]string, 0, len(r.adr6Proofs))
	for key := range r.adr6Proofs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	adr6DeltaCases := 0
	for _, c := range r.cases {
		if c.Kind == "adr6-not-applicable" && c.DeltaID != "" {
			adr6DeltaCases++
		}
	}
	if len(keys) == 0 || len(keys) != adr6DeltaCases {
		return nil, fmt.Errorf("ADR6 proof count = %d, want %d (> 0)", len(keys), adr6DeltaCases)
	}
	base := r.adr6Proofs[keys[0]]
	d := r.deltas[base.DeltaID]
	targetRef, _, err := componentTarget(d.SchemaIdentity)
	if err != nil {
		return nil, err
	}
	restOperation := ""
	for _, operation := range base.ConsideredSpec {
		if !containsString(base.SpecReachable, operation.OperationID) {
			restOperation = operation.OperationID
			break
		}
	}
	if restOperation == "" {
		return nil, errors.New("ADR6 mutant has no REST operation target")
	}
	type candidate struct {
		id, detector string
		run          func() (adr6ReachabilityProof, error)
	}
	const mismatchDetector = "ADR6 spec/mapping reachable channel set mismatch"
	candidates := []candidate{
		{
			id: "WIRE-ADR6-SPEC-REST-PARAMETER", detector: mismatchDetector,
			run: func() (adr6ReachabilityProof, error) {
				document, cloneErr := cloneSpecDocument(r.specDocuments[d.API])
				if cloneErr != nil {
					return adr6ReachabilityProof{}, cloneErr
				}
				if mutateErr := addSpecParameterMutation(&document, restOperation, targetRef); mutateErr != nil {
					return adr6ReachabilityProof{}, mutateErr
				}
				return buildADR6ReachabilityProof(d, document, r.operations)
			},
		},
		{
			id: "WIRE-ADR6-SPEC-REST-RESPONSE-HEADER", detector: mismatchDetector,
			run: func() (adr6ReachabilityProof, error) {
				document, cloneErr := cloneSpecDocument(r.specDocuments[d.API])
				if cloneErr != nil {
					return adr6ReachabilityProof{}, cloneErr
				}
				if mutateErr := addSpecResponseChannelMutation(
					&document, restOperation, targetRef, "response-header", "",
				); mutateErr != nil {
					return adr6ReachabilityProof{}, mutateErr
				}
				return buildADR6ReachabilityProof(d, document, r.operations)
			},
		},
		{
			id: "WIRE-ADR6-MAPPING-ONLY-PARAMETER", detector: mismatchDetector,
			run: func() (adr6ReachabilityProof, error) {
				operations, cloneErr := cloneOperations(r.operations)
				if cloneErr != nil {
					return adr6ReachabilityProof{}, cloneErr
				}
				if mutateErr := addMappingParameterMutation(
					operations, d.API, restOperation, targetRef,
				); mutateErr != nil {
					return adr6ReachabilityProof{}, mutateErr
				}
				return buildADR6ReachabilityProof(d, r.specDocuments[d.API], operations)
			},
		},
		{
			id: "WIRE-ADR6-MAPPING-ONLY-RESPONSE-HEADER", detector: mismatchDetector,
			run: func() (adr6ReachabilityProof, error) {
				operations, cloneErr := cloneOperations(r.operations)
				if cloneErr != nil {
					return adr6ReachabilityProof{}, cloneErr
				}
				if mutateErr := addMappingResponseMutation(
					operations, d.API, restOperation, targetRef, "response-header", "",
				); mutateErr != nil {
					return adr6ReachabilityProof{}, mutateErr
				}
				return buildADR6ReachabilityProof(d, r.specDocuments[d.API], operations)
			},
		},
		{
			id: "WIRE-ADR6-SPEC-REST-RESPONSE-MEDIA", detector: "ADR6 non-SSE channel reachability detected",
			run: func() (adr6ReachabilityProof, error) {
				document, cloneErr := cloneSpecDocument(r.specDocuments[d.API])
				if cloneErr != nil {
					return adr6ReachabilityProof{}, cloneErr
				}
				operations, cloneErr := cloneOperations(r.operations)
				if cloneErr != nil {
					return adr6ReachabilityProof{}, cloneErr
				}
				if mutateErr := addSpecResponseChannelMutation(
					&document, restOperation, targetRef, "response-media", "application/json",
				); mutateErr != nil {
					return adr6ReachabilityProof{}, mutateErr
				}
				if mutateErr := addMappingResponseMutation(
					operations, d.API, restOperation, targetRef, "response-media", "application/json",
				); mutateErr != nil {
					return adr6ReachabilityProof{}, mutateErr
				}
				return buildADR6ReachabilityProof(d, document, operations)
			},
		},
		{
			id: "WIRE-ADR6-SPEC-SECOND-SSE", detector: "ADR6 multiple operation reachability detected",
			run: func() (adr6ReachabilityProof, error) {
				document, cloneErr := cloneSpecDocument(r.specDocuments[d.API])
				if cloneErr != nil {
					return adr6ReachabilityProof{}, cloneErr
				}
				operations, cloneErr := cloneOperations(r.operations)
				if cloneErr != nil {
					return adr6ReachabilityProof{}, cloneErr
				}
				if mutateErr := addSpecResponseChannelMutation(
					&document, restOperation, targetRef, "response-media", "text/event-stream",
				); mutateErr != nil {
					return adr6ReachabilityProof{}, mutateErr
				}
				if mutateErr := addMappingResponseMutation(
					operations, d.API, restOperation, targetRef, "response-media", "text/event-stream",
				); mutateErr != nil {
					return adr6ReachabilityProof{}, mutateErr
				}
				return buildADR6ReachabilityProof(d, document, operations)
			},
		},
	}
	results := make([]mutationResult, 0, len(candidates))
	for _, candidate := range candidates {
		mutated, runErr := candidate.run()
		if runErr != nil {
			return nil, runErr
		}
		detectorErr := assertADR6UniqueReachability(mutated)
		if detectorErr == nil {
			return nil, fmt.Errorf("%s did not fail with detector %q", candidate.id, candidate.detector)
		}
		if !detectorMatches(detectorErr, candidate.detector) {
			return nil, fmt.Errorf("%s used wrong detector %q: %w",
				candidate.id, candidate.detector, detectorErr)
		}
		proof, marshalErr := canonicalJSON(mutated)
		if marshalErr != nil {
			return nil, marshalErr
		}
		results = append(results, mutationResult{
			ID: candidate.id, Kind: "adr6-oracle", Status: "killed",
			Detector: candidate.detector, AppliedInputSHA256: digest(proof), Reason: detectorErr.Error(),
		})
	}
	return results, nil
}

func (r *runner) artifacts(mutations []mutationResult) ([]Artifact, error) {
	sort.Slice(r.cases, func(i, j int) bool { return r.cases[i].ID < r.cases[j].ID })
	mandatory := 0
	integrations := 0
	adr6 := 0
	adr6Delta := 0
	passed := 0
	for _, c := range r.cases {
		if c.Kind == "mandatory-semantic" {
			mandatory++
		}
		if c.Kind == "delta-operation-integration" {
			integrations++
		}
		if c.Kind == "adr6-not-applicable" {
			adr6++
			if c.DeltaID != "" {
				adr6Delta++
			}
		}
		if c.Status == "pass" {
			passed++
		} else if c.Kind != "adr6-not-applicable" || c.Status != "not-applicable" {
			return nil, fmt.Errorf("case %s is not passing", c.ID)
		}
	}
	if mandatory == 0 || mandatory != len(r.requirements) {
		return nil, fmt.Errorf("mandatory case count %d, want %d", mandatory, len(r.requirements))
	}
	if integrations == 0 || adr6Delta != len(r.adr6Proofs) || integrations+adr6Delta != len(r.deltas) {
		return nil, fmt.Errorf(
			"operation qualification count inconsistent: integrations=%d adr6=%d adr6_proofs=%d deltas=%d",
			integrations, adr6Delta, len(r.adr6Proofs), len(r.deltas),
		)
	}
	if os.Getenv("WIRE_MUTATION_PROBE") != "1" &&
		(countMutants(mutations, "source-producer") != len(sourceMutations()) ||
			countMutants(mutations, "oracle") == 0 || countMutants(mutations, "adr6-oracle") == 0) {
		return nil, fmt.Errorf(
			"mutation qualification count inconsistent: producer=%d (want %d) oracle=%d adr6=%d",
			countMutants(mutations, "source-producer"), len(sourceMutations()),
			countMutants(mutations, "oracle"), countMutants(mutations, "adr6-oracle"),
		)
	}
	decoderData, err := buildDecoderQualification()
	if err != nil {
		return nil, err
	}

	registry := make([]map[string]string, 0, len(r.deltas))
	observations := make([]map[string]interface{}, 0, len(r.deltas))
	for _, d := range r.deltas {
		path := d.EvidencePaths[0]
		entry := map[string]string{
			"delta_id": d.ID, "api": d.API, "schema_identity": d.SchemaIdentity,
			"generated_type": d.GeneratedType, "generated_field": path[len(path)-1].GoField,
		}
		if !strings.HasPrefix(d.SchemaIdentity, "inline:") {
			entry["registry_type"] = d.API + "." + path[0].GoType
			modelType := modelTypes[entry["registry_type"]]
			entry["reflect_package_path"] = modelType.PkgPath()
			entry["reflect_type_name"] = modelType.Name()
			entry["reflect_field_path"] = path[0].GoType + "." + path[len(path)-1].GoField
			entry["reflect_json_path"] = path[len(path)-1].JSONName
		} else {
			entry["generated_operation"] = path[0].Detail
		}
		registry = append(registry, entry)
		var ids []string
		var behavior []interface{}
		var integrationID string
		var integrationStatus string
		var integrationProof interface{}
		for _, c := range r.cases {
			if c.DeltaID == d.ID && c.Kind == "mandatory-semantic" {
				ids = append(ids, c.ID)
				behavior = append(behavior, c.Observation)
			} else if c.DeltaID == d.ID &&
				(c.Kind == "delta-operation-integration" || c.Kind == "adr6-not-applicable") {
				integrationID = c.ID
				integrationStatus = c.Status
				integrationProof = c.Observation
			}
		}
		if err := assertExactStringSet("delta "+d.ID+" requirement ID", ids, d.RequirementIDs); err != nil {
			return nil, err
		}
		observations = append(observations, map[string]interface{}{
			"delta_id": d.ID, "family": d.Family, "runtime_status": "observed-pass",
			"requirement_ids":               ids,
			"operation_integration_case_id": integrationID, "operation_integration_status": integrationStatus,
			"operation_integration_proof": integrationProof,
			"observed_behavior":           behavior,
		})
	}
	sort.Slice(registry, func(i, j int) bool { return registry[i]["delta_id"] < registry[j]["delta_id"] })
	sort.Slice(observations, func(i, j int) bool {
		leftDelta, _ := observations[i]["delta_id"].(string)
		rightDelta, _ := observations[j]["delta_id"].(string)
		return leftDelta < rightDelta
	})

	registrySource, err := os.ReadFile(r.repo + "/tools/generated-sdk/wire/registry.go")
	if err != nil {
		return nil, err
	}
	registryData, err := canonicalJSON(map[string]interface{}{
		"schema_version": 1, "entry_count": len(registry),
		"registry_source_sha256": digest(registrySource), "entries": registry,
	})
	if err != nil {
		return nil, err
	}
	manifestData, err := canonicalJSON(map[string]interface{}{
		"schema_version": 1, "status": "pass", "mandatory_case_count": mandatory,
		"delta_operation_integrations": integrations,
		"adr6_delta_not_applicable":    adr6Delta, "adr6_total_not_applicable": adr6,
		"total_case_count": len(r.cases), "registry_sha256": digest(registryData), "cases": r.cases,
	})
	if err != nil {
		return nil, err
	}
	adr6Counts := summarizeADR6Reachability(r.adr6Proofs)
	deltasData, err := canonicalJSON(map[string]interface{}{
		"schema_version": 1, "status": "pass", "entry_count": len(observations),
		"entries": observations,
	})
	if err != nil {
		return nil, err
	}
	mutationData, err := canonicalJSON(map[string]interface{}{
		"schema_version": 1, "status": "pass", "mutant_count": len(mutations),
		"producer_mutants":    countMutants(mutations, "source-producer"),
		"oracle_mutants":      countMutants(mutations, "oracle"),
		"adr6_oracle_mutants": countMutants(mutations, "adr6-oracle"),
		"killed":              len(mutations), "survived": 0, "invalid": 0, "mutants": mutations,
	})
	if err != nil {
		return nil, err
	}
	buildResults := func(publisherSHA256 string) ([]byte, error) {
		return canonicalJSON(map[string]interface{}{
			"schema_version": 1, "status": "pass",
			"blocking_reasons": []string{},
			"mandatory":        map[string]int{"executed": mandatory, "passed": mandatory, "failed": 0},
			"operation_integrations": map[string]int{
				"required": len(r.deltas), "executed": integrations,
				"adr6_not_applicable": adr6Delta, "accepted": integrations + adr6Delta, "missing": 0,
			},
			"adr6_reachability": adr6Counts,
			"total":             map[string]int{"executed": len(r.cases), "passed": passed, "not_applicable": adr6},
			"by_kind":           sortedCounts(r.cases, func(c CaseRecord) string { return c.Kind }),
			"by_family":         sortedCounts(r.cases, func(c CaseRecord) string { return c.Family }),
			"by_behavior":       sortedCounts(r.cases, func(c CaseRecord) string { return c.Behavior }),
			"by_service": sortedCounts(r.cases, func(c CaseRecord) string {
				if c.Kind != "transport-operation" {
					return ""
				}
				return strings.SplitN(c.GeneratedMethod, ".", 2)[0]
			}),
			"by_api": sortedCounts(r.cases, func(c CaseRecord) string {
				if c.API == "" {
					return "shared"
				}
				return c.API
			}),
			"case_manifest_sha256":           digest(manifestData),
			"decoder_qualification_sha256":   digest(decoderData),
			"publisher_qualification_sha256": publisherSHA256,
		})
	}
	proofResults, err := buildResults(publisherProofPlaceholder)
	if err != nil {
		return nil, err
	}
	// Break the report/results digest cycle with fixed proof bytes, then rerun
	// qualification over the final seven paths and bytes below.
	provisional := []Artifact{
		{"tools/generated-sdk/evidence/wire/registry.json", registryData},
		{"tools/generated-sdk/evidence/wire/case-manifest.json", manifestData},
		{"tools/generated-sdk/evidence/wire/results.json", proofResults},
		{"tools/generated-sdk/evidence/wire/delta-observations.json", deltasData},
		{"tools/generated-sdk/evidence/checks/wire-mutations.json", mutationData},
		{decoderReportPath, decoderData},
		{publisherReportPath, []byte(publisherProofPlaceholder)},
	}
	publisherData, err := buildPublisherQualification(provisional)
	if err != nil {
		return nil, err
	}
	resultsData, err := buildResults(digest(publisherData))
	if err != nil {
		return nil, err
	}
	artifacts := []Artifact{
		{"tools/generated-sdk/evidence/wire/registry.json", registryData},
		{"tools/generated-sdk/evidence/wire/case-manifest.json", manifestData},
		{"tools/generated-sdk/evidence/wire/results.json", resultsData},
		{"tools/generated-sdk/evidence/wire/delta-observations.json", deltasData},
		{"tools/generated-sdk/evidence/checks/wire-mutations.json", mutationData},
		{decoderReportPath, decoderData},
		{publisherReportPath, publisherData},
	}
	actualPublisherData, err := buildPublisherQualification(artifacts)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(actualPublisherData, publisherData) {
		return nil, errors.New("publisher qualification fixed-point proof changed for actual artifacts")
	}
	for _, artifact := range artifacts {
		if err := validateArtifactContract(artifact.Path, artifact.Data); err != nil {
			return nil, err
		}
	}
	return artifacts, nil
}

func countMutants(mutations []mutationResult, kind string) int {
	count := 0
	for _, mutation := range mutations {
		if mutation.Kind == kind {
			count++
		}
	}
	return count
}

func summarizeADR6Reachability(proofs map[string]adr6ReachabilityProof) adr6ReachabilityCounts {
	result := adr6ReachabilityCounts{
		DeltaCount: len(proofs), ReachableByOperation: map[string]int{},
	}
	for _, proof := range proofs {
		result.SpecOperationsConsidered += len(proof.ConsideredSpec)
		result.MappingOperationsConsidered += len(proof.ConsideredMapping)
		if proof.ReachableChannelSetsEqual {
			result.EqualChannelSets++
		}
		for _, operation := range proof.ConsideredSpec {
			result.SpecChannelsConsidered += len(operation.ConsideredChannels)
			result.SpecMatchingChannels += len(operation.MatchingChannels)
		}
		for _, operation := range proof.ConsideredMapping {
			result.MappingChannelsConsidered += len(operation.ConsideredChannels)
			result.MappingMatchingChannels += len(operation.MatchingChannels)
		}
		for _, operationID := range proof.SpecReachable {
			result.ReachableByOperation[operationID]++
		}
	}
	return result
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	values := make(map[string]int, len(left))
	for _, value := range left {
		values[value]++
	}
	for _, value := range right {
		values[value]--
	}
	for _, count := range values {
		if count != 0 {
			return false
		}
	}
	return true
}
