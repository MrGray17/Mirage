//go:build linux

package runtime

import (
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"syscall"
)

// Fail closed on shared/translated filesystems whose permission and durability
// semantics have not been accepted for batch execution. Inspect every parent:
// a workspace can contain mount points backed by a different filesystem.
func supportedBatchFilesystem(kind int64) bool {
	switch kind {
	case unix.EXT4_SUPER_MAGIC, unix.XFS_SUPER_MAGIC, unix.BTRFS_SUPER_MAGIC, unix.OVERLAYFS_SUPER_MAGIC:
		return true
	}
	return false
}

func requireBatchFilesystem(root *os.Root, name string) error {
	dir, err := root.Open(name)
	if err != nil {
		return err
	}
	defer dir.Close()
	var stat unix.Statfs_t
	if err := unix.Fstatfs(int(dir.Fd()), &stat); err != nil {
		return err
	}
	if !supportedBatchFilesystem(int64(stat.Type)) {
		return fmt.Errorf("experimental batch execution refuses filesystem type %#x; use a Linux ext4, XFS, Btrfs or overlay workspace (Windows/WSL DrvFS, network and unknown filesystems are unsupported)", stat.Type)
	}
	return nil
}

func batchWorkspaceIdentity(info os.FileInfo) (string, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		return "", errors.New("workspace inode identity unavailable")
	}
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino), nil
}

func batchSingleLink(info os.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil || stat.Nlink != 1 {
		return errors.New("batch target is not a singly linked file")
	}
	return nil
}
