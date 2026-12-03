package generatedinventory

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/spec"
)

const transactionDirectory = "tools/generated-sdk/.transactions/inventory"

type inventoryFileSystem interface {
	Lstat(string) (fs.FileInfo, error)
	MkdirAll(string, fs.FileMode) error
	ReadFile(string) ([]byte, error)
	RemoveAll(string) error
	Rename(string, string) error
	WriteFile(string, []byte, fs.FileMode) error
}

type inventoryOSFileSystem struct{}

func (inventoryOSFileSystem) Lstat(path string) (fs.FileInfo, error) { return os.Lstat(path) }
func (inventoryOSFileSystem) MkdirAll(path string, mode fs.FileMode) error {
	return os.MkdirAll(path, mode)
}
func (inventoryOSFileSystem) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }
func (inventoryOSFileSystem) RemoveAll(path string) error          { return os.RemoveAll(path) }
func (inventoryOSFileSystem) Rename(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}
func (inventoryOSFileSystem) WriteFile(path string, data []byte, mode fs.FileMode) error {
	return os.WriteFile(path, data, mode)
}

type inventoryJournal struct {
	SchemaVersion int                    `json:"schema_version"`
	Phase         string                 `json:"phase"`
	Items         []inventoryJournalItem `json:"items"`
}

type inventoryJournalItem struct {
	Name    string `json:"name"`
	Staged  string `json:"staged"`
	Final   string `json:"final"`
	Backup  string `json:"backup"`
	HadOld  bool   `json:"had_old"`
	Touched bool   `json:"touched"`
}

func checkNoPendingInventoryTransaction(repoRoot string, fileSystem inventoryFileSystem) error {
	lockFile, hadLock, err := probeExistingInventoryProcessLock(repoRoot)
	if err != nil {
		return err
	}
	if lockFile != nil {
		checkErr := checkNoPendingInventoryTransactionFS(repoRoot, fileSystem)
		return errors.Join(checkErr, releaseInventoryProcessLock(lockFile))
	}
	checkErr := checkNoPendingInventoryTransactionFS(repoRoot, fileSystem)
	if checkErr != nil && !hadLock {
		recheckLock, _, recheckErr := probeExistingInventoryProcessLock(repoRoot)
		if recheckErr != nil {
			return recheckErr
		}
		if recheckLock != nil {
			recheckCheckErr := checkNoPendingInventoryTransactionFS(repoRoot, fileSystem)
			return errors.Join(recheckCheckErr, releaseInventoryProcessLock(recheckLock))
		}
	}
	return checkErr
}

func checkNoPendingInventoryTransactionFS(repoRoot string, fileSystem inventoryFileSystem) error {
	root := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))
	_, err := fileSystem.Lstat(root)
	if err == nil {
		return fmt.Errorf(
			"unfinished generated SDK inventory transaction exists at %s; run the explicit generated SDK inventory update to recover",
			transactionDirectory,
		)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func recoverInventoryTransaction(repoRoot string, fileSystem inventoryFileSystem) error {
	root := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))
	journalPath := filepath.Join(root, "journal.json")
	content, err := fileSystem.ReadFile(journalPath)
	if os.IsNotExist(err) {
		if _, statErr := fileSystem.Lstat(root); statErr == nil {
			return fileSystem.RemoveAll(root)
		} else if !os.IsNotExist(statErr) {
			return statErr
		}
		return nil
	}
	if err != nil {
		return err
	}
	var journal inventoryJournal
	if err := spec.DecodeStrict(content, &journal); err != nil {
		return fmt.Errorf("decode generated SDK inventory transaction journal: %w", err)
	}
	if journal.SchemaVersion != 1 {
		return fmt.Errorf("generated SDK inventory transaction journal schema is %d, want 1", journal.SchemaVersion)
	}
	if journal.Phase == "committed" {
		return fileSystem.RemoveAll(root)
	}
	if journal.Phase != "publishing" {
		return fmt.Errorf("generated SDK inventory transaction journal phase %q is unsupported", journal.Phase)
	}
	if err := rollbackInventoryTransaction(repoRoot, journal, fileSystem); err != nil {
		return fmt.Errorf("recover interrupted generated SDK inventory transaction: %w", err)
	}
	if err := fileSystem.RemoveAll(root); err != nil {
		return fmt.Errorf("remove recovered generated SDK inventory transaction: %w", err)
	}
	return nil
}

func publishInventoryTransaction(repoRoot string, items []inventoryJournalItem, fileSystem inventoryFileSystem) error {
	root := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))
	journal := inventoryJournal{SchemaVersion: 1, Phase: "publishing", Items: items}
	if err := writeInventoryJournal(root, journal, fileSystem); err != nil {
		return err
	}
	for index := range journal.Items {
		item := &journal.Items[index]
		final := filepath.Join(repoRoot, filepath.FromSlash(item.Final))
		if _, err := fileSystem.Lstat(final); err == nil {
			item.HadOld = true
		} else if !os.IsNotExist(err) {
			return failAndRollbackInventory(repoRoot, journal, fileSystem, err)
		}
		item.Touched = true
		if err := writeInventoryJournal(root, journal, fileSystem); err != nil {
			return failAndRollbackInventory(repoRoot, journal, fileSystem, err)
		}
		backup := filepath.Join(repoRoot, filepath.FromSlash(item.Backup))
		if item.HadOld {
			if err := fileSystem.Rename(final, backup); err != nil {
				return failAndRollbackInventory(repoRoot, journal, fileSystem, err)
			}
		} else if err := fileSystem.MkdirAll(filepath.Dir(final), 0o755); err != nil {
			return failAndRollbackInventory(repoRoot, journal, fileSystem, err)
		}
		staged := filepath.Join(repoRoot, filepath.FromSlash(item.Staged))
		if err := fileSystem.Rename(staged, final); err != nil {
			return failAndRollbackInventory(repoRoot, journal, fileSystem, err)
		}
	}
	journal.Phase = "committed"
	if err := writeInventoryJournal(root, journal, fileSystem); err != nil {
		return failAndRollbackInventory(repoRoot, journal, fileSystem, err)
	}
	if err := fileSystem.RemoveAll(root); err != nil {
		return fmt.Errorf("generated SDK inventory publication committed but cleanup failed: %w", err)
	}
	return nil
}

func failAndRollbackInventory(repoRoot string, journal inventoryJournal, fileSystem inventoryFileSystem, cause error) error {
	rollbackErr := rollbackInventoryTransaction(repoRoot, journal, fileSystem)
	if rollbackErr != nil {
		return errors.Join(cause, fmt.Errorf("generated SDK inventory rollback failed and recovery journal was retained: %w", rollbackErr))
	}
	root := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))
	if cleanupErr := fileSystem.RemoveAll(root); cleanupErr != nil {
		return errors.Join(cause, fmt.Errorf("generated SDK inventory rollback succeeded but cleanup failed: %w", cleanupErr))
	}
	return cause
}

func rollbackInventoryTransaction(repoRoot string, journal inventoryJournal, fileSystem inventoryFileSystem) error {
	var rollbackErrors []error
	for index := len(journal.Items) - 1; index >= 0; index-- {
		item := journal.Items[index]
		if !item.Touched {
			continue
		}
		final := filepath.Join(repoRoot, filepath.FromSlash(item.Final))
		backup := filepath.Join(repoRoot, filepath.FromSlash(item.Backup))
		if _, err := fileSystem.Lstat(backup); err == nil {
			if removeErr := fileSystem.RemoveAll(final); removeErr != nil {
				rollbackErrors = append(rollbackErrors, fmt.Errorf("%s remove new final: %w", item.Name, removeErr))
				continue
			}
			if renameErr := fileSystem.Rename(backup, final); renameErr != nil {
				rollbackErrors = append(rollbackErrors, fmt.Errorf("%s restore backup: %w", item.Name, renameErr))
			}
		} else if !os.IsNotExist(err) {
			rollbackErrors = append(rollbackErrors, fmt.Errorf("%s inspect backup: %w", item.Name, err))
		} else if !item.HadOld {
			if removeErr := fileSystem.RemoveAll(final); removeErr != nil {
				rollbackErrors = append(rollbackErrors, fmt.Errorf("%s remove new final: %w", item.Name, removeErr))
			}
		} else if _, err := fileSystem.Lstat(final); err != nil {
			rollbackErrors = append(rollbackErrors, fmt.Errorf("%s old final and backup are both missing", item.Name))
		}
	}
	return errors.Join(rollbackErrors...)
}

func writeInventoryJournal(root string, journal inventoryJournal, fileSystem inventoryFileSystem) error {
	content, err := spec.Canonical(journal)
	if err != nil {
		return err
	}
	if err := fileSystem.MkdirAll(root, 0o755); err != nil {
		return err
	}
	temp := filepath.Join(root, "journal.tmp")
	if err := fileSystem.WriteFile(temp, content, 0o644); err != nil {
		return err
	}
	return fileSystem.Rename(temp, filepath.Join(root, "journal.json"))
}
