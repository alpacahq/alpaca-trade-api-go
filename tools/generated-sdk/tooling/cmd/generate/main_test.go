//go:build unix

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/generatortrust"
	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/safetree"
	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/spec"
	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/specupdate"
)

func TestLoadObjectPreservesJSONNumberIdentity(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	input := filepath.Join(root, "input.json")
	output := filepath.Join(root, "output.json")
	const content = `{"integer":9007199254740993,"precise":0.12345678901234567890123456789}`
	if err := os.WriteFile(input, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	value, err := loadObject(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(output, value); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"9007199254740993", "0.12345678901234567890123456789"} {
		if !strings.Contains(string(got), want) {
			t.Fatalf("rewritten JSON lost %s: %s", want, got)
		}
	}
}

func TestApplyGeneratedSourcePatches(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	source := `package fixture

func fixture() {
	value = strconv.FormatFloat(v.Float(), 'g', -1, 32)
	if c.cfg.Debug {
		dump, err := httputil.DumpRequestOut(request, true)
		if err != nil {
			return nil, err
		}
		log.Printf("\n%s\n", string(dump))
	}
	if c.cfg.Debug {
		dump, err := httputil.DumpResponse(resp, true)
		if err != nil {
			return resp, err
		}
		log.Printf("\n%s\n", string(dump))
	}
}
`
	for _, packageName := range []string{"trading", "marketdata"} {
		dir := filepath.Join(root, packageName)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "client.go"), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	activityPath := filepath.Join(root, "trading", "model_get_account_activities_by_activity_type_200_response_inner.go")
	if err := os.WriteFile(
		activityPath,
		[]byte("package trading\n\nfunc fixture() error {\n\treturn fmt.Errorf(\"data failed to match schemas in oneOf(GetAccountActivitiesByActivityType200ResponseInner)\")\n}\n"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}
	if err := applyGeneratedSourcePatches(root); err != nil {
		t.Fatal(err)
	}
	for _, packageName := range []string{"trading", "marketdata"} {
		data, err := os.ReadFile(filepath.Join(root, packageName, "client.go"))
		if err != nil {
			t.Fatal(err)
		}
		got := string(data)
		for _, want := range []string{
			"v.Type().Bits()",
			"sanitizedRequest := &http.Request{",
			`[]string{"APCA-API-KEY-ID", "APCA-API-SECRET-KEY", "Authorization"}`,
			`sanitizedRequest.Header.Set(header, "[REDACTED]")`,
			"httputil.DumpRequestOut(sanitizedRequest, false)",
			"httputil.DumpResponse(resp, false)",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s does not contain %q", packageName, want)
			}
		}
		for _, forbidden := range []string{
			"request.Clone(",
			"request.Header.Clone(",
		} {
			if strings.Contains(got, forbidden) {
				t.Errorf("%s unexpectedly contains %q", packageName, forbidden)
			}
		}
	}
	activity, err := os.ReadFile(activityPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(activity), "unknown non-FILL activity as NonTradeActivities") {
		t.Fatalf("activity fallback patch is missing:\n%s", activity)
	}
}

func TestApplyGeneratedSourcePatchesFailsClosed(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, packageName := range []string{"trading", "marketdata"} {
		dir := filepath.Join(root, packageName)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "client.go"), []byte("package fixture\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	err := applyGeneratedSourcePatches(root)
	if err == nil || !strings.Contains(err.Error(), "source patch matched 0 times, want 1") {
		t.Fatalf("applyGeneratedSourcePatches error = %v", err)
	}
}

func TestDecodeStrictRejectsUnknownAndTrailingJSON(t *testing.T) {
	t.Parallel()
	var value struct {
		Name string `json:"name"`
	}
	if err := decodeStrict([]byte(`{"name":"ok"}`), &value); err != nil {
		t.Fatal(err)
	}
	if err := decodeStrict([]byte(`{"name":"ok","unknown":true}`), &value); err == nil {
		t.Fatal("unknown JSON field unexpectedly passed")
	}
	if err := decodeStrict([]byte(`{"name":"ok"} {}`), &value); err == nil {
		t.Fatal("trailing JSON unexpectedly passed")
	}
}

func TestGenerationPreflightsCoverEveryTrustBoundary(t *testing.T) {
	t.Parallel()
	root := filepath.Join(string(filepath.Separator), "repo")
	commands := generationPreflightCommands(root, "linux/arm64/v8")
	if len(commands) != 3 {
		t.Fatalf("generation preflight count = %d, want 3", len(commands))
	}
	want := []string{"generator trust", "pinned specification policy", "template policy"}
	for index, command := range commands {
		if command.name != want[index] {
			t.Fatalf("generation preflight %d = %q, want %q", index, command.name, want[index])
		}
		if !slices.Contains(command.args, "-repo-root") || !slices.Contains(command.args, root) {
			t.Fatalf("generation preflight %q is not repository-bound: %v", command.name, command.args)
		}
	}
	template := commands[2].args
	if !slices.Contains(template, "-platform") || !slices.Contains(template, "linux/arm64/v8") {
		t.Fatalf("template preflight is not platform-bound: %v", template)
	}
}

func TestCandidateStopsAtFailedPreflight(t *testing.T) {
	t.Parallel()
	injected := errors.New("injected preflight failure")
	called := 0
	preflight := func(context.Context, string, string) error {
		called++
		return injected
	}
	_, err := runCandidateWithPreflight(context.Background(), t.TempDir(), "linux/arm64/v8", preflight)
	if !errors.Is(err, injected) {
		t.Fatalf("runCandidateWithPreflight error = %v, want %v", err, injected)
	}
	if called != 1 {
		t.Fatalf("preflight call count = %d, want 1", called)
	}
}

func TestTemporaryWorkspaceCleanupAcrossPipelineOutcomes(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		err  error
	}{
		{name: "success"},
		{name: "failed generation", err: errors.New("injected generation failure")},
		{name: "failed compilation", err: errors.New("injected compilation failure")},
	} {
		t.Run(test.name, func(t *testing.T) {
			var workspace string
			_, err := withTemporaryWorkspace("generated-sdk-cleanup-test-", func(path string) (candidateResult, error) {
				workspace = path
				if writeErr := os.WriteFile(filepath.Join(path, "temporary"), []byte("temporary"), 0o644); writeErr != nil {
					t.Fatal(writeErr)
				}
				return candidateResult{}, test.err
			})
			if !errors.Is(err, test.err) {
				t.Fatalf("withTemporaryWorkspace error = %v, want %v", err, test.err)
			}
			if _, statErr := os.Stat(workspace); !os.IsNotExist(statErr) {
				t.Fatalf("temporary workspace remains after %s: %v", test.name, statErr)
			}
		})
	}
}

func TestTreeDigestIncludesFinalBytes(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, "trading", "client.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package trading\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	first, err := treeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package trading\n\nvar Generated = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	second, err := treeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("tree digest ignored changed final bytes")
	}
}

func TestGeneratedTreeOperationsRejectSymlinks(t *testing.T) {
	t.Parallel()
	source := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.go")
	if err := os.WriteFile(outside, []byte("package outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(source, "linked.go")); err != nil {
		t.Fatal(err)
	}
	if err := copyGoFiles(source, filepath.Join(t.TempDir(), "copy")); err == nil {
		t.Fatal("copyGoFiles followed generated symlink")
	}
	if _, err := fileDigests(source); err == nil {
		t.Fatal("fileDigests followed generated symlink")
	}
}

func TestCompileCandidateUsesIsolatedFixtureModule(t *testing.T) {
	t.Setenv("GOMODCACHE", t.TempDir())
	workspace := t.TempDir()
	moduleDir := filepath.Join(workspace, "module")
	if err := os.Mkdir(moduleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(moduleDir, "go.mod"),
		[]byte("module example.com/generated-fixture\n\ngo 1.23.0\n"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "go.sum"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, packageName := range []string{"trading", "marketdata"} {
		dir := filepath.Join(moduleDir, "generated", packageName)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(dir, "client.go"),
			[]byte("package "+packageName+"\n"),
			0o644,
		); err != nil {
			t.Fatal(err)
		}
	}
	version := strings.TrimPrefix(runtime.Version(), "go")
	goCommand, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	if err := vendorCandidateDependencies(context.Background(), goCommand, moduleDir); err != nil {
		t.Fatal(err)
	}
	if err := compileCandidatePackages(context.Background(), workspace, moduleDir, []string{version}); err != nil {
		t.Fatal(err)
	}
	for _, scratchName := range []string{".compile", ".gocache", ".vendor-cache"} {
		if _, err := os.Lstat(filepath.Join(moduleDir, scratchName)); !os.IsNotExist(err) {
			t.Fatalf("host scratch directory %s leaked into mounted moduleDir", scratchName)
		}
	}
}

func TestGoBinaryForToolchainAcceptsVersionedPathToolchain(t *testing.T) {
	actualGo, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	localGo := filepath.Join(binDir, "go")
	localVersion := "go version go0.0.0 " + runtime.GOOS + "/" + runtime.GOARCH
	if err := os.WriteFile(localGo, []byte("#!/bin/sh\necho '"+localVersion+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	version := strings.TrimPrefix(runtime.Version(), "go")
	versionedGo := filepath.Join(binDir, "go"+version)
	if err := os.Symlink(actualGo, versionedGo); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOMODCACHE", t.TempDir())

	got, err := goBinaryForToolchain(context.Background(), version)
	if err != nil {
		t.Fatal(err)
	}
	if got != versionedGo {
		t.Fatalf("resolved Go binary = %q, want versioned PATH binary %q", got, versionedGo)
	}
}

func TestCLIModeFlagValidation(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	var stdout bytes.Buffer
	if err := executeCLI(context.Background(), cliOptions{
		mode:     "unknown",
		repoRoot: root,
	}, &stdout); err == nil {
		t.Fatal("unsupported mode unexpectedly succeeded")
	}
	for _, mode := range []string{"check", "check-tracked", "update", "rollback"} {
		for _, tc := range []struct {
			name string
			opts cliOptions
		}{
			{"input-bundle", cliOptions{mode: mode, repoRoot: root, bundleDir: "/tmp/bundle"}},
			{"output-dir", cliOptions{mode: mode, repoRoot: root, outputDir: "/tmp/out"}},
			{"review-spec-change", cliOptions{mode: mode, repoRoot: root, reviewSpecChange: true}},
			{"json", cliOptions{mode: mode, repoRoot: root, jsonOutput: true}},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				var out bytes.Buffer
				if err := executeCLI(context.Background(), tc.opts, &out); err == nil {
					t.Fatalf("mode %q unexpectedly accepted %s", mode, tc.name)
				}
			})
		}
	}
}

func TestExecuteCLIFastRefusalInCIAndDirtyTransaction(t *testing.T) {
	t.Run("update refused in CI", func(t *testing.T) {
		t.Setenv("CI", "true")
		var out bytes.Buffer
		err := executeCLI(context.Background(), cliOptions{
			mode:     "update",
			repoRoot: t.TempDir(),
		}, &out)
		if err == nil || !strings.Contains(err.Error(), "forbidden in CI") {
			t.Fatalf("CI update error = %v, want CI refusal", err)
		}
	})

	for _, artifact := range []string{installJournalRelPath, installLockRelPath} {
		t.Run("dirty "+filepath.Base(artifact), func(t *testing.T) {
			t.Setenv("CI", "")
			root := t.TempDir()
			target := filepath.Join(root, filepath.FromSlash(artifact))
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("dirty\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, mode := range []string{"candidate", "check", "check-tracked", "update"} {
				var out bytes.Buffer
				err := executeCLI(context.Background(), cliOptions{
					mode:     mode,
					repoRoot: root,
				}, &out)
				if err == nil || !strings.Contains(err.Error(), "rollback") {
					t.Fatalf("mode %q with %s error = %v, want rollback refusal", mode, artifact, err)
				}
			}
		})
	}
}

func TestInstallGeneratedArtifactsInitialAndUpdate(t *testing.T) {
	t.Parallel()
	root := newTestRepoRoot(t)
	candidate1 := writeFixtureCandidate(t, map[string]string{
		"trading/client.go":    "package trading\n\nconst Version = 1\n",
		"trading/stale.go":     "package trading\n\nconst Stale = true\n",
		"marketdata/client.go": "package marketdata\n",
	})
	report1, manifest1 := fixtureEvidence(t, "v1")

	if err := installGeneratedArtifacts(
		context.Background(), root, candidate1, report1, manifest1,
		func(context.Context, string) error { return nil },
	); err != nil {
		t.Fatalf("initial install failed: %v", err)
	}
	if err := checkNoActiveInstallTransaction(root); err != nil {
		t.Fatalf("transaction artifact remained after install: %v", err)
	}
	if err := verifyInstalledArtifacts(
		context.Background(), root, candidate1, report1, manifest1,
		func(context.Context, string) error { return nil },
	); err != nil {
		t.Fatalf("verifyInstalledArtifacts after initial install failed: %v", err)
	}

	// Update removes stale.go, modifies trading/client.go, and adds marketdata/bars.go.
	candidate2 := writeFixtureCandidate(t, map[string]string{
		"trading/client.go":    "package trading\n\nconst Version = 2\n",
		"marketdata/client.go": "package marketdata\n",
		"marketdata/bars.go":   "package marketdata\n\nconst Bars = true\n",
	})
	report2, manifest2 := fixtureEvidence(t, "v2")
	if err := installGeneratedArtifacts(
		context.Background(), root, candidate2, report2, manifest2,
		func(context.Context, string) error { return nil },
	); err != nil {
		t.Fatalf("update install failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "internal", "generated", "trading", "stale.go")); !os.IsNotExist(err) {
		t.Fatalf("stale file remained after update: %v", err)
	}
	if err := verifyInstalledArtifacts(
		context.Background(), root, candidate2, report2, manifest2,
		func(context.Context, string) error { return nil },
	); err != nil {
		t.Fatalf("verifyInstalledArtifacts after update failed: %v", err)
	}
}

func TestInstallGeneratedArtifactsRollbackOnCompileFailure(t *testing.T) {
	t.Parallel()
	compileErr := errors.New("injected compile failure")

	t.Run("first install prunes empty parent directories", func(t *testing.T) {
		t.Parallel()
		root := newTestRepoRoot(t)
		candidate := writeFixtureCandidate(t, map[string]string{
			"trading/client.go": "package trading\n",
		})
		err := installGeneratedArtifacts(
			context.Background(), root, candidate, []byte("{\"a\":1}\n"), []byte("{\"b\":1}\n"),
			func(context.Context, string) error { return compileErr },
		)
		if !errors.Is(err, compileErr) {
			t.Fatalf("install error = %v, want %v", err, compileErr)
		}
		for _, path := range []string{
			"internal/generated",
			"internal",
			"tools/generated-sdk/evidence",
			installJournalRelPath,
			installLockRelPath,
		} {
			if _, statErr := os.Lstat(filepath.Join(root, filepath.FromSlash(path))); !os.IsNotExist(statErr) {
				t.Fatalf("path %s remained after first-install rollback: %v", path, statErr)
			}
		}
	})

	t.Run("existing install restores prior files byte-for-byte", func(t *testing.T) {
		t.Parallel()
		root := newTestRepoRoot(t)
		candidate1 := writeFixtureCandidate(t, map[string]string{
			"trading/client.go": "package trading\n\nconst Original = true\n",
		})
		report1, manifest1 := fixtureEvidence(t, "v1")
		if err := installGeneratedArtifacts(
			context.Background(), root, candidate1, report1, manifest1,
			func(context.Context, string) error { return nil },
		); err != nil {
			t.Fatal(err)
		}

		candidate2 := writeFixtureCandidate(t, map[string]string{
			"trading/client.go": "package trading\n\nconst Original = false\n",
			"trading/extra.go":  "package trading\n",
		})
		report2, manifest2 := fixtureEvidence(t, "v2")
		err := installGeneratedArtifacts(
			context.Background(), root, candidate2, report2, manifest2,
			func(context.Context, string) error { return compileErr },
		)
		if !errors.Is(err, compileErr) {
			t.Fatalf("install error = %v, want %v", err, compileErr)
		}
		if err := verifyInstalledArtifacts(
			context.Background(), root, candidate1, report1, manifest1,
			func(context.Context, string) error { return nil },
		); err != nil {
			t.Fatalf("prior artifacts were not restored: %v", err)
		}
		if err := checkNoActiveInstallTransaction(root); err != nil {
			t.Fatalf("transaction artifact remained after rollback: %v", err)
		}
	})

	t.Run("failed rollback preserves install lock alongside journal", func(t *testing.T) {
		t.Parallel()
		root := newTestRepoRoot(t)
		candidate1 := writeFixtureCandidate(t, map[string]string{
			"trading/client.go": "package trading\n\nconst Original = true\n",
		})
		report1, manifest1 := fixtureEvidence(t, "v1")
		if err := installGeneratedArtifacts(
			context.Background(), root, candidate1, report1, manifest1,
			func(context.Context, string) error { return nil },
		); err != nil {
			t.Fatal(err)
		}

		candidate2 := writeFixtureCandidate(t, map[string]string{
			"trading/client.go": "package trading\n\nconst Original = false\n",
		})
		report2, manifest2 := fixtureEvidence(t, "v2")
		err := installGeneratedArtifacts(
			context.Background(), root, candidate2, report2, manifest2,
			func(_ context.Context, repoRoot string) error {
				// Simulate catastrophic loss of both final and backup during validation so rollback fails.
				_ = os.RemoveAll(filepath.Join(repoRoot, filepath.FromSlash(installedGeneratedRelDir)))
				matches, _ := filepath.Glob(filepath.Join(repoRoot, filepath.FromSlash(installTransactionRelDir), "generation-backup-00-*"))
				for _, match := range matches {
					_ = os.RemoveAll(match)
				}
				return compileErr
			},
		)
		if !errors.Is(err, compileErr) || !strings.Contains(err.Error(), "lost both final and backup") {
			t.Fatalf("install error = %v, want joined compile and rollback failure", err)
		}
		for _, rel := range []string{installJournalRelPath, installLockRelPath} {
			if _, statErr := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); statErr != nil {
				t.Fatalf("expected %s to remain after failed rollback: %v", rel, statErr)
			}
		}
	})
}

func TestExplicitRollbackAcrossPhases(t *testing.T) {
	t.Parallel()

	t.Run("clean repo fails closed with no transaction", func(t *testing.T) {
		t.Parallel()
		if err := rollbackInstall(newTestRepoRoot(t)); err == nil || !strings.Contains(err.Error(), "no generated SDK installation transaction") {
			t.Fatalf("rollback on clean repo error = %v, want no-transaction error", err)
		}
	})

	t.Run("orphan lock and journal temp files cleaned", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		lockPath := filepath.Join(root, filepath.FromSlash(installLockRelPath))
		if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(lockPath, []byte("pid=1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		journalPath := filepath.Join(root, filepath.FromSlash(installJournalRelPath))
		for _, suffix := range []string{".initial", ".next"} {
			if err := os.WriteFile(journalPath+suffix, []byte("{}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := rollbackInstall(root); err != nil {
			t.Fatalf("orphan rollback failed: %v", err)
		}
		if err := checkNoActiveInstallTransaction(root); err != nil {
			t.Fatalf("lock remained after orphan rollback: %v", err)
		}
		for _, suffix := range []string{".initial", ".next"} {
			if _, err := os.Lstat(journalPath + suffix); !os.IsNotExist(err) {
				t.Fatalf("journal temp file %s remained: %v", suffix, err)
			}
		}
	})

	for _, phase := range []string{"preparing", "staged", "applying", "validating", "committed"} {
		t.Run("phase "+phase, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			const token = "0123456789ab"
			txDir := filepath.Join(root, filepath.FromSlash(installTransactionRelDir))
			if err := os.MkdirAll(txDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(installLockRelPath)), []byte("pid=1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			entries := []installSwapEntry{
				{
					BackupPath:  installTransactionRelDir + "/generation-backup-00-" + token,
					Destination: installedGeneratedRelDir,
					HadFinal:    true,
					IsDir:       true,
					StagePath:   "internal/.generated-stage-" + token,
				},
				{
					BackupPath:  installTransactionRelDir + "/generation-backup-01-" + token,
					Destination: generationReportRelPath,
					HadFinal:    true,
					StagePath:   "tools/generated-sdk/evidence/.generation.json.stage-" + token,
				},
				{
					BackupPath:  installTransactionRelDir + "/generation-backup-02-" + token,
					Destination: sourceManifestRelPath,
					HadFinal:    true,
					StagePath:   "tools/generated-sdk/evidence/.generated-source-manifest.json.stage-" + token,
				},
			}
			writeText := func(rel, content string) {
				t.Helper()
				full := filepath.Join(root, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			applied := 0
			switch phase {
			case "preparing", "staged":
				writeText(installedGeneratedRelDir+"/a.go", "package old\n")
				writeText(generationReportRelPath, "old-report\n")
				writeText(sourceManifestRelPath, "old-manifest\n")
				writeText(entries[0].StagePath+"/a.go", "package new\n")
				writeText(entries[1].StagePath, "new-report\n")
				writeText(entries[2].StagePath, "new-manifest\n")
			case "applying":
				applied = 1
				writeText(entries[0].BackupPath+"/a.go", "package old\n")
				writeText(installedGeneratedRelDir+"/a.go", "package new\n")
				writeText(generationReportRelPath, "old-report\n")
				writeText(entries[1].StagePath, "new-report\n")
				writeText(sourceManifestRelPath, "old-manifest\n")
				writeText(entries[2].StagePath, "new-manifest\n")
			case "validating", "committed":
				applied = 3
				writeText(entries[0].BackupPath+"/a.go", "package old\n")
				writeText(entries[1].BackupPath, "old-report\n")
				writeText(entries[2].BackupPath, "old-manifest\n")
				writeText(installedGeneratedRelDir+"/a.go", "package new\n")
				writeText(generationReportRelPath, "new-report\n")
				writeText(sourceManifestRelPath, "new-manifest\n")
			}

			journal := installJournal{
				Applied:       applied,
				Entries:       entries,
				Phase:         phase,
				SchemaVersion: 1,
			}
			journalBytes, err := spec.Canonical(journal)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(installJournalRelPath)), journalBytes, 0o600); err != nil {
				t.Fatal(err)
			}

			var out bytes.Buffer
			if err := executeCLI(context.Background(), cliOptions{mode: "rollback", repoRoot: root}, &out); err != nil {
				t.Fatalf("rollback failed for phase %s: %v", phase, err)
			}
			if err := checkNoActiveInstallTransaction(root); err != nil {
				t.Fatalf("transaction artifact remained after %s rollback: %v", phase, err)
			}
			wantGo := "package old\n"
			wantReport := "old-report\n"
			if phase == "committed" {
				wantGo = "package new\n"
				wantReport = "new-report\n"
			}
			gotGo, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(installedGeneratedRelDir), "a.go"))
			if err != nil || string(gotGo) != wantGo {
				t.Fatalf("phase %s generated file = %q (%v), want %q", phase, gotGo, err, wantGo)
			}
			gotReport, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(generationReportRelPath)))
			if err != nil || string(gotReport) != wantReport {
				t.Fatalf("phase %s report = %q (%v), want %q", phase, gotReport, err, wantReport)
			}
		})
	}

	t.Run("leftover journal .next and .initial files alongside active journal", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		const token = "0123456789ab"
		txDir := filepath.Join(root, filepath.FromSlash(installTransactionRelDir))
		if err := os.MkdirAll(txDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(installLockRelPath)), []byte("pid=1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		entries := []installSwapEntry{
			{
				BackupPath:  installTransactionRelDir + "/generation-backup-00-" + token,
				Destination: installedGeneratedRelDir,
				HadFinal:    true,
				IsDir:       true,
				StagePath:   "internal/.generated-stage-" + token,
			},
			{
				BackupPath:  installTransactionRelDir + "/generation-backup-01-" + token,
				Destination: generationReportRelPath,
				HadFinal:    true,
				StagePath:   "tools/generated-sdk/evidence/.generation.json.stage-" + token,
			},
			{
				BackupPath:  installTransactionRelDir + "/generation-backup-02-" + token,
				Destination: sourceManifestRelPath,
				HadFinal:    true,
				StagePath:   "tools/generated-sdk/evidence/.generated-source-manifest.json.stage-" + token,
			},
		}
		writeText := func(rel, content string) {
			t.Helper()
			full := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		writeText(entries[0].BackupPath+"/a.go", "package old\n")
		writeText(installedGeneratedRelDir+"/a.go", "package new\n")
		writeText(generationReportRelPath, "old-report\n")
		writeText(entries[1].StagePath, "new-report\n")
		writeText(sourceManifestRelPath, "old-manifest\n")
		writeText(entries[2].StagePath, "new-manifest\n")

		journalBytes, err := spec.Canonical(installJournal{
			Applied:       1,
			Entries:       entries,
			Phase:         "applying",
			SchemaVersion: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		journalPath := filepath.Join(root, filepath.FromSlash(installJournalRelPath))
		if err := os.WriteFile(journalPath, journalBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, suffix := range []string{".initial", ".next"} {
			if err := os.WriteFile(journalPath+suffix, []byte("{\"partial\":true}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		var out bytes.Buffer
		if err := executeCLI(context.Background(), cliOptions{mode: "rollback", repoRoot: root}, &out); err != nil {
			t.Fatalf("rollback with leftover journal temp files failed: %v", err)
		}
		if err := checkNoActiveInstallTransaction(root); err != nil {
			t.Fatalf("transaction artifact remained: %v", err)
		}
		for _, suffix := range []string{".initial", ".next"} {
			if _, statErr := os.Lstat(journalPath + suffix); !os.IsNotExist(statErr) {
				t.Fatalf("journal temp file %s remained: %v", suffix, statErr)
			}
		}
		gotGo, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(installedGeneratedRelDir), "a.go"))
		if err != nil || string(gotGo) != "package old\n" {
			t.Fatalf("restored file = %q (%v), want %q", gotGo, err, "package old\n")
		}
	})

	for _, phase := range []string{"preparing", "applying"} {
		t.Run("first install HadFinal false phase "+phase, func(t *testing.T) {
			t.Parallel()
			root := newTestRepoRoot(t)
			const token = "0123456789ab"
			txDir := filepath.Join(root, filepath.FromSlash(installTransactionRelDir))
			if err := os.MkdirAll(txDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(installLockRelPath)), []byte("pid=1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			entries := []installSwapEntry{
				{
					Destination: installedGeneratedRelDir,
					HadFinal:    false,
					IsDir:       true,
					StagePath:   "internal/.generated-stage-" + token,
				},
				{
					Destination: generationReportRelPath,
					HadFinal:    false,
					StagePath:   "tools/generated-sdk/evidence/.generation.json.stage-" + token,
				},
				{
					Destination: sourceManifestRelPath,
					HadFinal:    false,
					StagePath:   "tools/generated-sdk/evidence/.generated-source-manifest.json.stage-" + token,
				},
			}
			writeText := func(rel, content string) {
				t.Helper()
				full := filepath.Join(root, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			applied := 0
			if phase == "preparing" {
				writeText(entries[0].StagePath+"/a.go", "package new\n")
			} else {
				applied = 1
				writeText(installedGeneratedRelDir+"/a.go", "package new\n")
				writeText(entries[1].StagePath, "new-report\n")
				writeText(entries[2].StagePath, "new-manifest\n")
			}
			journalBytes, err := spec.Canonical(installJournal{
				Applied:       applied,
				Entries:       entries,
				Phase:         phase,
				SchemaVersion: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(installJournalRelPath)), journalBytes, 0o600); err != nil {
				t.Fatal(err)
			}

			var out bytes.Buffer
			if err := executeCLI(context.Background(), cliOptions{mode: "rollback", repoRoot: root}, &out); err != nil {
				t.Fatalf("first-install rollback failed for phase %s: %v", phase, err)
			}
			for _, pruned := range []string{"internal/generated", "internal", "tools/generated-sdk/evidence", installJournalRelPath, installLockRelPath} {
				if _, statErr := os.Lstat(filepath.Join(root, filepath.FromSlash(pruned))); !os.IsNotExist(statErr) {
					t.Fatalf("expected %s to be pruned after first-install rollback: %v", pruned, statErr)
				}
			}
		})
	}
}

func TestRollbackRejectsInvalidOrEscapingJournal(t *testing.T) {
	t.Parallel()
	const token = "0123456789ab"
	validJournal := installJournal{
		Applied: 0,
		Entries: []installSwapEntry{
			{
				Destination: installedGeneratedRelDir,
				IsDir:       true,
				StagePath:   "internal/.generated-stage-" + token,
			},
			{
				Destination: generationReportRelPath,
				StagePath:   "tools/generated-sdk/evidence/.generation.json.stage-" + token,
			},
			{
				Destination: sourceManifestRelPath,
				StagePath:   "tools/generated-sdk/evidence/.generated-source-manifest.json.stage-" + token,
			},
		},
		Phase:         "staged",
		SchemaVersion: 1,
	}
	canonicalValid, err := spec.Canonical(validJournal)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		content []byte
	}{
		{"malformed JSON", []byte("{bad\n")},
		{"non-canonical JSON", append([]byte(" "), canonicalValid...)},
		{"unknown field", []byte(`{"applied":0,"entries":[],"extra":true,"phase":"staged","schema_version":1}` + "\n")},
		{"escaping destination", func() []byte {
			j := validJournal
			j.Entries = append([]installSwapEntry(nil), validJournal.Entries...)
			j.Entries[0].Destination = "../outside"
			b, _ := spec.Canonical(j)
			return b
		}()},
		{"escaping stage", func() []byte {
			j := validJournal
			j.Entries = append([]installSwapEntry(nil), validJournal.Entries...)
			j.Entries[0].StagePath = "../outside.stage-" + token
			b, _ := spec.Canonical(j)
			return b
		}()},
		{"escaping backup", func() []byte {
			j := validJournal
			j.Entries = append([]installSwapEntry(nil), validJournal.Entries...)
			j.Entries[0].HadFinal = true
			j.Entries[0].BackupPath = "../outside"
			b, _ := spec.Canonical(j)
			return b
		}()},
		{"inconsistent token", func() []byte {
			j := validJournal
			j.Entries = append([]installSwapEntry(nil), validJournal.Entries...)
			j.Entries[1].StagePath = "tools/generated-sdk/evidence/.generation.json.stage-fedcba987654"
			b, _ := spec.Canonical(j)
			return b
		}()},
		{"invalid phase", func() []byte {
			j := validJournal
			j.Phase = "mystery"
			b, _ := spec.Canonical(j)
			return b
		}()},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			journalPath := filepath.Join(root, filepath.FromSlash(installJournalRelPath))
			if err := os.MkdirAll(filepath.Dir(journalPath), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(journalPath, tc.content, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := rollbackInstall(root); err == nil {
				t.Fatalf("rollback unexpectedly accepted %s", tc.name)
			}
		})
	}

	t.Run("intra-repo symlinked parent directory", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		realDir := filepath.Join(root, "alpaca")
		if err := os.MkdirAll(realDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realDir, filepath.Join(root, "internal")); err != nil {
			t.Fatal(err)
		}
		journalPath := filepath.Join(root, filepath.FromSlash(installJournalRelPath))
		if err := os.MkdirAll(filepath.Dir(journalPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(journalPath, canonicalValid, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := rollbackInstall(root); err == nil {
			t.Fatal("rollback unexpectedly accepted symlinked internal parent directory")
		}
	})

	t.Run("symlinked destination", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "internal"), 0o755); err != nil {
			t.Fatal(err)
		}
		sibling := filepath.Join(root, "sibling")
		if err := os.MkdirAll(sibling, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(sibling, filepath.Join(root, "internal", "generated")); err != nil {
			t.Fatal(err)
		}
		journalPath := filepath.Join(root, filepath.FromSlash(installJournalRelPath))
		if err := os.MkdirAll(filepath.Dir(journalPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(journalPath, canonicalValid, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := rollbackInstall(root); err == nil {
			t.Fatal("rollback unexpectedly accepted symlinked destination")
		}
	})

	t.Run("non-regular journal .next path", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		journalPath := filepath.Join(root, filepath.FromSlash(installJournalRelPath))
		if err := os.MkdirAll(filepath.Dir(journalPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(journalPath, canonicalValid, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(journalPath+".next", 0o700); err != nil {
			t.Fatal(err)
		}
		if err := rollbackInstall(root); err == nil {
			t.Fatal("rollback unexpectedly accepted directory at journal .next path")
		}
	})
}

func TestVerifyInstalledArtifactsRejectsMutationsAndSymlinks(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (string, string, []byte, []byte) {
		t.Helper()
		root := newTestRepoRoot(t)
		candidate := writeFixtureCandidate(t, map[string]string{
			"trading/client.go":    "package trading\n",
			"marketdata/client.go": "package marketdata\n",
		})
		report, manifest := fixtureEvidence(t, "passed")
		if err := installGeneratedArtifacts(
			context.Background(), root, candidate, report, manifest,
			func(context.Context, string) error { return nil },
		); err != nil {
			t.Fatal(err)
		}
		return root, candidate, report, manifest
	}

	t.Run("mutated source file", func(t *testing.T) {
		t.Parallel()
		root, candidate, report, manifest := setup(t)
		if err := os.WriteFile(filepath.Join(root, "internal", "generated", "trading", "client.go"), []byte("package trading\n// edited\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := verifyInstalledArtifacts(context.Background(), root, candidate, report, manifest, func(context.Context, string) error { return nil }); err == nil {
			t.Fatal("mutated generated file unexpectedly passed verification")
		}
	})

	t.Run("extra untracked file", func(t *testing.T) {
		t.Parallel()
		root, candidate, report, manifest := setup(t)
		if err := os.WriteFile(filepath.Join(root, "internal", "generated", "trading", "extra.go"), []byte("package trading\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := verifyInstalledArtifacts(context.Background(), root, candidate, report, manifest, func(context.Context, string) error { return nil }); err == nil {
			t.Fatal("extra generated file unexpectedly passed verification")
		}
	})

	t.Run("symlink inside generated tree", func(t *testing.T) {
		t.Parallel()
		root, candidate, report, manifest := setup(t)
		outside := filepath.Join(t.TempDir(), "outside.go")
		if err := os.WriteFile(outside, []byte("package trading\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(root, "internal", "generated", "trading", "link.go")); err != nil {
			t.Fatal(err)
		}
		if err := verifyInstalledArtifacts(context.Background(), root, candidate, report, manifest, func(context.Context, string) error { return nil }); err == nil {
			t.Fatal("symlink inside generated tree unexpectedly passed verification")
		}
	})

	t.Run("non-canonical evidence report", func(t *testing.T) {
		t.Parallel()
		root, candidate, report, manifest := setup(t)
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(generationReportRelPath)), []byte("{\n  \"schema_version\": 1\n}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := verifyInstalledArtifacts(context.Background(), root, candidate, report, manifest, func(context.Context, string) error { return nil }); err == nil {
			t.Fatal("non-canonical generation report unexpectedly passed verification")
		}
	})

	t.Run("mutated source manifest", func(t *testing.T) {
		t.Parallel()
		root, candidate, report, manifest := setup(t)
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(sourceManifestRelPath)), []byte("{\"files\":{\"a\":\"b\"}}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := verifyInstalledArtifacts(context.Background(), root, candidate, report, manifest, func(context.Context, string) error { return nil }); err == nil {
			t.Fatal("mutated generated-source-manifest unexpectedly passed verification")
		}
	})

	t.Run("symlink evidence report", func(t *testing.T) {
		t.Parallel()
		root, candidate, report, manifest := setup(t)
		reportPath := filepath.Join(root, filepath.FromSlash(generationReportRelPath))
		outside := filepath.Join(t.TempDir(), "generation.json")
		if err := os.WriteFile(outside, report, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(reportPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, reportPath); err != nil {
			t.Fatal(err)
		}
		if err := verifyInstalledArtifacts(context.Background(), root, candidate, report, manifest, func(context.Context, string) error { return nil }); err == nil {
			t.Fatal("symlinked generation report unexpectedly passed verification")
		}
	})
}

func TestGenerationEvidenceIsCanonicalDeterministicAndPlatformIndependent(t *testing.T) {
	t.Parallel()
	root, trust := newFixtureTrustedRepo(t)
	writeRepoFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeRepoFile("tools/generated-sdk/.cache/ignored.jar", "cache-bytes")
	writeRepoFile("tools/generated-sdk/.transactions/ignored.json", "tx-bytes")

	candidate := writeFixtureCandidate(t, map[string]string{
		"trading/client.go":    "package trading\n",
		"marketdata/client.go": "package marketdata\n",
	})
	rawHash := strings.Repeat("3", 64)
	finalHash, err := treeDigest(candidate)
	if err != nil {
		t.Fatal(err)
	}
	reportBytes, manifestBytes, err := buildGenerationEvidence(root, candidate, trust, rawHash, rawHash, finalHash, 2)
	if err != nil {
		t.Fatal(err)
	}
	var reportMap map[string]any
	if err := json.Unmarshal(reportBytes, &reportMap); err != nil {
		t.Fatal(err)
	}
	for _, forbiddenKey := range []string{"platform", "host", "timestamp", "generated_at", "tooling_sha256"} {
		if _, exists := reportMap[forbiddenKey]; exists {
			t.Fatalf("generation.json unexpectedly contains excluded field %q", forbiddenKey)
		}
	}
	var decodedReport generationReport
	if err := spec.DecodeStrict(reportBytes, &decodedReport); err != nil {
		t.Fatal(err)
	}
	var decodedManifest generatedSourceManifest
	if err := spec.DecodeStrict(manifestBytes, &decodedManifest); err != nil {
		t.Fatal(err)
	}
	if len(decodedManifest.Files) != 2 || decodedReport.InstalledFiles != 2 {
		t.Fatalf("unexpected file counts: report=%d manifest=%d", decodedReport.InstalledFiles, len(decodedManifest.Files))
	}
	if decodedManifest.GenerationReportSHA256 != spec.Digest(reportBytes) {
		t.Fatalf("generation_report_sha256 mismatch")
	}

	// Mutating local caches, tooling configs, or tooling Go sources does not perturb generation evidence.
	writeRepoFile("tools/generated-sdk/.cache/ignored.jar", "different-cache-bytes")
	writeRepoFile("tools/generated-sdk/tooling/coverage.out", "mode: set\n")
	writeRepoFile("tools/generated-sdk/tooling/cmd/generate/generate.test", "compiled-test-binary")
	writeRepoFile("tools/generated-sdk/tooling/cmd/generate/generate", "compiled-cli-binary")
	writeRepoFile("tools/generated-sdk/tooling/.DS_Store", "finder-metadata")
	writeRepoFile("tools/generated-sdk/tooling/.vscode/settings.json", "{}\n")
	writeRepoFile("tools/generated-sdk/tooling/vendor/example.com/pkg/pkg.go", "package pkg\n")
	writeRepoFile("tools/generated-sdk/tooling/.golangci.yml", "version: \"2\"\n")
	writeRepoFile("tools/generated-sdk/tooling/cmd/generate/main.go", "package main\n// changed\n")
	writeRepoFile("tools/generated-sdk/tooling/cmd/generate/main_test.go", "package main\n// test changed\n")
	reportBytes2, _, err := buildGenerationEvidence(root, candidate, trust, rawHash, rawHash, finalHash, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(reportBytes, reportBytes2) {
		t.Fatal("generation.json changed when untracked cache or tooling files changed")
	}

	// Concurrent TOCTOU input or trust-root mutation relative to the verified snapshot fails closed.
	t.Run("rejects concurrent specification drift", func(t *testing.T) {
		driftRoot, driftTrust := newFixtureTrustedRepo(t)
		if err := os.WriteFile(
			filepath.Join(driftRoot, "tools/generated-sdk/specs/trading.openapi.json"),
			[]byte("{\"openapi\":\"3.0.3\",\"drifted\":true}\n"),
			0o644,
		); err != nil {
			t.Fatal(err)
		}
		if _, _, err := buildGenerationEvidence(driftRoot, candidate, driftTrust, rawHash, rawHash, finalHash, 2); err == nil {
			t.Fatal("buildGenerationEvidence unexpectedly accepted drifted trading specification")
		}
	})

	t.Run("rejects concurrent trust-root mutation", func(t *testing.T) {
		driftRoot, driftTrust := newFixtureTrustedRepo(t)
		mutatedTrustBytes, err := os.ReadFile(filepath.Join(driftRoot, filepath.FromSlash(generatortrust.TrustRootPath)))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(driftRoot, filepath.FromSlash(generatortrust.TrustRootPath)),
			append([]byte(" "), mutatedTrustBytes...),
			0o644,
		); err != nil {
			t.Fatal(err)
		}
		if _, _, err := buildGenerationEvidence(driftRoot, candidate, driftTrust, rawHash, rawHash, finalHash, 2); err == nil {
			t.Fatal("buildGenerationEvidence unexpectedly accepted non-canonical trust-root.json")
		}
	})
}

func TestClassifySourceChanges(t *testing.T) {
	t.Parallel()
	got := classifySourceChanges(
		map[string]string{
			"marketdata/keep.go":  "same",
			"trading/modified.go": "old",
			"trading/removed.go":  "gone",
		},
		map[string]string{
			"marketdata/keep.go":  "same",
			"trading/added.go":    "new",
			"trading/modified.go": "new",
		},
	)
	want := []sourceChange{
		{Kind: "added", Path: "trading/added.go"},
		{Kind: "modified", Path: "trading/modified.go"},
		{Kind: "deleted", Path: "trading/removed.go"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("classifySourceChanges = %#v, want %#v", got, want)
	}
}

func TestCandidateModeNeverTouchesInstalledPaths(t *testing.T) {
	t.Parallel()
	fakePrepare := func(t *testing.T, trust *generatortrust.TrustRoot) candidatePreparer {
		t.Helper()
		candidateDir := writeFixtureCandidate(t, map[string]string{
			"trading/client.go":    "package trading\n\nconst Candidate = true\n",
			"marketdata/client.go": "package marketdata\n\nconst Candidate = true\n",
		})
		finalDigest, err := treeDigest(candidateDir)
		if err != nil {
			t.Fatal(err)
		}
		rawDigest := strings.Repeat("a", 64)
		return func(
			_ context.Context,
			_, requestedPlatform string,
			proposedTrust *generatortrust.TrustRoot,
			_ map[string][]byte,
			_ bool,
			_ func(context.Context, string, string) error,
			consume func(preparedCandidate) error,
		) error {
			activeTrust := trust
			if proposedTrust != nil {
				activeTrust = proposedTrust
			}
			return consume(preparedCandidate{
				candidateDir: candidateDir,
				fileCount:    2,
				finalSHA256:  finalDigest,
				firstRaw:     rawDigest,
				platform:     requestedPlatform,
				secondRaw:    rawDigest,
				trust:        activeTrust,
			})
		}
	}

	t.Run("absent installed paths stay absent through export and json output", func(t *testing.T) {
		t.Parallel()
		root, trust := newFixtureTrustedRepo(t)
		externalOut := filepath.Join(t.TempDir(), "exported-candidate")
		var stdout bytes.Buffer
		if err := executeCLI(context.Background(), cliOptions{
			jsonOutput: true,
			mode:       "candidate",
			outputDir:  externalOut,
			platform:   "linux/arm64/v8",
			prepare:    fakePrepare(t, trust),
			repoRoot:   root,
		}, &stdout); err != nil {
			t.Fatalf("candidate mode failed: %v", err)
		}
		var result candidateResult
		if err := decodeStrict(stdout.Bytes(), &result); err != nil {
			t.Fatalf("decode candidate json output: %v", err)
		}
		if result.FileCount != 2 || result.Platform != "linux/arm64/v8" {
			t.Fatalf("unexpected candidate result: %+v", result)
		}
		for _, exported := range []string{"trading/client.go", "marketdata/client.go"} {
			info, err := os.Lstat(filepath.Join(externalOut, filepath.FromSlash(exported)))
			if err != nil || !info.Mode().IsRegular() {
				t.Fatalf("exported file %s missing or irregular: %v", exported, err)
			}
		}
		for _, untouched := range []string{"internal", installedGeneratedRelDir, "tools/generated-sdk/evidence", installTransactionRelDir} {
			if _, statErr := os.Lstat(filepath.Join(root, filepath.FromSlash(untouched))); !os.IsNotExist(statErr) {
				t.Fatalf("candidate mode unexpectedly created %s: %v", untouched, statErr)
			}
		}
	})

	t.Run("sentinel files in installed paths remain untouched by candidate and input-bundle while check fails", func(t *testing.T) {
		t.Parallel()
		root, trust := newFixtureTrustedRepo(t)
		bundleDir, _ := newFixtureTrustedRepo(t)
		sentinels := map[string]string{
			installedGeneratedRelDir + "/trading/client.go": "SENTINEL: corrupt generated client\n",
			generationReportRelPath:                         "SENTINEL: corrupt generation report\n",
			sourceManifestRelPath:                           "SENTINEL: corrupt source manifest\n",
		}
		for rel, content := range sentinels {
			full := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		prepare := fakePrepare(t, trust)
		var out1 bytes.Buffer
		if err := executeCLI(context.Background(), cliOptions{
			mode:     "candidate",
			platform: "linux/arm64/v8",
			prepare:  prepare,
			repoRoot: root,
		}, &out1); err != nil {
			t.Fatalf("candidate mode failed with sentinels present: %v", err)
		}

		externalBundleOut := filepath.Join(t.TempDir(), "bundle-candidate")
		var out2 bytes.Buffer
		if err := executeCLI(context.Background(), cliOptions{
			bundleDir:        bundleDir,
			mode:             "candidate",
			outputDir:        externalBundleOut,
			platform:         "linux/arm64/v8",
			prepare:          prepare,
			repoRoot:         root,
			reviewSpecChange: true,
		}, &out2); err != nil {
			t.Fatalf("candidate bundle mode failed with sentinels present: %v", err)
		}

		for rel, want := range sentinels {
			got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil || string(got) != want {
				t.Fatalf("sentinel %s = %q (%v), want %q", rel, got, err, want)
			}
		}
		if _, statErr := os.Lstat(filepath.Join(root, filepath.FromSlash(installTransactionRelDir))); !os.IsNotExist(statErr) {
			t.Fatalf("candidate mode unexpectedly created transaction directory: %v", statErr)
		}

		var checkOut bytes.Buffer
		if err := executeCLI(context.Background(), cliOptions{
			mode:     "check",
			platform: "linux/arm64/v8",
			prepare:  prepare,
			repoRoot: root,
		}, &checkOut); err == nil {
			t.Fatal("check mode unexpectedly accepted corrupt sentinel files")
		}
	})

	t.Run("rejects output-dir and input-bundle inside repository", func(t *testing.T) {
		t.Parallel()
		root, trust := newFixtureTrustedRepo(t)
		prepare := fakePrepare(t, trust)
		var out bytes.Buffer
		if err := executeCLI(context.Background(), cliOptions{
			mode:      "candidate",
			outputDir: filepath.Join(root, "inside-out"),
			platform:  "linux/arm64/v8",
			prepare:   prepare,
			repoRoot:  root,
		}, &out); err == nil {
			t.Fatal("candidate mode unexpectedly accepted repository-internal -output-dir")
		}
		insideBundle := filepath.Join(root, "inside-bundle")
		if err := os.MkdirAll(insideBundle, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := executeCLI(context.Background(), cliOptions{
			bundleDir: insideBundle,
			mode:      "candidate",
			platform:  "linux/arm64/v8",
			prepare:   prepare,
			repoRoot:  root,
		}, &out); err == nil {
			t.Fatal("candidate mode unexpectedly accepted repository-internal -input-bundle")
		}
	})
}

func TestVerifyTrackedArtifacts(t *testing.T) {
	t.Parallel()
	setupValid := func(t *testing.T) string {
		t.Helper()
		root, trust := newFixtureTrustedRepo(t)
		candidate := writeFixtureCandidate(t, map[string]string{
			"trading/client.go":    "package trading\n",
			"marketdata/client.go": "package marketdata\n",
		})
		rawHash := strings.Repeat("b", 64)
		finalHash, err := treeDigest(candidate)
		if err != nil {
			t.Fatal(err)
		}
		reportBytes, manifestBytes, err := buildGenerationEvidence(root, candidate, trust, rawHash, rawHash, finalHash, 2)
		if err != nil {
			t.Fatal(err)
		}
		if err := installGeneratedArtifacts(
			context.Background(), root, candidate, reportBytes, manifestBytes,
			func(context.Context, string) error { return nil },
		); err != nil {
			t.Fatal(err)
		}
		return root
	}
	noopCompile := func(context.Context, string, *generatortrust.TrustRoot) error { return nil }

	t.Run("valid tracked installation passes", func(t *testing.T) {
		t.Parallel()
		root := setupValid(t)
		if err := verifyTrackedArtifacts(context.Background(), root, false, noopCompile); err != nil {
			t.Fatalf("verifyTrackedArtifacts failed on valid fixture: %v", err)
		}
	})

	t.Run("tooling source edits do not invalidate tracked generation evidence", func(t *testing.T) {
		t.Parallel()
		root := setupValid(t)
		for _, rel := range []string{
			"tools/generated-sdk/tooling/cmd/generate/main.go",
			"tools/generated-sdk/tooling/cmd/generate/main_test.go",
			"tools/generated-sdk/tooling/.golangci.yml",
		} {
			target := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("// edited after generation\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := verifyTrackedArtifacts(context.Background(), root, false, noopCompile); err != nil {
			t.Fatalf("verifyTrackedArtifacts rejected non-output tooling edits: %v", err)
		}
	})

	t.Run("stale generation report digest fails closed", func(t *testing.T) {
		t.Parallel()
		root := setupValid(t)
		reportPath := filepath.Join(root, filepath.FromSlash(generationReportRelPath))
		data, err := os.ReadFile(reportPath)
		if err != nil {
			t.Fatal(err)
		}
		var report generationReport
		if err := spec.DecodeStrict(data, &report); err != nil {
			t.Fatal(err)
		}
		report.OverlaySHA256 = strings.Repeat("f", 64)
		tampered, err := spec.Canonical(report)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(reportPath, tampered, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := verifyTrackedArtifacts(context.Background(), root, false, noopCompile); err == nil {
			t.Fatal("verifyTrackedArtifacts unexpectedly accepted tampered generation report")
		}
	})

	t.Run("hand-edited generated file fails closed", func(t *testing.T) {
		t.Parallel()
		root := setupValid(t)
		if err := os.WriteFile(
			filepath.Join(root, "internal/generated/trading/client.go"),
			[]byte("package trading\n// hand edit\n"),
			0o644,
		); err != nil {
			t.Fatal(err)
		}
		if err := verifyTrackedArtifacts(context.Background(), root, false, noopCompile); err == nil {
			t.Fatal("verifyTrackedArtifacts unexpectedly accepted hand-edited generated source")
		}
	})

	t.Run("mismatched raw tree digests in report fail closed", func(t *testing.T) {
		t.Parallel()
		root := setupValid(t)
		reportPath := filepath.Join(root, filepath.FromSlash(generationReportRelPath))
		data, err := os.ReadFile(reportPath)
		if err != nil {
			t.Fatal(err)
		}
		var report generationReport
		if err := spec.DecodeStrict(data, &report); err != nil {
			t.Fatal(err)
		}
		report.SecondRawTreeSHA256 = strings.Repeat("c", 64)
		rewritten, err := spec.Canonical(report)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(reportPath, rewritten, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := verifyTrackedArtifacts(context.Background(), root, false, noopCompile); err == nil {
			t.Fatal("verifyTrackedArtifacts unexpectedly accepted unequal raw tree digests")
		}
	})
}

func testRepositoryRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve generate test path")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	return root
}

func newFixtureTrustedRepo(t *testing.T) (string, *generatortrust.TrustRoot) {
	t.Helper()
	baseTrust, err := generatortrust.Load(testRepositoryRoot(t))
	if err != nil {
		t.Fatalf("load repository trust root: %v", err)
	}
	root := newTestRepoRoot(t)
	writeFile := func(rel, content string) string {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return digestBytes([]byte(content))
	}
	writeFile("tools/generated-sdk/go.mod", "module example.com/tooling\n\ngo 1.26.10\n")
	writeFile("tools/generated-sdk/tooling/cmd/generate/main.go", "package main\n")

	tradingDigest := writeFile("tools/generated-sdk/specs/trading.openapi.json", "{\"openapi\":\"3.0.3\"}\n")
	marketDataDigest := writeFile("tools/generated-sdk/specs/market-data.openapi.json", "{\"openapi\":\"3.0.3\"}\n")
	allowlistDigest := writeFile("tools/generated-sdk/specs/feature-allowlist.json", "{\"schema_version\":1}\n")
	provenanceDigest := writeFile("tools/generated-sdk/specs/provenance.json", "{\"schema_version\":1}\n")
	overlayDigest := writeFile("tools/generated-sdk/generator/overlays.json", "{\"schema_version\":1}\n")

	baseTrust.Specifications = map[string]generatortrust.Artifact{
		"trading":     {Path: "tools/generated-sdk/specs/trading.openapi.json", SHA256: tradingDigest},
		"market-data": {Path: "tools/generated-sdk/specs/market-data.openapi.json", SHA256: marketDataDigest},
	}
	baseTrust.PolicyArtifacts = map[string]generatortrust.Artifact{
		"feature_allowlist": {Path: "tools/generated-sdk/specs/feature-allowlist.json", SHA256: allowlistDigest},
		"provenance":        {Path: "tools/generated-sdk/specs/provenance.json", SHA256: provenanceDigest},
	}
	clonedTemplates := make(map[string]generatortrust.Artifact, len(baseTrust.TemplateArtifacts))
	for key, artifact := range baseTrust.TemplateArtifacts {
		clonedTemplates[key] = artifact
	}
	clonedTemplates["overlays"] = generatortrust.Artifact{
		Path:   "tools/generated-sdk/generator/overlays.json",
		SHA256: overlayDigest,
	}
	baseTrust.TemplateArtifacts = clonedTemplates

	trustBytes, err := spec.Canonical(baseTrust)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(generatortrust.TrustRootPath, string(trustBytes))
	return root, baseTrust
}

func newTestRepoRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tools", "generated-sdk"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func fixtureEvidence(t *testing.T, status string) ([]byte, []byte) {
	t.Helper()
	reportBytes, err := spec.Canonical(generationReport{
		CompileStatus: "passed",
		Deterministic: true,
		SchemaVersion: 1,
		Status:        status,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := spec.Canonical(generatedSourceManifest{
		Files:                  []generatedFileRecord{},
		GenerationReportPath:   generationReportRelPath,
		GenerationReportSHA256: spec.Digest(reportBytes),
		SchemaVersion:          1,
		Status:                 status,
	})
	if err != nil {
		t.Fatal(err)
	}
	return reportBytes, manifestBytes
}

func writeFixtureCandidate(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestReplaceEnvironment(t *testing.T) {
	got := replaceEnvironment(
		[]string{"HOME=/tmp/home", "GOFLAGS=-mod=mod", "GOWORK=/tmp/work"},
		map[string]string{"GOFLAGS": "-mod=readonly", "GOWORK": "off"},
	)
	for _, want := range []string{"HOME=/tmp/home", "GOFLAGS=-mod=readonly", "GOWORK=off"} {
		if !slices.Contains(got, want) {
			t.Fatalf("environment %v does not contain %q", got, want)
		}
	}
	if slices.Contains(got, "GOFLAGS=-mod=mod") || slices.Contains(got, "GOWORK=/tmp/work") {
		t.Fatalf("environment retained replaced values: %v", got)
	}
}

func TestWithoutEnvironment(t *testing.T) {
	got := withoutEnvironment(
		[]string{"GOROOT=/wrong", "HOME=/tmp/home", "GOCACHE=/tmp/cache"},
		"GOROOT",
	)
	if slices.Contains(got, "GOROOT=/wrong") {
		t.Fatalf("environment retained removed value: %v", got)
	}
	for _, want := range []string{"HOME=/tmp/home", "GOCACHE=/tmp/cache"} {
		if !slices.Contains(got, want) {
			t.Fatalf("environment %v does not contain %q", got, want)
		}
	}
}

func TestInstallAndRollbackExclusiveOwnership(t *testing.T) {
	t.Parallel()

	t.Run("live install excludes rollback check and second install without suggesting rollback", func(t *testing.T) {
		t.Parallel()
		root := newTestRepoRoot(t)
		candidate1 := writeFixtureCandidate(t, map[string]string{
			"trading/client.go": "package trading\n\nconst Version = 1\n",
		})
		report1, manifest1 := fixtureEvidence(t, "v1")
		if err := installGeneratedArtifacts(
			context.Background(), root, candidate1, report1, manifest1,
			func(context.Context, string) error { return nil },
		); err != nil {
			t.Fatal(err)
		}

		candidate2 := writeFixtureCandidate(t, map[string]string{
			"trading/client.go": "package trading\n\nconst Version = 2\n",
		})
		report2, manifest2 := fixtureEvidence(t, "v2")
		enteredValidate := make(chan struct{})
		releaseValidate := make(chan struct{})
		doneInstall := make(chan error, 1)

		go func() {
			doneInstall <- installGeneratedArtifacts(
				context.Background(), root, candidate2, report2, manifest2,
				func(context.Context, string) error {
					close(enteredValidate)
					<-releaseValidate
					return nil
				},
			)
		}()

		<-enteredValidate

		checkErr := checkNoActiveInstallTransaction(root)
		if !errors.Is(checkErr, errLiveInstallTransaction) || strings.Contains(checkErr.Error(), "rollback") {
			close(releaseValidate)
			t.Fatalf("checkNoActiveInstallTransaction during live install = %v, want live transaction error without rollback advice", checkErr)
		}

		rollbackErr := rollbackInstall(root)
		if !errors.Is(rollbackErr, errLiveInstallTransaction) {
			close(releaseValidate)
			t.Fatalf("rollbackInstall during live install = %v, want %v", rollbackErr, errLiveInstallTransaction)
		}

		secondErr := installGeneratedArtifacts(
			context.Background(), root, candidate2, report2, manifest2,
			func(context.Context, string) error { return nil },
		)
		if !errors.Is(secondErr, errLiveInstallTransaction) || strings.Contains(secondErr.Error(), "rollback") {
			close(releaseValidate)
			t.Fatalf("concurrent installGeneratedArtifacts = %v, want live transaction error without rollback advice", secondErr)
		}

		close(releaseValidate)
		if err := <-doneInstall; err != nil {
			t.Fatalf("live install failed after concurrent probes: %v", err)
		}
		if err := verifyInstalledArtifacts(
			context.Background(), root, candidate2, report2, manifest2,
			func(context.Context, string) error { return nil },
		); err != nil {
			t.Fatalf("verifyInstalledArtifacts after live install = %v", err)
		}
	})

	t.Run("overlapping rollback calls preserve restored files", func(t *testing.T) {
		t.Parallel()
		root := newTestRepoRoot(t)
		const token = "0123456789ab"
		txDir := filepath.Join(root, filepath.FromSlash(installTransactionRelDir))
		if err := os.MkdirAll(txDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(installLockRelPath)), []byte("pid=1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		entries := []installSwapEntry{
			{
				BackupPath:  installTransactionRelDir + "/generation-backup-00-" + token,
				Destination: installedGeneratedRelDir,
				HadFinal:    true,
				IsDir:       true,
				StagePath:   "internal/.generated-stage-" + token,
			},
			{
				BackupPath:  installTransactionRelDir + "/generation-backup-01-" + token,
				Destination: generationReportRelPath,
				HadFinal:    true,
				StagePath:   "tools/generated-sdk/evidence/.generation.json.stage-" + token,
			},
			{
				BackupPath:  installTransactionRelDir + "/generation-backup-02-" + token,
				Destination: sourceManifestRelPath,
				HadFinal:    true,
				StagePath:   "tools/generated-sdk/evidence/.generated-source-manifest.json.stage-" + token,
			},
		}
		writeText := func(rel, content string) {
			t.Helper()
			full := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		writeText(entries[0].BackupPath+"/a.go", "package old\n")
		writeText(installedGeneratedRelDir+"/a.go", "package new\n")
		writeText(entries[1].BackupPath, "old-report\n")
		writeText(generationReportRelPath, "new-report\n")
		writeText(entries[2].BackupPath, "old-manifest\n")
		writeText(sourceManifestRelPath, "new-manifest\n")

		journalBytes, err := spec.Canonical(installJournal{
			Applied:       3,
			Entries:       entries,
			Phase:         "validating",
			SchemaVersion: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(installJournalRelPath)), journalBytes, 0o600); err != nil {
			t.Fatal(err)
		}

		// Abandoned transaction (no live process lock held) still advises rollback.
		abandonedErr := checkNoActiveInstallTransaction(root)
		if !errors.Is(abandonedErr, errAbandonedInstallTransaction) {
			t.Fatalf("checkNoActiveInstallTransaction on abandoned transaction = %v, want %v", abandonedErr, errAbandonedInstallTransaction)
		}

		const workers = 16
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				<-start
				errs <- rollbackInstall(root)
			}()
		}
		close(start)
		wg.Wait()
		close(errs)

		successCount := 0
		for err := range errs {
			switch {
			case err == nil:
				successCount++
			case errors.Is(err, errLiveInstallTransaction):
			case strings.Contains(err.Error(), "no generated SDK installation transaction exists"):
			default:
				t.Fatalf("unexpected concurrent rollback error: %v", err)
			}
		}
		if successCount != 1 {
			t.Fatalf("concurrent rollback success count = %d, want 1", successCount)
		}
		gotGo, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(installedGeneratedRelDir), "a.go"))
		if err != nil || string(gotGo) != "package old\n" {
			t.Fatalf("restored generated file = %q (%v), want %q", gotGo, err, "package old\n")
		}
		if err := checkNoActiveInstallTransaction(root); err != nil {
			t.Fatalf("transaction artifact remained after concurrent rollback: %v", err)
		}
	})

	t.Run("first-run process lock acquisition handles concurrent transaction directory creation", func(t *testing.T) {
		t.Parallel()
		root := newTestRepoRoot(t)
		const workers = 16
		start := make(chan struct{})
		releaseWinner := make(chan struct{})
		winnerAcquired := make(chan struct{})
		errs := make(chan error, workers-1)
		var losersWG sync.WaitGroup
		var allWG sync.WaitGroup
		allWG.Add(workers)
		for range workers {
			go func() {
				defer allWG.Done()
				<-start
				file, err := acquireInstallProcessLock(root)
				if err == nil {
					close(winnerAcquired)
					<-releaseWinner
					if relErr := releaseInstallProcessLock(file); relErr != nil {
						t.Errorf("releaseInstallProcessLock = %v", relErr)
					}
					return
				}
				errs <- err
				losersWG.Done()
			}()
		}
		losersWG.Add(workers - 1)
		close(start)
		<-winnerAcquired
		losersWG.Wait()
		close(releaseWinner)
		allWG.Wait()
		close(errs)

		for err := range errs {
			if !errors.Is(err, errLiveInstallTransaction) {
				t.Fatalf("concurrent first-run acquireInstallProcessLock error = %v, want %v", err, errLiveInstallTransaction)
			}
		}
	})

	t.Run("runUpdate holds process lock during candidate preparation", func(t *testing.T) {
		t.Parallel()
		root, _ := newFixtureTrustedRepo(t)
		enteredPrepare := make(chan struct{})
		releasePrepare := make(chan struct{})
		doneUpdate := make(chan error, 1)
		prepareErr := errors.New("stop after prepare lock check")

		go func() {
			_, err := runUpdate(
				context.Background(),
				root,
				"linux/arm64/v8",
				func(
					_ context.Context,
					_, _ string,
					_ *generatortrust.TrustRoot,
					_ map[string][]byte,
					_ bool,
					_ func(context.Context, string, string) error,
					_ func(preparedCandidate) error,
				) error {
					close(enteredPrepare)
					<-releasePrepare
					return prepareErr
				},
			)
			doneUpdate <- err
		}()

		<-enteredPrepare

		secondPrepareCalled := false
		_, secondErr := runUpdate(
			context.Background(),
			root,
			"linux/arm64/v8",
			func(
				_ context.Context,
				_, _ string,
				_ *generatortrust.TrustRoot,
				_ map[string][]byte,
				_ bool,
				_ func(context.Context, string, string) error,
				_ func(preparedCandidate) error,
			) error {
				secondPrepareCalled = true
				return nil
			},
		)
		if !errors.Is(secondErr, errLiveInstallTransaction) || secondPrepareCalled {
			close(releasePrepare)
			t.Fatalf("second runUpdate = %v (prepareCalled=%v), want %v without invoking prepare", secondErr, secondPrepareCalled, errLiveInstallTransaction)
		}

		if rollbackErr := rollbackInstall(root); !errors.Is(rollbackErr, errLiveInstallTransaction) {
			close(releasePrepare)
			t.Fatalf("rollbackInstall during runUpdate prepare = %v, want %v", rollbackErr, errLiveInstallTransaction)
		}

		if checkErr := checkNoActiveInstallTransaction(root); !errors.Is(checkErr, errLiveInstallTransaction) {
			close(releasePrepare)
			t.Fatalf("checkNoActiveInstallTransaction during runUpdate prepare = %v, want %v", checkErr, errLiveInstallTransaction)
		}

		close(releasePrepare)
		if err := <-doneUpdate; !errors.Is(err, prepareErr) {
			t.Fatalf("first runUpdate error = %v, want %v", err, prepareErr)
		}
	})
}

func installGeneratedArtifacts(
	ctx context.Context,
	repoRoot, candidateDir string,
	reportData, manifestData []byte,
	compileInstalled func(context.Context, string) error,
) (resultErr error) {
	if err := safetree.Validate(candidateDir); err != nil {
		return err
	}
	processLock, err := acquireInstallProcessLock(repoRoot)
	if err != nil {
		return err
	}
	defer func() {
		resultErr = errors.Join(resultErr, releaseInstallProcessLock(processLock))
	}()
	return installGeneratedArtifactsLocked(
		ctx, repoRoot, candidateDir, reportData, manifestData, compileInstalled,
	)
}

func TestSpecUpdateTransactionGuardAcrossModes(t *testing.T) {
	for _, artifact := range []string{specUpdateJournalRelPath, specUpdateLockRelPath} {
		t.Run("non-candidate modes fail closed on "+filepath.Base(artifact), func(t *testing.T) {
			t.Setenv("CI", "")
			root := t.TempDir()
			target := filepath.Join(root, filepath.FromSlash(artifact))
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("dirty\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, mode := range []string{"check", "check-tracked", "update"} {
				var out bytes.Buffer
				err := executeCLI(context.Background(), cliOptions{
					mode:     mode,
					repoRoot: root,
				}, &out)
				if !errors.Is(err, errActiveSpecUpdateTransaction) {
					t.Fatalf("mode %q with %s error = %v, want %v", mode, artifact, err, errActiveSpecUpdateTransaction)
				}
				if !strings.Contains(err.Error(), "wait") || !strings.Contains(err.Error(), "generated-sdk-spec-update-rollback") {
					t.Fatalf("mode %q error = %q, want wait and spec-update rollback guidance", mode, err.Error())
				}
			}
			for _, untouched := range []string{"internal", "tools/generated-sdk/evidence"} {
				if _, statErr := os.Lstat(filepath.Join(root, filepath.FromSlash(untouched))); !os.IsNotExist(statErr) {
					t.Fatalf("refused CLI run unexpectedly created %s: %v", untouched, statErr)
				}
			}
		})
	}

	t.Run("non-regular spec-update markers fail closed without rollback advice", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []string{"symlink", "directory"} {
			root := newTestRepoRoot(t)
			txDir := filepath.Join(root, filepath.FromSlash(installTransactionRelDir))
			if err := os.MkdirAll(txDir, 0o700); err != nil {
				t.Fatal(err)
			}
			markerPath := filepath.Join(root, filepath.FromSlash(specUpdateLockRelPath))
			switch kind {
			case "symlink":
				decoy := filepath.Join(t.TempDir(), "decoy")
				if err := os.WriteFile(decoy, []byte("decoy\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(decoy, markerPath); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(markerPath, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			err := checkNoActiveSpecUpdateTransaction(root)
			if err == nil || errors.Is(err, errActiveSpecUpdateTransaction) || !strings.Contains(err.Error(), "not a regular file") {
				t.Fatalf("checkNoActiveSpecUpdateTransaction(%s) = %v, want non-regular-file error", kind, err)
			}
		}
	})

	t.Run("installGeneratedArtifactsLocked refuses active spec-update transaction", func(t *testing.T) {
		t.Parallel()
		for _, artifact := range []string{specUpdateJournalRelPath, specUpdateLockRelPath} {
			root := newTestRepoRoot(t)
			candidate := writeFixtureCandidate(t, map[string]string{
				"trading/client.go":    "package trading\n",
				"marketdata/client.go": "package marketdata\n",
			})
			report, manifest := fixtureEvidence(t, "v1")
			target := filepath.Join(root, filepath.FromSlash(artifact))
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("active\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			err := installGeneratedArtifacts(
				context.Background(), root, candidate, report, manifest,
				func(context.Context, string) error { return nil },
			)
			if !errors.Is(err, errActiveSpecUpdateTransaction) {
				t.Fatalf("installGeneratedArtifacts with %s = %v, want %v", artifact, err, errActiveSpecUpdateTransaction)
			}
			for _, untouched := range []string{installedGeneratedRelDir, generationReportRelPath, sourceManifestRelPath, installLockRelPath, installJournalRelPath} {
				if _, statErr := os.Lstat(filepath.Join(root, filepath.FromSlash(untouched))); !os.IsNotExist(statErr) {
					t.Fatalf("refused install unexpectedly created %s: %v", untouched, statErr)
				}
			}
		}
	})

	t.Run("candidate mode permits active spec-update transaction for post-adoption validation", func(t *testing.T) {
		t.Parallel()
		root, trust := newFixtureTrustedRepo(t)
		platform, err := generatortrust.DefaultPlatform(runtime.GOARCH)
		if err != nil {
			t.Fatal(err)
		}
		for _, artifact := range []string{specUpdateLockRelPath, specUpdateJournalRelPath} {
			target := filepath.Join(root, filepath.FromSlash(artifact))
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("in-progress\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		candidateDir := writeFixtureCandidate(t, map[string]string{
			"trading/client.go":    "package trading\n",
			"marketdata/client.go": "package marketdata\n",
		})
		digests, err := fileDigests(candidateDir)
		if err != nil {
			t.Fatal(err)
		}
		finalDigest := digestManifest(digests)
		var stdout bytes.Buffer
		if err := executeCLI(context.Background(), cliOptions{
			jsonOutput: true,
			mode:       "candidate",
			platform:   platform,
			prepare: func(
				_ context.Context,
				_, requestedPlatform string,
				_ *generatortrust.TrustRoot,
				_ map[string][]byte,
				_ bool,
				_ func(context.Context, string, string) error,
				consume func(preparedCandidate) error,
			) error {
				return consume(preparedCandidate{
					candidateDir: candidateDir,
					fileCount:    len(digests),
					finalSHA256:  finalDigest,
					firstRaw:     digestBytes([]byte("raw")),
					platform:     requestedPlatform,
					secondRaw:    digestBytes([]byte("raw")),
					trust:        trust,
				})
			},
			repoRoot: root,
		}, &stdout); err != nil {
			t.Fatalf("candidate mode with active spec-update transaction failed: %v", err)
		}
		var result candidateResult
		if err := decodeStrict(stdout.Bytes(), &result); err != nil {
			t.Fatalf("decode candidate json output: %v", err)
		}
		if result.FileCount != len(digests) || result.FinalSHA256 != finalDigest {
			t.Fatalf("unexpected candidate result: %+v", result)
		}
	})

	t.Run("specupdate rollback clears spec-update lock and unblocks generate", func(t *testing.T) {
		t.Parallel()
		root := newTestRepoRoot(t)
		lockPath := filepath.Join(root, filepath.FromSlash(specUpdateLockRelPath))
		if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(lockPath, []byte("generated-sdk-spec-update\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := checkNoActiveSpecUpdateTransaction(root); !errors.Is(err, errActiveSpecUpdateTransaction) {
			t.Fatalf("checkNoActiveSpecUpdateTransaction before rollback = %v, want %v", err, errActiveSpecUpdateTransaction)
		}
		if err := specupdate.Rollback(root); err != nil {
			t.Fatalf("specupdate.Rollback failed: %v", err)
		}
		if err := checkNoActiveSpecUpdateTransaction(root); err != nil {
			t.Fatalf("checkNoActiveSpecUpdateTransaction after rollback = %v, want nil", err)
		}
	})

	t.Run("spec-update marker constants match internal/specupdate/adopt.go", func(t *testing.T) {
		t.Parallel()
		adoptPath := filepath.Join("..", "..", "internal", "specupdate", "adopt.go")
		parsed, err := parser.ParseFile(token.NewFileSet(), adoptPath, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", adoptPath, err)
		}
		constants := map[string]string{}
		for _, decl := range parsed.Decls {
			genDecl, ok := decl.(*ast.GenDecl)
			if !ok || genDecl.Tok != token.CONST {
				continue
			}
			for _, specNode := range genDecl.Specs {
				valueSpec, ok := specNode.(*ast.ValueSpec)
				if !ok || len(valueSpec.Names) != len(valueSpec.Values) {
					continue
				}
				for index, name := range valueSpec.Names {
					lit, ok := valueSpec.Values[index].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					unquoted, unquoteErr := strconv.Unquote(lit.Value)
					if unquoteErr != nil {
						t.Fatalf("unquote %s: %v", name.Name, unquoteErr)
					}
					constants[name.Name] = unquoted
				}
			}
		}
		if got := constants["transactionLockPath"]; got != specUpdateLockRelPath {
			t.Fatalf("specUpdateLockRelPath = %q, adopt.go transactionLockPath = %q", specUpdateLockRelPath, got)
		}
		if got := constants["transactionPath"]; got != specUpdateJournalRelPath {
			t.Fatalf("specUpdateJournalRelPath = %q, adopt.go transactionPath = %q", specUpdateJournalRelPath, got)
		}
	})
}
