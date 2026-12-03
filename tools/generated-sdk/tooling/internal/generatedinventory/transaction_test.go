package generatedinventory

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/spec"
)

type faultInventoryFS struct {
	inventoryOSFileSystem
	failRename func(oldPath, newPath string) error
}

func (f *faultInventoryFS) Rename(oldPath, newPath string) error {
	if f.failRename != nil {
		if err := f.failRename(oldPath, newPath); err != nil {
			return err
		}
	}
	return f.inventoryOSFileSystem.Rename(oldPath, newPath)
}

func stageInventoryItems(t *testing.T, repoRoot string, files map[string]string) []inventoryJournalItem {
	t.Helper()
	txRoot := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))
	stagedRoot := filepath.Join(txRoot, "staged")
	backupRoot := filepath.Join(txRoot, "backup")
	if err := os.MkdirAll(stagedRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(backupRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"inventory/a.json", "inventory/b.json"}
	items := make([]inventoryJournalItem, 0, len(names))
	for index, rel := range names {
		data, ok := files[rel]
		if !ok {
			continue
		}
		stagedRel := fmt.Sprintf("%s/staged/%02d-%s", transactionDirectory, index, filepath.Base(rel))
		backupRel := fmt.Sprintf("%s/backup/%02d-%s", transactionDirectory, index, filepath.Base(rel))
		if err := os.WriteFile(filepath.Join(repoRoot, filepath.FromSlash(stagedRel)), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		items = append(items, inventoryJournalItem{
			Name:   rel,
			Staged: stagedRel,
			Final:  rel,
			Backup: backupRel,
		})
	}
	return items
}

func readRepoFile(t *testing.T, repoRoot, slashRel string) string {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(repoRoot), slashRel)
	if err != nil {
		t.Fatalf("read %s: %v", slashRel, err)
	}
	return string(data)
}

func TestPublishInventoryTransactionCommitAndReplace(t *testing.T) {
	repoRoot := t.TempDir()
	items := stageInventoryItems(t, repoRoot, map[string]string{
		"inventory/a.json": `{"v":1}`,
		"inventory/b.json": `{"v":1}`,
	})
	if err := publishInventoryTransaction(repoRoot, items, inventoryOSFileSystem{}); err != nil {
		t.Fatalf("initial publish: %v", err)
	}
	if got := readRepoFile(t, repoRoot, "inventory/a.json"); got != `{"v":1}` {
		t.Fatalf("a.json = %q, want v1", got)
	}
	if _, err := os.Lstat(filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("transaction directory still present after commit: %v", err)
	}

	replaceItems := stageInventoryItems(t, repoRoot, map[string]string{
		"inventory/a.json": `{"v":2}`,
		"inventory/b.json": `{"v":2}`,
	})
	if err := publishInventoryTransaction(repoRoot, replaceItems, inventoryOSFileSystem{}); err != nil {
		t.Fatalf("replace publish: %v", err)
	}
	if got := readRepoFile(t, repoRoot, "inventory/b.json"); got != `{"v":2}` {
		t.Fatalf("b.json = %q, want v2", got)
	}
	if _, err := os.Lstat(filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("transaction directory still present after replace: %v", err)
	}
}

func TestPublishInventoryTransactionRollsBackMidFlightFailure(t *testing.T) {
	repoRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoRoot, "inventory"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, "inventory", "a.json"), []byte(`{"old":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	items := stageInventoryItems(t, repoRoot, map[string]string{
		"inventory/a.json": `{"new":true}`,
		"inventory/b.json": `{"created":true}`,
	})
	injected := errors.New("injected second-item rename failure")
	fsys := &faultInventoryFS{
		failRename: func(oldPath, newPath string) error {
			if strings.HasSuffix(filepath.ToSlash(oldPath), "/staged/01-b.json") &&
				strings.HasSuffix(filepath.ToSlash(newPath), "/inventory/b.json") {
				return injected
			}
			return nil
		},
	}
	err := publishInventoryTransaction(repoRoot, items, fsys)
	if !errors.Is(err, injected) {
		t.Fatalf("publish error = %v, want %v", err, injected)
	}
	if got := readRepoFile(t, repoRoot, "inventory/a.json"); got != `{"old":true}` {
		t.Fatalf("a.json after rollback = %q, want old content", got)
	}
	if _, statErr := os.Lstat(filepath.Join(repoRoot, "inventory", "b.json")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("b.json should not exist after rollback: %v", statErr)
	}
	if _, statErr := os.Lstat(filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("transaction directory should be removed after clean rollback: %v", statErr)
	}
}

func TestDoubleFailureRetainsJournalAndNextRecoveryRestoresState(t *testing.T) {
	repoRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoRoot, "inventory"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoRoot, "inventory", "a.json"), []byte(`{"old":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	items := stageInventoryItems(t, repoRoot, map[string]string{
		"inventory/a.json": `{"new":1}`,
		"inventory/b.json": `{"new":2}`,
	})
	pubErr := errors.New("injected publication failure")
	restoreErr := errors.New("injected backup restore failure")
	failRestore := false
	fsys := &faultInventoryFS{
		failRename: func(oldPath, newPath string) error {
			if strings.HasSuffix(filepath.ToSlash(oldPath), "/staged/01-b.json") {
				failRestore = true
				return pubErr
			}
			if failRestore && strings.Contains(filepath.ToSlash(oldPath), "/backup/") {
				return restoreErr
			}
			return nil
		},
	}
	err := publishInventoryTransaction(repoRoot, items, fsys)
	if !errors.Is(err, pubErr) || !errors.Is(err, restoreErr) {
		t.Fatalf("expected joined publication and rollback errors, got %v", err)
	}
	journalPath := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory), "journal.json")
	if _, statErr := os.Lstat(journalPath); statErr != nil {
		t.Fatalf("recovery journal was not retained: %v", statErr)
	}

	if err := Run(repoRoot, "check"); err == nil || !strings.Contains(err.Error(), transactionDirectory) {
		t.Fatalf("Run(check) with pending transaction = %v, want unfinished transaction error", err)
	}

	failRestore = false
	if err := recoverInventoryTransaction(repoRoot, fsys); err != nil {
		t.Fatalf("recoverInventoryTransaction: %v", err)
	}
	if got := readRepoFile(t, repoRoot, "inventory/a.json"); got != `{"old":1}` {
		t.Fatalf("a.json after recovery = %q, want old content", got)
	}
	if _, statErr := os.Lstat(filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("transaction directory not removed after recovery: %v", statErr)
	}
}

func TestRecoverCommittedAndEmptyTransactionDirectories(t *testing.T) {
	repoRoot := t.TempDir()
	txRoot := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))
	committed, err := spec.Canonical(inventoryJournal{SchemaVersion: 1, Phase: "committed"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(txRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(txRoot, "journal.json"), committed, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := recoverInventoryTransaction(repoRoot, inventoryOSFileSystem{}); err != nil {
		t.Fatalf("recover committed journal: %v", err)
	}
	if _, statErr := os.Lstat(txRoot); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("committed transaction directory not removed: %v", statErr)
	}

	if err := os.MkdirAll(txRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := recoverInventoryTransaction(repoRoot, inventoryOSFileSystem{}); err != nil {
		t.Fatalf("recover journal-less directory: %v", err)
	}
	if _, statErr := os.Lstat(txRoot); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("journal-less directory not removed: %v", statErr)
	}
}

func TestRunRejectsInvalidModeAndCIUpdatesBeforeBuild(t *testing.T) {
	repoRoot := t.TempDir()
	if err := Run(repoRoot, "bogus"); err == nil || !strings.Contains(err.Error(), "unsupported mode") {
		t.Fatalf("Run(bogus) = %v, want unsupported mode error", err)
	}
	t.Setenv("CI", "true")
	if err := Run(repoRoot, "update"); err == nil || !strings.Contains(err.Error(), "forbidden in CI") {
		t.Fatalf("Run(update) in CI = %v, want forbidden in CI error", err)
	}
}

func TestInventoryProcessLockBlocksConcurrentPublishAndCheckWithoutDirtyingCleanRoot(t *testing.T) {
	repoRoot := t.TempDir()
	if err := checkNoPendingInventoryTransaction(repoRoot, inventoryOSFileSystem{}); err != nil {
		t.Fatalf("clean root check failed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(repoRoot, "tools")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("clean root check should not create transaction state, got %v", err)
	}

	lockFile, err := acquireInventoryProcessLock(repoRoot)
	if err != nil {
		t.Fatalf("acquireInventoryProcessLock: %v", err)
	}
	if lockFile == nil {
		t.Skip("advisory process locks are unavailable on this platform")
	}
	defer func() {
		if relErr := releaseInventoryProcessLock(lockFile); relErr != nil {
			t.Errorf("releaseInventoryProcessLock: %v", relErr)
		}
	}()

	if err := publish(repoRoot, map[string][]byte{"inventory/a.json": []byte("{}\n")}); !errors.Is(err, errLiveInventoryTransaction) {
		t.Fatalf("concurrent publish error = %v, want %v", err, errLiveInventoryTransaction)
	}
	if err := checkNoPendingInventoryTransaction(repoRoot, inventoryOSFileSystem{}); !errors.Is(err, errLiveInventoryTransaction) {
		t.Fatalf("concurrent check error = %v, want %v", err, errLiveInventoryTransaction)
	}
}

func TestVerifyCompleteSchemasRejectsIncompleteMappings(t *testing.T) {
	valid := SpecMapping{
		Schemas: []SchemaMapping{{API: "trading", Identity: "#/components/schemas/Order", Complete: true}},
		Counts:  MappingCounts{ReachableSchemas: 1, CompleteSchemas: 1, IncompleteSchemas: 0},
	}
	if err := verifyCompleteSchemas(valid); err != nil {
		t.Fatalf("complete mapping rejected: %v", err)
	}

	incomplete := SpecMapping{
		Schemas: []SchemaMapping{{API: "trading", Identity: "#/components/schemas/Order", Complete: false}},
		Counts:  MappingCounts{ReachableSchemas: 1, CompleteSchemas: 0, IncompleteSchemas: 1},
	}
	if err := verifyCompleteSchemas(incomplete); err == nil || !strings.Contains(err.Error(), "incomplete schema") {
		t.Fatalf("verifyCompleteSchemas(incomplete) = %v, want incomplete schema error", err)
	}
}
