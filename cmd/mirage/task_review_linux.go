//go:build linux

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func showTaskReviewTerminal(model taskReviewModel, output io.Writer) error {
	out, ok := output.(*os.File)
	if !ok {
		return errors.New("full-screen review requires an interactive output terminal")
	}
	inFD, outFD := int(os.Stdin.Fd()), int(out.Fd())
	old, err := unix.IoctlGetTermios(inFD, unix.TCGETS)
	if err != nil {
		return errors.New("full-screen review requires an interactive input terminal")
	}
	if _, err := unix.IoctlGetWinsize(outFD, unix.TIOCGWINSZ); err != nil {
		return errors.New("full-screen review requires an interactive output terminal")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	raw := *old
	raw.Lflag &^= unix.ICANON | unix.ECHO
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(inFD, unix.TCSETS, &raw); err != nil {
		return err
	}
	defer func() {
		_ = unix.IoctlSetTermios(inFD, unix.TCSETS, old)
		_, _ = io.WriteString(out, "\x1b[?25h\x1b[?1049l")
	}()
	if _, err := io.WriteString(out, "\x1b[?1049h\x1b[?25l"); err != nil {
		return err
	}
	var previous string
	for ctx.Err() == nil {
		size, err := unix.IoctlGetWinsize(outFD, unix.TIOCGWINSZ)
		if err != nil {
			return err
		}
		width, height := min(int(size.Col), 160), min(int(size.Row), 80)
		frame := strings.Join(model.screen(width, height), "\r\n")
		if frame != previous {
			if _, err := io.WriteString(out, "\x1b[H\x1b[2J"+frame); err != nil {
				return err
			}
			previous = frame
		}
		fds := []unix.PollFd{{Fd: int32(inFD), Events: unix.POLLIN}}
		count, err := unix.Poll(fds, 200)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if count == 0 {
			continue
		}
		if fds[0].Revents&unix.POLLIN == 0 {
			return nil
		}
		var key [1]byte
		n, err := unix.Read(inFD, key[:])
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if n == 0 || !model.key(key[0]) {
			return nil
		}
	}
	return nil
}
