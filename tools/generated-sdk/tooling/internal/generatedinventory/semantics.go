package generatedinventory

import (
	"fmt"
	"sort"
	"strings"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/spec"
)

type SemanticDeltaInventory struct {
	SchemaVersion int             `json:"schema_version"`
	EntryCount    int             `json:"entry_count"`
	FamilyCounts  map[string]int  `json:"family_counts"`
	Entries       []SemanticDelta `json:"entries"`
}

type SemanticDelta struct {
	ID                     string           `json:"id"`
	API                    string           `json:"api"`
	SchemaIdentity         string           `json:"schema_identity"`
	SchemaDigest           string           `json:"schema_digest"`
	Family                 string           `json:"family"`
	EvidencePaths          [][]EvidenceStep `json:"evidence_paths"`
	GeneratedType          string           `json:"generated_type"`
	SpecEnumWireValues     []any            `json:"spec_enum_wire_values,omitempty"`
	GeneratedEnumConstants []any            `json:"generated_enum_constants"`
	UnknownSentinel        any              `json:"unknown_sentinel,omitempty"`
	SpecShape              any              `json:"spec_shape,omitempty"`
	ExpectedStaticBehavior string           `json:"expected_static_behavior"`
	RuntimeRisk            string           `json:"runtime_risk"`
	RequirementIDs         []string         `json:"requirement_ids"`
}

type SemanticRequirementManifest struct {
	SchemaVersion    int                   `json:"schema_version"`
	Source           string                `json:"source"`
	DeltaCount       int                   `json:"delta_count"`
	RequirementCount int                   `json:"requirement_count"`
	Requirements     []SemanticRequirement `json:"requirements"`
	ClosurePolicy    []string              `json:"closure_policy"`
}

type SemanticRequirement struct {
	ID             string `json:"id"`
	DeltaID        string `json:"delta_id"`
	SchemaIdentity string `json:"schema_identity"`
	Family         string `json:"family"`
	CaseKind       string `json:"case_kind"`
	Input          any    `json:"input"`
	Expected       string `json:"expected"`
	FailureAction  string `json:"failure_action"`
}

func buildSemanticDeltas(
	mapping SpecMapping,
	inventories map[string]*spec.Inventory,
	source string,
) (SemanticDeltaInventory, SemanticRequirementManifest, error) {
	result := SemanticDeltaInventory{
		SchemaVersion: 1,
		FamilyCounts:  map[string]int{},
	}
	requirements := SemanticRequirementManifest{
		SchemaVersion: 1,
		Source:        source,
		ClosurePolicy: []string{
			"Every requirement must have an executed passing wire case.",
			"Missing cases fail wire qualification and are never implicitly accepted.",
			"Any runtime failure requires review of the generated model or template policy.",
		},
	}
	specByAPI := map[string]map[string]spec.SchemaIdentity{}
	for api, inventory := range inventories {
		specByAPI[api] = map[string]spec.SchemaIdentity{}
		for _, identity := range inventory.ReachableSchemas {
			specByAPI[api][identity.Identity] = identity
		}
	}
	for _, schema := range mapping.Schemas {
		if schema.SemanticStatus != "requires-runtime-qualification" {
			continue
		}
		specIdentity, ok := specByAPI[schema.API][schema.Identity]
		if !ok {
			return SemanticDeltaInventory{}, SemanticRequirementManifest{},
				fmt.Errorf("delta schema %s:%s is absent", schema.API, schema.Identity)
		}
		delta := SemanticDelta{
			ID:                     schema.SemanticDeltaID,
			API:                    schema.API,
			SchemaIdentity:         schema.Identity,
			SchemaDigest:           schema.Digest,
			EvidencePaths:          schema.EvidencePaths,
			GeneratedType:          schema.GoType,
			GeneratedEnumConstants: []any{},
			SpecShape:              specIdentity.Schema,
		}
		switch {
		case len(schema.EnumValues) > 0:
			delta.Family = "unconstrained-primitive-enum"
			delta.SpecEnumWireValues = append([]any(nil), schema.EnumValues...)
			sentinel, err := enumUnknownSentinel(
				schema.GoType,
				specIdentity.Schema,
				schema.EnumValues,
			)
			if err != nil {
				return SemanticDeltaInventory{}, SemanticRequirementManifest{},
					fmt.Errorf("%s:%s unknown sentinel: %w", schema.API, schema.Identity, err)
			}
			delta.UnknownSentinel = sentinel
			delta.ExpectedStaticBehavior = "generated primitive field has no generated enum constants or static membership check"
			delta.RuntimeRisk = "known and unknown wire values require generated runtime decode, encode, and round-trip qualification"
			for index, value := range schema.EnumValues {
				id := fmt.Sprintf(
					"WIRE-SEM-%s-KNOWN-%03d",
					strings.TrimPrefix(delta.ID, "WIRE-DELTA-"),
					index+1,
				)
				delta.RequirementIDs = append(delta.RequirementIDs, id)
				requirements.Requirements = append(
					requirements.Requirements,
					newSemanticRequirement(id, delta, "known-enum-value", value),
				)
			}
			for _, suffix := range []string{"UNKNOWN", "ROUNDTRIP"} {
				id := "WIRE-SEM-" +
					strings.TrimPrefix(delta.ID, "WIRE-DELTA-") +
					"-" + suffix
				input := delta.UnknownSentinel
				kind := "unknown-enum-sentinel"
				if suffix == "ROUNDTRIP" {
					kind = "enum-round-trip"
					input = map[string]any{
						"known_values":     schema.EnumValues,
						"unknown_sentinel": delta.UnknownSentinel,
					}
				}
				delta.RequirementIDs = append(delta.RequirementIDs, id)
				requirements.Requirements = append(
					requirements.Requirements,
					newSemanticRequirement(id, delta, kind, input),
				)
			}
		case strings.HasPrefix(schema.GoType, "[]") ||
			strings.HasPrefix(schema.GoType, "map["):
			delta.Family = "nullable-collection-collapse"
			delta.ExpectedStaticBehavior = "generated plain collection uses its zero or nil representation without an isSet wrapper"
			delta.RuntimeRisk = "absent, explicit null, and empty collection states may collapse during decode, encode, or round trip"
			for _, suffix := range []string{
				"ABSENT",
				"NULL",
				"EMPTY",
				"POPULATED",
				"ROUNDTRIP",
			} {
				id := "WIRE-SEM-" +
					strings.TrimPrefix(delta.ID, "WIRE-DELTA-") +
					"-" + suffix
				kind := "nullable-collection-" + strings.ToLower(suffix)
				var input any
				switch suffix {
				case "ABSENT":
					input = map[string]any{"state": "property-absent"}
				case "NULL":
					input = nil
				case "EMPTY":
					input = []any{}
				case "POPULATED":
					input = []any{map[string]any{"sentinel": "value"}}
				default:
					input = map[string]any{
						"states": []string{"absent", "null", "empty", "populated"},
					}
				}
				delta.RequirementIDs = append(delta.RequirementIDs, id)
				requirements.Requirements = append(
					requirements.Requirements,
					newSemanticRequirement(id, delta, kind, input),
				)
			}
		default:
			return SemanticDeltaInventory{}, SemanticRequirementManifest{},
				fmt.Errorf(
					"schema %s has unsupported runtime delta representation",
					schema.Identity,
				)
		}
		result.FamilyCounts[delta.Family]++
		result.Entries = append(result.Entries, delta)
	}
	sort.Slice(result.Entries, func(i, j int) bool {
		return result.Entries[i].ID < result.Entries[j].ID
	})
	sort.Slice(requirements.Requirements, func(i, j int) bool {
		return requirements.Requirements[i].ID < requirements.Requirements[j].ID
	})
	result.EntryCount = len(result.Entries)
	requirements.DeltaCount = result.EntryCount
	requirements.RequirementCount = len(requirements.Requirements)
	return result, requirements, nil
}

func newSemanticRequirement(
	id string,
	delta SemanticDelta,
	kind string,
	input any,
) SemanticRequirement {
	return SemanticRequirement{
		ID:             id,
		DeltaID:        delta.ID,
		SchemaIdentity: delta.SchemaIdentity,
		Family:         delta.Family,
		CaseKind:       kind,
		Input:          input,
		Expected:       "verify generated runtime decode, encode, and round-trip behavior",
		FailureAction:  "fail wire qualification and review generated model or template policy",
	}
}
