package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/wire"
	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/wire/publication"
)

const (
	modeCheck  = "check"
	modeUpdate = "update"
)

func main() {
	mode := flag.String("mode", modeCheck, "check or update")
	repo := flag.String("repo-root", ".", "repository root")
	flag.Parse()
	if err := run(*mode, *repo, wire.BuildArtifacts, os.Stdout); err != nil {
		// Best-effort diagnostic before exiting with non-zero status.
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(mode, repo string, build func(string) ([]wire.Artifact, error), stdout io.Writer) error {
	switch mode {
	case modeCheck:
		root, err := filepath.Abs(repo)
		if err != nil {
			return err
		}
		if err := publication.CheckNoPendingTransaction(root); err != nil {
			return err
		}
		artifacts, err := build(root)
		if err != nil {
			return err
		}
		return check(root, artifacts, stdout)
	case modeUpdate:
		if os.Getenv("CI") != "" {
			return errors.New("generated wire evidence updates are forbidden in CI")
		}
		root, err := filepath.Abs(repo)
		if err != nil {
			return err
		}
		artifacts, err := build(root)
		if err != nil {
			return err
		}
		if err := wire.ValidateArtifactsComplete(artifacts); err != nil {
			return fmt.Errorf("refusing to publish incomplete wire artifacts: %w", err)
		}
		publishArtifacts := make([]publication.Artifact, 0, len(artifacts))
		for _, artifact := range artifacts {
			publishArtifacts = append(publishArtifacts, publication.Artifact{Path: artifact.Path, Data: artifact.Data})
		}
		if err := publication.Publish(root, publishArtifacts); err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "generated wire update published %d complete artifacts\n", len(artifacts))
		return err
	default:
		return fmt.Errorf("unsupported mode %q", mode)
	}
}

func check(root string, artifacts []wire.Artifact, stdout io.Writer) error {
	for _, artifact := range artifacts {
		current, err := os.ReadFile(filepath.Join(root, artifact.Path))
		if err != nil {
			return fmt.Errorf("read %s: %w", artifact.Path, err)
		}
		if !bytes.Equal(current, artifact.Data) {
			return fmt.Errorf("%s is stale; run make generated-sdk-wire-update outside CI", artifact.Path)
		}
	}
	if err := wire.ValidateArtifactsComplete(artifacts); err != nil {
		return fmt.Errorf("wire artifacts are current but wire remains incomplete: %w", err)
	}
	_, err := fmt.Fprintf(stdout, "generated wire check passed: %d artifacts are current and complete\n", len(artifacts))
	return err
}
