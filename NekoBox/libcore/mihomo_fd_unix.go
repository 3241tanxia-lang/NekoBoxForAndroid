//go:build android || linux

package libcore

import "golang.org/x/sys/unix"

func closeDetachedFd(fd int32) {
	if fd > 0 {
		_ = unix.Close(int(fd))
	}
}
