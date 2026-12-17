package registry

import (
	"slices"
	"strings"
	"testing"

	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/protocol"
)

func TestRegistryIsCompleteAndPinned(t *testing.T) {
	t.Parallel()
	reg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if reg.SHA256 != RegistrySHA256 {
		t.Fatalf("registry digest is %s", reg.SHA256)
	}
	tradingCount := len(reg.ForAPI(protocol.APITrading))
	dataCount := len(reg.ForAPI(protocol.APIData))
	if tradingCount == 0 || dataCount == 0 || tradingCount+dataCount != len(reg.Operations) {
		t.Fatalf("partition mismatch: trading=%d data=%d total=%d", tradingCount, dataCount, len(reg.Operations))
	}
	for _, id := range []protocol.OperationID{
		"subscribeToActivitiesSSE",
		"SubscribeToCorporateActionsEventsSSE",
	} {
		api := protocol.APITrading
		if strings.HasPrefix(string(id), "Subscribe") {
			api = protocol.APIData
		}
		op, ok := reg.Lookup(api, id)
		if !ok || op.Applicable || op.DecisionID != "ADR6" {
			t.Fatalf("invalid SSE record for %s: %+v", id, op)
		}
	}
	logos, ok := reg.Lookup(protocol.APIData, "Logos")
	if !ok || !logos.BinaryResponse {
		t.Fatalf("Logos BinaryResponse = %+v, ok=%t, want true", logos, ok)
	}
	account, ok := reg.Lookup(protocol.APITrading, "getAccount")
	if !ok || account.BinaryResponse {
		t.Fatalf("getAccount BinaryResponse = %+v, ok=%t, want false", account, ok)
	}
}

func TestOperationsFromInventoryRejectsNonJSONBody(t *testing.T) {
	t.Parallel()
	source := inventory{
		Operations: []inventoryOperation{
			{
				Operation: Operation{
					API:         "trading",
					OperationID: "postExample",
				},
				Bodies: []inventoryBody{
					{
						Body:      Body{Required: true, PublicBinding: "Body"},
						MediaType: "text/plain",
					},
				},
			},
		},
	}
	if _, err := operationsFromInventory(source); err == nil || !strings.Contains(err.Error(), "application/json") {
		t.Fatalf("non-JSON body error = %v, want application/json error", err)
	}
}

func TestOperationsFromInventoryRejectsUnknownAPI(t *testing.T) {
	t.Parallel()
	for _, rawAPI := range []protocol.API{"", "data", "broker", "TRADING"} {
		source := inventory{
			Operations: []inventoryOperation{
				{
					Operation: Operation{
						API:         rawAPI,
						OperationID: "exampleOp",
					},
				},
			},
		}
		if _, err := operationsFromInventory(source); err == nil ||
			!strings.Contains(err.Error(), "unknown inventory API") {
			t.Fatalf("inventory API %q error = %v, want unknown inventory API error", rawAPI, err)
		}
	}
}

func TestInventoryOmissionAndRemapMutationsAreRejected(t *testing.T) {
	for name, mutant := range map[string][]byte{
		"omission": inventoryRaw[:len(inventoryRaw)-1],
		"remap": []byte(strings.Replace(
			string(inventoryRaw),
			`"builder_method": "GetAccount"`,
			`"builder_method": "LegacyClock"`,
			1,
		)),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readInventory(mutant); err == nil {
				t.Fatal("mutated inventory was accepted")
			}
		})
	}
}

func TestSpecificationMetadataIsExact(t *testing.T) {
	t.Parallel()
	if got, ok := SpecVersion(protocol.APITrading); !ok || got == "" || got != TradingSpecVersion {
		t.Fatalf("trading spec version = %q, %v (want %q)", got, ok, TradingSpecVersion)
	}
	if got, ok := SpecVersion(protocol.APIData); !ok || got == "" || got != MarketDataSpecVersion {
		t.Fatalf("data spec version = %q, %v (want %q)", got, ok, MarketDataSpecVersion)
	}
	for path, want := range map[string]string{
		"/v2/account":                       "v2",
		"/v3/calendar/{market}":             "v3",
		"/v1beta3/crypto/{loc}/bars":        "unknown",
		"/v1beta1/events/corporate-actions": "unknown",
	} {
		if got := EndpointVersion(path); got != want {
			t.Fatalf("EndpointVersion(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestReviewedSSEIsScopedByAPI(t *testing.T) {
	t.Parallel()
	if !isReviewedSSE(protocol.APITrading, "subscribeToActivitiesSSE") {
		t.Fatal("expected trading subscribeToActivitiesSSE to be excluded")
	}
	if isReviewedSSE(protocol.APIData, "subscribeToActivitiesSSE") {
		t.Fatal("unexpectedly excluded subscribeToActivitiesSSE under data")
	}
	if !isReviewedSSE(protocol.APIData, "SubscribeToCorporateActionsEventsSSE") {
		t.Fatal("expected data SubscribeToCorporateActionsEventsSSE to be excluded")
	}
	if isReviewedSSE(protocol.APITrading, "SubscribeToCorporateActionsEventsSSE") {
		t.Fatal("unexpectedly excluded SubscribeToCorporateActionsEventsSSE under trading")
	}
}

func TestContentAddressedRegistryIsOrderIndependent(t *testing.T) {
	t.Parallel()
	reg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	reversed := slices.Clone(reg.Operations)
	slices.Reverse(reversed)
	got, err := contentAddressedRegistry(reversed)
	if err != nil {
		t.Fatalf("contentAddressedRegistry(reversed) failed: %v", err)
	}
	if got.SHA256 != reg.SHA256 {
		t.Fatalf("reversed SHA256 = %s, want %s", got.SHA256, reg.SHA256)
	}
}
