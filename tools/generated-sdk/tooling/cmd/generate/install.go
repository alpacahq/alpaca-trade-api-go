package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/generatortrust"
	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/safetree"
	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/spec"
)

const (
	installedGeneratedRelDir  = "internal/generated"
	generationReportRelPath   = "tools/generated-sdk/evidence/generation.json"
	sourceManifestRelPath     = "tools/generated-sdk/evidence/generated-source-manifest.json"
	installTransactionRelDir  = "tools/generated-sdk/.transactions"
	installProcessLockRelPath = "tools/generated-sdk/.transactions/generation-install.flock"
	installLockRelPath        = "tools/generated-sdk/.transactions/generation-install.lock"
	installJournalRelPath     = "tools/generated-sdk/.transactions/generation-install.json"
	specUpdateLockRelPath     = "tools/generated-sdk/.transactions/spec-update.lock"
	specUpdateJournalRelPath  = "tools/generated-sdk/.transactions/spec-update.json"
)

var (
	errAbandonedInstallTransaction = errors.New("an incomplete generated SDK installation transaction exists; run make generated-sdk-generation-rollback")
	errActiveSpecUpdateTransaction = errors.New("a generated SDK specification adoption transaction is active; wait for it to finish, or run make generated-sdk-spec-update-rollback if it was interrupted")
	errLiveInstallTransaction      = errors.New("another generated SDK installation or recovery process is currently active; wait for it to finish")
	installTokenRegex              = regexp.MustCompile(`^[0-9a-f]{12}$`)
	sha256HexRegex                 = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type generationReport struct {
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
	ToolingSHA256          string   `json:"tooling_sha256"`
	TradingSpecSHA256      string   `json:"trading_spec_sha256"`
	TrustRootSHA256        string   `json:"trust_root_sha256"`
	TrustedContainers      []string `json:"trusted_containers"`
	TrustedTestContainers  []string `json:"trusted_test_containers"`
}

type generatedFileRecord struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

type generatedSourceManifest struct {
	Files                  []generatedFileRecord `json:"files"`
	GenerationReportPath   string                `json:"generation_report_path"`
	GenerationReportSHA256 string                `json:"generation_report_sha256"`
	Purpose                string                `json:"purpose"`
	SchemaVersion          int                   `json:"schema_version"`
	Status                 string                `json:"status"`
}

type sourceChange struct {
	Kind string
	Path string
}

type installJournal struct {
	Applied       int                `json:"applied"`
	Entries       []installSwapEntry `json:"entries"`
	Phase         string             `json:"phase"`
	SchemaVersion int                `json:"schema_version"`
}

type installSwapEntry struct {
	BackupPath  string `json:"backup_path,omitempty"`
	Destination string `json:"destination"`
	HadFinal    bool   `json:"had_final"`
	IsDir       bool   `json:"is_dir"`
	StagePath   string `json:"stage_path"`
}

func buildGenerationEvidence(
	repoRoot, candidateDir string,
	trust *generatortrust.TrustRoot,
	firstRaw, secondRaw, installedTree string,
	installedFiles int,
) ([]byte, []byte, error) {
	report, err := buildGenerationReport(
		repoRoot, trust, firstRaw, secondRaw, installedTree, installedFiles,
	)
	if err != nil {
		return nil, nil, err
	}
	reportBytes, err := spec.Canonical(report)
	if err != nil {
		return nil, nil, err
	}
	manifest, err := buildGeneratedSourceManifest(candidateDir, digestBytes(reportBytes))
	if err != nil {
		return nil, nil, err
	}
	manifestBytes, err := spec.Canonical(manifest)
	if err != nil {
		return nil, nil, err
	}
	return reportBytes, manifestBytes, nil
}

func buildGenerationReport(
	repoRoot string,
	trust *generatortrust.TrustRoot,
	firstRaw, secondRaw, installedTree string,
	installedFiles int,
) (generationReport, error) {
	containers := make([]string, 0, len(trust.Container.Platforms))
	for _, platform := range trust.Container.Platforms {
		containers = append(containers, generatortrust.ImageReference(trust, platform))
	}
	slices.Sort(containers)

	testContainers := make([]string, 0, len(trust.TestContainer.Platforms))
	for _, platform := range trust.TestContainer.Platforms {
		testContainers = append(testContainers, generatortrust.TestImageReference(trust, platform))
	}
	slices.Sort(testContainers)

	readVerifiedArtifactDigest := func(label string, artifact generatortrust.Artifact) (string, error) {
		if artifact.Path == "" || artifact.SHA256 == "" {
			return "", fmt.Errorf("missing trusted %s artifact metadata", label)
		}
		data, err := safetree.ReadRegular(filepath.Join(repoRoot, filepath.FromSlash(artifact.Path)))
		if err != nil {
			return "", err
		}
		digest := digestBytes(data)
		if digest != artifact.SHA256 {
			return "", fmt.Errorf(
				"trusted %s (%s) digest changed from verified snapshot: got %s, want %s",
				label,
				artifact.Path,
				digest,
				artifact.SHA256,
			)
		}
		return digest, nil
	}
	tradingSpec, err := readVerifiedArtifactDigest("trading specification", trust.Specifications["trading"])
	if err != nil {
		return generationReport{}, err
	}
	marketDataSpec, err := readVerifiedArtifactDigest("market-data specification", trust.Specifications["market-data"])
	if err != nil {
		return generationReport{}, err
	}
	provenanceDigest, err := readVerifiedArtifactDigest("specification provenance", trust.PolicyArtifacts["provenance"])
	if err != nil {
		return generationReport{}, err
	}
	featureAllowlistDigest, err := readVerifiedArtifactDigest("feature allowlist", trust.PolicyArtifacts["feature_allowlist"])
	if err != nil {
		return generationReport{}, err
	}
	overlayDigest, err := readVerifiedArtifactDigest("generator overlays", trust.TemplateArtifacts["overlays"])
	if err != nil {
		return generationReport{}, err
	}
	trustRootBytes, err := safetree.ReadRegular(filepath.Join(repoRoot, filepath.FromSlash(generatortrust.TrustRootPath)))
	if err != nil {
		return generationReport{}, err
	}
	expectedTrustBytes, err := spec.Canonical(trust)
	if err != nil {
		return generationReport{}, err
	}
	if !bytes.Equal(trustRootBytes, expectedTrustBytes) {
		return generationReport{}, errors.New("generator trust root changed or is non-canonical relative to verified snapshot")
	}
	trustRootDigest := digestBytes(trustRootBytes)
	toolingHash, err := toolingDigest(repoRoot)
	if err != nil {
		return generationReport{}, err
	}

	return generationReport{
		CompileStatus:          "pass",
		Deterministic:          true,
		FeatureAllowlistSHA256: featureAllowlistDigest,
		FirstRawTreeSHA256:     firstRaw,
		FormatterGoVersion:     "go" + trust.TestContainer.GoVersion,
		Generator:              "OpenAPI Generator " + trust.Generator.Version,
		GoToolchains:           append([]string(nil), trust.GoToolchains...),
		InstalledFiles:         installedFiles,
		InstalledTreeSHA256:    installedTree,
		MarketDataSpecSHA256:   marketDataSpec,
		OverlaySHA256:          overlayDigest,
		ProvenanceSHA256:       provenanceDigest,
		Purpose:                "deterministic-generated-source",
		SchemaVersion:          1,
		SecondRawTreeSHA256:    secondRaw,
		Status:                 "pass",
		ToolingSHA256:          toolingHash,
		TradingSpecSHA256:      tradingSpec,
		TrustRootSHA256:        trustRootDigest,
		TrustedContainers:      containers,
		TrustedTestContainers:  testContainers,
	}, nil
}

func buildGeneratedSourceManifest(generatedRoot, reportSHA256 string) (generatedSourceManifest, error) {
	if err := safetree.Validate(generatedRoot); err != nil {
		return generatedSourceManifest{}, err
	}
	files, err := fileDigests(generatedRoot)
	if err != nil {
		return generatedSourceManifest{}, err
	}
	paths := make([]string, 0, len(files))
	for relative := range files {
		paths = append(paths, relative)
	}
	slices.Sort(paths)

	records := make([]generatedFileRecord, 0, len(paths))
	for _, relative := range paths {
		data, err := safetree.ReadRegular(filepath.Join(generatedRoot, filepath.FromSlash(relative)))
		if err != nil {
			return generatedSourceManifest{}, err
		}
		records = append(records, generatedFileRecord{
			Path:   installedGeneratedRelDir + "/" + relative,
			SHA256: digestBytes(data),
			Size:   len(data),
		})
	}
	return generatedSourceManifest{
		Files:                  records,
		GenerationReportPath:   generationReportRelPath,
		GenerationReportSHA256: reportSHA256,
		Purpose:                "complete-generated-source",
		SchemaVersion:          1,
		Status:                 "pass",
	}, nil
}

func toolingDigest(repoRoot string) (string, error) {
	files := map[string]string{}
	const goModRel = "tools/generated-sdk/go.mod"
	goModData, err := safetree.ReadRegular(filepath.Join(repoRoot, filepath.FromSlash(goModRel)))
	if err != nil {
		return "", err
	}
	files[goModRel] = digestBytes(goModData)

	const goSumRel = "tools/generated-sdk/go.sum"
	goSumPath := filepath.Join(repoRoot, filepath.FromSlash(goSumRel))
	if _, statErr := os.Lstat(goSumPath); statErr == nil {
		goSumData, readErr := safetree.ReadRegular(goSumPath)
		if readErr != nil {
			return "", readErr
		}
		files[goSumRel] = digestBytes(goSumData)
	} else if !os.IsNotExist(statErr) {
		return "", statErr
	}

	toolingDir := filepath.Join(repoRoot, "tools", "generated-sdk", "tooling")
	toolingFiles, err := toolingInputDigests(toolingDir)
	if err != nil {
		return "", err
	}
	for relative, digest := range toolingFiles {
		files["tools/generated-sdk/tooling/"+relative] = digest
	}
	return digestManifest(files), nil
}

func toolingInputDigests(toolingDir string) (map[string]string, error) {
	info, err := os.Lstat(toolingDir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s is not a contained directory", toolingDir)
	}
	digests := map[string]string{}
	goFileCount := 0
	walkErr := filepath.WalkDir(toolingDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(toolingDir, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		slashRel := filepath.ToSlash(relative)
		base := entry.Name()
		if slashRel != ".golangci.yml" && (base == "vendor" || strings.HasPrefix(base, ".")) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink not permitted in generated SDK tooling: %s", slashRel)
		}
		if entry.IsDir() {
			return nil
		}
		isGoSource := !strings.HasPrefix(base, ".") && filepath.Ext(base) == ".go"
		if !isGoSource && slashRel != ".golangci.yml" {
			return nil
		}
		data, err := safetree.ReadRegular(path)
		if err != nil {
			return err
		}
		if isGoSource {
			goFileCount++
		}
		digests[slashRel] = digestBytes(data)
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	if goFileCount == 0 {
		return nil, errors.New("generated SDK tooling directory contains no Go source files")
	}
	return digests, nil
}

func digestManifest(files map[string]string) string {
	keys := make([]string, 0, len(files))
	for key := range files {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var buffer bytes.Buffer
	for _, key := range keys {
		buffer.WriteString(key)
		buffer.WriteByte(0)
		buffer.WriteString(files[key])
		buffer.WriteByte(0)
	}
	return digestBytes(buffer.Bytes())
}

func verifyInstalledArtifacts(
	ctx context.Context,
	repoRoot, candidateDir string,
	expectedReportBytes, expectedManifestBytes []byte,
	compileInstalled func(context.Context, string) error,
) error {
	installedDir := filepath.Join(repoRoot, filepath.FromSlash(installedGeneratedRelDir))
	installedDigests, err := fileDigests(installedDir)
	if err != nil {
		return fmt.Errorf("validate installed generated source: %w", err)
	}
	candidateDigests, err := fileDigests(candidateDir)
	if err != nil {
		return err
	}
	if diffs := digestDifferences(installedDigests, candidateDigests); len(diffs) != 0 {
		return fmt.Errorf(
			"installed generated clients differ from deterministic generation (%d path(s), first=%s)",
			len(diffs),
			diffs[0],
		)
	}

	reportPath := filepath.Join(repoRoot, filepath.FromSlash(generationReportRelPath))
	actualReportBytes, err := safetree.ReadRegular(reportPath)
	if err != nil {
		return fmt.Errorf("read generation report: %w", err)
	}
	var actualReport generationReport
	if err := spec.DecodeStrict(actualReportBytes, &actualReport); err != nil {
		return fmt.Errorf("decode generation report: %w", err)
	}
	if !bytes.Equal(actualReportBytes, expectedReportBytes) {
		return errors.New("generation report differs from canonical replay")
	}

	manifestPath := filepath.Join(repoRoot, filepath.FromSlash(sourceManifestRelPath))
	actualManifestBytes, err := safetree.ReadRegular(manifestPath)
	if err != nil {
		return fmt.Errorf("read generated source manifest: %w", err)
	}
	var actualManifest generatedSourceManifest
	if err := spec.DecodeStrict(actualManifestBytes, &actualManifest); err != nil {
		return fmt.Errorf("decode generated source manifest: %w", err)
	}
	if !bytes.Equal(actualManifestBytes, expectedManifestBytes) {
		return errors.New("generated source manifest differs from canonical replay")
	}

	if err := compileInstalled(ctx, repoRoot); err != nil {
		return err
	}
	return nil
}

func verifyTrackedArtifacts(
	ctx context.Context,
	repoRoot string,
	enforcePinnedPatterns bool,
	compileInstalled func(context.Context, string, *generatortrust.TrustRoot) error,
) error {
	trust, err := generatortrust.Load(repoRoot)
	if err != nil {
		return err
	}
	installedDir := filepath.Join(repoRoot, filepath.FromSlash(installedGeneratedRelDir))
	installedDigests, err := fileDigests(installedDir)
	if err != nil {
		return fmt.Errorf("validate installed generated source: %w", err)
	}
	if len(installedDigests) == 0 {
		return errors.New("installed generated source tree contains no files")
	}
	if enforcePinnedPatterns {
		if err := validateCandidatePatterns(installedDir); err != nil {
			return err
		}
	}

	reportPath := filepath.Join(repoRoot, filepath.FromSlash(generationReportRelPath))
	actualReportBytes, err := safetree.ReadRegular(reportPath)
	if err != nil {
		return fmt.Errorf("read generation report: %w", err)
	}
	var actualReport generationReport
	if err := spec.DecodeStrict(actualReportBytes, &actualReport); err != nil {
		return fmt.Errorf("decode generation report: %w", err)
	}
	if !sha256HexRegex.MatchString(actualReport.FirstRawTreeSHA256) ||
		!sha256HexRegex.MatchString(actualReport.SecondRawTreeSHA256) {
		return errors.New("generation report raw tree digests are invalid")
	}
	if actualReport.FirstRawTreeSHA256 != actualReport.SecondRawTreeSHA256 {
		return errors.New("generation report raw tree digests differ")
	}

	expectedReportBytes, expectedManifestBytes, err := buildGenerationEvidence(
		repoRoot,
		installedDir,
		trust,
		actualReport.FirstRawTreeSHA256,
		actualReport.SecondRawTreeSHA256,
		digestManifest(installedDigests),
		len(installedDigests),
	)
	if err != nil {
		return err
	}
	return verifyInstalledArtifacts(
		ctx,
		repoRoot,
		installedDir,
		expectedReportBytes,
		expectedManifestBytes,
		func(compileCtx context.Context, rootPath string) error {
			return compileInstalled(compileCtx, rootPath, trust)
		},
	)
}

func compileInstalledPackages(ctx context.Context, repoRoot string, toolchains []string) error {
	compileRoot, err := os.MkdirTemp("", "generated-sdk-installed-compile-")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.RemoveAll(compileRoot)
	}()

	for _, toolchain := range toolchains {
		goCommand, err := goBinaryForToolchain(ctx, toolchain)
		if err != nil {
			return err
		}
		cache := filepath.Join(compileRoot, toolchain)
		if err := os.MkdirAll(cache, 0o700); err != nil {
			return err
		}
		// #nosec G204 -- goCommand is verified by goBinaryForToolchain and package arguments are fixed.
		command := exec.CommandContext(ctx, goCommand, "build", "./internal/generated/...")
		command.Dir = repoRoot
		command.Env = replaceEnvironment(
			withoutEnvironment(os.Environ(), "GOROOT"),
			map[string]string{
				"GOCACHE":     cache,
				"GOFLAGS":     "-mod=readonly",
				"GOPROXY":     "off",
				"GOSUMDB":     "off",
				"GOTOOLCHAIN": "local",
				"GOWORK":      "off",
			},
		)
		if output, err := command.CombinedOutput(); err != nil {
			return fmt.Errorf(
				"compile installed generated packages with Go %s: %w: %s",
				toolchain,
				err,
				strings.TrimSpace(string(output)),
			)
		}
	}
	return nil
}

func checkNoActiveInstallTransaction(repoRoot string) (resultErr error) {
	toolsSDKDir := filepath.Join(repoRoot, "tools", "generated-sdk")
	info, err := os.Lstat(toolsSDKDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a contained directory", toolsSDKDir)
	}
	transactionDir := filepath.Join(repoRoot, filepath.FromSlash(installTransactionRelDir))
	txInfo, err := os.Lstat(transactionDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !txInfo.IsDir() || txInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("generated SDK transaction state is not a contained directory")
	}
	processLock, hadProcessLock, err := probeExistingInstallProcessLock(repoRoot)
	if err != nil {
		return err
	}
	if processLock != nil {
		defer func() {
			resultErr = errors.Join(resultErr, releaseInstallProcessLock(processLock))
		}()
	}
	err = checkNoAbandonedInstallTransaction(repoRoot)
	if err != nil && !hadProcessLock && errors.Is(err, errAbandonedInstallTransaction) {
		// Re-probe once in case a live updater created the process lock concurrently.
		recheckLock, _, recheckErr := probeExistingInstallProcessLock(repoRoot)
		if recheckErr != nil {
			return recheckErr
		}
		if recheckLock != nil {
			defer func() {
				resultErr = errors.Join(resultErr, releaseInstallProcessLock(recheckLock))
			}()
			return checkNoAbandonedInstallTransaction(repoRoot)
		}
	}
	return err
}

func checkNoAbandonedInstallTransaction(repoRoot string) error {
	for _, relative := range []string{installJournalRelPath, installLockRelPath} {
		path := filepath.Join(repoRoot, filepath.FromSlash(relative))
		if _, statErr := os.Lstat(path); statErr == nil {
			return errAbandonedInstallTransaction
		} else if !os.IsNotExist(statErr) {
			return statErr
		}
	}
	return nil
}

func checkNoActiveSpecUpdateTransaction(repoRoot string) error {
	if err := validateOptionalContainedDir(repoRoot, installTransactionRelDir); err != nil {
		return err
	}
	for _, relative := range []string{specUpdateJournalRelPath, specUpdateLockRelPath} {
		path := filepath.Join(repoRoot, filepath.FromSlash(relative))
		info, statErr := os.Lstat(path)
		switch {
		case statErr == nil:
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%s is not a regular file", relative)
			}
			return errActiveSpecUpdateTransaction
		case !os.IsNotExist(statErr):
			return statErr
		}
	}
	return nil
}

func installGeneratedArtifactsLocked(
	ctx context.Context,
	repoRoot, candidateDir string,
	reportData, manifestData []byte,
	compileInstalled func(context.Context, string) error,
) (resultErr error) {
	if err := safetree.Validate(candidateDir); err != nil {
		return err
	}
	if err := checkNoAbandonedInstallTransaction(repoRoot); err != nil {
		return err
	}
	if err := checkNoActiveSpecUpdateTransaction(repoRoot); err != nil {
		return err
	}
	lockPath := filepath.Join(repoRoot, filepath.FromSlash(installLockRelPath))
	journalPath := filepath.Join(repoRoot, filepath.FromSlash(installJournalRelPath))
	if err := acquireInstallLock(repoRoot, lockPath); err != nil {
		return err
	}
	releaseLock := true
	defer func() {
		if releaseLock {
			resultErr = errors.Join(resultErr, removeInstallLock(lockPath))
		}
	}()

	token := digestBytes(reportData)[:12]
	entries, err := prepareInstallEntries(repoRoot, token)
	if err != nil {
		return err
	}
	journal := installJournal{
		Applied:       0,
		Entries:       entries,
		Phase:         "preparing",
		SchemaVersion: 1,
	}
	if err := createInstallJournal(journalPath, journal); err != nil {
		if os.IsExist(err) {
			return errors.New("an incomplete generated SDK installation transaction already exists; run make generated-sdk-generation-rollback")
		}
		return err
	}
	// Once the journal exists on disk, cleanupInstallTransaction owns lock removal on commit or
	// successful rollback; if rollback itself fails, the lock must remain beside the journal.
	releaseLock = false
	journalCreated := true
	committed := false
	defer func() {
		if resultErr != nil && journalCreated && !committed {
			resultErr = errors.Join(resultErr, rollbackInstallTransaction(repoRoot, journalPath))
		}
	}()

	if err := ensureContainedDir(repoRoot, "internal"); err != nil {
		return err
	}
	if err := ensureContainedDir(repoRoot, "tools/generated-sdk/evidence"); err != nil {
		return err
	}
	if err := stageTreeAt(candidateDir, filepath.Join(repoRoot, filepath.FromSlash(journal.Entries[0].StagePath))); err != nil {
		return err
	}
	if err := writeExclusiveSynced(filepath.Join(repoRoot, filepath.FromSlash(journal.Entries[1].StagePath)), reportData, 0o644); err != nil {
		return err
	}
	if err := writeExclusiveSynced(filepath.Join(repoRoot, filepath.FromSlash(journal.Entries[2].StagePath)), manifestData, 0o644); err != nil {
		return err
	}

	journal.Phase = "staged"
	if err := updateInstallJournal(journalPath, journal); err != nil {
		return err
	}

	for index := range journal.Entries {
		entry := journal.Entries[index]
		journal.Applied = index + 1
		journal.Phase = "applying"
		if err := updateInstallJournal(journalPath, journal); err != nil {
			return err
		}
		destination := filepath.Join(repoRoot, filepath.FromSlash(entry.Destination))
		stage := filepath.Join(repoRoot, filepath.FromSlash(entry.StagePath))
		if entry.HadFinal {
			backup := filepath.Join(repoRoot, filepath.FromSlash(entry.BackupPath))
			if err := os.Rename(destination, backup); err != nil {
				return err
			}
			if err := syncDirectory(filepath.Dir(destination)); err != nil {
				return err
			}
			if err := syncDirectory(filepath.Dir(backup)); err != nil {
				return err
			}
		}
		if err := os.Rename(stage, destination); err != nil {
			return err
		}
		if err := syncDirectory(filepath.Dir(destination)); err != nil {
			return err
		}
	}

	journal.Phase = "validating"
	if err := updateInstallJournal(journalPath, journal); err != nil {
		return err
	}
	if err := compileInstalled(ctx, repoRoot); err != nil {
		return fmt.Errorf("post-install validation: %w", err)
	}

	journal.Phase = "committed"
	if err := updateInstallJournal(journalPath, journal); err != nil {
		return err
	}
	committed = true
	if err := cleanupInstallTransaction(repoRoot, journalPath, journal, true); err != nil {
		return err
	}
	journalCreated = false
	releaseLock = false
	return nil
}

func rollbackInstall(repoRoot string) (resultErr error) {
	if err := prepareInstallTransactionDir(repoRoot, false); err != nil {
		return err
	}
	transactionDir := filepath.Join(repoRoot, filepath.FromSlash(installTransactionRelDir))
	if _, err := os.Lstat(transactionDir); err != nil {
		if os.IsNotExist(err) {
			return errors.New("no generated SDK installation transaction exists")
		}
		return err
	}
	processLock, err := acquireInstallProcessLock(repoRoot)
	if err != nil {
		return err
	}
	defer func() {
		resultErr = errors.Join(resultErr, releaseInstallProcessLock(processLock))
	}()
	journalPath := filepath.Join(repoRoot, filepath.FromSlash(installJournalRelPath))
	if _, err := os.Lstat(journalPath); err != nil {
		if os.IsNotExist(err) {
			lockPath := filepath.Join(repoRoot, filepath.FromSlash(installLockRelPath))
			lockInfo, lockErr := os.Lstat(lockPath)
			if lockErr == nil {
				if !lockInfo.Mode().IsRegular() {
					return errors.New("generated SDK installation lock is not a regular file")
				}
				if err := removeJournalTempFiles(journalPath); err != nil {
					return err
				}
				return removeInstallLock(lockPath)
			}
			if !os.IsNotExist(lockErr) {
				return lockErr
			}
			return errors.New("no generated SDK installation transaction exists")
		}
		return err
	}
	return rollbackInstallTransaction(repoRoot, journalPath)
}

func rollbackInstallTransaction(repoRoot, journalPath string) error {
	journal, err := loadInstallJournal(repoRoot, journalPath)
	if err != nil {
		return err
	}
	if err := removeJournalTempFiles(journalPath); err != nil {
		return err
	}
	if journal.Phase == "committed" {
		return cleanupInstallTransaction(repoRoot, journalPath, journal, true)
	}
	journal.Phase = "rolling-back"
	if err := updateInstallJournal(journalPath, journal); err != nil {
		return err
	}
	for index := len(journal.Entries) - 1; index >= 0; index-- {
		entry := journal.Entries[index]
		destination := filepath.Join(repoRoot, filepath.FromSlash(entry.Destination))
		stage := filepath.Join(repoRoot, filepath.FromSlash(entry.StagePath))
		if entry.HadFinal {
			backup := filepath.Join(repoRoot, filepath.FromSlash(entry.BackupPath))
			backupExists, statErr := pathExists(backup)
			if statErr != nil {
				return statErr
			}
			if backupExists {
				if err := os.RemoveAll(destination); err != nil {
					return err
				}
				if err := os.Rename(backup, destination); err != nil {
					return err
				}
				if err := syncDirectory(filepath.Dir(destination)); err != nil {
					return err
				}
				if err := syncDirectory(filepath.Dir(backup)); err != nil {
					return err
				}
			} else if destExists, destErr := pathExists(destination); destErr != nil {
				return destErr
			} else if !destExists {
				return fmt.Errorf("generated installation lost both final and backup for %s", entry.Destination)
			}
		} else {
			if err := os.RemoveAll(destination); err != nil {
				return err
			}
		}
		if err := os.RemoveAll(stage); err != nil {
			return err
		}
		if !entry.HadFinal {
			pruneEmptyGeneratedParent(repoRoot, entry.Destination)
		}
		if index < journal.Applied {
			journal.Applied = index
			if err := updateInstallJournal(journalPath, journal); err != nil {
				return err
			}
		}
	}
	return cleanupInstallTransaction(repoRoot, journalPath, journal, false)
}

func pruneEmptyGeneratedParent(repoRoot, destination string) {
	parentRel := filepath.ToSlash(filepath.Dir(filepath.FromSlash(destination)))
	if parentRel != "internal" && parentRel != "tools/generated-sdk/evidence" {
		return
	}
	parentAbs := filepath.Join(repoRoot, filepath.FromSlash(parentRel))
	info, err := os.Lstat(parentAbs)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return
	}
	if removeErr := os.Remove(parentAbs); removeErr == nil {
		_ = syncDirectory(filepath.Dir(parentAbs))
	}
}

func cleanupInstallTransaction(repoRoot, journalPath string, journal installJournal, verifyFinals bool) error {
	if verifyFinals {
		for _, entry := range journal.Entries {
			destination := filepath.Join(repoRoot, filepath.FromSlash(entry.Destination))
			info, err := os.Lstat(destination)
			if err != nil {
				return fmt.Errorf("committed generated installation lacks %s: %w", entry.Destination, err)
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("committed generated installation target %s is a symlink", entry.Destination)
			}
			if entry.IsDir && !info.IsDir() {
				return fmt.Errorf("committed generated installation target %s is not a directory", entry.Destination)
			}
			if !entry.IsDir && !info.Mode().IsRegular() {
				return fmt.Errorf("committed generated installation target %s is not a regular file", entry.Destination)
			}
		}
	}

	directories := map[string]bool{filepath.Dir(journalPath): true}
	for _, entry := range journal.Entries {
		stage := filepath.Join(repoRoot, filepath.FromSlash(entry.StagePath))
		if err := os.RemoveAll(stage); err != nil {
			return err
		}
		directories[filepath.Dir(stage)] = true
		if entry.HadFinal {
			backup := filepath.Join(repoRoot, filepath.FromSlash(entry.BackupPath))
			if err := os.RemoveAll(backup); err != nil {
				return err
			}
			directories[filepath.Dir(backup)] = true
		}
	}
	for _, path := range []string{
		journalPath,
		journalPath + ".next",
		journalPath + ".initial",
		filepath.Join(repoRoot, filepath.FromSlash(installLockRelPath)),
	} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for directory := range directories {
		if exists, err := pathExists(directory); err == nil && exists {
			if err := syncDirectory(directory); err != nil {
				return err
			}
		}
	}
	return nil
}

func prepareInstallEntries(repoRoot, token string) ([]installSwapEntry, error) {
	specs := expectedInstallSpecs()
	entries := make([]installSwapEntry, 0, len(specs))
	for index, item := range specs {
		parentRel := filepath.ToSlash(filepath.Dir(filepath.FromSlash(item.destination)))
		if err := validateOptionalContainedDir(repoRoot, parentRel); err != nil {
			return nil, err
		}
		destinationAbs := filepath.Join(repoRoot, filepath.FromSlash(item.destination))
		info, err := os.Lstat(destinationAbs)
		hadFinal := false
		switch {
		case err == nil:
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("%s is a symlink", item.destination)
			}
			if item.isDir && !info.IsDir() {
				return nil, fmt.Errorf("%s is not a directory", item.destination)
			}
			if !item.isDir && !info.Mode().IsRegular() {
				return nil, fmt.Errorf("%s is not a regular file", item.destination)
			}
			hadFinal = true
		case !os.IsNotExist(err):
			return nil, err
		}
		entry := installSwapEntry{
			Destination: item.destination,
			HadFinal:    hadFinal,
			IsDir:       item.isDir,
			StagePath:   parentRel + "/" + item.stagePrefix + token,
		}
		if hadFinal {
			entry.BackupPath = fmt.Sprintf("%s/generation-backup-%02d-%s", installTransactionRelDir, index, token)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

type installTargetSpec struct {
	destination string
	isDir       bool
	stagePrefix string
}

func expectedInstallSpecs() []installTargetSpec {
	return []installTargetSpec{
		{
			destination: installedGeneratedRelDir,
			isDir:       true,
			stagePrefix: ".generated-stage-",
		},
		{
			destination: generationReportRelPath,
			isDir:       false,
			stagePrefix: ".generation.json.stage-",
		},
		{
			destination: sourceManifestRelPath,
			isDir:       false,
			stagePrefix: ".generated-source-manifest.json.stage-",
		},
	}
}

func loadInstallJournal(repoRoot, path string) (installJournal, error) {
	data, err := safetree.ReadRegular(path)
	if err != nil {
		return installJournal{}, err
	}
	var journal installJournal
	if err := spec.DecodeStrict(data, &journal); err != nil {
		return installJournal{}, fmt.Errorf("decode generated installation journal: %w", err)
	}
	canonical, err := spec.Canonical(journal)
	if err != nil {
		return installJournal{}, err
	}
	if !bytes.Equal(data, canonical) {
		return installJournal{}, errors.New("generated installation journal is not canonical JSON")
	}
	if err := validateInstallJournal(repoRoot, journal); err != nil {
		return installJournal{}, err
	}
	return journal, nil
}

func validateInstallJournal(repoRoot string, journal installJournal) error {
	if journal.SchemaVersion != 1 || journal.Applied < 0 || journal.Applied > len(journal.Entries) {
		return errors.New("invalid generated installation journal")
	}
	switch journal.Phase {
	case "preparing", "staged", "applying", "validating", "committed", "rolling-back":
	default:
		return errors.New("generated installation journal has an invalid phase")
	}
	specs := expectedInstallSpecs()
	if len(journal.Entries) != len(specs) {
		return errors.New("generated installation journal entry count differs from policy")
	}
	var token string
	for index, entry := range journal.Entries {
		want := specs[index]
		if entry.Destination != want.destination || entry.IsDir != want.isDir {
			return fmt.Errorf("unexpected generated installation target %q", entry.Destination)
		}
		wantParent := filepath.ToSlash(filepath.Dir(filepath.FromSlash(want.destination)))
		if err := validateOptionalContainedDir(repoRoot, wantParent); err != nil {
			return err
		}
		destinationAbs, err := resolveContainedJournalPath(repoRoot, entry.Destination)
		if err != nil {
			return err
		}
		if err := rejectSymlinkIfPresent(destinationAbs, entry.Destination); err != nil {
			return err
		}
		stageAbs, err := resolveContainedJournalPath(repoRoot, entry.StagePath)
		if err != nil {
			return err
		}
		if err := rejectSymlinkIfPresent(stageAbs, entry.StagePath); err != nil {
			return err
		}
		if filepath.ToSlash(filepath.Dir(filepath.FromSlash(entry.StagePath))) != wantParent {
			return fmt.Errorf("unexpected generated installation stage directory %q", entry.StagePath)
		}
		stageBase := filepath.Base(filepath.FromSlash(entry.StagePath))
		if !strings.HasPrefix(stageBase, want.stagePrefix) {
			return fmt.Errorf("unexpected generated installation stage path %q", entry.StagePath)
		}
		entryToken := strings.TrimPrefix(stageBase, want.stagePrefix)
		if !installTokenRegex.MatchString(entryToken) {
			return fmt.Errorf("unexpected generated installation stage token %q", entry.StagePath)
		}
		if token == "" {
			token = entryToken
		} else if token != entryToken {
			return errors.New("generated installation journal tokens are inconsistent")
		}
		if entry.HadFinal {
			wantBackup := fmt.Sprintf("%s/generation-backup-%02d-%s", installTransactionRelDir, index, token)
			if entry.BackupPath != wantBackup {
				return fmt.Errorf("unexpected generated installation backup path %q", entry.BackupPath)
			}
			backupAbs, err := resolveContainedJournalPath(repoRoot, entry.BackupPath)
			if err != nil {
				return err
			}
			if err := rejectSymlinkIfPresent(backupAbs, entry.BackupPath); err != nil {
				return err
			}
		} else if entry.BackupPath != "" {
			return fmt.Errorf("unexpected generated installation backup for %s", entry.Destination)
		}
	}
	return nil
}

func rejectSymlinkIfPresent(path, description string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symlink", description)
	}
	return nil
}

func removeJournalTempFiles(journalPath string) error {
	removed := false
	for _, suffix := range []string{".initial", ".next"} {
		candidate := journalPath + suffix
		info, err := os.Lstat(candidate)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("generated SDK journal temporary path %s is not a regular file", filepath.Base(candidate))
		}
		if err := os.Remove(candidate); err != nil && !os.IsNotExist(err) {
			return err
		}
		removed = true
	}
	if removed {
		return syncDirectory(filepath.Dir(journalPath))
	}
	return nil
}

func resolveContainedJournalPath(repoRoot, relative string) (string, error) {
	if relative == "" || filepath.IsAbs(relative) ||
		filepath.Clean(filepath.FromSlash(relative)) != filepath.FromSlash(relative) ||
		!filepath.IsLocal(filepath.FromSlash(relative)) {
		return "", fmt.Errorf("unsafe generated installation path %q", relative)
	}
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	candidate := filepath.Join(root, filepath.FromSlash(relative))
	resolved, err := resolvePath(candidate)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("generated installation path %q escapes repository", relative)
	}
	return candidate, nil
}

func validateOptionalContainedDir(repoRoot, relative string) error {
	current := filepath.Clean(repoRoot)
	for _, component := range strings.Split(relative, "/") {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is not a contained directory", current)
		}
	}
	return nil
}

func ensureContainedDir(repoRoot, relative string) error {
	current := filepath.Clean(repoRoot)
	for _, component := range strings.Split(relative, "/") {
		parent := current
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		switch {
		case err == nil:
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s is not a contained directory", current)
			}
		case os.IsNotExist(err):
			if err := os.Mkdir(current, 0o755); err != nil {
				return err
			}
			if err := syncDirectory(parent); err != nil {
				return err
			}
		default:
			return err
		}
	}
	return nil
}

func prepareInstallTransactionDir(repoRoot string, create bool) error {
	current := filepath.Clean(repoRoot)
	for _, component := range []string{"tools", "generated-sdk"} {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is not a contained directory", current)
		}
	}
	transactionDir := filepath.Join(repoRoot, filepath.FromSlash(installTransactionRelDir))
	info, err := os.Lstat(transactionDir)
	switch {
	case err == nil:
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("generated SDK transaction state is not a contained directory")
		}
		return nil
	case !os.IsNotExist(err):
		return err
	case !create:
		return nil
	}
	if err := os.Mkdir(transactionDir, 0o700); err != nil {
		if !os.IsExist(err) {
			return err
		}
		racedInfo, statErr := os.Lstat(transactionDir)
		if statErr != nil {
			return statErr
		}
		if !racedInfo.IsDir() || racedInfo.Mode()&os.ModeSymlink != 0 {
			return errors.New("generated SDK transaction state is not a contained directory")
		}
		return nil
	}
	return syncDirectory(filepath.Dir(transactionDir))
}

func flockFD(file *os.File) (int, error) {
	rawFD := file.Fd()
	if rawFD > uintptr(math.MaxInt) {
		return 0, errors.New("invalid process lock file descriptor")
	}
	return int(rawFD), nil
}

func lockOpenProcessLockFile(file *os.File) (*os.File, error) {
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, errors.New("generated SDK installation process lock is not a regular file")
	}
	fd, err := flockFD(file)
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, errLiveInstallTransaction
		}
		return nil, err
	}
	return file, nil
}

func acquireInstallProcessLock(repoRoot string) (*os.File, error) {
	if err := prepareInstallTransactionDir(repoRoot, true); err != nil {
		return nil, err
	}
	flockPath := filepath.Join(repoRoot, filepath.FromSlash(installProcessLockRelPath))
	// #nosec G304 -- flockPath is constructed from a fixed repository-contained transaction path.
	file, err := os.OpenFile(flockPath, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	return lockOpenProcessLockFile(file)
}

func probeExistingInstallProcessLock(repoRoot string) (*os.File, bool, error) {
	flockPath := filepath.Join(repoRoot, filepath.FromSlash(installProcessLockRelPath))
	// #nosec G304 -- flockPath is constructed from a fixed repository-contained transaction path.
	file, err := os.OpenFile(flockPath, os.O_RDWR|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS) {
		// #nosec G304 -- flockPath is constructed from a fixed repository-contained transaction path.
		file, err = os.OpenFile(flockPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	}
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	lockedFile, lockErr := lockOpenProcessLockFile(file)
	if lockErr != nil {
		return nil, true, lockErr
	}
	return lockedFile, true, nil
}

func releaseInstallProcessLock(file *os.File) error {
	if file == nil {
		return nil
	}
	fd, err := flockFD(file)
	var unlockErr error
	if err != nil {
		unlockErr = err
	} else {
		unlockErr = syscall.Flock(fd, syscall.LOCK_UN)
	}
	return errors.Join(unlockErr, file.Close())
}

func acquireInstallLock(repoRoot, lockPath string) error {
	if err := prepareInstallTransactionDir(repoRoot, true); err != nil {
		return err
	}
	if err := writeExclusiveSynced(lockPath, []byte("generated-sdk-generation-install\n"), 0o600); err != nil {
		if os.IsExist(err) {
			return errAbandonedInstallTransaction
		}
		return err
	}
	return nil
}

func removeInstallLock(lockPath string) error {
	if err := os.Remove(lockPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return syncDirectory(filepath.Dir(lockPath))
}

func createInstallJournal(path string, journal installJournal) error {
	data, err := spec.Canonical(journal)
	if err != nil {
		return err
	}
	initial := path + ".initial"
	if err := writeExclusiveSynced(initial, data, 0o600); err != nil {
		return err
	}
	if err := os.Link(initial, path); err != nil {
		_ = os.Remove(initial)
		return err
	}
	if err := syncDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	if err := os.Remove(initial); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

func updateInstallJournal(path string, journal installJournal) error {
	data, err := spec.Canonical(journal)
	if err != nil {
		return err
	}
	temporary := path + ".next"
	if err := writeExclusiveSynced(temporary, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temporary, path); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(path))
}

func stageTreeAt(source, destination string) error {
	if err := safetree.Validate(source); err != nil {
		return err
	}
	if err := os.Mkdir(destination, 0o755); err != nil {
		return err
	}
	createdDirs := []string{destination}
	walkErr := filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			if err := os.Mkdir(target, 0o755); err != nil {
				return err
			}
			createdDirs = append(createdDirs, target)
			return nil
		}
		data, err := safetree.ReadRegular(path)
		if err != nil {
			return err
		}
		return writeExclusiveSynced(target, data, 0o644)
	})
	if walkErr != nil {
		_ = os.RemoveAll(destination)
		return walkErr
	}
	for index := len(createdDirs) - 1; index >= 0; index-- {
		if err := syncDirectory(createdDirs[index]); err != nil {
			return err
		}
	}
	return syncDirectory(filepath.Dir(destination))
}

func writeExclusiveSynced(path string, data []byte, mode fs.FileMode) error {
	// #nosec G304 -- path is constructed from validated repository-relative staging/transaction locations.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	remove := true
	defer func() {
		_ = file.Close()
		if remove {
			_ = os.Remove(path)
		}
	}()
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	remove = false
	return syncDirectory(filepath.Dir(path))
}

func syncDirectory(path string) error {
	// #nosec G304 -- path is a validated repository-contained directory.
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() {
		_ = directory.Close()
	}()
	return directory.Sync()
}

func pathExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func optionalFileDigests(root string) (map[string]string, error) {
	if _, err := os.Lstat(root); os.IsNotExist(err) {
		return map[string]string{}, nil
	} else if err != nil {
		return nil, err
	}
	return fileDigests(root)
}

func digestDifferences(left, right map[string]string) []string {
	keys := map[string]bool{}
	for key := range left {
		keys[key] = true
	}
	for key := range right {
		keys[key] = true
	}
	var result []string
	for key := range keys {
		if left[key] != right[key] {
			result = append(result, key)
		}
	}
	slices.Sort(result)
	return result
}

func classifySourceChanges(before, after map[string]string) []sourceChange {
	paths := map[string]bool{}
	for path := range before {
		paths[path] = true
	}
	for path := range after {
		paths[path] = true
	}
	result := make([]sourceChange, 0, len(paths))
	for path := range paths {
		switch {
		case before[path] == "":
			result = append(result, sourceChange{Kind: "added", Path: path})
		case after[path] == "":
			result = append(result, sourceChange{Kind: "deleted", Path: path})
		case before[path] != after[path]:
			result = append(result, sourceChange{Kind: "modified", Path: path})
		}
	}
	slices.SortFunc(result, func(left, right sourceChange) int {
		return strings.Compare(left.Path, right.Path)
	})
	return result
}
