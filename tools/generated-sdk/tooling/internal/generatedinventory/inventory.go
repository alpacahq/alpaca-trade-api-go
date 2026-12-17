package generatedinventory

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/safetree"
	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/spec"
	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/processlock"
)

const (
	mappingPath              = "tools/generated-sdk/inventory/spec-to-generated.json"
	semanticDeltasPath       = "tools/generated-sdk/inventory/generated-semantic-deltas.json"
	semanticRequirementsPath = "tools/generated-sdk/inventory/wire-semantic-requirements.json"
	manifestPath             = "tools/generated-sdk/evidence/generation.json"
	sourceManifestPath       = "tools/generated-sdk/evidence/generated-source-manifest.json"
	installedGeneratedDir    = "internal/generated"
	tradingSpecPath          = "tools/generated-sdk/specs/trading.openapi.json"
	marketDataSpecPath       = "tools/generated-sdk/specs/market-data.openapi.json"
)

type treeManifest struct {
	FileCount  int
	TreeSHA256 string
	Files      []fileEntry
}

type fileEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type generationEvidenceReport struct {
	CompileStatus          string   `json:"compile_status"`
	Deterministic          bool     `json:"deterministic"`
	FeatureAllowlistSHA256 string   `json:"feature_allowlist_sha256"`
	FirstRawTreeSHA256     string   `json:"first_raw_tree_sha256"`
	FormatterGoVersion     string   `json:"formatter_go_version"`
	Generator              string   `json:"generator"`
	GoToolchains           []string `json:"go_toolchains"`
	InstalledFiles         int      `json:"installed_files"`
	InstalledTreeSHA256    string   `json:"installed_tree_sha256"`
	MarketDataSpecSHA256   string   `json:"market_data_spec_sha256"`
	OverlaySHA256          string   `json:"overlay_sha256"`
	ProvenanceSHA256       string   `json:"provenance_sha256"`
	Purpose                string   `json:"purpose"`
	SchemaVersion          int      `json:"schema_version"`
	SecondRawTreeSHA256    string   `json:"second_raw_tree_sha256"`
	Status                 string   `json:"status"`
	TradingSpecSHA256      string   `json:"trading_spec_sha256"`
	TrustRootSHA256        string   `json:"trust_root_sha256"`
	TrustedContainers      []string `json:"trusted_containers"`
	TrustedTestContainers  []string `json:"trusted_test_containers"`
}

type generatedSourceFileRecord struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type generatedSourceManifest struct {
	Files                  []generatedSourceFileRecord `json:"files"`
	GenerationReportPath   string                      `json:"generation_report_path"`
	GenerationReportSHA256 string                      `json:"generation_report_sha256"`
	Purpose                string                      `json:"purpose"`
	SchemaVersion          int                         `json:"schema_version"`
	Status                 string                      `json:"status"`
}

type verifiedGeneratedEvidence struct {
	manifestSHA256 string
	trees          map[string]treeManifest
	specData       map[string][]byte
	specSHA256     map[string]string
}

type SourceLocation struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

type Field struct {
	Name         string          `json:"name"`
	Type         string          `json:"type"`
	TypeIdentity string          `json:"type_identity"`
	JSONName     string          `json:"json_name,omitempty"`
	JSONTag      string          `json:"json_tag,omitempty"`
	JSONSource   string          `json:"json_source,omitempty"`
	JSONEvidence *SourceLocation `json:"json_evidence,omitempty"`
	Exported     bool            `json:"exported"`
	Location     SourceLocation  `json:"location"`
}

type EnumValue struct {
	Identifier string         `json:"identifier"`
	WireValue  any            `json:"wire_value"`
	Location   SourceLocation `json:"location"`
}

type TypeDecl struct {
	Name         string         `json:"name"`
	Kind         string         `json:"kind"`
	TypeIdentity string         `json:"type_identity"`
	Underlying   string         `json:"underlying"`
	Alias        bool           `json:"alias"`
	Exported     bool           `json:"exported"`
	Fields       []Field        `json:"fields,omitempty"`
	EnumValues   []EnumValue    `json:"enum_values,omitempty"`
	Location     SourceLocation `json:"location"`
}

type Method struct {
	Receiver      string         `json:"receiver,omitempty"`
	Name          string         `json:"name"`
	Params        string         `json:"params"`
	Results       string         `json:"results"`
	TypeSignature string         `json:"type_signature"`
	Exported      bool           `json:"exported"`
	Location      SourceLocation `json:"location"`
}

type File struct {
	Path    string     `json:"path"`
	SHA256  string     `json:"sha256"`
	Imports []string   `json:"imports"`
	Types   []TypeDecl `json:"types"`
	Methods []Method   `json:"methods"`
}

type RequestField struct {
	Field      string         `json:"field"`
	Type       string         `json:"type"`
	Setter     string         `json:"setter"`
	SetterType string         `json:"setter_type"`
	Binding    string         `json:"binding"`
	Location   SourceLocation `json:"location"`
}

type Serialization struct {
	WireName string         `json:"wire_name"`
	Location string         `json:"location"`
	Field    string         `json:"field"`
	Style    string         `json:"style"`
	Explode  string         `json:"explode"`
	Evidence SourceLocation `json:"evidence"`
}

type GeneratedOperation struct {
	Service              string                    `json:"service"`
	BuilderMethod        string                    `json:"builder_method"`
	RequestType          string                    `json:"request_type"`
	ExecuteMethod        string                    `json:"execute_method"`
	HTTPMethod           string                    `json:"http_method"`
	Path                 string                    `json:"path"`
	MethodEvidence       SourceLocation            `json:"method_evidence"`
	PathEvidence         SourceLocation            `json:"path_evidence"`
	ReturnTypes          []string                  `json:"return_types"`
	ResultType           string                    `json:"result_type"`
	ErrorType            string                    `json:"error_type"`
	RequestFields        []RequestField            `json:"request_fields"`
	Serialization        []Serialization           `json:"serialization"`
	BodyField            string                    `json:"body_field,omitempty"`
	BodyEvidence         *SourceLocation           `json:"body_evidence,omitempty"`
	ContentTypes         []string                  `json:"content_types"`
	AcceptTypes          []string                  `json:"accept_types"`
	SuccessBranch        string                    `json:"success_branch"`
	ErrorBranch          string                    `json:"error_branch"`
	ResponseHeaderAccess string                    `json:"response_header_access"`
	ErrorBranchEvidence  SourceLocation            `json:"error_branch_evidence"`
	DecodeEvidence       *SourceLocation           `json:"decode_evidence,omitempty"`
	NoContentEvidence    *SourceLocation           `json:"no_content_evidence,omitempty"`
	BinaryEvidence       *SourceLocation           `json:"binary_evidence,omitempty"`
	ReturnEvidence       SourceLocation            `json:"return_evidence"`
	ReturnExpressions    []string                  `json:"return_expressions"`
	RequiredGuards       map[string]SourceLocation `json:"required_guards"`
	Location             SourceLocation            `json:"location"`
}

type CompiledPackage struct {
	ImportPath     string   `json:"import_path"`
	Name           string   `json:"name"`
	GoFiles        int      `json:"go_files"`
	Imports        []string `json:"imports"`
	ExportVerified bool     `json:"export_verified"`
	GoPolicy       string   `json:"go_policy"`
	Proof          string   `json:"proof"`
}

type TypeCheckProof struct {
	PackageObjects      int      `json:"package_objects"`
	StubbedImports      []string `json:"stubbed_imports"`
	StubUsedForMappings bool     `json:"stub_used_for_mappings"`
	Proof               string   `json:"proof"`
}

type Package struct {
	Name            string               `json:"name"`
	Path            string               `json:"path"`
	TreeSHA256      string               `json:"tree_sha256"`
	FileCount       int                  `json:"file_count"`
	ExternalImports []string             `json:"external_imports"`
	Compiled        CompiledPackage      `json:"compiled"`
	TypeCheck       TypeCheckProof       `json:"type_check"`
	Files           []File               `json:"files"`
	Types           []TypeDecl           `json:"types"`
	Methods         []Method             `json:"methods"`
	Services        []string             `json:"services"`
	Operations      []GeneratedOperation `json:"operations"`
}

type GeneratedInventory struct {
	SchemaVersion  int                `json:"schema_version"`
	Manifest       string             `json:"generation_manifest"`
	ManifestSHA256 string             `json:"generation_manifest_sha256"`
	Packages       map[string]Package `json:"packages"`
	Counts         GeneratedCounts    `json:"counts"`
}

type GeneratedCounts struct {
	Files      int `json:"files"`
	Types      int `json:"types"`
	Fields     int `json:"fields"`
	Methods    int `json:"methods"`
	Services   int `json:"services"`
	Operations int `json:"operations"`
}

type ParameterMapping struct {
	Name                      string          `json:"name"`
	In                        string          `json:"in"`
	Style                     string          `json:"style"`
	Explode                   bool            `json:"explode"`
	Required                  bool            `json:"required"`
	Schema                    string          `json:"schema"`
	RequestField              string          `json:"request_field"`
	GoType                    string          `json:"go_type"`
	PublicBinding             string          `json:"public_binding"`
	BindingType               string          `json:"binding_type"`
	GeneratedStyle            string          `json:"generated_style"`
	GeneratedCollectionFormat string          `json:"generated_collection_format"`
	Serialization             SourceLocation  `json:"serialization_evidence"`
	RequiredGuard             *SourceLocation `json:"required_guard_evidence,omitempty"`
}

type BodyMapping struct {
	Required      bool            `json:"required"`
	MediaType     string          `json:"media_type"`
	Schema        string          `json:"schema"`
	RequestField  string          `json:"request_field"`
	GoType        string          `json:"go_type"`
	PublicBinding string          `json:"public_binding"`
	Evidence      SourceLocation  `json:"binding_evidence"`
	RequiredGuard *SourceLocation `json:"required_guard_evidence,omitempty"`
}

type HeaderMapping struct {
	Name     string         `json:"name"`
	Required bool           `json:"required"`
	Schema   string         `json:"schema"`
	Handling string         `json:"handling"`
	GoType   string         `json:"go_type"`
	Source   string         `json:"source"`
	Evidence SourceLocation `json:"evidence"`
}

type MediaMapping struct {
	MediaType  string `json:"media_type"`
	Schema     string `json:"schema"`
	Handling   string `json:"handling"`
	ResultType string `json:"result_type,omitempty"`
}

type ResponseMapping struct {
	Status     string          `json:"status"`
	Handling   string          `json:"handling"`
	ResultType string          `json:"result_type,omitempty"`
	Media      []MediaMapping  `json:"media"`
	Headers    []HeaderMapping `json:"headers"`
	Evidence   SourceLocation  `json:"evidence"`
}

type OperationMapping struct {
	API            string             `json:"api"`
	OperationID    string             `json:"operation_id"`
	Method         string             `json:"method"`
	Path           string             `json:"path"`
	Service        string             `json:"service"`
	BuilderMethod  string             `json:"builder_method"`
	RequestType    string             `json:"request_type"`
	ExecuteMethod  string             `json:"execute_method"`
	MethodEvidence SourceLocation     `json:"method_evidence"`
	PathEvidence   SourceLocation     `json:"path_evidence"`
	ResultType     string             `json:"result_type"`
	ReturnTypes    []string           `json:"return_types"`
	ErrorType      string             `json:"error_type"`
	Parameters     []ParameterMapping `json:"parameters"`
	Bodies         []BodyMapping      `json:"bodies"`
	Responses      []ResponseMapping  `json:"responses"`
}

type SchemaMapping struct {
	API             string           `json:"api"`
	Identity        string           `json:"identity"`
	Digest          string           `json:"digest"`
	Representation  string           `json:"representation"`
	GoType          string           `json:"go_type"`
	EvidencePaths   [][]EvidenceStep `json:"evidence_paths"`
	EnumValues      []any            `json:"enum_values,omitempty"`
	Methods         []MethodProof    `json:"methods,omitempty"`
	Notes           []string         `json:"notes,omitempty"`
	Complete        bool             `json:"complete"`
	Issues          []string         `json:"issues,omitempty"`
	SemanticStatus  string           `json:"semantic_status"`
	SemanticDeltaID string           `json:"semantic_delta_id,omitempty"`
	Parent          string           `json:"parent,omitempty"`
}

type EvidenceStep struct {
	Kind         string         `json:"kind"`
	GoType       string         `json:"go_type"`
	GoField      string         `json:"go_field,omitempty"`
	JSONName     string         `json:"json_name,omitempty"`
	SchemaPath   string         `json:"schema_path"`
	Detail       string         `json:"detail,omitempty"`
	Location     SourceLocation `json:"location"`
	TypeIdentity string         `json:"type_identity,omitempty"`
}

type MethodProof struct {
	Type     string         `json:"type"`
	Method   string         `json:"method"`
	Location SourceLocation `json:"location"`
}

type SpecMapping struct {
	SchemaVersion  int                `json:"schema_version"`
	ManifestSHA256 string             `json:"generation_manifest_sha256"`
	SpecSHA256     map[string]string  `json:"specification_sha256"`
	Operations     []OperationMapping `json:"operations"`
	Schemas        []SchemaMapping    `json:"schemas"`
	Counts         MappingCounts      `json:"counts"`
}

type MappingCounts struct {
	Operations        int `json:"operations"`
	Parameters        int `json:"parameters"`
	Bodies            int `json:"bodies"`
	BodyMedia         int `json:"body_media"`
	Responses         int `json:"responses"`
	ResponseHeaders   int `json:"response_headers"`
	ResponseMedia     int `json:"response_media"`
	ReachableSchemas  int `json:"reachable_schemas"`
	CompleteSchemas   int `json:"complete_schemas"`
	IncompleteSchemas int `json:"incomplete_schemas"`
}

type Artifacts struct {
	Mapping      SpecMapping
	Deltas       SemanticDeltaInventory
	Requirements SemanticRequirementManifest
}

func Run(repoRoot, mode string) error {
	switch mode {
	case "check":
		if err := checkNoPendingInventoryTransaction(repoRoot); err != nil {
			return err
		}
	case "update":
		if os.Getenv("CI") != "" {
			return errors.New("generated SDK inventory updates are forbidden in CI")
		}
	default:
		return fmt.Errorf("unsupported mode %q", mode)
	}
	artifacts, err := Build(repoRoot)
	if err != nil {
		return err
	}
	outputs := map[string][]byte{}
	for path, value := range map[string]any{
		mappingPath:              artifacts.Mapping,
		semanticDeltasPath:       artifacts.Deltas,
		semanticRequirementsPath: artifacts.Requirements,
	} {
		content, err := canonical(value)
		if err != nil {
			return err
		}
		outputs[path] = content
	}
	if mode == "check" {
		for path, content := range outputs {
			current, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(path)))
			if err != nil {
				return err
			}
			if !bytes.Equal(current, content) {
				return fmt.Errorf("%s is stale; run the explicit generated SDK inventory update", path)
			}
		}
		return nil
	}
	return publish(repoRoot, outputs)
}

func Build(repoRoot string) (Artifacts, error) {
	evidence, err := loadVerifiedGeneratedTrees(repoRoot)
	if err != nil {
		return Artifacts{}, err
	}
	generated := GeneratedInventory{
		SchemaVersion:  1,
		Manifest:       manifestPath,
		ManifestSHA256: evidence.manifestSHA256,
		Packages:       map[string]Package{},
	}
	for _, target := range generatedPackageTargets() {
		pkg, err := scanPackage(repoRoot, target.api, target.path, evidence.trees[target.api])
		if err != nil {
			return Artifacts{}, fmt.Errorf("scan %s: %w", target.api, err)
		}
		generated.Packages[target.api] = pkg
		generated.Counts.Files += len(pkg.Files)
		generated.Counts.Types += len(pkg.Types)
		generated.Counts.Methods += len(pkg.Methods)
		generated.Counts.Services += len(pkg.Services)
		generated.Counts.Operations += len(pkg.Operations)
		for _, typ := range pkg.Types {
			generated.Counts.Fields += len(typ.Fields)
		}
	}

	inventories := map[string]*spec.Inventory{}
	for _, input := range []struct {
		api  string
		path string
	}{
		{api: "trading", path: tradingSpecPath},
		{api: "market_data", path: marketDataSpecPath},
	} {
		document, err := spec.Parse(evidence.specData[input.api], filepath.Ext(input.path))
		if err != nil {
			return Artifacts{}, err
		}
		inventory, err := spec.BuildInventory(document, input.path)
		if err != nil {
			return Artifacts{}, err
		}
		inventories[input.api] = inventory
	}
	mapping, err := mapSpecifications(generated, inventories, evidence.specSHA256)
	if err != nil {
		return Artifacts{}, err
	}
	deltas, requirements, err := buildSemanticDeltas(mapping, inventories, semanticDeltasPath)
	if err != nil {
		return Artifacts{}, err
	}
	return Artifacts{
		Mapping:      mapping,
		Deltas:       deltas,
		Requirements: requirements,
	}, nil
}

type generatedPackageTarget struct {
	api  string
	path string
}

func generatedPackageTargets() []generatedPackageTarget {
	return []generatedPackageTarget{
		{api: "trading", path: "internal/generated/trading"},
		{api: "market_data", path: "internal/generated/marketdata"},
	}
}

func loadVerifiedGeneratedTrees(repoRoot string) (verifiedGeneratedEvidence, error) {
	manifestData, err := safetree.ReadRegular(filepath.Join(repoRoot, filepath.FromSlash(manifestPath)))
	if err != nil {
		return verifiedGeneratedEvidence{}, fmt.Errorf("read generation report: %w", err)
	}
	manifestSHA := digest(manifestData)
	var report generationEvidenceReport
	if err := spec.DecodeStrict(manifestData, &report); err != nil {
		return verifiedGeneratedEvidence{}, fmt.Errorf("decode generation report: %w", err)
	}
	if err := validateGenerationReport(report); err != nil {
		return verifiedGeneratedEvidence{}, err
	}

	sourceManifestData, err := safetree.ReadRegular(filepath.Join(repoRoot, filepath.FromSlash(sourceManifestPath)))
	if err != nil {
		return verifiedGeneratedEvidence{}, fmt.Errorf("read generated source manifest: %w", err)
	}
	var sourceManifest generatedSourceManifest
	if err := spec.DecodeStrict(sourceManifestData, &sourceManifest); err != nil {
		return verifiedGeneratedEvidence{}, fmt.Errorf("decode generated source manifest: %w", err)
	}
	expectedByAPI, err := validateSourceManifest(sourceManifest, report, manifestSHA)
	if err != nil {
		return verifiedGeneratedEvidence{}, err
	}

	if err := verifyInstalledGeneratedRoot(repoRoot, report.InstalledFiles); err != nil {
		return verifiedGeneratedEvidence{}, err
	}

	trees := make(map[string]treeManifest, len(generatedPackageTargets()))
	for _, target := range generatedPackageTargets() {
		tree, err := scanTree(filepath.Join(repoRoot, filepath.FromSlash(target.path)))
		if err != nil {
			return verifiedGeneratedEvidence{}, err
		}
		if !slices.Equal(tree.Files, expectedByAPI[target.api]) {
			return verifiedGeneratedEvidence{}, fmt.Errorf(
				"installed %s source tree differs from %s",
				target.path,
				sourceManifestPath,
			)
		}
		trees[target.api] = tree
	}

	specData := make(map[string][]byte, 2)
	specSHA256 := make(map[string]string, 2)
	for _, input := range []struct {
		api      string
		path     string
		expected string
	}{
		{api: "trading", path: tradingSpecPath, expected: report.TradingSpecSHA256},
		{api: "market_data", path: marketDataSpecPath, expected: report.MarketDataSpecSHA256},
	} {
		data, err := safetree.ReadRegular(filepath.Join(repoRoot, filepath.FromSlash(input.path)))
		if err != nil {
			return verifiedGeneratedEvidence{}, err
		}
		actual := digest(data)
		if actual != input.expected {
			return verifiedGeneratedEvidence{}, fmt.Errorf(
				"%s digest %s differs from generation report %s",
				input.path,
				actual,
				input.expected,
			)
		}
		specData[input.api] = data
		specSHA256[input.api] = actual
	}
	return verifiedGeneratedEvidence{
		manifestSHA256: manifestSHA,
		trees:          trees,
		specData:       specData,
		specSHA256:     specSHA256,
	}, nil
}

func validateGenerationReport(report generationEvidenceReport) error {
	if report.SchemaVersion != 1 {
		return fmt.Errorf("generation report schema_version is %d, want 1", report.SchemaVersion)
	}
	if report.Purpose != "deterministic-generated-source" {
		return fmt.Errorf("generation report purpose is %q", report.Purpose)
	}
	if report.Status != "pass" || report.CompileStatus != "pass" || !report.Deterministic {
		return fmt.Errorf(
			"generation report is not passing/deterministic (status=%q compile=%q deterministic=%t)",
			report.Status,
			report.CompileStatus,
			report.Deterministic,
		)
	}
	if !isSHA256Hex(report.FirstRawTreeSHA256) || report.FirstRawTreeSHA256 != report.SecondRawTreeSHA256 {
		return errors.New("generation report raw tree digests are invalid or differ")
	}
	if report.InstalledFiles <= 0 || !isSHA256Hex(report.InstalledTreeSHA256) {
		return errors.New("generation report installed tree metadata is invalid")
	}
	if !isSHA256Hex(report.TradingSpecSHA256) || !isSHA256Hex(report.MarketDataSpecSHA256) {
		return errors.New("generation report specification digests are invalid")
	}
	return nil
}

func validateSourceManifest(
	manifest generatedSourceManifest,
	report generationEvidenceReport,
	manifestSHA string,
) (map[string][]fileEntry, error) {
	if manifest.SchemaVersion != 1 || manifest.Status != "pass" || manifest.Purpose != "complete-generated-source" {
		return nil, fmt.Errorf(
			"generated source manifest metadata invalid (schema=%d status=%q purpose=%q)",
			manifest.SchemaVersion,
			manifest.Status,
			manifest.Purpose,
		)
	}
	if manifest.GenerationReportPath != manifestPath || manifest.GenerationReportSHA256 != manifestSHA {
		return nil, errors.New("generated source manifest does not match generation.json")
	}
	if len(manifest.Files) != report.InstalledFiles {
		return nil, fmt.Errorf(
			"generated source manifest lists %d files, want %d",
			len(manifest.Files),
			report.InstalledFiles,
		)
	}
	expectedByAPI := map[string][]fileEntry{
		"trading":     {},
		"market_data": {},
	}
	installedDigests := make(map[string]string, len(manifest.Files))
	prevPath := ""
	for _, record := range manifest.Files {
		if prevPath != "" && record.Path <= prevPath {
			return nil, fmt.Errorf("generated source manifest path %q is not strictly sorted", record.Path)
		}
		prevPath = record.Path
		if !isSHA256Hex(record.SHA256) || record.Size < 0 {
			return nil, fmt.Errorf("generated source manifest record %q has invalid digest or size", record.Path)
		}
		api, relInPkg, ok := splitGeneratedSourcePath(record.Path)
		if !ok {
			return nil, fmt.Errorf("generated source manifest path %q is outside expected generated packages", record.Path)
		}
		expectedByAPI[api] = append(expectedByAPI[api], fileEntry{
			Path:   relInPkg,
			SHA256: record.SHA256,
			Size:   record.Size,
		})
		installedDigests[strings.TrimPrefix(record.Path, installedGeneratedDir+"/")] = record.SHA256
	}
	if got := digestInstalledTree(installedDigests); got != report.InstalledTreeSHA256 {
		return nil, fmt.Errorf(
			"generated source manifest tree digest %s differs from generation report %s",
			got,
			report.InstalledTreeSHA256,
		)
	}
	return expectedByAPI, nil
}

func splitGeneratedSourcePath(path string) (string, string, bool) {
	if path != filepath.ToSlash(filepath.Clean(path)) || strings.Contains(path, "..") {
		return "", "", false
	}
	for _, target := range generatedPackageTargets() {
		prefix := target.path + "/"
		if strings.HasPrefix(path, prefix) {
			rel := strings.TrimPrefix(path, prefix)
			if rel == "" || strings.HasSuffix(rel, "/") {
				return "", "", false
			}
			return target.api, rel, true
		}
	}
	return "", "", false
}

func digestInstalledTree(files map[string]string) string {
	var buffer bytes.Buffer
	for _, key := range slices.Sorted(maps.Keys(files)) {
		buffer.WriteString(key)
		buffer.WriteByte(0)
		buffer.WriteString(files[key])
		buffer.WriteByte(0)
	}
	return digest(buffer.Bytes())
}

func verifyInstalledGeneratedRoot(repoRoot string, expectedFiles int) error {
	generatedRoot := filepath.Join(repoRoot, filepath.FromSlash(installedGeneratedDir))
	if err := safetree.Validate(generatedRoot); err != nil {
		return fmt.Errorf("validate %s: %w", installedGeneratedDir, err)
	}
	actualFiles := 0
	err := filepath.WalkDir(generatedRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == generatedRoot || entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("non-regular generated file %s", path)
		}
		relative, err := filepath.Rel(generatedRoot, path)
		if err != nil {
			return err
		}
		slashPath := installedGeneratedDir + "/" + filepath.ToSlash(relative)
		if _, _, ok := splitGeneratedSourcePath(slashPath); !ok {
			return fmt.Errorf("unexpected file under %s: %s", installedGeneratedDir, slashPath)
		}
		actualFiles++
		return nil
	})
	if err != nil {
		return err
	}
	if actualFiles != expectedFiles {
		return fmt.Errorf(
			"%s contains %d files, want %d from generation report",
			installedGeneratedDir,
			actualFiles,
			expectedFiles,
		)
	}
	return nil
}

func isSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	for index := range len(value) {
		ch := value[index]
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}
	return true
}

func scanPackage(repoRoot, api, rel string, tree treeManifest) (Package, error) {
	root := filepath.Join(repoRoot, filepath.FromSlash(rel))
	fset := token.NewFileSet()
	var astFiles []*ast.File
	files := make([]File, 0, len(tree.Files))
	typeByName := map[string]*TypeDecl{}
	methodsByReceiver := map[string][]Method{}
	funcs := map[string]*ast.FuncDecl{}
	importsByFile := map[string]map[string]string{}
	allImports := map[string]bool{}
	for _, item := range tree.Files {
		path := filepath.Join(root, filepath.FromSlash(item.Path))
		parsed, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return Package{}, err
		}
		astFiles = append(astFiles, parsed)
		out := File{Path: item.Path, SHA256: item.SHA256}
		importsByFile[path] = map[string]string{}
		for _, imp := range parsed.Imports {
			value, unquoteErr := strconv.Unquote(imp.Path.Value)
			if unquoteErr != nil {
				return Package{}, fmt.Errorf("unquote import %s in %s: %w", imp.Path.Value, item.Path, unquoteErr)
			}
			out.Imports = append(out.Imports, value)
			allImports[value] = true
			name := filepath.Base(value)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			importsByFile[path][name] = value
		}
		sort.Strings(out.Imports)
		enumByType := enumValues(repoRoot, fset, parsed)
		for _, decl := range parsed.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, raw := range d.Specs {
					ts := raw.(*ast.TypeSpec)
					td := TypeDecl{
						Name: ts.Name.Name, Underlying: exprString(fset, ts.Type), Alias: ts.Assign.IsValid(),
						Exported: ast.IsExported(ts.Name.Name), Location: location(repoRoot, fset, ts.Pos()),
						EnumValues: enumByType[ts.Name.Name],
					}
					switch typed := ts.Type.(type) {
					case *ast.StructType:
						td.Kind = "struct"
						for _, field := range typed.Fields.List {
							fieldType := exprString(fset, field.Type)
							tag := ""
							jsonName := ""
							if field.Tag != nil {
								var unquoteErr error
								tag, unquoteErr = strconv.Unquote(field.Tag.Value)
								if unquoteErr != nil {
									return Package{}, fmt.Errorf("unquote struct tag %s in %s: %w", field.Tag.Value, item.Path, unquoteErr)
								}
								jsonName = strings.Split(reflect.StructTag(tag).Get("json"), ",")[0]
								if jsonName == "-" {
									jsonName = ""
								}
							}
							for _, name := range field.Names {
								var jsonEvidence *SourceLocation
								jsonSource := ""
								if jsonName != "" {
									loc := location(repoRoot, fset, field.Tag.Pos())
									jsonEvidence = &loc
									jsonSource = "struct-tag"
								}
								td.Fields = append(td.Fields, Field{
									Name: name.Name, Type: fieldType, JSONName: jsonName, JSONTag: tag,
									JSONSource: jsonSource, JSONEvidence: jsonEvidence,
									Exported: ast.IsExported(name.Name), Location: location(repoRoot, fset, name.Pos()),
								})
							}
							if len(field.Names) == 0 {
								td.Fields = append(td.Fields, Field{
									Name: fieldType, Type: fieldType, JSONName: jsonName, JSONTag: tag,
									Exported: ast.IsExported(strings.TrimPrefix(fieldType, "*")),
									Location: location(repoRoot, fset, field.Pos()),
								})
							}
						}
					case *ast.InterfaceType:
						td.Kind = "interface"
					default:
						if len(td.EnumValues) > 0 {
							td.Kind = "enum"
						} else if ts.Assign.IsValid() {
							td.Kind = "alias"
						} else {
							td.Kind = "defined"
						}
					}
					out.Types = append(out.Types, td)
					copy := td
					typeByName[td.Name] = &copy
				}
			case *ast.FuncDecl:
				method := methodInfo(repoRoot, fset, d)
				out.Methods = append(out.Methods, method)
				methodsByReceiver[method.Receiver] = append(methodsByReceiver[method.Receiver], method)
				funcs[method.Receiver+"."+method.Name] = d
			}
		}
		enrichCustomJSONBindings(repoRoot, fset, parsed, &out)
		sort.Slice(out.Types, func(i, j int) bool { return out.Types[i].Name < out.Types[j].Name })
		sort.Slice(out.Methods, func(i, j int) bool {
			return out.Methods[i].Receiver+"."+out.Methods[i].Name < out.Methods[j].Receiver+"."+out.Methods[j].Name
		})
		files = append(files, out)
	}
	conf := types.Config{Importer: importer.Default()}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}}
	checked, err := conf.Check("github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/"+api, fset, astFiles, info)
	if err != nil {
		return Package{}, fmt.Errorf("go/types: %w", err)
	}
	if checked == nil || checked.Scope().Len() == 0 {
		return Package{}, errors.New("go/types produced an empty package")
	}
	qualifyTypeInformation(files, checked)
	for fileIndex := range files {
		for i := range files[fileIndex].Methods {
			fn := funcs[files[fileIndex].Methods[i].Receiver+"."+files[fileIndex].Methods[i].Name]
			if fn == nil {
				fn = funcs["."+files[fileIndex].Methods[i].Name]
			}
			if fn != nil {
				if object, ok := info.Defs[fn.Name].(*types.Func); ok {
					files[fileIndex].Methods[i].TypeSignature = types.TypeString(object.Type(), packageQualifier)
				}
			}
		}
	}
	compiled, err := compiledInfo(repoRoot, "./"+rel)
	if err != nil {
		return Package{}, err
	}
	pkg := Package{
		Name: api, Path: rel, TreeSHA256: tree.TreeSHA256, FileCount: len(files), Files: files, Compiled: compiled,
		TypeCheck: TypeCheckProof{
			PackageObjects: checked.Scope().Len(), StubbedImports: []string{},
			StubUsedForMappings: false,
			Proof:               "go/types proves generated declarations, fields, and signatures without stubbed imports",
		},
	}
	for _, imp := range slices.Sorted(maps.Keys(allImports)) {
		if strings.Contains(strings.Split(imp, "/")[0], ".") {
			pkg.ExternalImports = append(pkg.ExternalImports, imp)
		}
	}
	if len(pkg.ExternalImports) != 0 {
		return Package{}, fmt.Errorf("generated package has unexpected external imports %v", pkg.ExternalImports)
	}
	for _, file := range files {
		pkg.Types = append(pkg.Types, file.Types...)
		pkg.Methods = append(pkg.Methods, file.Methods...)
	}
	for _, td := range pkg.Types {
		if strings.HasSuffix(td.Name, "APIService") && td.Kind == "defined" {
			pkg.Services = append(pkg.Services, td.Name)
		}
	}
	sort.Strings(pkg.Services)
	extractor := packageExtractor{
		repoRoot:    repoRoot,
		fset:        fset,
		funcs:       funcs,
		typesByName: typeByName,
		methods:     methodsByReceiver,
	}
	for key, fn := range funcs {
		if !strings.HasSuffix(fn.Name.Name, "Execute") || fn.Recv == nil || !strings.HasSuffix(key, "Execute") {
			continue
		}
		receiver := receiverName(fn)
		if !strings.HasSuffix(receiver, "APIService") {
			continue
		}
		filename := fset.Position(fn.Pos()).Filename
		op, err := extractor.extractOperation(fn, receiver, importsByFile[filename])
		if err != nil {
			return Package{}, err
		}
		pkg.Operations = append(pkg.Operations, op)
	}
	sort.Slice(pkg.Operations, func(i, j int) bool {
		return pkg.Operations[i].HTTPMethod+" "+pkg.Operations[i].Path < pkg.Operations[j].HTTPMethod+" "+pkg.Operations[j].Path
	})
	return pkg, nil
}

type packageExtractor struct {
	repoRoot    string
	fset        *token.FileSet
	funcs       map[string]*ast.FuncDecl
	typesByName map[string]*TypeDecl
	methods     map[string][]Method
}

func (e packageExtractor) extractOperation(fn *ast.FuncDecl, service string, imports map[string]string) (GeneratedOperation, error) {
	name := strings.TrimSuffix(fn.Name.Name, "Execute")
	op := GeneratedOperation{
		Service: service, BuilderMethod: name, ExecuteMethod: fn.Name.Name,
		Location: location(e.repoRoot, e.fset, fn.Pos()), ErrorType: "error",
		SuccessBranch:        "status < 300; decode using response Content-Type when a typed result exists",
		ErrorBranch:          "status >= 300 returns *GenericOpenAPIError with raw body and HTTP status",
		ResponseHeaderAccess: "returned *http.Response exposes the complete Header map",
		RequiredGuards:       map[string]SourceLocation{},
	}
	op.ReturnTypes = fieldListTypes(e.fset, fn.Type.Results)
	if len(op.ReturnTypes) > 0 && op.ReturnTypes[len(op.ReturnTypes)-1] == "error" {
		for _, result := range op.ReturnTypes {
			if result != "error" && result != "*http.Response" {
				op.ResultType = result
				break
			}
		}
	}
	if fn.Type.Params != nil && len(fn.Type.Params.List) > 0 {
		op.RequestType = strings.TrimPrefix(exprString(e.fset, fn.Type.Params.List[0].Type), "*")
	}
	var methodFound, pathFound, statusErrorBranch, genericError bool
	var lastReturn token.Pos
	aliases := map[string]string{}
	var extractionErr error
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if extractionErr != nil {
			return false
		}
		switch node := n.(type) {
		case *ast.ValueSpec:
			for i, name := range node.Names {
				if name.Name != "localVarHTTPMethod" || i >= len(node.Values) {
					continue
				}
				method, err := httpMethod(node.Values[i], imports)
				if err != nil {
					extractionErr = err
					return false
				}
				op.HTTPMethod = method
				op.MethodEvidence = location(e.repoRoot, e.fset, node.Pos())
				methodFound = true
			}
		case *ast.AssignStmt:
			for i, lhs := range node.Lhs {
				id, ok := lhs.(*ast.Ident)
				if !ok || i >= len(node.Rhs) {
					continue
				}
				if len(node.Lhs) == 1 && len(node.Rhs) == 1 && !strings.HasPrefix(id.Name, "localVar") {
					field, fieldErr := exactRequestField(node.Rhs[i], aliases)
					if fieldErr != nil {
						extractionErr = fieldErr
						return false
					}
					if field != "" {
						aliases[id.Name] = field
					}
				}
				if id.Name == "localVarHTTPMethod" {
					method, err := httpMethod(node.Rhs[i], imports)
					if err != nil {
						extractionErr = err
						return false
					}
					op.HTTPMethod = method
					op.MethodEvidence = location(e.repoRoot, e.fset, node.Pos())
					methodFound = true
				}
				if id.Name == "localVarPath" {
					if pathFound {
						continue
					}
					value, err := exactPathExpression(node.Rhs[i])
					if err != nil {
						extractionErr = err
						return false
					}
					op.Path = value
					op.PathEvidence = location(e.repoRoot, e.fset, node.Pos())
					pathFound = true
				}
				if id.Name == "localVarPostBody" {
					if field := requestSelector(node.Rhs[i]); field != "" {
						op.BodyField = field
						loc := location(e.repoRoot, e.fset, node.Pos())
						op.BodyEvidence = &loc
					}
				}
				if id.Name == "localVarHTTPContentTypes" {
					op.ContentTypes = stringSlice(node.Rhs[i])
				}
				if id.Name == "localVarHTTPHeaderAccepts" {
					op.AcceptTypes = stringSlice(node.Rhs[i])
				}
			}
		case *ast.CallExpr:
			ser, ok, err := e.serializationFromCall(node, aliases, imports)
			if err != nil {
				extractionErr = err
				return false
			}
			if ok {
				duplicate := false
				for _, existing := range op.Serialization {
					if existing.WireName == ser.WireName && existing.Location == ser.Location && existing.Field == ser.Field && existing.Style == ser.Style && existing.Explode == ser.Explode {
						duplicate = true
						break
					}
				}
				if !duplicate {
					op.Serialization = append(op.Serialization, ser)
				}
			}
			if selector, ok := node.Fun.(*ast.SelectorExpr); ok {
				switch selector.Sel.Name {
				case "decode":
					loc := location(e.repoRoot, e.fset, node.Pos())
					op.DecodeEvidence = &loc
				case "saveFile":
					loc := location(e.repoRoot, e.fset, node.Pos())
					op.BinaryEvidence = &loc
				}
			}
		case *ast.BinaryExpr:
			if node.Op == token.GEQ && exprString(e.fset, node.X) == "localVarHTTPResponse.StatusCode" && exprString(e.fset, node.Y) == "300" {
				statusErrorBranch = true
				op.ErrorBranchEvidence = location(e.repoRoot, e.fset, node.Pos())
			}
		case *ast.IfStmt:
			if field := requiredNilGuard(node.Cond); field != "" {
				op.RequiredGuards[field] = location(e.repoRoot, e.fset, node.Pos())
			}
		case *ast.CompositeLit:
			if exprString(e.fset, node.Type) == "GenericOpenAPIError" {
				genericError = true
			}
		case *ast.ReturnStmt:
			if node.Pos() > lastReturn {
				lastReturn = node.Pos()
				op.ReturnEvidence = location(e.repoRoot, e.fset, node.Pos())
				op.ReturnExpressions = nil
				for _, expression := range node.Results {
					op.ReturnExpressions = append(op.ReturnExpressions, exprString(e.fset, expression))
				}
			}
		}
		return true
	})
	if extractionErr != nil {
		return GeneratedOperation{}, fmt.Errorf("%s.%s extraction: %w", service, fn.Name.Name, extractionErr)
	}
	if !methodFound || !pathFound {
		return GeneratedOperation{}, fmt.Errorf("%s.%s lacks independently extractable HTTP method/path", service, fn.Name.Name)
	}
	if !statusErrorBranch || !genericError {
		return GeneratedOperation{}, fmt.Errorf("%s.%s lacks the required status >= 300 GenericOpenAPIError branch", service, fn.Name.Name)
	}
	if op.ResultType == "" {
		loc := op.ReturnEvidence
		op.NoContentEvidence = &loc
	}
	if op.ResultType == "" {
		if len(op.ReturnExpressions) < 2 || op.ReturnExpressions[0] != "localVarHTTPResponse" {
			return GeneratedOperation{}, fmt.Errorf("%s.%s has an unexpected no-content return branch %v", service, fn.Name.Name, op.ReturnExpressions)
		}
	} else if len(op.ReturnExpressions) < 3 || op.ReturnExpressions[0] != "localVarReturnValue" {
		return GeneratedOperation{}, fmt.Errorf("%s.%s has an unexpected typed return branch %v", service, fn.Name.Name, op.ReturnExpressions)
	}
	if op.ResultType != "" && op.ResultType != "*os.File" && op.ResultType != "[]byte" && op.DecodeEvidence == nil {
		return GeneratedOperation{}, fmt.Errorf("%s.%s has a typed result without decode evidence", service, fn.Name.Name)
	}
	if (op.ResultType == "*os.File" || op.ResultType == "[]byte") && op.BinaryEvidence == nil {
		return GeneratedOperation{}, fmt.Errorf("%s.%s has a binary result without binary evidence", service, fn.Name.Name)
	}
	request := e.typesByName[op.RequestType]
	setters := e.setterMap(op.RequestType)
	if request != nil {
		for _, field := range request.Fields {
			if field.Name == "ctx" || field.Name == "ApiService" {
				continue
			}
			binding := setters[field.Name]
			if binding.name == "" {
				if builder := e.funcs[service+"."+name]; builder != nil {
					if parameterType := e.builderParameterForField(builder, field.Name); parameterType != "" {
						binding = setterBinding{name: name, typ: parameterType, binding: "builder-parameter"}
					}
				}
			}
			op.RequestFields = append(op.RequestFields, RequestField{
				Field: field.Name, Type: field.Type, Setter: binding.name, SetterType: binding.typ,
				Binding: binding.binding, Location: field.Location,
			})
		}
	}
	sort.Slice(op.Serialization, func(i, j int) bool {
		return op.Serialization[i].Location+":"+op.Serialization[i].WireName < op.Serialization[j].Location+":"+op.Serialization[j].WireName
	})
	return op, nil
}

type setterBinding struct{ name, typ, binding string }

func (e packageExtractor) setterMap(request string) map[string]setterBinding {
	result := map[string]setterBinding{}
	for _, method := range e.methods[request] {
		fn := e.funcs[request+"."+method.Name]
		if fn == nil || fn.Body == nil || method.Name == "Execute" {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for _, lhs := range assign.Lhs {
				if sel, ok := lhs.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == "r" {
						types := fieldListTypes(e.fset, fn.Type.Params)
						typ := ""
						if len(types) > 0 {
							typ = types[0]
						}
						result[sel.Sel.Name] = setterBinding{name: method.Name, typ: typ, binding: "setter"}
					}
				}
			}
			return true
		})
	}
	return result
}

func (e packageExtractor) builderParameterForField(fn *ast.FuncDecl, field string) string {
	if fn.Body == nil {
		return ""
	}
	paramTypes := map[string]string{}
	for _, param := range fn.Type.Params.List {
		for _, name := range param.Names {
			paramTypes[name.Name] = exprString(e.fset, param.Type)
		}
	}
	found := ""
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		value, valueOK := kv.Value.(*ast.Ident)
		if ok && valueOK && key.Name == field {
			found = paramTypes[value.Name]
		}
		return true
	})
	return found
}

func (e packageExtractor) serializationFromCall(call *ast.CallExpr, aliases, imports map[string]string) (Serialization, bool, error) {
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Replace" && len(call.Args) >= 3 {
		packageID, ok := sel.X.(*ast.Ident)
		if !ok || imports[packageID.Name] != "strings" {
			return Serialization{}, false, fmt.Errorf("path replacement does not resolve to strings.Replace")
		}
		wire := concatenatedString(call.Args[1])
		field, err := exactRequestField(call.Args[2], aliases)
		if err != nil {
			return Serialization{}, false, err
		}
		if wire != "" && field != "" {
			return Serialization{WireName: strings.Trim(wire, "{}"), Location: "path", Field: field, Style: "simple", Explode: "scalar", Evidence: location(e.repoRoot, e.fset, call.Pos())}, true, nil
		}
		return Serialization{}, false, errors.New("path replacement has unknown wire name or request field")
	}
	id, ok := call.Fun.(*ast.Ident)
	if !ok || id.Name != "parameterAddToHeaderOrQuery" || len(call.Args) < 5 {
		return Serialization{}, false, nil
	}
	target, _ := call.Args[0].(*ast.Ident)
	wire := stringLiteralFromExpr(call.Args[1])
	field, err := exactRequestField(call.Args[2], aliases)
	if err != nil {
		return Serialization{}, false, err
	}
	if wire == "" || target == nil {
		return Serialization{}, false, errors.New("parameter serialization has unknown target, name, or request field")
	}
	if field == "" {
		return Serialization{}, false, nil
	}
	where := "query"
	if target.Name == "localVarHeaderParams" {
		where = "header"
	} else if target.Name != "localVarQueryParams" {
		return Serialization{}, false, fmt.Errorf("parameter serialization target %s is unsupported", target.Name)
	}
	collection := stringLiteralFromExpr(call.Args[4])
	if collection == "" {
		collection = "scalar"
	}
	return Serialization{
		WireName: wire, Location: where, Field: field,
		Style: stringLiteralFromExpr(call.Args[3]), Explode: collection,
		Evidence: location(e.repoRoot, e.fset, call.Pos()),
	}, true, nil
}

func httpMethod(expr ast.Expr, imports map[string]string) (string, error) {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return "", errors.New("HTTP method is not an imported selector")
	}
	packageID, ok := selector.X.(*ast.Ident)
	if !ok || imports[packageID.Name] != "net/http" {
		return "", errors.New("HTTP method selector does not resolve to net/http")
	}
	methods := map[string]string{
		"MethodDelete": "DELETE", "MethodGet": "GET", "MethodHead": "HEAD",
		"MethodOptions": "OPTIONS", "MethodPatch": "PATCH", "MethodPost": "POST",
		"MethodPut": "PUT", "MethodTrace": "TRACE",
	}
	method, ok := methods[selector.Sel.Name]
	if !ok {
		return "", fmt.Errorf("unsupported net/http method selector %s", selector.Sel.Name)
	}
	return method, nil
}

func exactPathExpression(expr ast.Expr) (string, error) {
	binary, ok := expr.(*ast.BinaryExpr)
	if !ok || binary.Op != token.ADD {
		return "", errors.New("path expression is not localBasePath plus one literal")
	}
	base, ok := binary.X.(*ast.Ident)
	if !ok || base.Name != "localBasePath" {
		return "", errors.New("path expression has an unknown base")
	}
	path := stringLiteralFromExpr(binary.Y)
	if !strings.HasPrefix(path, "/") {
		return "", errors.New("path expression has no absolute literal path")
	}
	return path, nil
}

func exactRequestField(expr ast.Expr, aliases map[string]string) (string, error) {
	fields := map[string]bool{}
	ast.Inspect(expr, func(node ast.Node) bool {
		switch value := node.(type) {
		case *ast.SelectorExpr:
			if id, ok := value.X.(*ast.Ident); ok && id.Name == "r" {
				if value.Sel.Name != "ctx" && value.Sel.Name != "ApiService" {
					fields[value.Sel.Name] = true
				}
			}
		case *ast.Ident:
			if field := aliases[value.Name]; field != "" {
				fields[field] = true
			}
		}
		return true
	})
	if len(fields) > 1 {
		return "", fmt.Errorf("request expression ambiguously references %v", slices.Sorted(maps.Keys(fields)))
	}
	for field := range fields {
		return field, nil
	}
	return "", nil
}

func requiredNilGuard(expr ast.Expr) string {
	binary, ok := expr.(*ast.BinaryExpr)
	if !ok || binary.Op != token.EQL {
		return ""
	}
	selector, ok := binary.X.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	request, ok := selector.X.(*ast.Ident)
	nilValue, nilOK := binary.Y.(*ast.Ident)
	if !ok || !nilOK || request.Name != "r" || nilValue.Name != "nil" {
		return ""
	}
	return selector.Sel.Name
}

func mapSpecifications(generated GeneratedInventory, inventories map[string]*spec.Inventory, specSHA map[string]string) (SpecMapping, error) {
	result := SpecMapping{SchemaVersion: 1, ManifestSHA256: generated.ManifestSHA256, SpecSHA256: specSHA}
	for _, api := range []string{"trading", "market_data"} {
		inv := inventories[api]
		pkg := generated.Packages[api]
		byMethodPath := map[string][]GeneratedOperation{}
		for _, op := range pkg.Operations {
			key := op.HTTPMethod + " " + op.Path
			byMethodPath[key] = append(byMethodPath[key], op)
		}
		for _, operation := range inv.Operations {
			key := operation.Method + " " + operation.Path
			matches := byMethodPath[key]
			if len(matches) != 1 {
				return SpecMapping{}, fmt.Errorf("%s %s maps to %d generated operations", api, key, len(matches))
			}
			mapped, err := mapOperation(api, operation, matches[0], inv)
			if err != nil {
				return SpecMapping{}, fmt.Errorf("%s %s: %w", api, operation.OperationID, err)
			}
			result.Operations = append(result.Operations, mapped)
			result.Counts.Operations++
			result.Counts.Parameters += len(mapped.Parameters)
			result.Counts.Bodies += boolInt(operation.RequestBody != nil)
			result.Counts.BodyMedia += len(mapped.Bodies)
			result.Counts.Responses += len(mapped.Responses)
			for _, response := range mapped.Responses {
				result.Counts.ResponseHeaders += len(response.Headers)
				result.Counts.ResponseMedia += len(response.Media)
			}
		}
		schemas, err := mapSchemas(api, inv, pkg, result.Operations)
		if err != nil {
			return SpecMapping{}, err
		}
		result.Schemas = append(result.Schemas, schemas...)
		result.Counts.ReachableSchemas += len(schemas)
		for _, schema := range schemas {
			if schema.Complete {
				result.Counts.CompleteSchemas++
			} else {
				result.Counts.IncompleteSchemas++
			}
		}
	}
	sort.Slice(result.Operations, func(i, j int) bool {
		return result.Operations[i].API+":"+result.Operations[i].OperationID < result.Operations[j].API+":"+result.Operations[j].OperationID
	})
	sort.Slice(result.Schemas, func(i, j int) bool {
		return result.Schemas[i].API+":"+result.Schemas[i].Identity < result.Schemas[j].API+":"+result.Schemas[j].Identity
	})
	expectedOperations := len(inventories["trading"].Operations) + len(inventories["market_data"].Operations)
	if result.Counts.Operations != expectedOperations || result.Counts.Operations != generated.Counts.Operations {
		return SpecMapping{}, fmt.Errorf("operation completeness is %d spec mapped versus %d generated", result.Counts.Operations, generated.Counts.Operations)
	}
	if err := verifyCompleteSchemas(result); err != nil {
		return SpecMapping{}, err
	}
	return result, nil
}

func verifyCompleteSchemas(mapping SpecMapping) error {
	var incomplete []string
	for _, schema := range mapping.Schemas {
		if !schema.Complete {
			incomplete = append(incomplete, schema.API+":"+schema.Identity)
		}
	}
	if mapping.Counts.IncompleteSchemas != len(incomplete) {
		return fmt.Errorf(
			"incomplete schema count is %d, want %d",
			mapping.Counts.IncompleteSchemas,
			len(incomplete),
		)
	}
	if len(incomplete) != 0 {
		return fmt.Errorf(
			"spec mapping has %d incomplete schema representation(s): %s",
			len(incomplete),
			strings.Join(incomplete, ", "),
		)
	}
	return nil
}

func mapOperation(api string, operation spec.Operation, generated GeneratedOperation, inventory *spec.Inventory) (OperationMapping, error) {
	result := OperationMapping{
		API: api, OperationID: operation.OperationID, Method: operation.Method, Path: operation.Path,
		Service: generated.Service, BuilderMethod: generated.BuilderMethod, RequestType: generated.RequestType,
		ExecuteMethod: generated.ExecuteMethod, MethodEvidence: generated.MethodEvidence,
		PathEvidence: generated.PathEvidence, ResultType: generated.ResultType,
		ReturnTypes: generated.ReturnTypes, ErrorType: generated.ErrorType,
	}
	fieldByName := map[string]RequestField{}
	for _, field := range generated.RequestFields {
		fieldByName[field.Field] = field
	}
	for _, parameter := range operation.Parameters {
		var match *Serialization
		for i := range generated.Serialization {
			serial := &generated.Serialization[i]
			if serial.WireName == parameter.Name && serial.Location == parameter.In {
				if match != nil {
					return OperationMapping{}, fmt.Errorf("parameter %s has duplicate serialization", parameter.Name)
				}
				match = serial
			}
		}
		if match == nil {
			return OperationMapping{}, fmt.Errorf("parameter %s in %s has no serialization", parameter.Name, parameter.In)
		}
		field, ok := fieldByName[match.Field]
		if !ok {
			return OperationMapping{}, fmt.Errorf("parameter %s references absent request field %s", parameter.Name, match.Field)
		}
		if field.Setter == "" {
			return OperationMapping{}, fmt.Errorf("parameter %s request field %s has no public binding", parameter.Name, match.Field)
		}
		if field.Binding == "setter" && field.Setter != exportedFieldName(field.Field) {
			return OperationMapping{}, fmt.Errorf("parameter %s setter %s does not match request field %s", parameter.Name, field.Setter, field.Field)
		}
		expectedBinding := "setter"
		var requiredGuard *SourceLocation
		if parameter.Required {
			expectedBinding = "builder-parameter"
			if guard, ok := generated.RequiredGuards[match.Field]; ok {
				expectedBinding = "setter"
				requiredGuard = &guard
			}
		}
		if field.Binding != expectedBinding {
			return OperationMapping{}, fmt.Errorf("parameter %s required=%t uses %s, want %s", parameter.Name, parameter.Required, field.Binding, expectedBinding)
		}
		if match.Style != parameter.Style {
			return OperationMapping{}, fmt.Errorf("parameter %s generated style %s differs from %s", parameter.Name, match.Style, parameter.Style)
		}
		expectedCollection := "scalar"
		if isArraySchema(parameter.Schema.Schema) || strings.Contains(field.Type, "[]") {
			if parameter.Explode {
				expectedCollection = "multi"
			} else {
				expectedCollection = "csv"
			}
		}
		if match.Explode != expectedCollection {
			return OperationMapping{}, fmt.Errorf("parameter %s collection format %s differs from expected %s", parameter.Name, match.Explode, expectedCollection)
		}
		if !compatibleSetterType(field.Type, field.SetterType) {
			return OperationMapping{}, fmt.Errorf("parameter %s field type %s differs from binding type %s", parameter.Name, field.Type, field.SetterType)
		}
		if expected := expectedSchemaTypeResolved(parameter.Schema.Schema, inventory); expected != "" && !compatibleParameterSchema(field.Type, expected, parameter.Schema.Schema) {
			return OperationMapping{}, fmt.Errorf("parameter %s field type %s differs from schema type %s", parameter.Name, field.Type, expected)
		}
		result.Parameters = append(result.Parameters, ParameterMapping{
			Name: parameter.Name, In: parameter.In, Style: parameter.Style, Explode: parameter.Explode,
			Required: parameter.Required, Schema: parameter.Schema.Identity, RequestField: match.Field,
			GoType: field.Type, PublicBinding: field.Setter, BindingType: field.Binding,
			GeneratedStyle: match.Style, GeneratedCollectionFormat: match.Explode,
			Serialization: match.Evidence, RequiredGuard: requiredGuard,
		})
	}
	if len(generated.Serialization) != len(operation.Parameters) {
		return OperationMapping{}, fmt.Errorf("generated serialization count %d differs from spec parameters %d", len(generated.Serialization), len(operation.Parameters))
	}
	if operation.RequestBody != nil {
		if generated.BodyField == "" || generated.BodyEvidence == nil {
			return OperationMapping{}, errors.New("request body has no generated binding")
		}
		field, ok := fieldByName[generated.BodyField]
		if !ok || field.Setter == "" {
			return OperationMapping{}, fmt.Errorf("body field %s is absent or unbound", generated.BodyField)
		}
		if field.Binding == "setter" && field.Setter != exportedFieldName(field.Field) {
			return OperationMapping{}, fmt.Errorf("body setter %s does not match request field %s", field.Setter, field.Field)
		}
		var requiredGuard *SourceLocation
		if operation.RequestBody.Required {
			guard, guarded := generated.RequiredGuards[generated.BodyField]
			if field.Binding != "builder-parameter" && (field.Binding != "setter" || !guarded) {
				return OperationMapping{}, fmt.Errorf("required body uses %s without a required guard", field.Binding)
			}
			if guarded {
				requiredGuard = &guard
			}
		} else if field.Binding != "setter" {
			return OperationMapping{}, fmt.Errorf("optional body uses %s, want setter", field.Binding)
		}
		for _, media := range operation.RequestBody.Content {
			if !slices.Contains(generated.ContentTypes, media.MediaType) {
				return OperationMapping{}, fmt.Errorf("request media %s is absent from generated Content-Type branch", media.MediaType)
			}
			result.Bodies = append(result.Bodies, BodyMapping{
				Required: operation.RequestBody.Required, MediaType: media.MediaType, Schema: media.Schema.Identity,
				RequestField: generated.BodyField, GoType: field.Type, PublicBinding: field.Setter,
				Evidence: *generated.BodyEvidence, RequiredGuard: requiredGuard,
			})
		}
	} else if generated.BodyField != "" {
		return OperationMapping{}, errors.New("generated body binding exists without a spec request body")
	}
	for _, response := range operation.Responses {
		status, numeric := statusCode(response.Status)
		handling := "generic-openapi-error"
		resultType := ""
		evidence := generated.ErrorBranchEvidence
		if numeric && status < 300 {
			resultType = generated.ResultType
			switch generated.ResultType {
			case "":
				handling = "no-content-result"
				evidence = *generated.NoContentEvidence
			case "*os.File", "[]byte":
				handling = "binary-result"
				evidence = *generated.BinaryEvidence
			default:
				handling = "typed-success-result"
				evidence = *generated.DecodeEvidence
			}
		} else if !numeric && response.Status != "default" {
			return OperationMapping{}, fmt.Errorf("unsupported response status %s", response.Status)
		}
		rm := ResponseMapping{Status: response.Status, Handling: handling, ResultType: resultType, Evidence: evidence}
		for _, media := range response.Content {
			mediaHandling := handling
			if handling == "generic-openapi-error" {
				mediaHandling = "raw response body retained by GenericOpenAPIError; specified error model is not decoded"
			} else if !slices.Contains(generated.AcceptTypes, media.MediaType) && media.MediaType != "application/octet-stream" {
				return OperationMapping{}, fmt.Errorf("success media %s is absent from generated Accept branch", media.MediaType)
			}
			rm.Media = append(rm.Media, MediaMapping{MediaType: media.MediaType, Schema: media.Schema.Identity, Handling: mediaHandling, ResultType: resultType})
		}
		for _, header := range response.Headers {
			rm.Headers = append(rm.Headers, HeaderMapping{
				Name: header.Name, Required: header.Required, Schema: header.Schema.Identity,
				Handling: "raw-header-access", GoType: "http.Header values via *http.Response",
				Source: generated.ResponseHeaderAccess, Evidence: generated.ReturnEvidence,
			})
		}
		result.Responses = append(result.Responses, rm)
	}
	return result, nil
}

func mapSchemas(api string, inv *spec.Inventory, pkg Package, operations []OperationMapping) ([]SchemaMapping, error) {
	resolver := newSchemaResolver(api, inv, pkg, operations)
	result := make([]SchemaMapping, 0, len(inv.ReachableSchemas))
	for _, identity := range inv.ReachableSchemas {
		mapping, err := resolver.resolve(identity)
		if err != nil {
			return nil, fmt.Errorf("%s schema %s: %w", api, identity.Identity, err)
		}
		result = append(result, mapping)
	}
	return result, nil
}

type schemaResolver struct {
	api              string
	inventory        *spec.Inventory
	pkg              Package
	types            map[string]TypeDecl
	fileTypes        map[string][]TypeDecl
	methods          map[string]map[string]Method
	schemas          map[string]spec.SchemaIdentity
	operations       map[string]OperationMapping
	schemaOperations []OperationMapping
}

func newSchemaResolver(api string, inv *spec.Inventory, pkg Package, operations []OperationMapping) *schemaResolver {
	resolver := &schemaResolver{
		api: api, inventory: inv, pkg: pkg, types: map[string]TypeDecl{},
		fileTypes: map[string][]TypeDecl{}, methods: map[string]map[string]Method{},
		schemas: map[string]spec.SchemaIdentity{}, operations: map[string]OperationMapping{},
	}
	for _, file := range pkg.Files {
		stem := strings.TrimSuffix(strings.TrimPrefix(file.Path, "model_"), ".go")
		resolver.fileTypes[stem] = file.Types
	}
	for _, typ := range pkg.Types {
		resolver.types[typ.Name] = typ
	}
	for _, method := range pkg.Methods {
		if resolver.methods[method.Receiver] == nil {
			resolver.methods[method.Receiver] = map[string]Method{}
		}
		resolver.methods[method.Receiver][method.Name] = method
	}
	for _, identity := range inv.ReachableSchemas {
		resolver.schemas[identity.Identity] = identity
	}
	for _, operation := range operations {
		if operation.API == api {
			resolver.operations[operation.OperationID] = operation
			resolver.schemaOperations = append(resolver.schemaOperations, operation)
		}
	}
	return resolver
}

func (r *schemaResolver) resolve(identity spec.SchemaIdentity) (SchemaMapping, error) {
	mapping := SchemaMapping{
		API: r.api, Identity: identity.Identity, Digest: identity.Digest, Complete: true,
		SemanticStatus: "statically-mapped",
	}
	base, tokens, err := schemaIdentityParts(identity.Identity)
	if err != nil {
		return mapping, err
	}
	rootSchema, ok := r.schemas[base]
	if !ok {
		return mapping, fmt.Errorf("root schema identity %s is absent", base)
	}
	currentSchema := rootSchema.Schema
	currentType, path, parent, err := r.resolveRoot(base)
	if err != nil {
		return mapping, err
	}
	for index := 0; index < len(tokens); {
		currentSchema = r.dereferenceSchema(currentSchema)
		tokenValue := tokens[index]
		switch tokenValue {
		case "properties":
			if index+1 >= len(tokens) {
				return mapping, errors.New("properties token has no name")
			}
			name := tokens[index+1]
			properties := objectValue(currentSchema, "properties")
			child, exists := properties[name]
			if !exists {
				return mapping, fmt.Errorf("schema property %s is absent", name)
			}
			field, owner, err := r.fieldForJSON(currentType, name)
			if err != nil {
				return mapping, err
			}
			step := EvidenceStep{
				Kind: "property-field", GoType: field.Type, TypeIdentity: field.TypeIdentity,
				GoField: field.Name, JSONName: name, SchemaPath: strings.Join(tokens[:index+2], "/"),
				Location: field.Location,
			}
			if field.JSONSource == "ToMap" {
				step.Kind = "custom-json-field"
				step.Detail = "exact ToMap key binding"
				if field.JSONEvidence == nil {
					return mapping, fmt.Errorf("%s.%s has no custom JSON source evidence", owner.Name, field.Name)
				}
				step.Location = *field.JSONEvidence
				methods, methodErr := r.requireMethods(owner.Name, "MarshalJSON", "UnmarshalJSON", "ToMap")
				if methodErr != nil {
					return mapping, methodErr
				}
				mapping.Methods = appendUniqueMethods(mapping.Methods, methods...)
			}
			path = append(path, step)
			currentType = field.Type
			currentSchema = child
			index += 2
		case "items":
			element, ok := sliceElement(currentType)
			if !ok {
				return mapping, fmt.Errorf("generated Go type %s is not a slice or array", currentType)
			}
			path = append(path, EvidenceStep{
				Kind: "slice-element", GoType: element, TypeIdentity: element,
				SchemaPath: strings.Join(tokens[:index+1], "/"), Location: lastLocation(path),
			})
			currentType = element
			currentSchema = objectValueAny(currentSchema, "items")
			index++
		case "additionalProperties":
			valueType, ok := mapValue(currentType)
			if !ok {
				owner, ownerOK := r.namedType(currentType)
				if ownerOK {
					field, fieldOK := namedField(owner, "AdditionalProperties")
					if fieldOK {
						valueType, ok = mapValue(field.Type)
						if ok {
							path = append(path, EvidenceStep{
								Kind: "additional-properties-field", GoType: field.Type, TypeIdentity: field.TypeIdentity,
								GoField: field.Name, SchemaPath: strings.Join(tokens[:index+1], "/"), Location: field.Location,
							})
						}
					}
				}
			}
			if !ok {
				return mapping, fmt.Errorf("generated Go type %s has no exact map value representation", currentType)
			}
			path = append(path, EvidenceStep{
				Kind: "map-value", GoType: valueType, TypeIdentity: valueType,
				SchemaPath: strings.Join(tokens[:index+1], "/"), Location: lastLocation(path),
			})
			currentType = valueType
			currentSchema = objectValueAny(currentSchema, "additionalProperties")
			index++
		case "allOf":
			if index+1 >= len(tokens) {
				return mapping, errors.New("allOf token has no branch index")
			}
			branchIndex, parseErr := strconv.Atoi(tokens[index+1])
			if parseErr != nil {
				return mapping, parseErr
			}
			branch, branchErr := indexedSchema(currentSchema, "allOf", branchIndex)
			if branchErr != nil {
				return mapping, branchErr
			}
			branchSteps, branchErr := r.verifyFlattenedBranch(currentType, branch, strings.Join(tokens[:index+2], "/"))
			if branchErr != nil {
				return mapping, branchErr
			}
			path = append(path, branchSteps...)
			currentSchema = branch
			index += 2
		case "oneOf", "anyOf":
			if index+1 >= len(tokens) {
				return mapping, fmt.Errorf("%s token has no branch index", tokenValue)
			}
			branchIndex, parseErr := strconv.Atoi(tokens[index+1])
			if parseErr != nil {
				return mapping, parseErr
			}
			branch, branchErr := indexedSchema(currentSchema, tokenValue, branchIndex)
			if branchErr != nil {
				return mapping, branchErr
			}
			step, nextType, branchErr := r.verifyUnionBranch(currentType, branch, tokenValue, strings.Join(tokens[:index+2], "/"))
			if branchErr != nil {
				return mapping, branchErr
			}
			path = append(path, step)
			currentType, currentSchema = nextType, branch
			index += 2
		default:
			return mapping, fmt.Errorf("unsupported schema path token %q", tokenValue)
		}
	}
	mapping.GoType = currentType
	mapping.EvidencePaths = [][]EvidenceStep{path}
	mapping.Parent = parent
	mapping.Representation = representationFromPath(path)
	if err := r.verifySchemaPolicies(&mapping, identity, currentSchema); err != nil {
		return mapping, err
	}
	if len(mapping.EvidencePaths) == 0 || len(mapping.EvidencePaths[0]) == 0 {
		return mapping, errors.New("exact evidence path is empty")
	}
	return mapping, nil
}

func schemaIdentityParts(identity string) (string, []string, error) {
	if strings.HasPrefix(identity, "#/components/schemas/") {
		parts := strings.Split(identity, "/")
		if len(parts) < 4 {
			return "", nil, fmt.Errorf("invalid component identity %s", identity)
		}
		return strings.Join(parts[:4], "/"), parts[4:], nil
	}
	if strings.HasPrefix(identity, "inline:") {
		if index := strings.Index(identity, "/"); index >= 0 {
			return identity[:index], strings.Split(identity[index+1:], "/"), nil
		}
		return identity, nil, nil
	}
	return "", nil, fmt.Errorf("unknown schema identity %s", identity)
}

func (r *schemaResolver) resolveRoot(base string) (string, []EvidenceStep, string, error) {
	if strings.HasPrefix(base, "#/components/schemas/") {
		component := strings.TrimPrefix(base, "#/components/schemas/")
		if typ, ok := componentType(component, r.types, r.fileTypes); ok {
			return typ.Name, []EvidenceStep{{
				Kind: "type-declaration", GoType: typ.Name, TypeIdentity: typ.TypeIdentity,
				SchemaPath: base, Location: typ.Location,
			}}, base, nil
		}
		for _, candidate := range r.inventory.ReachableSchemas {
			if !strings.HasPrefix(candidate.Identity, "#/components/schemas/") || candidate.Identity == base {
				continue
			}
			rootName := strings.TrimPrefix(candidate.Identity, "#/components/schemas/")
			if strings.Contains(rootName, "/") {
				continue
			}
			owner, ownerOK := componentType(rootName, r.types, r.fileTypes)
			if !ownerOK {
				continue
			}
			property, ok := directReferenceProperty(candidate.Schema, base)
			if !ok {
				continue
			}
			field, _, fieldErr := r.fieldForJSON(owner.Name, property)
			if fieldErr != nil {
				return "", nil, "", fieldErr
			}
			return field.Type, []EvidenceStep{
				{Kind: "type-declaration", GoType: owner.Name, TypeIdentity: owner.TypeIdentity, SchemaPath: candidate.Identity, Location: owner.Location},
				{Kind: "referenced-component-field", GoType: field.Type, TypeIdentity: field.TypeIdentity, GoField: field.Name, JSONName: property, SchemaPath: base, Location: field.Location},
			}, candidate.Identity, nil
		}
	}
	for _, operation := range r.schemaOperations {
		for _, parameter := range operation.Parameters {
			if parameter.Schema == base {
				return parameter.GoType, []EvidenceStep{{
					Kind: "operation-parameter", GoType: parameter.GoType, GoField: parameter.RequestField,
					SchemaPath: base, Detail: operation.OperationID, Location: parameter.Serialization,
				}}, operation.OperationID, nil
			}
		}
		for _, body := range operation.Bodies {
			if body.Schema == base {
				return body.GoType, []EvidenceStep{{
					Kind: "request-body", GoType: body.GoType, GoField: body.RequestField,
					SchemaPath: base, Detail: operation.OperationID, Location: body.Evidence,
				}}, operation.OperationID, nil
			}
		}
		for _, response := range operation.Responses {
			for _, media := range response.Media {
				if media.Schema == base {
					return response.ResultTypeOrError(), []EvidenceStep{{
						Kind: "response-result", GoType: response.ResultTypeOrError(),
						SchemaPath: base, Detail: operation.OperationID + " status " + response.Status,
						Location: response.Evidence,
					}}, operation.OperationID, nil
				}
			}
			for _, header := range response.Headers {
				if header.Schema == base {
					return header.GoType, []EvidenceStep{{
						Kind: "response-header", GoType: header.GoType,
						SchemaPath: base, Detail: operation.OperationID + " status " + response.Status + " header " + header.Name,
						Location: header.Evidence,
					}}, operation.OperationID, nil
				}
			}
		}
	}
	return "", nil, "", fmt.Errorf("no exact generated root for %s", base)
}

func directReferenceProperty(schema any, target string) (string, bool) {
	object, ok := schema.(map[string]any)
	if !ok {
		return "", false
	}
	properties, ok := object["properties"].(map[string]any)
	if !ok {
		return "", false
	}
	for name, child := range properties {
		if containsReference(child, target) {
			return name, true
		}
	}
	return "", false
}

func (r *schemaResolver) dereferenceSchema(schema any) any {
	object, ok := schema.(map[string]any)
	if !ok {
		return schema
	}
	ref, ok := object["$ref"].(string)
	if !ok {
		return schema
	}
	if target, exists := r.schemas[ref]; exists {
		return target.Schema
	}
	return schema
}

func objectValue(schema any, key string) map[string]any {
	object, _ := schema.(map[string]any)
	value, _ := object[key].(map[string]any)
	return value
}

func objectValueAny(schema any, key string) any {
	object, _ := schema.(map[string]any)
	return object[key]
}

func indexedSchema(schema any, key string, index int) (any, error) {
	object, ok := schema.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s parent is not an object", key)
	}
	values, ok := object[key].([]any)
	if !ok || index < 0 || index >= len(values) {
		return nil, fmt.Errorf("%s branch %d is absent", key, index)
	}
	return values[index], nil
}

func (r *schemaResolver) namedType(value string) (TypeDecl, bool) {
	name := baseTypeName(value)
	typ, ok := r.types[name]
	return typ, ok
}

func baseTypeName(value string) string {
	value = strings.TrimSpace(value)
	for strings.HasPrefix(value, "*") {
		value = strings.TrimPrefix(value, "*")
	}
	if strings.HasPrefix(value, "[]") {
		return baseTypeName(strings.TrimPrefix(value, "[]"))
	}
	if index := strings.LastIndex(value, "."); index >= 0 {
		value = value[index+1:]
	}
	return value
}

func exportedPrimitiveName(value string) string {
	switch value {
	case "bool":
		return "Bool"
	case "int":
		return "Int"
	case "int32":
		return "Int32"
	case "int64":
		return "Int64"
	case "float32":
		return "Float32"
	case "float64":
		return "Float64"
	case "string":
		return "String"
	case "time.Time":
		return "Time"
	default:
		if value == "" {
			return value
		}
		return strings.ToUpper(value[:1]) + value[1:]
	}
}

func (r *schemaResolver) fieldForJSON(goType, name string) (Field, TypeDecl, error) {
	typ, ok := r.namedType(goType)
	if !ok {
		return Field{}, TypeDecl{}, fmt.Errorf("generated Go type %s has no declaration for property %s", goType, name)
	}
	for _, field := range typ.Fields {
		if field.JSONName == name {
			if field.JSONEvidence == nil {
				return Field{}, TypeDecl{}, fmt.Errorf("%s.%s has no exact JSON evidence", typ.Name, field.Name)
			}
			return field, typ, nil
		}
	}
	return Field{}, TypeDecl{}, fmt.Errorf("%s has no exact JSON field %s", typ.Name, name)
}

func sliceElement(value string) (string, bool) {
	value = strings.TrimSpace(strings.TrimPrefix(value, "*"))
	if !strings.HasPrefix(value, "[]") {
		return "", false
	}
	return strings.TrimPrefix(value, "[]"), true
}

func mapValue(value string) (string, bool) {
	value = strings.TrimSpace(strings.TrimPrefix(value, "*"))
	if !strings.HasPrefix(value, "map[") {
		return "", false
	}
	closeIndex := strings.Index(value, "]")
	if closeIndex < 0 || closeIndex+1 >= len(value) {
		return "", false
	}
	return value[closeIndex+1:], true
}

func lastLocation(path []EvidenceStep) SourceLocation {
	if len(path) == 0 {
		return SourceLocation{}
	}
	return path[len(path)-1].Location
}

func (r *schemaResolver) verifyFlattenedBranch(goType string, branch any, schemaPath string) ([]EvidenceStep, error) {
	branch = r.dereferenceSchema(branch)
	properties := objectValue(branch, "properties")
	steps := []EvidenceStep{{
		Kind: "allOf-branch", GoType: goType, SchemaPath: schemaPath,
		Location: r.typeLocation(goType), Detail: "flattened branch",
	}}
	for _, name := range slices.Sorted(maps.Keys(properties)) {
		field, _, err := r.fieldForJSON(goType, name)
		if err != nil {
			return nil, fmt.Errorf("allOf branch property %s: %w", name, err)
		}
		steps = append(steps, EvidenceStep{
			Kind: "allOf-flattened-field", GoType: field.Type, TypeIdentity: field.TypeIdentity,
			GoField: field.Name, JSONName: name, SchemaPath: schemaPath + "/properties/" + name,
			Location: field.Location,
		})
	}
	return steps, nil
}

func (r *schemaResolver) verifyUnionBranch(goType string, branch any, composition, schemaPath string) (EvidenceStep, string, error) {
	object, _ := branch.(map[string]any)
	if ref, ok := object["$ref"].(string); ok {
		targetName := goName(strings.TrimPrefix(ref, "#/components/schemas/"))
		wrapper, wrapperOK := r.namedType(goType)
		if !wrapperOK {
			return EvidenceStep{}, "", fmt.Errorf("%s wrapper %s has no declaration", composition, goType)
		}
		for _, field := range wrapper.Fields {
			if baseTypeName(field.Type) == targetName {
				return EvidenceStep{
					Kind: composition + "-branch-field", GoType: field.Type, TypeIdentity: field.TypeIdentity,
					GoField: field.Name, SchemaPath: schemaPath, Location: field.Location, Detail: ref,
				}, field.Type, nil
			}
		}
		return EvidenceStep{}, "", fmt.Errorf("%s wrapper %s has no branch field for %s", composition, wrapper.Name, ref)
	}
	required, _ := object["required"].([]any)
	if len(required) > 0 {
		name, _ := required[0].(string)
		field, _, err := r.fieldForJSON(goType, name)
		if err != nil {
			return EvidenceStep{}, "", fmt.Errorf("%s required branch: %w", composition, err)
		}
		return EvidenceStep{
			Kind: composition + "-required-field", GoType: field.Type, TypeIdentity: field.TypeIdentity,
			GoField: field.Name, JSONName: name, SchemaPath: schemaPath, Location: field.Location,
		}, goType, nil
	}
	return EvidenceStep{}, "", fmt.Errorf("%s branch has neither $ref nor required field evidence", composition)
}

func (r *schemaResolver) typeLocation(goType string) SourceLocation {
	if typ, ok := r.namedType(goType); ok {
		return typ.Location
	}
	return SourceLocation{}
}

func representationFromPath(path []EvidenceStep) string {
	if len(path) == 0 {
		return ""
	}
	return path[len(path)-1].Kind
}

func (r *schemaResolver) verifySchemaPolicies(mapping *SchemaMapping, identity spec.SchemaIdentity, schema any) error {
	schema = r.dereferenceSchema(schema)
	object, _ := schema.(map[string]any)
	if values, ok := object["enum"].([]any); ok {
		typ, typeOK := r.namedType(mapping.GoType)
		if !typeOK || len(typ.EnumValues) == 0 {
			mapping.EnumValues = append([]any(nil), values...)
			mapping.SemanticStatus = "requires-runtime-qualification"
			mapping.SemanticDeltaID = semanticDeltaID(mapping.API, mapping.Identity, "unconstrained-primitive-enum")
			mapping.Notes = append(mapping.Notes, "exact generated representation is an unconstrained primitive; static compatibility is not approved")
		} else {
			generated := make([]any, 0, len(typ.EnumValues))
			for _, value := range typ.EnumValues {
				generated = append(generated, value.WireValue)
			}
			if !equalJSONSet(values, generated) {
				return fmt.Errorf("enum wire values %v differ from OpenAPI %v", generated, values)
			}
			mapping.EnumValues = generated
			methods, err := r.requireMethods(typ.Name, "UnmarshalJSON", "IsValid")
			if err != nil {
				return err
			}
			mapping.Methods = appendUniqueMethods(mapping.Methods, methods...)
			mapping.Notes = append(mapping.Notes, "generated enum UnmarshalJSON preserves unknown wire text; IsValid reports membership")
		}
	}
	if identity.Nullable {
		if strings.HasPrefix(mapping.GoType, "[]") || strings.HasPrefix(mapping.GoType, "map[") {
			mapping.SemanticStatus = "requires-runtime-qualification"
			mapping.SemanticDeltaID = semanticDeltaID(mapping.API, mapping.Identity, "nullable-collection-collapse")
			mapping.Notes = append(mapping.Notes, "exact generated representation is a plain collection; absent, null, and empty behavior requires runtime wire qualification")
			return nil
		}
		base := baseTypeName(mapping.GoType)
		wrapperName := base
		if !strings.HasPrefix(wrapperName, "Nullable") {
			wrapperName = "Nullable" + exportedPrimitiveName(wrapperName)
		}
		if base == wrapperName {
			methods, err := r.requireMethods(wrapperName, "Get", "Set", "IsSet", "MarshalJSON", "UnmarshalJSON")
			if err != nil {
				return err
			}
			mapping.Methods = appendUniqueMethods(mapping.Methods, methods...)
		} else if strings.HasPrefix(mapping.GoType, "*") && strings.HasSuffix(identity.Identity, "/items") {
			mapping.Notes = append(mapping.Notes, "nullable array item is represented exactly by a native pointer element")
		} else {
			mapping.Complete = false
			mapping.Issues = append(mapping.Issues, fmt.Sprintf("nullable schema is represented as %s, not the available %s isSet wrapper", mapping.GoType, wrapperName))
			mapping.Notes = append(mapping.Notes, "generated representation cannot independently preserve the specified null state")
		}
	}
	for _, composition := range []string{"allOf", "oneOf", "anyOf"} {
		branches, ok := object[composition].([]any)
		if !ok {
			continue
		}
		if composition == "allOf" {
			for index, branch := range branches {
				steps, err := r.verifyFlattenedBranch(mapping.GoType, branch, fmt.Sprintf("%s/%s/%d", identity.Identity, composition, index))
				if err != nil {
					return err
				}
				mapping.EvidencePaths[0] = append(mapping.EvidencePaths[0], steps...)
			}
			continue
		}
		for index, branch := range branches {
			step, _, err := r.verifyUnionBranch(mapping.GoType, branch, composition, fmt.Sprintf("%s/%s/%d", identity.Identity, composition, index))
			if err != nil {
				return err
			}
			mapping.EvidencePaths[0] = append(mapping.EvidencePaths[0], step)
		}
		if _, requiredOnly := object["properties"]; !requiredOnly {
			methodNames := []string{"UnmarshalJSON", "MarshalJSON", "GetActualInstance", "GetActualInstanceValue"}
			typeName := baseTypeName(mapping.GoType)
			if _, hasRawJSON := r.methods[typeName]["RawJSON"]; hasRawJSON {
				methodNames = []string{"RawJSON", "UnmarshalJSON", "MarshalJSON"}
			}
			if composition == "oneOf" {
				if _, hasMatches := r.methods[typeName]["MatchedSchemas"]; hasMatches {
					methodNames = []string{
						"RawJSON", "MatchedSchemas", "IsAmbiguous", "UnmarshalJSON", "MarshalJSON",
						"GetActualInstance", "GetActualInstanceValue",
					}
					mapping.Notes = append(mapping.Notes,
						"generated oneOf retains authoritative raw JSON, preserves every accepted branch, and exposes ambiguity without claiming a unique instance")
				}
			}
			methods, err := r.requireMethods(typeName, methodNames...)
			if err != nil {
				return err
			}
			mapping.Methods = appendUniqueMethods(mapping.Methods, methods...)
		}
	}
	if discriminator, ok := object["discriminator"].(map[string]any); ok {
		propertyName, _ := discriminator["propertyName"].(string)
		targets, _ := discriminator["mapping"].(map[string]any)
		if propertyName == "" || len(targets) == 0 {
			return errors.New("discriminator property or mapping is empty")
		}
		rootName := baseTypeName(mapping.GoType)
		for _, wireValue := range slices.Sorted(maps.Keys(targets)) {
			rawTarget := targets[wireValue]
			target, _ := rawTarget.(string)
			targetName := goName(strings.TrimPrefix(target, "#/components/schemas/"))
			if _, ok := r.types[targetName]; !ok {
				return fmt.Errorf("discriminator target %s has no declaration", target)
			}
			if _, _, err := r.fieldForJSON(targetName, propertyName); err != nil {
				return fmt.Errorf("discriminator target %s property: %w", target, err)
			}
			constructor := targetName + "As" + rootName
			method, ok := r.methods[""][constructor]
			if !ok {
				return fmt.Errorf("discriminator constructor %s is absent", constructor)
			}
			mapping.Methods = appendUniqueMethods(mapping.Methods, MethodProof{Type: "", Method: constructor, Location: method.Location})
			mapping.EvidencePaths[0] = append(mapping.EvidencePaths[0], EvidenceStep{
				Kind: "discriminator-mapping", GoType: targetName, SchemaPath: identity.Identity,
				Detail: wireValue + "=" + target, Location: r.types[targetName].Location,
			})
		}
	}
	return nil
}

func semanticDeltaID(api, identity, family string) string {
	sum := digest([]byte(api + "\x00" + identity + "\x00" + family))
	return "WIRE-DELTA-" + strings.ToUpper(sum[:16])
}

func enumUnknownSentinel(goType string, specShape any, known []any) (any, error) {
	baseType := strings.TrimSpace(goType)
	for strings.HasPrefix(baseType, "*") {
		baseType = strings.TrimSpace(strings.TrimPrefix(baseType, "*"))
	}
	specType, specFormat, err := primitiveSchemaType(specShape)
	if err != nil {
		return nil, err
	}
	const stringSentinel = "__alpaca_wire_unknown_enum_sentinel__"
	switch baseType {
	case "string":
		if specType != "string" {
			return nil, fmt.Errorf("generated string conflicts with spec type %q", specType)
		}
		for _, value := range known {
			text, ok := value.(string)
			if !ok {
				return nil, fmt.Errorf("string enum contains %T", value)
			}
			if text == stringSentinel {
				return nil, errors.New("reviewed string sentinel collides with a known enum value")
			}
		}
		return stringSentinel, nil
	case "bool":
		if specType != "boolean" {
			return nil, fmt.Errorf("generated bool conflicts with spec type %q", specType)
		}
		present := map[bool]bool{}
		for _, value := range known {
			boolean, ok := value.(bool)
			if !ok {
				return nil, fmt.Errorf("boolean enum contains %T", value)
			}
			present[boolean] = true
		}
		for _, candidate := range []bool{false, true} {
			if !present[candidate] {
				return candidate, nil
			}
		}
		return nil, errors.New("boolean enum exhausts all representable values")
	}
	signedBits := map[string]int{"int8": 8, "int16": 16, "int32": 32, "int64": 64}
	if bits, ok := signedBits[baseType]; ok {
		if specType != "integer" || (specFormat != "" && specFormat != baseType) {
			return nil, fmt.Errorf("generated %s conflicts with spec type %q format %q", baseType, specType, specFormat)
		}
		low, high := signedBounds(bits)
		values := map[int64]bool{}
		minimum, maximum := high, low
		for _, value := range known {
			number, err := integerText(value)
			if err != nil {
				return nil, err
			}
			parsed, err := strconv.ParseInt(number, 10, bits)
			if err != nil {
				return nil, fmt.Errorf("known enum value %q is not representable as %s: %w", number, baseType, err)
			}
			values[parsed] = true
			if parsed < minimum {
				minimum = parsed
			}
			if parsed > maximum {
				maximum = parsed
			}
		}
		var candidate int64
		switch {
		case maximum < high:
			candidate = maximum + 1
		case minimum > low:
			candidate = minimum - 1
		default:
			sortedValues := make([]int64, 0, len(values))
			for value := range values {
				sortedValues = append(sortedValues, value)
			}
			sort.Slice(sortedValues, func(i, j int) bool { return sortedValues[i] < sortedValues[j] })
			found := false
			for index := 1; index < len(sortedValues); index++ {
				if sortedValues[index-1] < sortedValues[index]-1 {
					candidate = sortedValues[index-1] + 1
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("%s enum exhausts all representable sentinel candidates", baseType)
			}
		}
		if values[candidate] {
			return nil, fmt.Errorf("%s sentinel %d collides with known enum", baseType, candidate)
		}
		return json.Number(strconv.FormatInt(candidate, 10)), nil
	}
	unsignedBits := map[string]int{"uint8": 8, "uint16": 16, "uint32": 32, "uint64": 64}
	if bits, ok := unsignedBits[baseType]; ok {
		if specType != "integer" || (specFormat != "" && specFormat != baseType) {
			return nil, fmt.Errorf("generated %s conflicts with spec type %q format %q", baseType, specType, specFormat)
		}
		high := unsignedHigh(bits)
		values := map[uint64]bool{}
		var maximum uint64
		minimum := high
		for _, value := range known {
			number, err := integerText(value)
			if err != nil {
				return nil, err
			}
			parsed, err := strconv.ParseUint(number, 10, bits)
			if err != nil {
				return nil, fmt.Errorf("known enum value %q is not representable as %s: %w", number, baseType, err)
			}
			values[parsed] = true
			if parsed < minimum {
				minimum = parsed
			}
			if parsed > maximum {
				maximum = parsed
			}
		}
		var candidate uint64
		switch {
		case maximum < high:
			candidate = maximum + 1
		case minimum > 0:
			candidate = minimum - 1
		default:
			sortedValues := make([]uint64, 0, len(values))
			for value := range values {
				sortedValues = append(sortedValues, value)
			}
			sort.Slice(sortedValues, func(i, j int) bool { return sortedValues[i] < sortedValues[j] })
			found := false
			for index := 1; index < len(sortedValues); index++ {
				if sortedValues[index-1] < sortedValues[index]-1 {
					candidate = sortedValues[index-1] + 1
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("%s enum exhausts all representable sentinel candidates", baseType)
			}
		}
		if values[candidate] {
			return nil, fmt.Errorf("%s sentinel %d collides with known enum", baseType, candidate)
		}
		return json.Number(strconv.FormatUint(candidate, 10)), nil
	}
	return nil, fmt.Errorf("unsupported generated primitive enum type %q; supported types are string, bool, and fixed-width signed or unsigned integers", baseType)
}

func primitiveSchemaType(shape any) (string, string, error) {
	object, ok := shape.(map[string]any)
	if !ok {
		return "", "", fmt.Errorf("spec enum shape is %T, want object", shape)
	}
	var types []string
	switch value := object["type"].(type) {
	case string:
		types = append(types, value)
	case []any:
		for _, item := range value {
			text, ok := item.(string)
			if !ok {
				return "", "", fmt.Errorf("spec type member is %T", item)
			}
			if text != "null" {
				types = append(types, text)
			}
		}
	default:
		return "", "", fmt.Errorf("spec type is %T", object["type"])
	}
	if len(types) != 1 {
		return "", "", fmt.Errorf("spec enum has %d non-null primitive types", len(types))
	}
	format, _ := object["format"].(string)
	return types[0], format, nil
}

func integerText(value any) (string, error) {
	switch number := value.(type) {
	case json.Number:
		text := number.String()
		if strings.ContainsAny(text, ".eE") {
			return "", fmt.Errorf("enum number %q is not an integer", text)
		}
		return text, nil
	case int:
		return strconv.Itoa(number), nil
	case int8:
		return strconv.FormatInt(int64(number), 10), nil
	case int16:
		return strconv.FormatInt(int64(number), 10), nil
	case int32:
		return strconv.FormatInt(int64(number), 10), nil
	case int64:
		return strconv.FormatInt(number, 10), nil
	case uint:
		return strconv.FormatUint(uint64(number), 10), nil
	case uint8:
		return strconv.FormatUint(uint64(number), 10), nil
	case uint16:
		return strconv.FormatUint(uint64(number), 10), nil
	case uint32:
		return strconv.FormatUint(uint64(number), 10), nil
	case uint64:
		return strconv.FormatUint(number, 10), nil
	default:
		return "", fmt.Errorf("integer enum contains %T", value)
	}
}

func signedBounds(bits int) (int64, int64) {
	if bits == 64 {
		high := int64(^uint64(0) >> 1)
		return -high - 1, high
	}
	high := int64(1)<<(bits-1) - 1
	return -high - 1, high
}

func unsignedHigh(bits int) uint64 {
	if bits == 64 {
		return ^uint64(0)
	}
	return uint64(1)<<bits - 1
}

func (r *schemaResolver) requireMethods(receiver string, names ...string) ([]MethodProof, error) {
	var result []MethodProof
	for _, name := range names {
		method, ok := r.methods[receiver][name]
		if !ok {
			return nil, fmt.Errorf("%s.%s method is absent", receiver, name)
		}
		result = append(result, MethodProof{Type: receiver, Method: name, Location: method.Location})
	}
	return result, nil
}

func appendUniqueMethods(values []MethodProof, additions ...MethodProof) []MethodProof {
	for _, addition := range additions {
		found := false
		for _, value := range values {
			if value.Type == addition.Type && value.Method == addition.Method {
				found = true
				break
			}
		}
		if !found {
			values = append(values, addition)
		}
	}
	return values
}

func equalJSONSet(left, right []any) bool {
	if len(left) != len(right) {
		return false
	}
	normalize := func(values []any) ([]string, bool) {
		result := make([]string, 0, len(values))
		for _, value := range values {
			data, err := json.Marshal(value)
			if err != nil {
				return nil, false
			}
			result = append(result, string(data))
		}
		sort.Strings(result)
		return result, true
	}
	leftNorm, leftOK := normalize(left)
	rightNorm, rightOK := normalize(right)
	return leftOK && rightOK && reflect.DeepEqual(leftNorm, rightNorm)
}

func containsReference(value any, target string) bool {
	switch typed := value.(type) {
	case map[string]any:
		if ref, ok := typed["$ref"].(string); ok && ref == target {
			return true
		}
		for _, child := range typed {
			if containsReference(child, target) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if containsReference(child, target) {
				return true
			}
		}
	}
	return false
}

func (r ResponseMapping) ResultTypeOrError() string {
	if r.ResultType != "" {
		return r.ResultType
	}
	return "*GenericOpenAPIError"
}

func componentType(component string, byName map[string]TypeDecl, byStem map[string][]TypeDecl) (TypeDecl, bool) {
	if exact, ok := byStem[strings.ToLower(component)]; ok {
		for _, typ := range exact {
			if ast.IsExported(typ.Name) && !strings.HasPrefix(typ.Name, "Nullable") {
				return typ, true
			}
		}
		if len(exact) > 0 {
			return exact[0], true
		}
	}
	name := goName(component)
	typ, ok := byName[name]
	return typ, ok
}

func namedField(typ TypeDecl, name string) (Field, bool) {
	for _, field := range typ.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return Field{}, false
}

func compiledInfo(repoRoot, pattern string) (CompiledPackage, error) {
	if err := requireOfflineEnvironment(); err != nil {
		return CompiledPackage{}, err
	}
	goBinary, err := offlineGoExecutable(repoRoot)
	if err != nil {
		return CompiledPackage{}, err
	}
	versionCommand := exec.Command(goBinary, "version")
	versionCommand.Env = os.Environ()
	versionData, err := versionCommand.CombinedOutput()
	if err != nil {
		return CompiledPackage{}, fmt.Errorf("compiled package Go identity: %w: %s", err, strings.TrimSpace(string(versionData)))
	}
	cmd := exec.Command(goBinary, "list", "-export", "-json", pattern)
	cmd.Dir = repoRoot
	cmd.Env = os.Environ()
	data, err := cmd.CombinedOutput()
	if err != nil {
		return CompiledPackage{}, fmt.Errorf("compiled package information: %w: %s", err, strings.TrimSpace(string(data)))
	}
	var raw struct {
		ImportPath string
		Name       string
		GoFiles    []string
		Imports    []string
		Export     string
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return CompiledPackage{}, err
	}
	if raw.Export == "" {
		return CompiledPackage{}, errors.New("go list returned no compiled export data")
	}
	sort.Strings(raw.Imports)
	return CompiledPackage{
		ImportPath: raw.ImportPath, Name: raw.Name, GoFiles: len(raw.GoFiles), Imports: raw.Imports,
		ExportVerified: true, GoPolicy: "active offline toolchain satisfies root go.mod",
		Proof: "go list -export compiled the root generated package with the inherited offline environment",
	}, nil
}

func requireOfflineEnvironment() error {
	required := map[string]string{"GOWORK": "off", "GOPROXY": "off", "GOSUMDB": "off"}
	for name, want := range required {
		if got := os.Getenv(name); got != want {
			return fmt.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	if !strings.Contains(os.Getenv("GOFLAGS"), "-mod=readonly") {
		return fmt.Errorf("GOFLAGS must contain -mod=readonly")
	}
	return nil
}

func offlineGoExecutable(repoRoot string) (string, error) {
	modData, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		return "", err
	}
	required := ""
	for _, line := range strings.Split(string(modData), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "go" {
			required = fields[1]
			break
		}
	}
	if required == "" {
		return "", errors.New("root go.mod has no Go version")
	}
	current := strings.TrimPrefix(runtime.Version(), "go")
	if compareGoVersions(current, required) >= 0 {
		return filepath.Join(runtime.GOROOT(), "bin", "go"), nil
	}
	moduleCache := os.Getenv("GOMODCACHE")
	if moduleCache == "" {
		goPath := os.Getenv("GOPATH")
		if goPath == "" {
			home, homeErr := os.UserHomeDir()
			if homeErr != nil {
				return "", homeErr
			}
			goPath = filepath.Join(home, "go")
		}
		moduleCache = filepath.Join(strings.Split(goPath, string(os.PathListSeparator))[0], "pkg", "mod")
	}
	candidate := filepath.Join(moduleCache, "golang.org", fmt.Sprintf("toolchain@v0.0.1-go%s.%s-%s", required, runtime.GOOS, runtime.GOARCH), "bin", "go")
	// #nosec G703 -- candidate resolves the pinned Go toolchain binary under GOMODCACHE.
	if info, statErr := os.Stat(candidate); statErr != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("offline Go %s executable is unavailable at %s", required, candidate)
	}
	return candidate, nil
}

func compareGoVersions(left, right string) int {
	parse := func(value string) [3]int {
		var result [3]int
		parts := strings.Split(value, ".")
		for index := 0; index < len(parts) && index < len(result); index++ {
			digits := strings.TrimRightFunc(parts[index], func(r rune) bool { return r < '0' || r > '9' })
			result[index], _ = strconv.Atoi(digits)
		}
		return result
	}
	l, r := parse(left), parse(right)
	for index := range l {
		if l[index] < r[index] {
			return -1
		}
		if l[index] > r[index] {
			return 1
		}
	}
	return 0
}

func scanTree(root string) (treeManifest, error) {
	var entries []fileEntry
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root || entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("non-regular generated file %s", path)
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		content, err := safetree.ReadRegular(path)
		if err != nil {
			return err
		}
		entries = append(entries, fileEntry{Path: filepath.ToSlash(relative), SHA256: digest(content), Size: int64(len(content))})
		return nil
	})
	if err != nil {
		return treeManifest{}, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	data, err := json.Marshal(entries)
	if err != nil {
		return treeManifest{}, err
	}
	return treeManifest{FileCount: len(entries), TreeSHA256: digest(data), Files: entries}, nil
}

func enumValues(repoRoot string, fset *token.FileSet, file *ast.File) map[string][]EnumValue {
	result := map[string][]EnumValue{}
	current := ""
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, raw := range gen.Specs {
			spec, ok := raw.(*ast.ValueSpec)
			if !ok {
				continue
			}
			if spec.Type != nil {
				if id, ok := spec.Type.(*ast.Ident); ok {
					current = id.Name
				}
			}
			if current != "" {
				for index, name := range spec.Names {
					var wire any
					if index < len(spec.Values) {
						wire = literalValue(spec.Values[index])
					} else if len(spec.Values) == 1 {
						wire = literalValue(spec.Values[0])
					}
					if wire != nil {
						result[current] = append(result[current], EnumValue{
							Identifier: name.Name, WireValue: wire,
							Location: location(repoRoot, fset, name.Pos()),
						})
					}
				}
			}
		}
	}
	return result
}

func enrichCustomJSONBindings(repoRoot string, fset *token.FileSet, file *ast.File, output *File) {
	typeByName := map[string]*TypeDecl{}
	for index := range output.Types {
		typeByName[output.Types[index].Name] = &output.Types[index]
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "ToMap" || fn.Recv == nil {
			continue
		}
		typ := typeByName[receiverName(fn)]
		if typ == nil {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			assign, ok := node.(*ast.AssignStmt)
			if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
				return true
			}
			index, ok := assign.Lhs[0].(*ast.IndexExpr)
			if !ok {
				return true
			}
			jsonName := stringLiteralFromExpr(index.Index)
			fieldName := requestSelectorAny(assign.Rhs[0])
			if jsonName == "" || fieldName == "" {
				return true
			}
			for fieldIndex := range typ.Fields {
				if typ.Fields[fieldIndex].Name != fieldName {
					continue
				}
				if typ.Fields[fieldIndex].JSONName != "" {
					continue
				}
				loc := location(repoRoot, fset, assign.Pos())
				typ.Fields[fieldIndex].JSONName = jsonName
				typ.Fields[fieldIndex].JSONSource = "ToMap"
				typ.Fields[fieldIndex].JSONEvidence = &loc
			}
			return true
		})
	}
}

func exportedFieldName(value string) string {
	if value == "" {
		return value
	}
	return strings.ToUpper(value[:1]) + value[1:]
}

func requestSelectorAny(expr ast.Expr) string {
	var result string
	ast.Inspect(expr, func(node ast.Node) bool {
		if result != "" {
			return false
		}
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if _, ok := selector.X.(*ast.Ident); ok {
			result = selector.Sel.Name
		}
		return true
	})
	return result
}

func literalValue(expr ast.Expr) any {
	literal, ok := expr.(*ast.BasicLit)
	if !ok {
		return nil
	}
	switch literal.Kind {
	case token.STRING, token.CHAR:
		value, err := strconv.Unquote(literal.Value)
		if err == nil {
			return value
		}
	case token.INT:
		value, err := strconv.ParseInt(literal.Value, 0, 64)
		if err == nil {
			return value
		}
	case token.FLOAT:
		value, err := strconv.ParseFloat(literal.Value, 64)
		if err == nil {
			return value
		}
	}
	return nil
}

func qualifyTypeInformation(files []File, checked *types.Package) {
	for fileIndex := range files {
		for typeIndex := range files[fileIndex].Types {
			decl := &files[fileIndex].Types[typeIndex]
			object, ok := checked.Scope().Lookup(decl.Name).(*types.TypeName)
			if !ok {
				continue
			}
			decl.TypeIdentity = types.TypeString(object.Type(), packageQualifier)
			decl.Underlying = types.TypeString(object.Type().Underlying(), packageQualifier)
			structType, ok := object.Type().Underlying().(*types.Struct)
			if !ok {
				continue
			}
			for fieldIndex := range decl.Fields {
				field := &decl.Fields[fieldIndex]
				for index := 0; index < structType.NumFields(); index++ {
					objectField := structType.Field(index)
					if objectField.Name() == field.Name {
						field.TypeIdentity = types.TypeString(objectField.Type(), packageQualifier)
						break
					}
				}
			}
		}
	}
}

func packageQualifier(pkg *types.Package) string {
	if pkg == nil {
		return ""
	}
	return pkg.Name()
}

func methodInfo(repoRoot string, fset *token.FileSet, fn *ast.FuncDecl) Method {
	return Method{
		Receiver: receiverName(fn), Name: fn.Name.Name, Params: fieldListString(fset, fn.Type.Params),
		Results: fieldListString(fset, fn.Type.Results), Exported: ast.IsExported(fn.Name.Name),
		Location: location(repoRoot, fset, fn.Pos()),
	}
}

func receiverName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	switch typed := fn.Recv.List[0].Type.(type) {
	case *ast.Ident:
		return typed.Name
	case *ast.StarExpr:
		if id, ok := typed.X.(*ast.Ident); ok {
			return id.Name
		}
	}
	return ""
}

func fieldListString(fset *token.FileSet, fields *ast.FieldList) string {
	if fields == nil {
		return ""
	}
	return exprString(fset, fields)
}

func fieldListTypes(fset *token.FileSet, fields *ast.FieldList) []string {
	if fields == nil {
		return nil
	}
	var result []string
	for _, field := range fields.List {
		count := len(field.Names)
		if count == 0 {
			count = 1
		}
		for range count {
			result = append(result, exprString(fset, field.Type))
		}
	}
	return result
}

func exprString(fset *token.FileSet, node any) string {
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, node); err != nil {
		return ""
	}
	return buf.String()
}

func location(repoRoot string, fset *token.FileSet, pos token.Pos) SourceLocation {
	p := fset.Position(pos)
	rel, err := filepath.Rel(repoRoot, p.Filename)
	if err != nil {
		rel = p.Filename
	}
	return SourceLocation{File: filepath.ToSlash(rel), Line: p.Line}
}

func requestSelector(expr ast.Expr) string {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if id, ok := sel.X.(*ast.Ident); ok && id.Name == "r" {
		return sel.Sel.Name
	}
	return ""
}

func stringLiteralFromExpr(expr ast.Expr) string {
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		value, _ := strconv.Unquote(lit.Value)
		return value
	}
	return ""
}

func concatenatedString(expr ast.Expr) string {
	switch typed := expr.(type) {
	case *ast.BasicLit:
		return stringLiteralFromExpr(typed)
	case *ast.BinaryExpr:
		return concatenatedString(typed.X) + concatenatedString(typed.Y)
	}
	return ""
}

func stringSlice(expr ast.Expr) []string {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	var result []string
	for _, element := range lit.Elts {
		if value := stringLiteralFromExpr(element); value != "" {
			result = append(result, value)
		}
	}
	return result
}

func statusCode(value string) (int, bool) {
	code, err := strconv.Atoi(value)
	return code, err == nil
}

func isArraySchema(schema any) bool {
	object, _ := schema.(map[string]any)
	value, _ := object["type"].(string)
	return value == "array"
}

func compatibleSetterType(fieldType, bindingType string) bool {
	fieldType = strings.TrimPrefix(fieldType, "*")
	return fieldType == bindingType
}

func expectedSchemaType(schema any) string {
	object, _ := schema.(map[string]any)
	if ref, ok := object["$ref"].(string); ok {
		return goName(strings.TrimPrefix(ref, "#/components/schemas/"))
	}
	if branches, ok := object["allOf"].([]any); ok {
		for _, branch := range branches {
			if result := expectedSchemaType(branch); result != "" {
				return result
			}
		}
	}
	typeName, _ := object["type"].(string)
	formatName, _ := object["format"].(string)
	switch typeName {
	case "string":
		switch formatName {
		case "date-time":
			return "time.Time"
		default:
			return "string"
		}
	case "integer":
		if formatName == "int64" {
			return "int64"
		}
		return "int32"
	case "number":
		if formatName == "double" {
			return "float64"
		}
		return "float32"
	case "boolean":
		return "bool"
	case "array":
		return "[]" + expectedSchemaType(object["items"])
	case "object":
		return "map[string]interface{}"
	}
	return ""
}

func expectedSchemaTypeResolved(schema any, inventory *spec.Inventory) string {
	object, _ := schema.(map[string]any)
	if ref, ok := object["$ref"].(string); ok {
		for _, identity := range inventory.ReachableSchemas {
			if identity.Identity == ref {
				if resolved := expectedSchemaType(identity.Schema); resolved != "" {
					return resolved
				}
			}
		}
	}
	return expectedSchemaType(schema)
}

func compatibleSchemaType(generated, expected string) bool {
	generated = strings.TrimPrefix(generated, "*")
	if generated == expected {
		return true
	}
	return baseTypeName(generated) == baseTypeName(expected)
}

func compatibleParameterSchema(generated, expected string, schema any) bool {
	object, _ := schema.(map[string]any)
	if ref, ok := object["$ref"].(string); ok {
		if baseTypeName(generated) == goName(strings.TrimPrefix(ref, "#/components/schemas/")) {
			return true
		}
	}
	return compatibleSchemaType(generated, expected)
}

func goName(value string) string {
	parts := strings.FieldsFunc(value, func(r rune) bool { return r == '_' || r == '-' || r == ' ' || r == '.' })
	for i := range parts {
		if parts[i] == "" {
			continue
		}
		parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
	}
	return strings.Join(parts, "")
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func canonical(value any) ([]byte, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func publish(repoRoot string, outputs map[string][]byte) error {
	lock, err := processlock.Acquire(inventoryLockPath(repoRoot))
	if err != nil {
		return mapInventoryLockError(err)
	}
	publishErr := publishLocked(repoRoot, outputs)
	return errors.Join(publishErr, lock.Release())
}

func publishLocked(repoRoot string, outputs map[string][]byte) error {
	if err := recoverInventoryTransaction(repoRoot, os.Rename); err != nil {
		return err
	}
	root := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))
	stagedRoot := filepath.Join(root, "staged")
	backupRoot := filepath.Join(root, "backup")
	paths := slices.Sorted(maps.Keys(outputs))
	items := make([]inventoryJournalItem, 0, len(paths))
	for index, path := range paths {
		stagedRelative, err := filepath.Rel(
			repoRoot,
			filepath.Join(stagedRoot, fmt.Sprintf("%02d-%s", index, filepath.Base(path))),
		)
		if err != nil {
			return err
		}
		backupRelative, err := filepath.Rel(
			repoRoot,
			filepath.Join(backupRoot, fmt.Sprintf("%02d-%s", index, filepath.Base(path))),
		)
		if err != nil {
			return err
		}
		staged := filepath.Join(repoRoot, stagedRelative)
		if err := os.MkdirAll(filepath.Dir(staged), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(staged, outputs[path], 0o644); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(repoRoot, filepath.Dir(backupRelative)), 0o755); err != nil {
			return err
		}
		items = append(items, inventoryJournalItem{
			Name:   path,
			Staged: filepath.ToSlash(stagedRelative),
			Final:  path,
			Backup: filepath.ToSlash(backupRelative),
		})
	}
	return publishInventoryTransaction(repoRoot, items, os.Rename)
}
