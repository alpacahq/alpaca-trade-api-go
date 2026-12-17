package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/wire"
	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/wire/publication"
)

func TestCommandUsesMeasuredPublisherQualification(t *testing.T) {
	// Full 7-output and 9-output self-qualification runs in wire/publication tests and BuildArtifacts.
	const smokeOutputCount = 2
	qualification, err := publication.SelfQualify(smokeOutputCount)
	if err != nil {
		t.Fatal(err)
	}
	if qualification.TransitionCount != len(publication.TransitionNames(smokeOutputCount)) ||
		qualification.InjectedFailures != qualification.TransitionCount ||
		qualification.RecoveryOutcomes != qualification.TransitionCount ||
		qualification.Unqualified != 0 {
		t.Fatalf("%d-output qualification = %+v", smokeOutputCount, qualification)
	}
}

func TestRunCheckFailsClosedBeforeBuildOnPendingTransaction(t *testing.T) {
	for _, pending := range []string{
		"tools/generated-sdk/.transactions/wire.json",
		"tools/generated-sdk/.transactions/wire",
	} {
		t.Run(pending, func(t *testing.T) {
			root := t.TempDir()
			target := filepath.Join(root, filepath.FromSlash(pending))
			if strings.HasSuffix(pending, ".json") {
				if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.MkdirAll(target, 0o755); err != nil {
				t.Fatal(err)
			}
			buildCalled := false
			stubBuild := func(string) ([]wire.Artifact, error) {
				buildCalled = true
				return nil, nil
			}
			err := run("check", root, stubBuild, io.Discard)
			if err == nil || !strings.Contains(err.Error(), pending) {
				t.Fatalf("run(check) error = %v, want unfinished transaction error mentioning %s", err, pending)
			}
			if buildCalled {
				t.Fatal("build was invoked despite a pending Wire publication transaction")
			}
		})
	}
}

func TestRunRejectsInvalidModeAndCIUpdateBeforeBuild(t *testing.T) {
	root := t.TempDir()
	buildCalled := false
	stubBuild := func(string) ([]wire.Artifact, error) {
		buildCalled = true
		return nil, nil
	}
	var out bytes.Buffer
	if err := run("bogus", root, stubBuild, &out); err == nil || !strings.Contains(err.Error(), "unsupported mode") {
		t.Fatalf("run(bogus) = %v, want unsupported mode error", err)
	}
	t.Setenv("CI", "true")
	if err := run("update", root, stubBuild, &out); err == nil || !strings.Contains(err.Error(), "forbidden in CI") {
		t.Fatalf("run(update) in CI = %v, want forbidden in CI error", err)
	}
	if buildCalled {
		t.Fatal("build should not run on invalid mode or CI update rejection")
	}
}
