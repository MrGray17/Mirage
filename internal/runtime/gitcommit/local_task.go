package gitcommit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/MrGray17/Mirage/internal/gitrefs"
	"github.com/MrGray17/Mirage/internal/runtime/gitbinding"
)

const taskRefPrefix = "refs/heads/mirage/task-"

var ErrTaskPublicationUncertain = errors.New("task ref publication outcome uncertain; inspect durable intent, never automatically retry")

// TaskTargetRef derives the only supported local destination from a
// domain-separated task plan digest. No caller-selected branch is allowed.
func TaskTargetRef(identity string) string {
	if len(identity) != 71 || !strings.HasPrefix(identity, "sha256:") || !validHex(identity[7:]) || strings.ToLower(identity) != identity {
		return ""
	}
	return taskRefPrefix + identity[7:]
}

func validTaskRef(ref string) bool {
	_, ok := gitrefs.BranchName(ref)
	suffix := strings.TrimPrefix(ref, taskRefPrefix)
	return ok && suffix != ref && len(suffix) == 64 && validHex(suffix) && strings.ToLower(suffix) == suffix
}

// LocalTaskObservation describes current ref state, not proof of attribution.
type LocalTaskObservation string

const (
	TaskRefAbsent  LocalTaskObservation = "REF_ABSENT"
	TaskRefExact   LocalTaskObservation = "EXPECTED_REF_OBSERVED"
	TaskRefOther   LocalTaskObservation = "DIFFERENT_REF_OBSERVED"
	TaskRefUnknown LocalTaskObservation = "REF_UNAVAILABLE"
)

// PublishLocalTask performs only create-new-ref publication on a trusted
// ordinary local Git repository. The required callbacks are the trusted
// executor's authority boundary: consume authorization and persist intent
// before any object write, then revalidate authorization and workspace just
// before the ref transaction. No remote, checkout or index mutation.
func PublishLocalTask(ctx context.Context, repository *gitbinding.Binding, manifest string, artifact *TaskArtifact, target string, authorize, finalCheck func() error) error {
	if runtime.GOOS != "linux" || repository == nil || artifact == nil ||
		artifact.binding != repository.Identity() || artifact.manifest != manifest ||
		artifact.base != repository.HeadCommit() || !validTaskRef(target) ||
		authorize == nil || finalCheck == nil {
		return errors.New("invalid local task publication authority")
	}
	if _, ok := gitrefs.BranchName(repository.HeadRef()); !ok || repository.HeadRef() == target {
		return errors.New("unsupported task base ref")
	}
	if err := repository.Revalidate(manifest); err != nil {
		return err
	}
	if err := validateLocalGitPaths(repository.Root(), target); err != nil {
		return err
	}
	observation, err := InspectLocalTaskRef(ctx, repository.Root(), target, artifact.CommitOID())
	if err != nil || observation != TaskRefAbsent {
		return errors.New("task destination is unavailable or already exists")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := authorize(); err != nil {
		return err
	}
	// Content-addressed writes may leave unreachable objects on failure. The
	// create-only ref transaction is the publication boundary.
	if err := artifact.VisitObjects(func(kind, oid string, data []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := validateLocalGitPaths(repository.Root(), target); err != nil {
			return err
		}
		output, err := localTaskGit(ctx, repository.Root(), data, 4096, "hash-object", "-w", "--no-filters", "-t", kind, "--stdin")
		if err != nil || strings.TrimSpace(string(output)) != oid {
			return errors.New("Git object insertion failed or returned different identity")
		}
		observed, err := localTaskGit(ctx, repository.Root(), nil, len(data)+1, "cat-file", kind, oid)
		if err != nil || !bytes.Equal(observed, data) {
			return errors.New("inserted Git object differs from reviewed bytes")
		}
		return nil
	}); err != nil {
		return err
	}
	if err := repository.Revalidate(manifest); err != nil {
		return err
	}
	if err := validateLocalGitPaths(repository.Root(), target); err != nil {
		return err
	}
	observation, err = InspectLocalTaskRef(ctx, repository.Root(), target, artifact.CommitOID())
	if err != nil || observation != TaskRefAbsent {
		return errors.New("task destination changed before publication")
	}
	if err := finalCheck(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Lock and verify the exact old base and create the destination in the
	// same ref transaction. No ref may be dereferenced through a symref.
	input := fmt.Sprintf("start\noption no-deref\nverify %s %s\noption no-deref\ncreate %s %s\nprepare\ncommit\n", repository.HeadRef(), artifact.base, target, artifact.commit)
	_, publishErr := localTaskGit(ctx, repository.Root(), []byte(input), 4096, "update-ref", "--stdin")
	// Observe even when the command times out or loses acknowledgement.
	observeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	observation, observeErr := InspectLocalTaskRef(observeCtx, repository.Root(), target, artifact.commit)
	if publishErr != nil || observeErr != nil || observation != TaskRefExact {
		return errors.Join(ErrTaskPublicationUncertain, publishErr, observeErr)
	}
	return nil
}

// InspectLocalTaskRef uses an exact ref name and rejects symbolic refs. It
// never writes or recovers a transaction and works after the base advances.
func InspectLocalTaskRef(ctx context.Context, root, target, expected string) (LocalTaskObservation, error) {
	if runtime.GOOS != "linux" || !validTaskRef(target) || !validOID(expected) {
		return TaskRefUnknown, errors.New("invalid task ref observation")
	}
	if err := validateLocalGitPaths(root, target); err != nil {
		return TaskRefUnknown, err
	}
	_, err := localTaskGit(ctx, root, nil, 4096, "symbolic-ref", "--quiet", target)
	if err == nil {
		return TaskRefOther, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return TaskRefUnknown, err
	}
	_, err = localTaskGit(ctx, root, nil, 4096, "show-ref", "--verify", "--quiet", target)
	if err != nil {
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return TaskRefAbsent, nil
		}
		return TaskRefUnknown, err
	}
	output, err := localTaskGit(ctx, root, nil, 4096, "show-ref", "--verify", "--hash", target)
	if err != nil {
		return TaskRefUnknown, err
	}
	oid := strings.TrimSpace(string(output))
	if !validOID(oid) {
		return TaskRefUnknown, errors.New("invalid observed ref")
	}
	if oid == expected {
		return TaskRefExact, nil
	}
	return TaskRefOther, nil
}

// Require ordinary physical Git storage along the paths this operation uses.
// The repository and host are trusted; this is not defense against concurrent
// hostile host writers or an attacker controlling the Git executable.
func validateLocalGitPaths(root, target string) error {
	if !filepath.IsAbs(root) || !validTaskRef(target) {
		return errors.New("invalid local repository or target")
	}
	physical, err := filepath.EvalSymlinks(root)
	if err != nil || physical != root {
		return errors.New("local repository root must be canonical")
	}
	for _, relative := range []string{".git", ".git/objects", ".git/refs", ".git/refs/heads", ".git/refs/heads/mirage"} {
		name := filepath.Join(root, relative)
		info, err := os.Lstat(name)
		if errors.Is(err, os.ErrNotExist) && (relative == ".git/refs/heads/mirage" || relative == ".git/refs/heads") {
			continue
		}
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("unsupported local Git directory topology")
		}
	}
	objects, err := os.ReadDir(filepath.Join(root, ".git", "objects"))
	if err != nil {
		return err
	}
	for _, entry := range objects {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return errors.New("unsupported Git object directory")
		}
	}
	for _, relative := range []string{".git/HEAD", ".git/config", ".git/packed-refs", ".git/" + target} {
		info, err := os.Lstat(filepath.Join(root, relative))
		if errors.Is(err, os.ErrNotExist) && (relative == ".git/packed-refs" || relative == ".git/"+target) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("unsupported local Git metadata")
		}
	}
	return nil
}

type localTaskOutput struct {
	buffer    bytes.Buffer
	remaining int
	overflow  bool
}

func (o *localTaskOutput) Write(data []byte) (int, error) {
	n := len(data)
	if len(data) > o.remaining {
		o.overflow = true
		data = data[:o.remaining]
	}
	_, _ = o.buffer.Write(data)
	o.remaining -= len(data)
	return n, nil
}

func localTaskGit(ctx context.Context, root string, input []byte, limit int, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	full := append([]string{"--no-optional-locks", "--git-dir=" + filepath.Join(root, ".git"), "--work-tree=" + root,
		"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false",
		"-c", "credential.helper=", "-c", "core.fsync=all", "-c", "core.fsyncMethod=fsync"}, args...)
	command := exec.CommandContext(ctx, "git", full...)
	command.Dir = root
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1"}
	command.Stdin = bytes.NewReader(input)
	output := &localTaskOutput{remaining: limit}
	command.Stdout = output
	command.Stderr = io.Discard
	if err := command.Run(); err != nil {
		return nil, err
	}
	if output.overflow {
		return nil, errors.New("bounded local Git output exceeded")
	}
	return output.buffer.Bytes(), nil
}
