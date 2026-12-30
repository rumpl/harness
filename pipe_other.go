//go:build !windows

package harness

import "io"

func closePipeRead(stdout io.ReadCloser, done <-chan struct{}) {
	_ = stdout.Close()
	<-done
}
