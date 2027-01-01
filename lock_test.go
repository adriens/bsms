package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestTransferLock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lock")
	release, err := acquireTransferLock(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if m := mode(t, filepath.Join(dir, "transfer.lock")); m != 0o600 {
		t.Errorf("fichier %o", m)
	}
	if m := mode(t, dir); m != 0o700 {
		t.Errorf("dossier %o", m)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := acquireTransferLock(ctx, dir); err != errTransferBusy {
		t.Fatalf("verrou tenu : %v", err)
	}

	got := make(chan error)
	go func() {
		r, err := acquireTransferLock(context.Background(), dir)
		if err == nil {
			r()
		}
		got <- err
	}()
	time.Sleep(100 * time.Millisecond)
	release()
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("le second détenteur n'a pas obtenu le verrou")
	}
}

// Two processes never read the network together: BlueZ would refuse the
// second hands-free profile, taken for the audio service's.
func TestNetworkLock(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	release, err := acquireNetworkLock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := acquireNetworkLock(ctx); err != errNetworkBusy {
		t.Fatalf("lecture en cours : %v", err)
	}
	release()
	r, err := acquireNetworkLock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r()
}
