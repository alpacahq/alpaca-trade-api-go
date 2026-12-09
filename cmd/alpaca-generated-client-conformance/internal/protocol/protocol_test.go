package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSchemaDigestsMatchProtocolSchemas(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("schema-digests.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		ProtocolVersion string            `json:"protocol_version"`
		Schemas         map[string]string `json:"schemas"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.ProtocolVersion != Version {
		t.Fatalf("protocol version = %q, want %q", manifest.ProtocolVersion, Version)
	}
	if len(manifest.Schemas) == 0 {
		t.Fatal("schema digest manifest is empty")
	}
	for name, expected := range manifest.Schemas {
		schemaData, err := os.ReadFile(filepath.Join("schemas", name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		digest := sha256.Sum256(schemaData)
		if actual := hex.EncodeToString(digest[:]); actual != expected {
			t.Fatalf("%s digest = %s, want %s", name, actual, expected)
		}
	}
}

func TestDecodeCaseStrictManifestAndLeaves(t *testing.T) {
	t.Parallel()
	input := `{
		"operationId":"getAccount",
		"spec_version":"2.0.1",
		"cases":[{
			"id":"getAccount.generated",
			"input":{"query":{"future_leaf":{"anything":[1,true,null]}}},
			"expect_parsed":{"unconstrained":{"leaf":true}}
		}]
	}`
	got, err := DecodeCase(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if got.OperationID != "getAccount" || got.SpecVersion != "2.0.1" {
		t.Fatalf("unexpected decoded case: %+v", got)
	}
}

func TestDecodeCaseRejectsFixedFieldMutations(t *testing.T) {
	t.Parallel()
	for name, input := range map[string]string{
		"top-level":              `{"operationId":"getAccount","input":{},"unknown":true}`,
		"case":                   `{"operationId":"getAccount","cases":[{"input":{},"unknown":true}]}`,
		"input":                  `{"operationId":"getAccount","input":{"unknown":true}}`,
		"missing-input":          `{"operationId":"getAccount"}`,
		"manifest-missing-input": `{"operationId":"getAccount","cases":[{"id":"case"}]}`,
		"trailing":               `{"operationId":"getAccount","input":{}} {}`,
		"oversized":              `{"operationId":"` + strings.Repeat("x", MaxInputSize) + `","input":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := DecodeCase(strings.NewReader(input)); err == nil {
				t.Fatal("mutation was accepted")
			}
		})
	}
}

func TestExitPolicyIsFrozen(t *testing.T) {
	t.Parallel()
	if ExitSuccess != 0 || ExitInvalid != 2 || ExitUnknown != 3 || ExitInfra != 4 {
		t.Fatalf("exit policy drifted: %d %d %d %d", ExitSuccess, ExitInvalid, ExitUnknown, ExitInfra)
	}
}

func TestAPIValidation(t *testing.T) {
	t.Parallel()
	if !APITrading.IsValid() || !APIData.IsValid() {
		t.Fatal("expected trading and data APIs to be valid")
	}
	if got := APITrading.GeneratedPackage(); got != "trading" {
		t.Fatalf("APITrading.GeneratedPackage() = %q, want trading", got)
	}
	if got := APIData.GeneratedPackage(); got != "marketdata" {
		t.Fatalf("APIData.GeneratedPackage() = %q, want marketdata", got)
	}
	for _, invalid := range []API{"", "market_data", "broker", "TRADING"} {
		if invalid.IsValid() {
			t.Fatalf("API(%q) was accepted as valid", invalid)
		}
		if got := invalid.GeneratedPackage(); got != "" {
			t.Fatalf("API(%q).GeneratedPackage() = %q, want empty", invalid, got)
		}
	}
}

func TestAuthAlternativeValidation(t *testing.T) {
	t.Parallel()
	if !AuthAlternativeAPIKey.IsValid() || !AuthAlternativeBasic.IsValid() {
		t.Fatal("expected api-key and basic auth alternatives to be valid")
	}
	for _, invalid := range []AuthAlternative{"", "oauth", "API-KEY"} {
		if invalid.IsValid() {
			t.Fatalf("AuthAlternative(%q) was accepted as valid", invalid)
		}
	}
	emptyAuth := `{"operationId":"getAccount","input":{},"auth_alternative":""}`
	if _, err := DecodeCase(strings.NewReader(emptyAuth)); err == nil {
		t.Fatal("explicit empty auth_alternative was accepted")
	}
}

func TestSchemaRunsBeforeTypedDecode(t *testing.T) {
	t.Parallel()
	_, err := DecodeCase(strings.NewReader(`{"operationId":"getAccount","unknown":true}`))
	if err == nil || !strings.Contains(err.Error(), "contract-input JSON Schema") {
		t.Fatalf("schema-first error = %v", err)
	}
}

func TestDecodeCaseRejectsDuplicateObjectKeysAtEveryDepth(t *testing.T) {
	t.Parallel()
	for name, input := range map[string]string{
		"root":   `{"operationId":"getAccount","operationId":"getClock","input":{}}`,
		"input":  `{"operationId":"getAccount","input":{"query":{},"query":{}}}`,
		"nested": `{"operationId":"getAccount","input":{"query":{"symbols":{"value":1,"value":2}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := DecodeCase(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), "duplicate object key") {
				t.Fatalf("duplicate key error = %v", err)
			}
		})
	}
}
