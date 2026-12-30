//go:build windows

package harness

import (
	"io"
	"syscall"
	"time"
)

var procCancelIoEx = syscall.NewLazyDLL("kernel32.dll").NewProc("CancelIoEx")

// closePipeRead unblocks any pending synchronous ReadFile on stdout before
// closing it. On Windows, closing the read end of an anonymous pipe does not
// interrupt an in-flight ReadFile while another process (such as a descendant)
// still holds the write end open; CancelIoEx aborts the pending read so the
// reader goroutine can exit before the handle is closed.
func closePipeRead(stdout io.ReadCloser, done <-chan struct{}) {
	if sc, ok := stdout.(syscall.Conn); ok {
		if rc, err := sc.SyscallConn(); err == nil {
			select {
			case <-done:
				_ = stdout.Close()
				return
			default:
			}
			ticker := time.NewTicker(time.Millisecond)
			defer ticker.Stop()
			for {
				_ = rc.Control(func(fd uintptr) {
					_, _, _ = procCancelIoEx.Call(fd, 0)
				})
				select {
				case <-done:
					_ = stdout.Close()
					return
				case <-ticker.C:
				}
			}
		}
	}
	_ = stdout.Close()
	<-done
}
