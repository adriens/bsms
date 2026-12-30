// Command bsms sends SMS from Linux through a paired phone, over Bluetooth.
package main

import (
	"context"
	"io"
	"os"

	"charm.land/fang/v2"
)

// version is set at build time (-ldflags "-X main.version=…").
var version string

func main() {
	opts := &options{json: wantsJSON(os.Args[1:])}
	root := newRootCmd(func(w io.Writer) phone { return dbusPhone{verbose: w} },
		opts, os.Stdin, os.Stdout, os.Stderr)
	fangOpts := []fang.Option{
		fang.WithErrorHandler(errorHandler(opts, os.Stdout, os.Stderr)),
		fang.WithNotifySignal(os.Interrupt),
	}
	if version != "" {
		fangOpts = append(fangOpts, fang.WithVersion(version))
	}
	os.Exit(exitCode(fang.Execute(context.Background(), root, fangOpts...)))
}
