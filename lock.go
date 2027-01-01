package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// transferLockDir is shared by every bsms process of the user, whatever
// their database: only one Bluetooth transfer may run at a time. It does not
// depend on XDG_RUNTIME_DIR, which cron jobs usually lack while services
// have it.
func transferLockDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(os.TempDir(), fmt.Sprintf("bsms-%d", os.Getuid()))
	}
	return filepath.Join(dir, "bsms")
}

var errTransferBusy = errors.New("un autre transfert Bluetooth est en cours")

// acquireTransferLock waits until ctx is done for the exclusive transfer
// lock. The kernel releases it if the process dies.
func acquireTransferLock(ctx context.Context, dir string) (release func(), err error) {
	return acquireLock(ctx, dir, "transfer.lock", "verrou de transfert", errTransferBusy)
}

// errNetworkBusy: another bsms process reads the network; BlueZ takes only
// one hands-free profile at a time, the second would look reserved.
var errNetworkBusy = errors.New("une autre lecture du réseau est en cours")

// acquireNetworkLock waits until ctx is done for the exclusive lock of the
// network reading, shared by serve, setup and the other processes.
func acquireNetworkLock(ctx context.Context) (release func(), err error) {
	return acquireLock(ctx, transferLockDir(), "network.lock", "verrou du réseau", errNetworkBusy)
}

func acquireLock(ctx context.Context, dir, name, what string, busy error) (release func(), err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("%s : %w", what, err)
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("%s : %w", what, err)
	}
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() {
				syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				f.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, fmt.Errorf("%s : %w", what, err)
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, busy
		case <-tick.C:
		}
	}
}
