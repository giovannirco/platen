package rawprint

import (
	"os"
	"syscall"
	"unsafe"
)

// deviceIDSize is the buffer passed to LPIOC_GET_DEVICE_ID.
const deviceIDSize = 1024

// lpiocGetDeviceID is LPIOC_GET_DEVICE_ID(len) from linux/usb/usblp:
// _IOC(_IOC_READ, 'P', IOCNR_GET_DEVICE_ID, len).
const lpiocGetDeviceID = 2<<30 | deviceIDSize<<16 | 'P'<<8 | 1

// DeviceID asks a USB printer's device file for its make and model.
func DeviceID(path string) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	buf := make([]byte, deviceIDSize)
	conn, err := f.SyscallConn()
	if err != nil {
		return "", err
	}
	var errno syscall.Errno
	if err := conn.Control(func(fd uintptr) {
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, lpiocGetDeviceID, uintptr(unsafe.Pointer(&buf[0])))
	}); err != nil {
		return "", err
	}
	if errno != 0 {
		return "", errno
	}
	return ParseDeviceID(buf)
}
