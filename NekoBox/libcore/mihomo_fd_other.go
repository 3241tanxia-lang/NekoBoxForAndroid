//go:build !android && !linux

package libcore

func closeDetachedFd(fd int32) {
	_ = fd
}
