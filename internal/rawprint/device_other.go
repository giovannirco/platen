//go:build !unix

package rawprint

import "os"

// openDevice opens a printer's device file for writing.
func openDevice(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY, 0)
}
