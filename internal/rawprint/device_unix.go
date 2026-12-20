//go:build unix

package rawprint

import (
	"os"
	"syscall"
)

// openDevice opens a printer's device file for writing in blocking mode. The
// Linux usblp driver lets a non-blocking write return before the data is
// sent and throws away what is still pending when the file is closed, which
// would cut off the end of every job.
func openDevice(path string) (*os.File, error) {
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}
