package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"charm.land/fang/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/charmbracelet/x/term"
)

// options holds the persistent flags. It is shared with the error handler,
// which runs after the command.
type options struct {
	json    bool
	verbose bool
	mask    bool // masked display for humans (014); never the JSON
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
			if opts.mask {
				err = maskedError{err}
			}
			if isTerminal(stderr) {
				fang.DefaultErrorHandler(w, styles, err)
			} else {
				fmt.Fprintln(stderr, "bsms:", err)
			}
			return
		}
		var qe queuedPollError
		if errors.As(err, &qe) {
			doc := maps.Clone(qe.doc)
			doc["error"], doc["code"] = err.Error(), exitCode(err)
			printJSON(stdout, doc)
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
		var sr setupError
		if errors.As(err, &sr) {
			printJSON(stdout, struct {
				Error string `json:"error"`
				Code  int    `json:"code"`
				setupReport
			}{err.Error(), exitCode(err), sr.report})
			return
		}
		var de deleteError
		if errors.As(err, &de) {
			printJSON(stdout, struct {
				Error string `json:"error"`
				Code  int    `json:"code"`
				deleteReport
			}{err.Error(), exitCode(err), de.report})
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

// maskedError shows an error with its phone numbers and Bluetooth addresses
// masked; the JSON error stays complete.
type maskedError struct{ err error }

func (e maskedError) Error() string {
	msg := e.err.Error()
	var oe optOutError
	if errors.As(e.err, &oe) {
		msg = strings.ReplaceAll(msg, oe.who.label(), display{true}.recipient(oe.who))
	}
	return scrubNumbers(msg)
}
func (e maskedError) Unwrap() error { return e.err }

// printJSON writes one JSON document, indented when w is a terminal and
// compact otherwise (pipes, files, HTTP).
func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if isTerminal(w) {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(v)
}

// printJSONLine writes one compact JSON line, for event streams (JSON Lines).
func printJSONLine(w io.Writer, v any) error {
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
	header, border, key                       lipgloss.Style
}

func newStyles(dark bool) styles {
	cs := fang.DefaultColorScheme(lipgloss.LightDark(dark))
	return styles{
		success:      lipgloss.NewStyle().Foreground(cs.Flag),
		warning:      lipgloss.NewStyle().Foreground(cs.QuotedString),
		connected:    lipgloss.NewStyle().Foreground(cs.Flag),
		disconnected: lipgloss.NewStyle().Foreground(cs.Comment),
		header:       lipgloss.NewStyle().Bold(true).Foreground(cs.Title),
		border:       lipgloss.NewStyle().Foreground(cs.Comment),
		key:          lipgloss.NewStyle().Foreground(cs.Flag),
	}
}

// humanStyles queries the terminal background only when w is a terminal.
func humanStyles(w io.Writer) styles {
	if isTerminal(w) {
		return newStyles(lipgloss.HasDarkBackground(os.Stdin, w.(*os.File)))
	}
	return newStyles(true)
}

// stdinTerminal tells whether stdin is a terminal. Replaced by the tests.
var stdinTerminal = func(r io.Reader) bool { return isTerminal(r) }

func isTerminal(w any) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(f.Fd())
}

func printHuman(w io.Writer, a ...any) {
	lipgloss.Fprintln(w, a...)
}

// writeTable writes rows under headers: rounded borders and colored headers
// on a terminal, plain aligned columns otherwise (stable for grep and scripts).
// Columns empty in every row are left out.
func writeTable(w io.Writer, headers []string, rows [][]string) {
	headers, rows = dropEmptyColumns(headers, rows)
	st := humanStyles(w)
	t := table.New().Headers(headers...).Rows(rows...)
	if isTerminal(w) {
		t.Border(lipgloss.RoundedBorder()).BorderStyle(st.border).
			StyleFunc(func(row, _ int) lipgloss.Style {
				if row == table.HeaderRow {
					return st.header.Padding(0, 1)
				}
				return lipgloss.NewStyle().Padding(0, 1)
			})
		lipgloss.Fprintln(w, t.String())
		return
	}
	writePlain(w, t, len(headers), nil)
}

// writeFields writes aligned "name  value" lines, skipping empty values.
func writeFields(w io.Writer, fields ...[2]string) {
	var rows [][]string
	for _, f := range fields {
		if f[1] != "" {
			rows = append(rows, []string{f[0], f[1]})
		}
	}
	writePlain(w, table.New().Rows(rows...), 2, func(s lipgloss.Style, col int) lipgloss.Style {
		if col == 0 {
			return s.Inherit(humanStyles(w).key)
		}
		return s
	})
}

// writePlain renders t without borders, columns separated by two spaces.
func writePlain(w io.Writer, t *table.Table, cols int, style func(lipgloss.Style, int) lipgloss.Style) {
	t.BorderTop(false).BorderBottom(false).BorderLeft(false).BorderRight(false).
		BorderHeader(false).BorderColumn(false).
		StyleFunc(func(_, col int) lipgloss.Style {
			s := lipgloss.NewStyle()
			if col < cols-1 {
				s = s.PaddingRight(2)
			}
			if style != nil {
				s = style(s, col)
			}
			return s
		})
	for line := range strings.SplitSeq(t.String(), "\n") {
		lipgloss.Fprintln(w, strings.TrimRight(line, " "))
	}
}

func dropEmptyColumns(headers []string, rows [][]string) ([]string, [][]string) {
	var keep []int
	for col := range headers {
		for _, row := range rows {
			if row[col] != "" {
				keep = append(keep, col)
				break
			}
		}
	}
	pick := func(cells []string) []string {
		out := make([]string, len(keep))
		for i, col := range keep {
			out[i] = cells[col]
		}
		return out
	}
	kept := make([][]string, len(rows))
	for i, row := range rows {
		kept[i] = pick(row)
	}
	return pick(headers), kept
}
