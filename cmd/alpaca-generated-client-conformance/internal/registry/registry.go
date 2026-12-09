package registry

import (
	"cmp"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/protocol"
)

// API identifies the API partition inside spec-to-generated.json. Inventory
// records use APITrading ("trading") and APIMarketData ("market_data"), whereas
// CLI flags and wire-protocol envelopes use protocol.APIData ("data").
type API string

const (
	APITrading    API = "trading"
	APIMarketData API = "market_data"
)

const (
	InventorySHA256       = "25a9657d13ba5960936a555c90e46e1870ba9e9a090ef4b09e9c486fdd5d3a03"
	RegistrySHA256        = "44c659f37a60f0b323fab39ad4a9c842dd3bcb6b71d3150395a7280c235dcc38"
	TradingSpecVersion    = "2.0.1"
	MarketDataSpecVersion = "1.1"
	NotApplicableReason   = "generated streaming execution is excluded by reviewed ADR6"
)

//go:embed spec-to-generated.json
var inventoryRaw []byte

type Parameter struct {
	Name          string `json:"name"`
	In            string `json:"in"`
	Required      bool   `json:"required"`
	PublicBinding string `json:"public_binding"`
	BindingType   string `json:"binding_type"`
}

type Body struct {
	Required      bool   `json:"required"`
	PublicBinding string `json:"public_binding"`
}

type operationCore struct {
	API           API                  `json:"api"`
	OperationID   protocol.OperationID `json:"operation_id"`
	Method        string               `json:"method"`
	Path          string               `json:"path"`
	Service       string               `json:"service"`
	BuilderMethod string               `json:"builder_method"`
	ExecuteMethod string               `json:"execute_method"`
	Parameters    []Parameter          `json:"parameters,omitempty"`
}

type Operation struct {
	operationCore
	Body           *Body  `json:"body,omitempty"`
	BinaryResponse bool   `json:"-"`
	Applicable     bool   `json:"applicable"`
	DecisionID     string `json:"decision_id,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

type Registry struct {
	Operations []Operation
	SHA256     string
}

type inventory struct {
	Operations []inventoryOperation `json:"operations"`
	Counts     inventoryCounts      `json:"counts"`
}

type inventoryCounts struct {
	Operations int `json:"operations"`
}

type inventoryOperation struct {
	operationCore
	Bodies    []inventoryBody     `json:"bodies"`
	Responses []inventoryResponse `json:"responses"`
}

type inventoryBody struct {
	Body
	MediaType string `json:"media_type"`
}

type inventoryResponse struct {
	Status string           `json:"status"`
	Media  []inventoryMedia `json:"media"`
}

type inventoryMedia struct {
	MediaType string `json:"media_type"`
}

// FromProtocolAPI translates a CLI/wire-protocol API identifier into the
// corresponding spec-to-generated.json inventory API identifier.
func FromProtocolAPI(api protocol.API) (API, bool) {
	switch api {
	case protocol.APITrading:
		return APITrading, true
	case protocol.APIData:
		return APIMarketData, true
	default:
		return "", false
	}
}

func Load() (Registry, error) {
	source, err := readInventory(inventoryRaw)
	if err != nil {
		return Registry{}, err
	}
	operations, err := operationsFromInventory(source)
	if err != nil {
		return Registry{}, err
	}
	if err := validate(operations, source.Counts.Operations); err != nil {
		return Registry{}, err
	}
	return contentAddressedRegistry(operations)
}

func readInventory(raw []byte) (inventory, error) {
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != InventorySHA256 {
		return inventory{}, fmt.Errorf(
			"generated inventory digest is %s, want %s",
			got,
			InventorySHA256,
		)
	}
	var source inventory
	if err := json.Unmarshal(raw, &source); err != nil {
		return inventory{}, fmt.Errorf("decode generated inventory: %w", err)
	}
	return source, nil
}

func operationsFromInventory(source inventory) ([]Operation, error) {
	operations := make([]Operation, 0, len(source.Operations))
	for _, src := range source.Operations {
		op := Operation{
			operationCore:  src.operationCore,
			BinaryResponse: hasBinarySuccessResponse(src.Responses),
			Applicable:     true,
		}
		if len(src.Bodies) > 1 {
			return nil, fmt.Errorf(
				"%s has %d request bodies",
				src.OperationID,
				len(src.Bodies),
			)
		}
		if len(src.Bodies) == 1 {
			if src.Bodies[0].MediaType != "application/json" {
				return nil, fmt.Errorf(
					"%s request body media is %q, want application/json",
					src.OperationID,
					src.Bodies[0].MediaType,
				)
			}
			body := src.Bodies[0].Body
			op.Body = &body
		}
		if isReviewedSSE(op.API, op.OperationID) {
			op.Applicable = false
			op.DecisionID = "ADR6"
			op.Reason = NotApplicableReason
		}
		operations = append(operations, op)
	}
	return operations, nil
}

func contentAddressedRegistry(operations []Operation) (Registry, error) {
	sorted := slices.Clone(operations)
	slices.SortFunc(sorted, func(a, b Operation) int {
		return cmp.Or(
			cmp.Compare(a.API, b.API),
			cmp.Compare(a.OperationID, b.OperationID),
		)
	})
	canonical, err := json.Marshal(sorted)
	if err != nil {
		return Registry{}, fmt.Errorf("marshal registry: %w", err)
	}
	registrySum := sha256.Sum256(canonical)
	got := hex.EncodeToString(registrySum[:])
	if got != RegistrySHA256 {
		return Registry{}, fmt.Errorf("registry digest is %s, want %s", got, RegistrySHA256)
	}
	return Registry{Operations: sorted, SHA256: got}, nil
}

func (r Registry) ForAPI(api protocol.API) []Operation {
	inventoryAPI, ok := FromProtocolAPI(api)
	if !ok {
		return nil
	}
	var out []Operation
	for _, op := range r.Operations {
		if op.API == inventoryAPI {
			out = append(out, op)
		}
	}
	return out
}

func (r Registry) Lookup(api protocol.API, operationID protocol.OperationID) (Operation, bool) {
	for _, op := range r.ForAPI(api) {
		if op.OperationID == operationID {
			return op, true
		}
	}
	return Operation{}, false
}

func SpecVersion(api protocol.API) (string, bool) {
	switch api {
	case protocol.APITrading:
		return TradingSpecVersion, true
	case protocol.APIData:
		return MarketDataSpecVersion, true
	default:
		return "", false
	}
}

func EndpointVersion(path string) string {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" || strings.Contains(parts[0], "beta") {
		return "unknown"
	}
	return parts[0]
}

type operationKey struct {
	api API
	id  protocol.OperationID
}

func validate(ops []Operation, expectedOperations int) error {
	if expectedOperations <= 0 || len(ops) != expectedOperations {
		return fmt.Errorf("registry has %d operations, want %d", len(ops), expectedOperations)
	}
	counts := map[API]int{
		APITrading:    0,
		APIMarketData: 0,
	}
	seen := map[operationKey]bool{}
	notApplicable := map[operationKey]bool{}
	for _, op := range ops {
		if op.OperationID == "" || op.Service == "" || op.BuilderMethod == "" || op.ExecuteMethod == "" {
			return fmt.Errorf("operation has incomplete generated identity: %+v", op)
		}
		key := operationKey{api: op.API, id: op.OperationID}
		if seen[key] {
			return fmt.Errorf("duplicate operation %s/%s", op.API, op.OperationID)
		}
		seen[key] = true
		counts[op.API]++
		if !op.Applicable {
			notApplicable[key] = true
		}
		if !strings.HasSuffix(op.Service, "APIService") || !strings.HasSuffix(op.ExecuteMethod, "Execute") {
			return fmt.Errorf("invalid generated identity for %s", op.OperationID)
		}
	}
	if counts[APITrading] == 0 || counts[APIMarketData] == 0 || counts[APITrading]+counts[APIMarketData] != len(ops) {
		return fmt.Errorf(
			"registry counts are trading=%d market_data=%d, total=%d",
			counts[APITrading], counts[APIMarketData], len(ops),
		)
	}
	if len(notApplicable) != len(reviewedSSEOperations) {
		return fmt.Errorf("not-applicable set is %v, want exact ADR6 SSE pair", notApplicable)
	}
	for _, required := range reviewedSSEOperations {
		if !notApplicable[required] {
			return fmt.Errorf("not-applicable set is %v, want exact ADR6 SSE pair", notApplicable)
		}
	}
	return nil
}

var (
	reviewedSSEOperations = []operationKey{
		{api: APITrading, id: "subscribeToActivitiesSSE"},
		{api: APIMarketData, id: "SubscribeToCorporateActionsEventsSSE"},
	}
	nonBinaryMediaTypes = []string{"", "application/json", "text/event-stream"}
)

func isReviewedSSE(api API, id protocol.OperationID) bool {
	return slices.Contains(reviewedSSEOperations, operationKey{api: api, id: id})
}

func hasBinarySuccessResponse(responses []inventoryResponse) bool {
	for _, resp := range responses {
		if !strings.HasPrefix(resp.Status, "2") {
			continue
		}
		for _, media := range resp.Media {
			if !slices.Contains(nonBinaryMediaTypes, media.MediaType) {
				return true
			}
		}
	}
	return false
}
