package publication

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelfQualifyUsesActualPublisher(t *testing.T) {
	for _, count := range []int{7, 9} {
		result, err := SelfQualify(count)
		if err != nil {
			t.Fatal(err)
		}
		if result.TransitionCount != len(TransitionNames(count)) ||
			result.InjectedFailures != result.TransitionCount ||
			result.RecoveryOutcomes != result.TransitionCount ||
			result.Unqualified != 0 || len(result.Records) != result.TransitionCount ||
			result.RecordsSHA256 == "" {
			t.Fatalf("%d-output result = %+v", count, result)
		}
		records := make(map[string]QualificationRecord, len(result.Records))
		for _, record := range result.Records {
			records[record.TransitionID] = record
		}
		for _, name := range []string{
			"filesystem-short-write",
			"filesystem-file-sync",
			"filesystem-close",
			"filesystem-rename",
			"filesystem-directory-sync",
		} {
			record, ok := records[name]
			if !ok || !record.FailureObserved || record.RecoveryOutcome != outcomeAllNew ||
				record.Result != "qualified" {
				t.Fatalf("%s record = %+v, present=%t", name, record, ok)
			}
		}
		if got := records["filesystem-directory-sync"].ImmediateOutcome; got != outcomeMixed {
			t.Fatalf("directory sync immediate outcome = %q, want %q", got, outcomeMixed)
		}
	}
}

type shortWriteFile struct {
	writeErr error
	syncErr  error
	closeErr error
}

func (file *shortWriteFile) Write(data []byte) (int, error) {
	return len(data) - 1, file.writeErr
}

func (file *shortWriteFile) Sync() error  { return file.syncErr }
func (file *shortWriteFile) Close() error { return file.closeErr }

type shortWriteFS struct {
	osFileSystem
	file      durableFile
	syncedDir bool
}

func (filesystem *shortWriteFS) OpenFile(string, int, os.FileMode) (durableFile, error) {
	return filesystem.file, nil
}

func (filesystem *shortWriteFS) SyncDir(string) error {
	filesystem.syncedDir = true
	return nil
}

func TestDurableWriteRejectsShortWriteAndJoinsEveryFileError(t *testing.T) {
	writeErr := errors.New("write failed")
	syncErr := errors.New("sync failed")
	closeErr := errors.New("close failed")
	filesystem := &shortWriteFS{file: &shortWriteFile{
		writeErr: writeErr,
		syncErr:  syncErr,
		closeErr: closeErr,
	}}
	err := durableWrite(filesystem, "artifact.json", []byte("complete"))
	for _, want := range []error{io.ErrShortWrite, writeErr, syncErr, closeErr} {
		if !errors.Is(err, want) {
			t.Fatalf("durableWrite error %v does not include %v", err, want)
		}
	}
	if filesystem.syncedDir {
		t.Fatal("directory was synced after failed file durability")
	}
}

type rollbackFailFS struct {
	osFileSystem
	failRestore     bool
	failRestoreBase string
}

func (filesystem *rollbackFailFS) Rename(oldPath, newPath string) error {
	backupSegment := string(filepath.Separator) + "backup" + string(filepath.Separator)
	if filesystem.failRestore && strings.Contains(oldPath, backupSegment) {
		if filesystem.failRestoreBase == "" || filepath.Base(oldPath) == filesystem.failRestoreBase {
			return errors.New("injected rollback restore failure")
		}
	}
	return filesystem.osFileSystem.Rename(oldPath, newPath)
}

func TestPartialRollbackRetryPreservesRestoredOldFilesAndRemovesNewFiles(t *testing.T) {
	root := t.TempDir()
	old, err := installQualificationInputs(root, []Artifact{
		{Path: "evidence/artifact-01.json", Data: []byte("{\"new\":1}\n")},
		{Path: "evidence/artifact-02.json", Data: []byte("{\"new\":2}\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	artifacts := []Artifact{
		{Path: "evidence/artifact-01.json", Data: []byte("{\"new\":1}\n")},
		{Path: "evidence/artifact-02.json", Data: []byte("{\"new\":2}\n")},
		{Path: "evidence/artifact-03.json", Data: []byte("{\"new\":3}\n")},
	}
	filesystem := &rollbackFailFS{failRestoreBase: "artifact-02.json"}
	err = publishFS(root, artifacts, filesystem, func(name string) error {
		if name == "journal-committed" {
			filesystem.failRestore = true
			return errors.New("injected publication failure")
		}
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "injected publication failure") ||
		!strings.Contains(err.Error(), "injected rollback restore failure") {
		t.Fatalf("joined error = %v", err)
	}
	gotFirst, err := os.ReadFile(filepath.Join(root, "evidence/artifact-01.json"))
	if err != nil || string(gotFirst) != string(old["evidence/artifact-01.json"]) {
		t.Fatalf("artifact-01 after partial rollback = %q, err=%v", gotFirst, err)
	}
	filesystem.failRestore = false
	transactionRoot := filepath.Join(root, filepath.FromSlash(transactionName))
	journalPath := transactionRoot + ".json"
	if err := recoverPublication(root, transactionRoot, journalPath, artifacts, filesystem); err != nil {
		t.Fatalf("retry recovery failed: %v", err)
	}
	if err := assertSet(root, artifacts[:2], old, false); err != nil {
		t.Fatalf("restored old evidence lost on retry: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "evidence/artifact-03.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("newly created artifact-03 survived rollback: %v", err)
	}
	if err := CheckNoPendingTransaction(root); err != nil {
		t.Fatalf("pending transaction remained after retry recovery: %v", err)
	}
}

func TestRollbackFailureIsJoinedAndRetainsRecoveryState(t *testing.T) {
	root := t.TempDir()
	artifacts, err := qualificationArtifacts(root, 2)
	if err != nil {
		t.Fatal(err)
	}
	filesystem := &rollbackFailFS{}
	err = publishFS(root, artifacts, filesystem, func(name string) error {
		if name == "staged-to-final-02" {
			filesystem.failRestore = true
			return errors.New("injected publication failure")
		}
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "injected publication failure") ||
		!strings.Contains(err.Error(), "injected rollback restore failure") {
		t.Fatalf("joined error = %v", err)
	}
	journalPath := filepath.Join(root, filepath.FromSlash(transactionName)) + ".json"
	if _, statErr := os.Stat(journalPath); statErr != nil {
		t.Fatalf("journal not retained: %v", statErr)
	}
	filesystem.failRestore = false
	transactionRoot := filepath.Join(root, filepath.FromSlash(transactionName))
	if err := recoverPublication(root, transactionRoot, journalPath, artifacts, filesystem); err != nil {
		t.Fatal(err)
	}
}

func TestCheckNoPendingTransactionRejectsLeftoverJournalAndDirectory(t *testing.T) {
	root := t.TempDir()
	if err := CheckNoPendingTransaction(root); err != nil {
		t.Fatalf("clean root failed: %v", err)
	}

	journalPath := filepath.Join(root, filepath.FromSlash(transactionName)) + ".json"
	if err := os.MkdirAll(filepath.Dir(journalPath), 0o755); err != nil {
		t.Fatal(err)
	}
	journalData := []byte(`{"schema_version":1,"state":"prepared","published":[]}`)
	if err := os.WriteFile(journalPath, journalData, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckNoPendingTransaction(root); err == nil || !strings.Contains(err.Error(), transactionName+".json") {
		t.Fatalf("CheckNoPendingTransaction with journal = %v, want unfinished transaction error", err)
	}
	if err := os.Remove(journalPath); err != nil {
		t.Fatal(err)
	}

	txDir := filepath.Join(root, filepath.FromSlash(transactionName))
	if err := os.MkdirAll(txDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CheckNoPendingTransaction(root); err == nil || !strings.Contains(err.Error(), transactionName) {
		t.Fatalf("CheckNoPendingTransaction with directory = %v, want unfinished transaction error", err)
	}
}

func TestProcessLockBlocksConcurrentPublishAndCheckWithoutDirtyingCleanRoot(t *testing.T) {
	root := t.TempDir()
	if err := CheckNoPendingTransaction(root); err != nil {
		t.Fatalf("clean root check failed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "tools")); !os.IsNotExist(err) {
		t.Fatalf("clean root check should not create transaction state, got %v", err)
	}

	lockFile, err := acquireProcessLock(root)
	if err != nil {
		t.Fatalf("acquireProcessLock: %v", err)
	}
	if lockFile == nil {
		t.Skip("advisory process locks are unavailable on this platform")
	}
	defer func() {
		if relErr := releaseProcessLock(lockFile); relErr != nil {
			t.Errorf("releaseProcessLock: %v", relErr)
		}
	}()

	artifacts, err := qualificationArtifacts(root, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := Publish(root, artifacts); !errors.Is(err, errLiveWireTransaction) {
		t.Fatalf("concurrent Publish error = %v, want %v", err, errLiveWireTransaction)
	}
	if err := CheckNoPendingTransaction(root); !errors.Is(err, errLiveWireTransaction) {
		t.Fatalf("concurrent CheckNoPendingTransaction error = %v, want %v", err, errLiveWireTransaction)
	}
}
