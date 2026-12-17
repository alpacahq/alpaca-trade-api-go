package generatedinventory

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/internal/spec"
	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/processlock"
)

const (
	transactionDirectory = "tools/generated-sdk/.transactions/inventory"
	processLockPath      = "tools/generated-sdk/.transactions/inventory.flock"
)

var errLiveInventoryTransaction = errors.New("another generated SDK inventory transaction is currently running")

func inventoryLockPath(repoRoot string) string {
	return filepath.Join(repoRoot, filepath.FromSlash(processLockPath))
}

func mapInventoryLockError(err error) error {
	if errors.Is(err, processlock.ErrLocked) {
		return errLiveInventoryTransaction
	}
	return err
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

func checkNoPendingInventoryTransaction(repoRoot string) error {
	lock, hadLock, err := processlock.ProbeExisting(inventoryLockPath(repoRoot))
	if err != nil {
		return mapInventoryLockError(err)
	}
	if lock != nil {
		checkErr := checkNoPendingInventoryTransactionDir(repoRoot)
		return errors.Join(checkErr, lock.Release())
	}
	checkErr := checkNoPendingInventoryTransactionDir(repoRoot)
	if checkErr != nil && !hadLock {
		recheckLock, _, recheckErr := processlock.ProbeExisting(inventoryLockPath(repoRoot))
		if recheckErr != nil {
			return mapInventoryLockError(recheckErr)
		}
		if recheckLock != nil {
			recheckCheckErr := checkNoPendingInventoryTransactionDir(repoRoot)
			return errors.Join(recheckCheckErr, recheckLock.Release())
		}
	}
	return checkErr
}

func checkNoPendingInventoryTransactionDir(repoRoot string) error {
	root := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))
	_, err := os.Lstat(root)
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

func recoverInventoryTransaction(repoRoot string, rename func(oldPath, newPath string) error) error {
	root := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))
	journalPath := filepath.Join(root, "journal.json")
	// #nosec G304 -- journalPath is constructed from a fixed repository-contained transaction path.
	content, err := os.ReadFile(journalPath)
	if os.IsNotExist(err) {
		if _, statErr := os.Lstat(root); statErr == nil {
			return os.RemoveAll(root)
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
		return os.RemoveAll(root)
	}
	if journal.Phase != "publishing" {
		return fmt.Errorf("generated SDK inventory transaction journal phase %q is unsupported", journal.Phase)
	}
	if err := rollbackInventoryTransaction(repoRoot, journal, rename); err != nil {
		return fmt.Errorf("recover interrupted generated SDK inventory transaction: %w", err)
	}
	if err := os.RemoveAll(root); err != nil {
		return fmt.Errorf("remove recovered generated SDK inventory transaction: %w", err)
	}
	return nil
}

func publishInventoryTransaction(repoRoot string, items []inventoryJournalItem, rename func(oldPath, newPath string) error) error {
	root := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))
	journal := inventoryJournal{SchemaVersion: 1, Phase: "publishing", Items: items}
	if err := writeInventoryJournal(root, journal, rename); err != nil {
		return err
	}
	for index := range journal.Items {
		item := &journal.Items[index]
		final := filepath.Join(repoRoot, filepath.FromSlash(item.Final))
		if _, err := os.Lstat(final); err == nil {
			item.HadOld = true
		} else if !os.IsNotExist(err) {
			return failAndRollbackInventory(repoRoot, journal, rename, err)
		}
		item.Touched = true
		if err := writeInventoryJournal(root, journal, rename); err != nil {
			return failAndRollbackInventory(repoRoot, journal, rename, err)
		}
		backup := filepath.Join(repoRoot, filepath.FromSlash(item.Backup))
		if item.HadOld {
			if err := rename(final, backup); err != nil {
				return failAndRollbackInventory(repoRoot, journal, rename, err)
			}
		} else if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
			return failAndRollbackInventory(repoRoot, journal, rename, err)
		}
		staged := filepath.Join(repoRoot, filepath.FromSlash(item.Staged))
		if err := rename(staged, final); err != nil {
			return failAndRollbackInventory(repoRoot, journal, rename, err)
		}
	}
	journal.Phase = "committed"
	if err := writeInventoryJournal(root, journal, rename); err != nil {
		return failAndRollbackInventory(repoRoot, journal, rename, err)
	}
	if err := os.RemoveAll(root); err != nil {
		return fmt.Errorf("generated SDK inventory publication committed but cleanup failed: %w", err)
	}
	return nil
}

func failAndRollbackInventory(repoRoot string, journal inventoryJournal, rename func(oldPath, newPath string) error, cause error) error {
	rollbackErr := rollbackInventoryTransaction(repoRoot, journal, rename)
	if rollbackErr != nil {
		return errors.Join(cause, fmt.Errorf("generated SDK inventory rollback failed and recovery journal was retained: %w", rollbackErr))
	}
	root := filepath.Join(repoRoot, filepath.FromSlash(transactionDirectory))
	if cleanupErr := os.RemoveAll(root); cleanupErr != nil {
		return errors.Join(cause, fmt.Errorf("generated SDK inventory rollback succeeded but cleanup failed: %w", cleanupErr))
	}
	return cause
}

func rollbackInventoryTransaction(repoRoot string, journal inventoryJournal, rename func(oldPath, newPath string) error) error {
	var rollbackErrors []error
	for index := len(journal.Items) - 1; index >= 0; index-- {
		item := journal.Items[index]
		if !item.Touched {
			continue
		}
		final := filepath.Join(repoRoot, filepath.FromSlash(item.Final))
		backup := filepath.Join(repoRoot, filepath.FromSlash(item.Backup))
		if _, err := os.Lstat(backup); err == nil {
			if removeErr := os.RemoveAll(final); removeErr != nil {
				rollbackErrors = append(rollbackErrors, fmt.Errorf("%s remove new final: %w", item.Name, removeErr))
				continue
			}
			if renameErr := rename(backup, final); renameErr != nil {
				rollbackErrors = append(rollbackErrors, fmt.Errorf("%s restore backup: %w", item.Name, renameErr))
			}
		} else if !os.IsNotExist(err) {
			rollbackErrors = append(rollbackErrors, fmt.Errorf("%s inspect backup: %w", item.Name, err))
		} else if !item.HadOld {
			if removeErr := os.RemoveAll(final); removeErr != nil {
				rollbackErrors = append(rollbackErrors, fmt.Errorf("%s remove new final: %w", item.Name, removeErr))
			}
		} else if _, err := os.Lstat(final); err != nil {
			rollbackErrors = append(rollbackErrors, fmt.Errorf("%s old final and backup are both missing", item.Name))
		}
	}
	return errors.Join(rollbackErrors...)
}

func writeInventoryJournal(root string, journal inventoryJournal, rename func(oldPath, newPath string) error) error {
	content, err := spec.Canonical(journal)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o750); err != nil {
		return err
	}
	temp := filepath.Join(root, "journal.tmp")
	if err := os.WriteFile(temp, content, 0o600); err != nil {
		return err
	}
	return rename(temp, filepath.Join(root, "journal.json"))
}
