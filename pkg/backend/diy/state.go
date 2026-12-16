// Copyright 2016, Pulumi Corporation.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package diy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/pulumi/pulumi/pkg/v3/resource/stack/snapshot"
	"github.com/pulumi/pulumi/sdk/v3/go/common/env"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/retry"
	"github.com/pulumi/pulumi/sdk/v3/go/property"

	"go.opentelemetry.io/otel"
	"gocloud.dev/blob"
	"gocloud.dev/gcerrors"

	"github.com/pulumi/pulumi/pkg/v3/backend"
	"github.com/pulumi/pulumi/pkg/v3/engine"
	"github.com/pulumi/pulumi/pkg/v3/resource/deploy"
	"github.com/pulumi/pulumi/pkg/v3/resource/stack"
	"github.com/pulumi/pulumi/pkg/v3/secrets"
	"github.com/pulumi/pulumi/sdk/v3/go/common/apitype"
	"github.com/pulumi/pulumi/sdk/v3/go/common/encoding"
	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/config"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/cmdutil"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/contract"
	"github.com/pulumi/pulumi/sdk/v3/go/common/util/logging"
)

// DisableIntegrityChecking can be set to true to disable checkpoint state integrity verification.  This is not
// recommended, because it could mean proceeding even in the face of a corrupted checkpoint state file, but can
// be used as a last resort when a command absolutely must be run.
var DisableIntegrityChecking bool

func (b *diyBackend) newUpdate(
	ctx context.Context,
	secretsProvider secrets.Provider,
	ref *diyBackendReference,
	op backend.UpdateOperation,
) (engine.UpdateInfo, error) {
	contract.Requiref(ref != nil, "ref", "must not be nil")

	// Construct the deployment target.
	target, err := b.getTarget(ctx, secretsProvider, ref,
		op.StackConfiguration.Config, op.StackConfiguration.Decrypter)
	if err != nil {
		return engine.UpdateInfo{}, err
	}

	// Construct and return a new update.
	return engine.UpdateInfo{
		Root:    op.Root,
		Project: op.Proj,
		Target:  target,
	}, nil
}

func (b *diyBackend) getTarget(
	ctx context.Context,
	secretsProvider secrets.Provider,
	ref *diyBackendReference,
	cfg config.Map,
	dec config.Decrypter,
) (*deploy.Target, error) {
	contract.Requiref(ref != nil, "ref", "must not be nil")
	stack, err := b.GetStack(ctx, ref)
	if err != nil {
		return nil, err
	}
	snapshot, err := stack.Snapshot(ctx, secretsProvider)
	if err != nil {
		return nil, err
	}
	// Load stack tags
	tags, err := b.loadStackTags(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("failed to load stack tags: %w", err)
	}

	return &deploy.Target{
		QualifiedStackName: ref.FullyQualifiedName(),
		Name:               ref.Name(),
		Organization:       "organization", // diy has no organizations really, but we just always say it's "organization"
		Config:             cfg,
		Decrypter:          dec,
		Snapshot:           snapshot,
		Tags:               tags,
	}, nil
}

var errCheckpointNotFound = errors.New("checkpoint does not exist")

// stackExists simply does a check that the checkpoint file we expect for this stack exists.
func (b *diyBackend) stackExists(
	ctx context.Context,
	ref *diyBackendReference,
) (string, error) {
	contract.Requiref(ref != nil, "ref", "must not be nil")

	chkpath := b.stackPath(ctx, ref)
	exists, err := b.bucket.Exists(ctx, chkpath)
	if err != nil {
		return chkpath, fmt.Errorf("failed to load checkpoint: %w", err)
	}
	if !exists {
		return chkpath, errCheckpointNotFound
	}

	return chkpath, nil
}

func (b *diyBackend) getSnapshot(ctx context.Context,
	secretsProvider secrets.Provider, ref *diyBackendReference,
) (*deploy.Snapshot, error) {
	tracer := otel.Tracer("pulumi-cli")
	ctx, span := cmdutil.StartSpan(ctx, tracer, "diyBackend.getSnapshot")
	defer span.End()

	contract.Requiref(ref != nil, "ref", "must not be nil")

	checkpoint, _, _, err := b.getCheckpoint(ctx, ref)
	if err != nil {
		return nil, fmt.Errorf("failed to load checkpoint: %w", err)
	}

	// Materialize an actual snapshot object.
	snap, err := stack.DeserializeCheckpoint(ctx, secretsProvider, checkpoint)
	if err != nil {
		return nil, err
	}

	// Ensure the snapshot passes verification before returning it, to catch bugs early.
	if !backend.DisableIntegrityChecking {
		if err := snap.VerifyIntegrity(); err != nil {
			if sie, ok := snapshot.AsSnapshotIntegrityError(err); ok {
				var metadata *apitype.SnapshotIntegrityErrorMetadataV1
				if snap.Metadata.IntegrityErrorMetadata != nil {
					metadata = &apitype.SnapshotIntegrityErrorMetadataV1{
						Version: snap.Metadata.IntegrityErrorMetadata.Version,
						Command: snap.Metadata.IntegrityErrorMetadata.Command,
						Error:   snap.Metadata.IntegrityErrorMetadata.Error,
					}
				}
				return nil, fmt.Errorf("snapshot integrity failure; refusing to use it: %w", sie.ForReadWithMetadata(metadata))
			}

			return nil, fmt.Errorf("snapshot integrity failure; refusing to use it: %w", err)
		}
	}

	return snap, nil
}

func (b *diyBackend) getSnapshotStackOutputs(ctx context.Context,
	secretsProvider secrets.Provider, ref *diyBackendReference,
) (property.Map, error) {
	tracer := otel.Tracer("pulumi-cli")
	ctx, span := cmdutil.StartSpan(ctx, tracer, "diyBackend.getSnapshotStackOutputs")
	defer span.End()

	contract.Requiref(ref != nil, "ref", "must not be nil")

	checkpoint, _, _, err := b.getCheckpoint(ctx, ref)
	if err != nil {
		return property.Map{}, fmt.Errorf("failed to load checkpoint: %w", err)
	}
	if checkpoint == nil || checkpoint.Latest == nil {
		return property.Map{}, nil
	}
	outputs, err := stack.DeserializeStackOutputs(ctx, *checkpoint.Latest, secretsProvider)
	if err != nil {
		return property.Map{}, err
	}
	return resource.FromResourcePropertyMap(outputs), nil
}

// getCheckpoint loads a checkpoint file for the given stack in this project, from the current project workspace,
// returning the checkpoint, version, and features.
func (b *diyBackend) getCheckpoint(
	ctx context.Context,
	ref *diyBackendReference,
) (*apitype.CheckpointV3, int, []string, error) {
	chkpath := b.stackPath(ctx, ref)
	byts, err := b.bucket.ReadAll(ctx, chkpath)
	if err != nil {
		return nil, 0, nil, err
	}
	m := encoding.Compress(encoding.JSON, encoding.DetectCompression(byts))

	return stack.UnmarshalVersionedCheckpointToLatestCheckpoint(m, byts)
}

func stripCompressionExt(file string) string {
	if ext := filepath.Ext(file); ext == encoding.GZIPExt || ext == encoding.ZSTDExt {
		return strings.TrimSuffix(file, ext)
	}
	return file
}

type compactJSONMarshaler struct{}

var diyJSONMarshaler encoding.Marshaler = compactJSONMarshaler{}

func (compactJSONMarshaler) Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}

func (compactJSONMarshaler) Unmarshal(data []byte, v any) error {
	return json.Unmarshal(data, v)
}

func marshalVersionedCheckpoint(
	version int,
	features []string,
	checkpoint any,
) (*apitype.VersionedCheckpoint, error) {
	bytes, err := diyJSONMarshaler.Marshal(checkpoint)
	if err != nil {
		return nil, fmt.Errorf("marshalling checkpoint: %w", err)
	}

	return &apitype.VersionedCheckpoint{
		Version:    version,
		Features:   features,
		Checkpoint: json.RawMessage(bytes),
	}, nil
}

// writtenCheckpoint records a checkpoint that saveCheckpoint has written.
type writtenCheckpoint struct {
	// file is the path the checkpoint was written to.
	file string
	// backupFile is the backup of the checkpoint that file replaced, or "" if there was nothing to
	// back up.
	backupFile string
}

// saveCheckpoint writes checkpoint as the stack's current checkpoint, backing up the existing one first.
//
// previous is the checkpoint this caller last wrote for the same stack during the current operation,
// or nil. Callers may only pass it while holding the stack's lock throughout, so that nothing else can
// have moved, replaced or deleted the file in between. saveCheckpoint then reuses previous.file instead
// of listing the bucket to find the checkpoint, and keeps previous.backupFile, the checkpoint from
// before the operation began, instead of copying the one it is about to overwrite. That turns every
// write after the first from a list, an existence check, a copy and a write into a single write, which
// matters on remote backends where each call is a round trip and checkpoints are written before and
// after every step.
func (b *diyBackend) saveCheckpoint(
	ctx context.Context,
	ref *diyBackendReference,
	checkpoint *apitype.VersionedCheckpoint,
	previous *writtenCheckpoint,
) (backupFile string, file string, _ error) {
	// Make a serializable stack and then use the encoder to encode it.
	var existingPath string
	if previous != nil {
		existingPath = previous.file
	} else {
		// stackPath does a bucket listing to find which compression variant exists on disk.
		existingPath = b.stackPath(ctx, ref)
	}
	existingCompression := encoding.CompressionNone
	if ext := filepath.Ext(existingPath); ext == encoding.GZIPExt {
		existingCompression = encoding.CompressionGzip
	} else if ext == encoding.ZSTDExt {
		existingCompression = encoding.CompressionZstd
	}

	baseFile := stripCompressionExt(existingPath)
	m, ext := encoding.Detect(baseFile)
	if m == nil {
		return "", "", fmt.Errorf("resource serialization failed; illegal markup extension: '%v'", ext)
	}
	if filepath.Ext(baseFile) == "" {
		baseFile += ext
	}
	file = baseFile
	compExt := b.compression.Ext()
	if compExt != "" {
		file = file + compExt
	}
	if ext == encoding.JSONExt {
		m = diyJSONMarshaler
	}
	m = encoding.Compress(m, b.compression)

	byts, err := m.Marshal(checkpoint)
	if err != nil {
		return "", "", fmt.Errorf("An IO error occurred while marshalling the checkpoint: %w", err)
	}

	// Back up the existing file if it already exists. Don't delete the original, the following WriteAll will
	// atomically replace it anyway and various other bits of the system depend on being able to find the
	// .json file to know the stack currently exists (see https://github.com/pulumi/pulumi/issues/9033 for
	// context).
	//
	// We only back up the file we're about to write and, if the compression format changed, back up the
	// old format. Keep the old format active until the replacement has been written successfully.
	//
	// If this caller has already written the checkpoint during this operation, the backup it made then
	// still holds the checkpoint from before the operation; keep it rather than overwriting it with one of
	// the operation's own intermediate checkpoints. The previous write used b.compression, so the format
	// cannot have changed since and the transition below does nothing.
	if previous != nil {
		backupFile = previous.backupFile
	} else {
		backupFile = backupTarget(ctx, b.bucket, file, true)
	}
	oldFile := ""
	if existingCompression != b.compression {
		filePlain := stripCompressionExt(file)
		switch existingCompression {
		case encoding.CompressionNone:
			oldFile = filePlain
		case encoding.CompressionGzip:
			oldFile = filePlain + encoding.GZIPExt
		case encoding.CompressionZstd:
			oldFile = filePlain + encoding.ZSTDExt
		}
		if backupFile = backupTarget(ctx, b.bucket, oldFile, true); backupFile == "" {
			oldFile = ""
		}
	}

	// And now write out the new snapshot file, overwriting that location.
	if err = b.bucket.WriteAll(ctx, file, byts, nil); err != nil {
		b.mutex.Lock()
		defer b.mutex.Unlock()

		// FIXME: Would be nice to make these configurable
		delay, _ := time.ParseDuration("1s")
		maxDelay, _ := time.ParseDuration("30s")
		backoff := 1.2

		// Retry the write 10 times in case of upstream bucket errors
		accepted, _, err := retry.Until(ctx, retry.Acceptor{
			Delay:    &delay,
			MaxDelay: &maxDelay,
			Backoff:  &backoff,
			Accept: func(try int, nextRetryTime time.Duration) (bool, any, error) {
				// And now write out the new snapshot file, overwriting that location.
				err := b.bucket.WriteAll(ctx, file, byts, nil)
				if err != nil {
					logging.V(7).Infof("Error while writing snapshot to: %s (attempt=%d, error=%s)", file, try, err)
					if try > 10 {
						return false, nil, fmt.Errorf("An IO error occurred while writing the new snapshot file: %w", err)
					}
					return false, nil, nil
				}
				return true, nil, nil
			},
		})
		if err != nil {
			return backupFile, "", err
		}
		if !accepted {
			return backupFile, "", ctx.Err()
		}
	}

	if oldFile != "" {
		if err := b.bucket.Delete(ctx, oldFile); err != nil {
			logging.V(5).Infof("error deleting source object after rename: %v (%v) skipping", oldFile, err)
		}
	}

	logging.V(7).Infof("Saved stack %s checkpoint to: %s (backup=%s)", ref.FullyQualifiedName(), file, backupFile)

	// And if we are retaining historical checkpoint information, write it out again
	if b.Env.GetBool(env.DIYBackendRetainCheckpoints) {
		if err = b.bucket.WriteAll(ctx, fmt.Sprintf("%v.%v", file, time.Now().UnixNano()), byts, nil); err != nil {
			return backupFile, "", fmt.Errorf("An IO error occurred while writing the new snapshot file: %w", err)
		}
	}

	return backupFile, file, nil
}

// saveStack writes deployment as the stack's current checkpoint. previous is as for saveCheckpoint.
//
// It returns the checkpoint it wrote whenever the write succeeded, including when the deployment then
// fails its integrity check, so that a caller saving again in the same operation can pass it on.
func (b *diyBackend) saveStack(
	ctx context.Context,
	ref *diyBackendReference,
	deployment apitype.TypedDeployment,
	previous *writtenCheckpoint,
) (*writtenCheckpoint, error) {
	contract.Requiref(ref != nil, "ref", "ref was nil")
	chk, err := stack.DeploymentV3ToCheckpointWithMarshaler(
		diyJSONMarshaler,
		ref.FullyQualifiedName(),
		deployment.Deployment,
		deployment.Version,
		deployment.Features,
	)
	if err != nil {
		return nil, fmt.Errorf("serializing checkpoint: %w", err)
	}

	backup, file, err := b.saveCheckpoint(ctx, ref, chk, previous)
	if err != nil {
		return nil, err
	}
	written := &writtenCheckpoint{file: file, backupFile: backup}

	if !backend.DisableIntegrityChecking {
		// Finally, *after* writing the checkpoint, check the integrity.  This is done afterwards so that we write
		// out the checkpoint file since it may contain resource state updates.  But we will warn the user that the
		// file is already written and might be bad.
		if verifyerr := snapshot.VerifyIntegrity(deployment.Deployment); verifyerr != nil {
			return written, fmt.Errorf(
				"%s: snapshot integrity failure; it was already written, but is invalid (backup available at %s): %w",
				file, backup, verifyerr)
		}
	}

	return written, nil
}

// removeStack removes information about a stack from the current workspace.
func (b *diyBackend) removeStack(ctx context.Context, ref *diyBackendReference, removeBackups bool) error {
	contract.Requiref(ref != nil, "ref", "must not be nil")

	var resultErr error

	file := b.stackPath(ctx, ref)
	if removeBackups {
		// Remove the stack file and its backup file.
		if err := removeTargetAndBackup(ctx, b.bucket, file); err != nil {
			resultErr = errors.Join(resultErr,
				fmt.Errorf("removing file for stack %s: %w", ref.FullyQualifiedName(), err))
		}

		// Remove the backups.
		backupDir := ref.BackupDir()
		if err := removeAllByPrefix(ctx, b.bucket, backupDir); err != nil {
			resultErr = errors.Join(resultErr,
				fmt.Errorf("removing backups for stack %s: %w", ref.FullyQualifiedName(), err))
		}
	} else {
		// Just make a backup of the file and don't write out anything new.
		backupTarget(ctx, b.bucket, file, false)
	}

	// Also remove the tags file if it exists
	if err := b.deleteStackTags(ctx, ref); err != nil {
		// Log the error but don't fail the removal for this
		logging.V(5).Infof("error deleting stack tags: %v", err)
	}

	historyDir := ref.HistoryDir()
	if err := removeAllByPrefix(ctx, b.bucket, historyDir); err != nil {
		resultErr = errors.Join(resultErr,
			fmt.Errorf("removing history for stack %s: %w", ref.FullyQualifiedName(), err))
	}

	return resultErr
}

// removeTargetAndBackup deletes the target file and its backup, if they exist.
func removeTargetAndBackup(ctx context.Context, bucket Bucket, file string) error {
	contract.Requiref(file != "", "file", "must not be empty")
	var resultErr error
	files := []string{file, file + ".bak"}
	for _, f := range files {
		if err := bucket.Delete(ctx, f); err != nil {
			// Ignore NotFound errors, as the file may not exist.
			if gcerrors.Code(err) != gcerrors.NotFound {
				resultErr = errors.Join(resultErr, fmt.Errorf("removing file %s: %w", f, err))
			}
		}
	}
	return resultErr
}

// backupTarget makes a backup of an existing file, in preparation for writing a new one.
func backupTarget(ctx context.Context, bucket Bucket, file string, keepOriginal bool) string {
	contract.Requiref(file != "", "file", "must not be empty")
	if exists, err := bucket.Exists(ctx, file); !exists && err == nil {
		logging.V(5).Infof("file %s does not exist, skipping backup", file)
		return ""
	}
	bck := file + ".bak"

	err := bucket.Copy(ctx, bck, file, nil)
	if err != nil {
		logging.V(5).Infof("error copying %s to %s: %s", file, bck, err)
	}

	if !keepOriginal {
		err = bucket.Delete(ctx, file)
		if err != nil {
			logging.V(5).Infof("error deleting source object after rename: %v (%v) skipping", file, err)
		}
	}

	// IDEA: consider multiple backups (.bak.bak.bak...etc).
	return bck
}

// backupStack copies the current Checkpoint file to ~/.pulumi/backups.
func (b *diyBackend) backupStack(ctx context.Context, ref *diyBackendReference) error {
	contract.Requiref(ref != nil, "ref", "must not be nil")

	// Exit early if backups are disabled.
	if b.Env.GetBool(env.DIYBackendDisableCheckpointBackups) {
		return nil
	}

	// Read the current checkpoint file. (Assuming it aleady exists.)
	stackPath := b.stackPath(ctx, ref)
	byts, err := b.bucket.ReadAll(ctx, stackPath)
	if err != nil {
		return err
	}

	// Get the backup directory.
	backupDir := ref.BackupDir()

	// Write out the new backup checkpoint file.
	stackFile := filepath.Base(stackPath)
	ext := filepath.Ext(stackFile)
	base := strings.TrimSuffix(stackFile, ext)
	if ext2 := filepath.Ext(base); ext2 != "" && (ext == encoding.GZIPExt || ext == encoding.ZSTDExt) {
		// base: stack-name.json, ext: .gz|.zst
		// ->
		// base: stack-name, ext: .json.gz|.json.zst
		ext = ext2 + ext
		base = strings.TrimSuffix(base, ext2)
	}
	backupFile := fmt.Sprintf("%s.%v%s", base, time.Now().UnixNano(), ext)
	return b.bucket.WriteAll(ctx, filepath.Join(backupDir, backupFile), byts, nil)
}

func (b *diyBackend) stackPath(ctx context.Context, ref *diyBackendReference) string {
	if ref == nil {
		return StacksDir
	}

	// We can't use listBucket here for as we need to do a partial prefix match on filename, while the
	// "dir" option to listBucket is always suffixed with "/". Also means we don't need to save any
	// results in a slice.
	plainPath := filepath.ToSlash(ref.StackBasePath()) + ".json"
	gzipPath := plainPath + encoding.GZIPExt
	zstdPath := plainPath + encoding.ZSTDExt

	bucketIter := b.bucket.List(&blob.ListOptions{
		Delimiter: "/",
		Prefix:    plainPath,
	})

	type candidate struct {
		path    string
		modTime time.Time
	}
	var best *candidate

	for {
		file, err := bucketIter.Next(ctx)
		if err == io.EOF {
			break
		}
		if err != nil {
			// Error fetching the available objects, assume .json
			return plainPath
		}

		switch file.Key {
		case plainPath, gzipPath, zstdPath:
			if best == nil || !file.ModTime.Before(best.modTime) {
				// Keep the most recently modified variant.
				best = &candidate{path: file.Key, modTime: file.ModTime}
			}
		}
	}

	if best != nil {
		return best.path
	}

	// Couldn't find any objects, assume noncompressed path.
	return plainPath
}

// getHistory returns stored update history. The first element of the result will be
// the most recent update record.
func (b *diyBackend) getHistory(
	ctx context.Context,
	stack *diyBackendReference,
	pageSize int, page int,
) ([]backend.UpdateInfo, error) {
	contract.Requiref(stack != nil, "stack", "must not be nil")

	dir := stack.HistoryDir()
	// TODO: we could consider optimizing the list operation using `page` and `pageSize`.
	// Unfortunately, this is mildly invasive given the gocloud List API.
	allFiles, err := listBucket(ctx, b.bucket, dir)
	if err != nil {
		// History doesn't exist until a stack has been updated.
		if gcerrors.Code(err) == gcerrors.NotFound {
			return nil, nil
		}
		return nil, err
	}

	var historyEntries []*blob.ListObject

	// filter down to just history entries, reversing list to be in most recent order.
	// listBucket returns the array sorted by file name, but because of how we name files, older updates come before
	// newer ones.
	for i := len(allFiles) - 1; i >= 0; i-- {
		file := allFiles[i]
		filepath := file.Key

		// ignore checkpoints
		if !strings.HasSuffix(filepath, ".history.json") &&
			!strings.HasSuffix(filepath, ".history.json.gz") &&
			!strings.HasSuffix(filepath, ".history.json.zst") {
			continue
		}

		historyEntries = append(historyEntries, file)
	}

	start := 0
	end := len(historyEntries) - 1
	if pageSize > 0 {
		if page < 1 {
			page = 1
		}
		start = (page - 1) * pageSize
		end = min(start+pageSize-1, len(historyEntries)-1)
	}

	var updates []backend.UpdateInfo

	for i := start; i <= end; i++ {
		file := historyEntries[i]
		filepath := file.Key

		var update backend.UpdateInfo
		b, err := b.bucket.ReadAll(ctx, filepath)
		if err != nil {
			return nil, fmt.Errorf("reading history file %s: %w", filepath, err)
		}
		m := encoding.Compress(encoding.JSON, encoding.DetectCompression(b))
		err = m.Unmarshal(b, &update)
		if err != nil {
			return nil, fmt.Errorf("reading history file %s: %w", filepath, err)
		}

		updates = append(updates, update)
	}

	return updates, nil
}

func (b *diyBackend) renameHistory(ctx context.Context, oldName, newName *diyBackendReference) error {
	contract.Requiref(oldName != nil, "oldName", "must not be nil")
	contract.Requiref(newName != nil, "newName", "must not be nil")

	oldHistory := oldName.HistoryDir()
	newHistory := newName.HistoryDir()

	allFiles, err := listBucket(ctx, b.bucket, oldHistory)
	if err != nil {
		// if there's nothing there, we don't really need to do a rename.
		if gcerrors.Code(err) == gcerrors.NotFound {
			return nil
		}
		return err
	}

	for _, file := range allFiles {
		fileName := objectName(file)
		oldBlob := path.Join(oldHistory, fileName)

		// The filename format is <stack-name>-<timestamp>.[checkpoint|history].json[.gz|.zst], we need to change
		// the stack name part but retain the other parts. If we find files that don't match this format
		// ignore them.
		dashIndex := strings.LastIndex(fileName, "-")
		if dashIndex == -1 || (fileName[:dashIndex] != oldName.name.String()) {
			// No dash or the string up to the dash isn't the old name
			continue
		}

		newFileName := newName.name.String() + fileName[dashIndex:]
		newBlob := path.Join(newHistory, newFileName)

		if err := b.bucket.Copy(ctx, newBlob, oldBlob, nil); err != nil {
			return fmt.Errorf("copying history file: %w", err)
		}
		if err := b.bucket.Delete(ctx, oldBlob); err != nil {
			return fmt.Errorf("deleting existing history file: %w", err)
		}
	}

	return nil
}

// addToHistory saves the UpdateInfo and makes a copy of the current Checkpoint file.
func (b *diyBackend) addToHistory(ctx context.Context, ref *diyBackendReference, update backend.UpdateInfo) error {
	contract.Requiref(ref != nil, "ref", "must not be nil")

	dir := ref.HistoryDir()

	// Prefix for the update and checkpoint files.
	pathPrefix := path.Join(dir, fmt.Sprintf("%s-%d", ref.name, time.Now().UnixNano()))

	m := encoding.Compress(diyJSONMarshaler, b.compression)
	ext := "json" + b.compression.Ext()

	// Save the history file.
	byts, err := m.Marshal(&update)
	if err != nil {
		return err
	}

	historyFile := fmt.Sprintf("%s.history.%s", pathPrefix, ext)
	if err = b.bucket.WriteAll(ctx, historyFile, byts, nil); err != nil {
		return err
	}

	// Make a copy of the checkpoint file. (Assuming it already exists.)
	checkpointFile := fmt.Sprintf("%s.checkpoint.%s", pathPrefix, ext)
	return b.bucket.Copy(ctx, checkpointFile, b.stackPath(ctx, ref), nil)
}
