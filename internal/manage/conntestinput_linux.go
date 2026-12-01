//go:build linux

package manage

import (
	"os"

	"golang.org/x/sys/unix"
)

func ctStartTerminalInput(b *ctBoard) func() {
	// Never acquire a controlling terminal for redirected output or test writers.
	if _, ok := b.out.(*os.File); !ok {
		return nil
	}
	fd, err := unix.Open("/dev/tty", unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	previous, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		unix.Close(fd)
		return nil
	}
	current := *previous
	current.Lflag &^= unix.ICANON | unix.ECHO | unix.ECHONL
	// Preserve signal handling: Ctrl+C must still cancel and clean up the test.
	current.Lflag |= unix.ISIG
	current.Cc[unix.VMIN], current.Cc[unix.VTIME] = 0, 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &current); err != nil {
		unix.Close(fd)
		return nil
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		var decoder ctTerminalInput
		var data [512]byte
		polls := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		for {
			select {
			case <-b.stop:
				return
			default:
			}
			n, err := unix.Poll(polls, 100)
			if err == unix.EINTR {
				continue
			}
			if err != nil {
				return
			}
			if n == 0 {
				continue
			}
			if polls[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0 {
				return
			}
			n, err = unix.Read(fd, data[:])
			if err == unix.EAGAIN || err == unix.EINTR {
				continue
			}
			if err != nil {
				return
			}
			if delta := decoder.feed(data[:n]); delta != 0 {
				b.scrollPage(delta)
			}
		}
	}()
	return func() {
		<-done
		// Discard partial mouse sequences before restoring canonical shell input.
		_ = unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIFLUSH)
		_ = unix.IoctlSetTermios(fd, unix.TCSETS, previous)
		_ = unix.Close(fd)
	}
}
