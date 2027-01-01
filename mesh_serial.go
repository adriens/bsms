package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// meshSerialError is a serial port that cannot be opened, in words the user
// can act on (research.md R3).
type meshSerialError struct {
	path  string
	cause error
}

func (e meshSerialError) Error() string {
	switch {
	case errors.Is(e.cause, syscall.EACCES), errors.Is(e.cause, syscall.EPERM):
		return "accès refusé au port série " + e.path +
			" : ajoute ton compte au groupe dialout (ou uucp), puis reconnecte-toi"
	case errors.Is(e.cause, syscall.ENOENT), errors.Is(e.cause, syscall.ENODEV), errors.Is(e.cause, syscall.ENXIO):
		return "appareil absent : " + e.path + " (nœud branché ? ls /dev/serial/by-id/)"
	case errors.Is(e.cause, syscall.EBUSY):
		return "port " + e.path + " déjà ouvert par un autre programme"
	case errors.Is(e.cause, syscall.ENOTTY):
		return e.path + " n'est pas un port série"
	}
	return fmt.Sprintf("port série %s : %v", e.path, e.cause)
}

func (e meshSerialError) Unwrap() error { return e.cause }

// meshWake is written before the first frame: it wakes the serial API of
// the firmware.
var meshWake = func() []byte {
	b := make([]byte, 32)
	for i := range b {
		b[i] = meshStart2
	}
	return b
}()

// openMeshSerial opens a serial port in raw mode, 115200 bauds 8N1. The
// descriptor is non-blocking, so that closing it stops a pending read.
func openMeshSerial(path string) (io.ReadWriteCloser, error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, meshSerialError{path, err}
	}
	fail := func(err error) (io.ReadWriteCloser, error) {
		unix.Close(fd)
		return nil, meshSerialError{path, err}
	}
	// Exclusive use: a second opener gets EBUSY.
	if err := unix.IoctlSetInt(fd, unix.TIOCEXCL, 0); err != nil {
		return fail(err)
	}
	t, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return fail(err)
	}
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL |
		unix.IXON | unix.IXOFF | unix.IXANY
	t.Oflag &^= unix.OPOST
	t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB | unix.CSTOPB | unix.CRTSCTS | unix.CBAUD
	t.Cflag |= unix.CS8 | unix.CREAD | unix.CLOCAL | unix.B115200
	t.Ispeed, t.Ospeed = unix.B115200, unix.B115200
	t.Cc[unix.VMIN], t.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, t); err != nil {
		return fail(err)
	}
	f := os.NewFile(uintptr(fd), path)
	if _, err := f.Write(meshWake); err != nil {
		f.Close()
		return nil, meshSerialError{path, err}
	}
	return f, nil
}
