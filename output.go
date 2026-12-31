package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"charm.land/fang/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
)

// options holds the persistent flags. It is shared with the error handler,
// which runs after the command.
type options struct {
	json    bool
	verbose bool
	device  string
	timeout time.Duration
}

// wantsJSON reports whether --json appears before "--" in the raw arguments,
// so that flag parsing errors can be reported in JSON too.
func wantsJSON(args []string) bool {
	if i := slices.Index(args, "--"); i >= 0 {
		args = args[:i]
	}
	return slices.Contains(args, "--json") || slices.Contains(args, "--json=true")
}

// usageError is a command line error: exit code 2.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

func usagef(format string, a ...any) error {
	return usageError{fmt.Errorf(format, a...)}
}

// sendError carries the details of a send whose outcome is not "accepted".
type sendError struct {
	err    error
	result string // "refused" or "unknown"
	sendDetails
}

func (e sendError) Error() string { return e.err.Error() }
func (e sendError) Unwrap() error { return e.err }

type sendDetails struct {
	Device   string  `json:"device"`
	Alias    string  `json:"alias,omitempty"`
	Name     *string `json:"name,omitempty"`
	Number   string  `json:"number"`
	Encoding string  `json:"encoding"`
	Segments int     `json:"segments"`
}

func exitCode(err error) int {
	var ue usageError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ue):
		return 2
	case errors.Is(err, errUnknown):
		return 3
	case errors.Is(err, errPending):
		return 4
	}
	return 1
}

// errPending means that SMS are still waiting in the queue: exit code 4.
var errPending = errors.New("SMS encore en attente")

// errorHandler prints errors in JSON on stdout when --json is set, in the
// Fang style on a terminal stderr, and as a plain "bsms: …" line otherwise.
func errorHandler(opts *options, stdout, stderr io.Writer) fang.ErrorHandler {
	return func(w io.Writer, styles fang.Styles, err error) {
		if !opts.json {
			if isTerminal(stderr) {
				fang.DefaultErrorHandler(w, styles, err)
			} else {
				fmt.Fprintln(stderr, "bsms:", err)
			}
			return
		}
		var pe pollError
		if errors.As(err, &pe) {
			printJSON(stdout, struct {
				Error string `json:"error"`
				Code  int    `json:"code"`
				passSummary
			}{err.Error(), exitCode(err), pe.sum})
			return
		}
		var gr groupSendError
		if errors.As(err, &gr) {
			printJSON(stdout, struct {
				Error string `json:"error"`
				Code  int    `json:"code"`
				groupReport
			}{err.Error(), exitCode(err), gr.report})
			return
		}
		out := struct {
			Error       string   `json:"error"`
			Code        int      `json:"code"`
			Suggestions []string `json:"suggestions,omitempty"`
			Result      string   `json:"result,omitempty"`
			*sendDetails
		}{Error: err.Error(), Code: exitCode(err)}
		var nf notFoundError
		if errors.As(err, &nf) {
			out.Error, out.Suggestions = nf.message(), nf.suggestions
		}
		var se sendError
		if errors.As(err, &se) {
			out.Result = se.result
			out.sendDetails = &se.sendDetails
		}
		printJSON(stdout, out)
	}
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// stepf writes one unstyled --verbose step line; w may be nil.
func stepf(w io.Writer, format string, a ...any) {
	if w != nil {
		fmt.Fprintf(w, "bsms: "+format+"\n", a...)
	}
}

// styles colors the human output. lipgloss.Fprint* drops the colors when the
// writer is not a terminal or when NO_COLOR is set.
type styles struct {
	success, warning, connected, disconnected lipgloss.Style
}

func newStyles(dark bool) styles {
	cs := fang.DefaultColorScheme(lipgloss.LightDark(dark))
	return styles{
		success:      lipgloss.NewStyle().Foreground(cs.Flag),
		warning:      lipgloss.NewStyle().Foreground(cs.QuotedString),
		connected:    lipgloss.NewStyle().Foreground(cs.Flag),
		disconnected: lipgloss.NewStyle().Foreground(cs.Comment),
	}
}

// humanStyles queries the terminal background only when w is a terminal.
func humanStyles(w io.Writer) styles {
	if isTerminal(w) {
		return newStyles(lipgloss.HasDarkBackground(os.Stdin, w.(*os.File)))
	}
	return newStyles(true)
}

func isTerminal(w any) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(f.Fd())
}

func printHuman(w io.Writer, a ...any) {
	lipgloss.Fprintln(w, a...)
}
