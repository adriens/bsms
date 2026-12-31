// Command bsms sends SMS from Linux through a paired phone, over Bluetooth.
package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"charm.land/fang/v2"
)

// version and builtBy are set at build time
// (-ldflags "-X main.version=… -X main.builtBy=goreleaser").
var version, builtBy string

func main() {
	opts := &options{json: wantsJSON(os.Args[1:])}
	root := newRootCmd(func(w io.Writer) phone { return dbusPhone{verbose: w} },
		defaultStore, transferLockDir(), opts, os.Stdin, os.Stdout, os.Stderr)
	fangOpts := []fang.Option{
		fang.WithErrorHandler(errorHandler(opts, os.Stdout, os.Stderr)),
		fang.WithNotifySignal(os.Interrupt, syscall.SIGTERM),
	}
	if version != "" {
		fangOpts = append(fangOpts, fang.WithVersion(version))
	}
	os.Exit(exitCode(fang.Execute(context.Background(), root, fangOpts...)))
}

// defaultStore opens $BSMS_DB, by default ~/.config/bsms/bsms.db.
func defaultStore(create bool) (*store, error) {
	// BSMS_RETENTION overrides the setting retention; 0 lets openStore read it.
	var retention time.Duration
	if env := os.Getenv("BSMS_RETENTION"); env != "" {
		var err error
		if retention, err = parseRetention("BSMS_RETENTION", env); err != nil {
			return nil, err
		}
	}
	path := os.Getenv("BSMS_DB")
	if path == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(dir, "bsms", "bsms.db")
	}
	if !create && storeMissing(path) {
		return nil, errNoStore
	}
	return openStore(path, time.Now, retention)
}
