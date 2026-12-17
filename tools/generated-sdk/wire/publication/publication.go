// Package publication implements and self-qualifies the durable Wire evidence transaction.
//
//nolint:cyclop,funlen,gocognit,gocyclo // Transaction phases are intentionally explicit and auditable.
package publication

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/tooling/processlock"
)

const (
	transactionName = "tools/generated-sdk/.transactions/wire"
	processLockPath = "tools/generated-sdk/.transactions/wire.flock"
)

var errLiveWireTransaction = errors.New("another Wire publication transaction is currently running")

const (
	outcomeAllNew = "all-new"
	outcomeAllOld = "all-old"
	outcomeMixed  = "mixed"
)

type Artifact struct {
	Path string
	Data []byte
	// ProofData is an auditable fixed-point identity used only by qualification.
	// Publish always writes Data.
	ProofData []byte
}

type Journal struct {
	SchemaVersion int      `json:"schema_version"`
	State         string   `json:"state"`
	Published     []string `json:"published"`
	Created       []string `json:"created,omitempty"`
}

type QualificationRecord struct {
	TransitionID       string `json:"transition_id"`
	FailureObserved    bool   `json:"failure_observed"`
	ImmediateOutcome   string `json:"immediate_outcome"`
	RecoveryOutcome    string `json:"recovery_outcome"`
	InputProofSHA256   string `json:"input_proof_sha256"`
	OutcomeProofSHA256 string `json:"outcome_proof_sha256"`
	Result             string `json:"result"`
}

type Qualification struct {
	OutputCount      int                   `json:"output_count"`
	TransitionCount  int                   `json:"transition_count"`
	InjectedFailures int                   `json:"injected_failures"`
	RecoveryOutcomes int                   `json:"recovery_outcomes"`
	Unqualified      int                   `json:"unqualified_transitions"`
	Records          []QualificationRecord `json:"records"`
	RecordsSHA256    string                `json:"records_sha256"`
}

type durableFile interface {
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

type fileSystem interface {
	MkdirAll(string, fs.FileMode) error
	ReadFile(string) ([]byte, error)
	OpenFile(string, int, fs.FileMode) (durableFile, error)
	Rename(string, string) error
	Remove(string) error
	RemoveAll(string) error
	Stat(string) (fs.FileInfo, error)
	SyncDir(string) error
}

type osFileSystem struct{}

func (osFileSystem) MkdirAll(path string, mode fs.FileMode) error { return os.MkdirAll(path, mode) }
func (osFileSystem) ReadFile(path string) ([]byte, error)         { return os.ReadFile(path) }
func (osFileSystem) OpenFile(path string, flag int, mode fs.FileMode) (durableFile, error) {
	return os.OpenFile(path, flag, mode)
}
func (osFileSystem) Rename(oldPath, newPath string) error  { return os.Rename(oldPath, newPath) }
func (osFileSystem) Remove(path string) error              { return os.Remove(path) }
func (osFileSystem) RemoveAll(path string) error           { return os.RemoveAll(path) }
func (osFileSystem) Stat(path string) (fs.FileInfo, error) { return os.Stat(path) }
func (osFileSystem) SyncDir(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}

type failpoint func(string) error

func TransitionNames(outputCount int) []string {
	result := make([]string, 0, outputCount*4+4)
	result = append(result, "journal-prepared")
	for index := 1; index <= outputCount; index++ {
		result = append(result, fmt.Sprintf("stage-write-%02d", index))
	}
	for index := 1; index <= outputCount; index++ {
		result = append(result,
			fmt.Sprintf("old-to-backup-%02d", index),
			fmt.Sprintf("staged-to-final-%02d", index),
			fmt.Sprintf("journal-publishing-%02d", index),
		)
	}
	return append(result,
		"journal-committed", "backup-cleanup", "journal-cleanup",
		"filesystem-short-write", "filesystem-file-sync", "filesystem-close",
		"filesystem-rename", "filesystem-directory-sync",
	)
}

func wireLockPath(root string) string {
	return filepath.Join(root, filepath.FromSlash(processLockPath))
}

func mapWireLockError(err error) error {
	if errors.Is(err, processlock.ErrLocked) {
		return errLiveWireTransaction
	}
	return err
}

func Publish(root string, artifacts []Artifact) error {
	lock, err := processlock.Acquire(wireLockPath(root))
	if err != nil {
		return mapWireLockError(err)
	}
	publishErr := publishFS(root, artifacts, osFileSystem{}, nil)
	return errors.Join(publishErr, lock.Release())
}

func CheckNoPendingTransaction(root string) error {
	lock, hadLock, err := processlock.ProbeExisting(wireLockPath(root))
	if err != nil {
		return mapWireLockError(err)
	}
	if lock != nil {
		checkErr := checkNoPendingTransactionFS(root, osFileSystem{})
		return errors.Join(checkErr, lock.Release())
	}
	checkErr := checkNoPendingTransactionFS(root, osFileSystem{})
	if checkErr != nil && !hadLock {
		recheckLock, _, recheckErr := processlock.ProbeExisting(wireLockPath(root))
		if recheckErr != nil {
			return mapWireLockError(recheckErr)
		}
		if recheckLock != nil {
			recheckCheckErr := checkNoPendingTransactionFS(root, osFileSystem{})
			return errors.Join(recheckCheckErr, recheckLock.Release())
		}
	}
	return checkErr
}

func checkNoPendingTransactionFS(root string, filesystem fileSystem) error {
	for _, relative := range []string{transactionName + ".json", transactionName} {
		_, err := filesystem.Stat(filepath.Join(root, filepath.FromSlash(relative)))
		if err == nil {
			return fmt.Errorf(
				"unfinished Wire publication transaction exists at %s; run make generated-sdk-wire-update outside CI to recover",
				relative,
			)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func SelfQualify(outputCount int) (Qualification, error) {
	root, err := os.MkdirTemp("", "alpaca-wire-publisher-inputs-")
	if err != nil {
		return Qualification{}, err
	}
	defer func() { _ = os.RemoveAll(root) }()
	artifacts, err := qualificationArtifacts(root, outputCount)
	if err != nil {
		return Qualification{}, err
	}
	return SelfQualifyArtifacts(artifacts)
}

func SelfQualifyArtifacts(artifacts []Artifact) (Qualification, error) {
	result := Qualification{OutputCount: len(artifacts)}
	for _, transition := range TransitionNames(len(artifacts)) {
		record, err := qualifyTransition(artifacts, transition)
		if err != nil {
			return Qualification{}, err
		}
		result.Records = append(result.Records, record)
		if record.FailureObserved {
			result.InjectedFailures++
		}
		if record.RecoveryOutcome == outcomeAllNew {
			result.RecoveryOutcomes++
		}
		if record.Result != "qualified" {
			result.Unqualified++
		}
	}
	result.TransitionCount = len(result.Records)
	data, err := json.Marshal(result.Records)
	if err != nil {
		return Qualification{}, err
	}
	result.RecordsSHA256 = digest(data)
	if result.InjectedFailures != result.TransitionCount ||
		result.RecoveryOutcomes != result.TransitionCount || result.Unqualified != 0 {
		return Qualification{}, fmt.Errorf("publisher self-qualification incomplete: %+v", result)
	}
	return result, nil
}

func qualifyTransition(artifacts []Artifact, transition string) (QualificationRecord, error) {
	root, err := os.MkdirTemp("", "alpaca-wire-publisher-qualification-")
	if err != nil {
		return QualificationRecord{}, err
	}
	defer func() { _ = os.RemoveAll(root) }()
	old, err := installQualificationInputs(root, artifacts)
	if err != nil {
		return QualificationRecord{}, err
	}
	injected := false
	filesystem := fileSystem(osFileSystem{})
	var inject failpoint
	if strings.HasPrefix(transition, "filesystem-") {
		failing := &qualificationFailureFS{fileSystem: filesystem, failure: transition}
		filesystem = failing
	} else {
		inject = func(current string) error {
			if current == transition && !injected {
				injected = true
				return fmt.Errorf("injected transition failure: %s", transition)
			}
			return nil
		}
	}
	publishErr := publishFSMode(root, artifacts, filesystem, inject, false)
	if failing, ok := filesystem.(*qualificationFailureFS); ok {
		injected = failing.observed
	}
	if publishErr == nil {
		return QualificationRecord{}, fmt.Errorf("%s did not observe injected failure", transition)
	}
	if !injected {
		return QualificationRecord{}, fmt.Errorf("%s failed before target transition: %w", transition, publishErr)
	}
	journalPath := filepath.Join(root, filepath.FromSlash(transactionName)) + ".json"
	if _, err := os.Stat(journalPath); err != nil {
		return QualificationRecord{}, fmt.Errorf("%s did not retain durable journal: %w", transition, err)
	}
	immediate, err := classifySet(root, artifacts, old)
	if err != nil {
		return QualificationRecord{}, fmt.Errorf("%s immediate state: %w", transition, err)
	}
	if err := Publish(root, artifacts); err != nil {
		return QualificationRecord{}, fmt.Errorf("%s next-start recovery: %w", transition, err)
	}
	if err := assertSet(root, artifacts, old, true); err != nil {
		return QualificationRecord{}, fmt.Errorf("%s recovered coherence: %w", transition, err)
	}
	inputProof, err := json.Marshal(struct {
		Transition string             `json:"transition"`
		Artifacts  []artifactIdentity `json:"artifacts"`
	}{transition, qualificationInputIdentity(artifacts)})
	if err != nil {
		return QualificationRecord{}, fmt.Errorf("%s marshal input proof: %w", transition, err)
	}
	outcomeProof, err := json.Marshal(struct {
		Immediate string `json:"immediate"`
		Recovered string `json:"recovered"`
	}{immediate, outcomeAllNew})
	if err != nil {
		return QualificationRecord{}, fmt.Errorf("%s marshal outcome proof: %w", transition, err)
	}
	return QualificationRecord{
		TransitionID: transition, FailureObserved: true, ImmediateOutcome: immediate,
		RecoveryOutcome: outcomeAllNew, InputProofSHA256: digest(inputProof),
		OutcomeProofSHA256: digest(outcomeProof), Result: "qualified",
	}, nil
}

type artifactIdentity struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

func qualificationInputIdentity(artifacts []Artifact) []artifactIdentity {
	result := make([]artifactIdentity, 0, len(artifacts))
	for _, artifact := range artifacts {
		proof := artifact.Data
		if artifact.ProofData != nil {
			proof = artifact.ProofData
		}
		result = append(result, artifactIdentity{Path: artifact.Path, SHA256: digest(proof)})
	}
	return result
}

func qualificationArtifacts(root string, count int) ([]Artifact, error) {
	artifacts := make([]Artifact, 0, count)
	for index := 1; index <= count; index++ {
		path := fmt.Sprintf("evidence/artifact-%02d.json", index)
		artifact := Artifact{Path: path, Data: []byte(fmt.Sprintf("{\"new\":%d}\n", index))}
		artifacts = append(artifacts, artifact)
	}
	_, err := installQualificationInputs(root, artifacts)
	return artifacts, err
}

func installQualificationInputs(root string, artifacts []Artifact) (map[string][]byte, error) {
	old := make(map[string][]byte, len(artifacts))
	for _, artifact := range artifacts {
		if artifact.Path == "" || filepath.IsAbs(artifact.Path) {
			return nil, fmt.Errorf("invalid qualification artifact path %q", artifact.Path)
		}
		if _, exists := old[artifact.Path]; exists {
			return nil, fmt.Errorf("duplicate qualification artifact path %q", artifact.Path)
		}
		old[artifact.Path] = []byte(fmt.Sprintf("{\"qualification_old_sha256\":%q}\n", digest([]byte(artifact.Path))))
		destination := filepath.Join(root, artifact.Path)
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(destination, old[artifact.Path], 0o600); err != nil {
			return nil, err
		}
	}
	return old, nil
}

func assertSet(root string, artifacts []Artifact, old map[string][]byte, wantNew bool) error {
	for _, artifact := range artifacts {
		want := old[artifact.Path]
		if wantNew {
			want = artifact.Data
		}
		got, err := os.ReadFile(filepath.Join(root, artifact.Path))
		if err != nil {
			return err
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("%s has mixed bytes", artifact.Path)
		}
	}
	return nil
}

func classifySet(root string, artifacts []Artifact, old map[string][]byte) (string, error) {
	oldCount := 0
	newCount := 0
	for _, artifact := range artifacts {
		got, err := os.ReadFile(filepath.Join(root, artifact.Path))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		switch {
		case bytes.Equal(got, old[artifact.Path]):
			oldCount++
		case bytes.Equal(got, artifact.Data):
			newCount++
		}
	}
	if oldCount == len(artifacts) {
		return outcomeAllOld, nil
	}
	if newCount == len(artifacts) {
		return outcomeAllNew, nil
	}
	return outcomeMixed, nil
}

func publishFS(root string, artifacts []Artifact, filesystem fileSystem, inject failpoint) error {
	return publishFSMode(root, artifacts, filesystem, inject, true)
}

func publishFSMode(
	root string,
	artifacts []Artifact,
	filesystem fileSystem,
	inject failpoint,
	rollbackOnError bool,
) (returnErr error) {
	if err := validateArtifacts(artifacts); err != nil {
		return err
	}
	transactionRoot := filepath.Join(root, filepath.FromSlash(transactionName))
	journalPath := transactionRoot + ".json"
	if err := recoverOrCleanPendingTransaction(root, transactionRoot, journalPath, artifacts, filesystem); err != nil {
		return err
	}
	created, err := collectCreatedArtifacts(root, artifacts, filesystem)
	if err != nil {
		return err
	}
	if err := filesystem.MkdirAll(filepath.Dir(journalPath), 0o755); err != nil {
		return err
	}
	state := Journal{SchemaVersion: 1, State: "prepared", Published: []string{}, Created: created}
	committed := false
	defer func() {
		if returnErr == nil || committed || !rollbackOnError {
			return
		}
		returnErr = errors.Join(returnErr,
			rollbackPublication(root, transactionRoot, journalPath, artifacts, state, filesystem))
	}()
	if err := writeJournal(filesystem, journalPath, state); err != nil {
		return err
	}
	if err := applyFailpoint(inject, "journal-prepared"); err != nil {
		return err
	}
	if err := filesystem.MkdirAll(filepath.Join(transactionRoot, "staged"), 0o755); err != nil {
		return err
	}
	if err := filesystem.MkdirAll(filepath.Join(transactionRoot, "backup"), 0o755); err != nil {
		return err
	}
	for index, artifact := range artifacts {
		if err := applyFailpoint(inject, fmt.Sprintf("stage-write-%02d", index+1)); err != nil {
			return err
		}
		staged := filepath.Join(transactionRoot, "staged", artifactSlotName(artifact.Path))
		if err := durableWrite(filesystem, staged, artifact.Data); err != nil {
			return err
		}
	}
	for index, artifact := range artifacts {
		destination := filepath.Join(root, artifact.Path)
		if err := filesystem.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return err
		}
		slot := artifactSlotName(artifact.Path)
		backup := filepath.Join(transactionRoot, "backup", slot)
		if err := applyFailpoint(inject, fmt.Sprintf("old-to-backup-%02d", index+1)); err != nil {
			return err
		}
		if _, err := filesystem.Stat(destination); err == nil {
			if err := filesystem.Rename(destination, backup); err != nil {
				return err
			}
			if err := filesystem.SyncDir(filepath.Dir(destination)); err != nil {
				return err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		staged := filepath.Join(transactionRoot, "staged", slot)
		if err := applyFailpoint(inject, fmt.Sprintf("staged-to-final-%02d", index+1)); err != nil {
			return err
		}
		if err := filesystem.Rename(staged, destination); err != nil {
			return err
		}
		if err := filesystem.SyncDir(filepath.Dir(destination)); err != nil {
			return err
		}
		state.Published = append(state.Published, artifact.Path)
		state.State = "publishing"
		if err := applyFailpoint(inject, fmt.Sprintf("journal-publishing-%02d", index+1)); err != nil {
			return err
		}
		if err := writeJournal(filesystem, journalPath, state); err != nil {
			return err
		}
	}
	state.State = "committed"
	if err := applyFailpoint(inject, "journal-committed"); err != nil {
		return err
	}
	if err := writeJournal(filesystem, journalPath, state); err != nil {
		return err
	}
	committed = true
	if err := applyFailpoint(inject, "backup-cleanup"); err != nil {
		return err
	}
	if err := filesystem.RemoveAll(transactionRoot); err != nil {
		return err
	}
	if err := applyFailpoint(inject, "journal-cleanup"); err != nil {
		return err
	}
	if err := filesystem.Remove(journalPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func validateArtifacts(artifacts []Artifact) error {
	seen := make(map[string]bool, len(artifacts))
	for _, artifact := range artifacts {
		if artifact.Path == "" || filepath.IsAbs(artifact.Path) {
			return fmt.Errorf("invalid artifact path %q", artifact.Path)
		}
		clean := filepath.ToSlash(filepath.Clean(artifact.Path))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
			return fmt.Errorf("invalid artifact path %q", artifact.Path)
		}
		if clean == transactionName || clean == transactionName+".json" || strings.HasPrefix(clean, transactionName+"/") {
			return fmt.Errorf("artifact path %q overlaps transaction state", artifact.Path)
		}
		if seen[clean] {
			return fmt.Errorf("duplicate artifact path %q", artifact.Path)
		}
		seen[clean] = true
	}
	return nil
}

func artifactSlotName(path string) string {
	clean := filepath.ToSlash(filepath.Clean(path))
	return digest([]byte(clean))[:16] + "-" + filepath.Base(clean)
}

func recoverOrCleanPendingTransaction(
	root, transactionRoot, journalPath string,
	artifacts []Artifact,
	filesystem fileSystem,
) error {
	_, err := filesystem.Stat(journalPath)
	if err == nil {
		if recoverErr := recoverPublication(root, transactionRoot, journalPath, artifacts, filesystem); recoverErr != nil {
			return fmt.Errorf("recover unfinished Wire publication: %w", recoverErr)
		}
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return filesystem.RemoveAll(transactionRoot)
}

func recoverPublication(
	root, transactionRoot, journalPath string,
	artifacts []Artifact,
	filesystem fileSystem,
) error {
	data, err := filesystem.ReadFile(journalPath)
	if err != nil {
		return err
	}
	var state Journal
	if err := strictDecode(data, &state); err != nil {
		return err
	}
	if state.SchemaVersion != 1 {
		return fmt.Errorf("unsupported journal schema %d", state.SchemaVersion)
	}
	switch state.State {
	case "committed":
		if err := filesystem.RemoveAll(transactionRoot); err != nil {
			return err
		}
		if err := filesystem.Remove(journalPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	case "prepared", "publishing":
		return rollbackPublication(root, transactionRoot, journalPath, artifacts, state, filesystem)
	default:
		return fmt.Errorf("unsupported journal state %q", state.State)
	}
}

func collectCreatedArtifacts(root string, artifacts []Artifact, filesystem fileSystem) ([]string, error) {
	var created []string
	for _, artifact := range artifacts {
		destination := filepath.Join(root, artifact.Path)
		if _, err := filesystem.Stat(destination); errors.Is(err, fs.ErrNotExist) {
			created = append(created, artifact.Path)
		} else if err != nil {
			return nil, err
		}
	}
	return created, nil
}

func rollbackPublication(
	root, transactionRoot, journalPath string,
	artifacts []Artifact,
	state Journal,
	filesystem fileSystem,
) error {
	created := make(map[string]bool, len(state.Created))
	for _, path := range state.Created {
		created[path] = true
	}
	var rollbackErr error
	for _, artifact := range artifacts {
		err := rollbackArtifact(root, transactionRoot, artifact, created[artifact.Path], filesystem)
		rollbackErr = errors.Join(rollbackErr, err)
	}
	if rollbackErr != nil {
		return rollbackErr
	}
	if err := filesystem.RemoveAll(transactionRoot); err != nil {
		return err
	}
	if err := filesystem.Remove(journalPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func rollbackArtifact(
	root, transactionRoot string,
	artifact Artifact,
	wasCreated bool,
	filesystem fileSystem,
) error {
	destination := filepath.Join(root, artifact.Path)
	backup := filepath.Join(transactionRoot, "backup", artifactSlotName(artifact.Path))
	if _, err := filesystem.Stat(backup); err == nil {
		if err := filesystem.Remove(destination); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove partial %s: %w", artifact.Path, err)
		}
		if err := filesystem.Rename(backup, destination); err != nil {
			return fmt.Errorf("restore %s: %w", artifact.Path, err)
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if wasCreated {
		if err := filesystem.Remove(destination); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove new %s: %w", artifact.Path, err)
		}
		return nil
	}
	if _, err := filesystem.Stat(destination); err != nil {
		return fmt.Errorf("restored %s and backup are both missing: %w", artifact.Path, err)
	}
	return nil
}

func durableWrite(filesystem fileSystem, path string, data []byte) error {
	file, err := filesystem.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	written, writeErr := file.Write(data)
	var shortWriteErr error
	if written != len(data) {
		shortWriteErr = fmt.Errorf("%w: wrote %d of %d bytes", io.ErrShortWrite, written, len(data))
	}
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, shortWriteErr, syncErr, closeErr); err != nil {
		return err
	}
	return filesystem.SyncDir(filepath.Dir(path))
}

type qualificationFailureFS struct {
	fileSystem
	failure         string
	observed        bool
	failNextDirSync bool
}

func (filesystem *qualificationFailureFS) OpenFile(
	path string,
	flag int,
	mode fs.FileMode,
) (durableFile, error) {
	file, err := filesystem.fileSystem.OpenFile(path, flag, mode)
	if err != nil {
		return nil, err
	}
	stagedSegment := string(filepath.Separator) + "staged" + string(filepath.Separator)
	if filesystem.observed || !strings.Contains(path, stagedSegment) {
		return file, nil
	}
	switch filesystem.failure {
	case "filesystem-short-write", "filesystem-file-sync", "filesystem-close":
		return &qualificationFailureFile{durableFile: file, owner: filesystem}, nil
	default:
		return file, nil
	}
}

func (filesystem *qualificationFailureFS) Rename(oldPath, newPath string) error {
	backupSegment := string(filepath.Separator) + "backup" + string(filepath.Separator)
	if !filesystem.observed && strings.Contains(newPath, backupSegment) {
		if filesystem.failure == "filesystem-rename" {
			filesystem.observed = true
			return errors.New("injected rename failure")
		}
		if filesystem.failure == "filesystem-directory-sync" {
			if err := filesystem.fileSystem.Rename(oldPath, newPath); err != nil {
				return err
			}
			filesystem.failNextDirSync = true
			return nil
		}
	}
	return filesystem.fileSystem.Rename(oldPath, newPath)
}

func (filesystem *qualificationFailureFS) SyncDir(path string) error {
	if filesystem.failNextDirSync {
		filesystem.failNextDirSync = false
		filesystem.observed = true
		return errors.New("injected directory sync failure")
	}
	return filesystem.fileSystem.SyncDir(path)
}

type qualificationFailureFile struct {
	durableFile
	owner *qualificationFailureFS
}

func (file *qualificationFailureFile) Write(data []byte) (int, error) {
	if file.owner.failure == "filesystem-short-write" && !file.owner.observed {
		file.owner.observed = true
		if len(data) == 0 {
			return 0, nil
		}
		return file.durableFile.Write(data[:len(data)-1])
	}
	return file.durableFile.Write(data)
}

func (file *qualificationFailureFile) Sync() error {
	if file.owner.failure == "filesystem-file-sync" && !file.owner.observed {
		file.owner.observed = true
		return errors.New("injected file sync failure")
	}
	return file.durableFile.Sync()
}

func (file *qualificationFailureFile) Close() error {
	if file.owner.failure == "filesystem-close" && !file.owner.observed {
		file.owner.observed = true
		return errors.Join(file.durableFile.Close(), errors.New("injected close failure"))
	}
	return file.durableFile.Close()
}

func writeJournal(filesystem fileSystem, path string, value Journal) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	temporary := path + ".tmp"
	if err := durableWrite(filesystem, temporary, data); err != nil {
		return err
	}
	if err := filesystem.Rename(temporary, path); err != nil {
		return err
	}
	return filesystem.SyncDir(filepath.Dir(path))
}

func strictDecode(data []byte, target interface{}) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON content")
	}
	return nil
}

func applyFailpoint(inject failpoint, transition string) error {
	if inject == nil {
		return nil
	}
	return inject(transition)
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
