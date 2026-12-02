//go:build !linux

package runtime

import (
	"errors"
	"os"
)

func batchWorkspaceIdentity(os.FileInfo) (string, error) {
	return "", errors.New("batch commit requires Linux")
}

func batchSingleLink(os.FileInfo) error {
	return errors.New("batch commit requires Linux")
}

func requireBatchFilesystem(*os.Root, string) error {
	return errors.New("batch commit requires a supported Linux filesystem")
}
