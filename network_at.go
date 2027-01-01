package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const maxOperator = 32

var cindNameRe = regexp.MustCompile(`\("([^"]+)"`)

// atReadNetwork reads the network state over the hands-free channel rw
// (research R2): supported features, indicators, operator. It never sends
// AT+CMER, so the service level connection is never established and the
// phone can route neither a call nor its audio to this computer. Each
// command waits at most step. The caller closes rw afterwards, which ends
// the reading goroutine.
func atReadNetwork(ctx context.Context, rw io.ReadWriter, step time.Duration) (networkState, error) {
	var s networkState
	lines := make(chan string, 16)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(rw)
		sc.Split(splitATLines)
		for sc.Scan() {
			if l := strings.TrimSpace(sc.Text()); l != "" {
				select {
				case lines <- l:
				case <-done:
					return
				}
			}
		}
	}()
	cmd := func(c string) ([]string, error) {
		if _, err := io.WriteString(rw, c+"\r"); err != nil {
			return nil, &networkError{netUnreachable, err}
		}
		timer := time.NewTimer(step)
		defer timer.Stop()
		var out []string
		for {
			select {
			case <-ctx.Done():
				return nil, &networkError{netUnreachable, ctx.Err()}
			case <-timer.C:
				return nil, &networkError{netUnreachable, fmt.Errorf("%s : pas de réponse", c)}
			case l, ok := <-lines:
				switch {
				case !ok:
					return nil, &networkError{netUnreachable, fmt.Errorf("%s : liaison fermée", c)}
				case l == "OK":
					return out, nil
				case l == "ERROR" || strings.HasPrefix(l, "+CME ERROR"):
					return out, errATError
				}
				out = append(out, l)
			}
		}
	}

	// Some phones refuse AT+BRSF=0; the indicators are still readable.
	if _, err := cmd("AT+BRSF=0"); err != nil && !errors.Is(err, errATError) {
		return s, err
	}
	desc, err := cmd("AT+CIND=?")
	if err != nil {
		return s, atFailed("AT+CIND=?", err)
	}
	names := indicatorNames(desc)
	vals, err := cmd("AT+CIND?")
	if err != nil {
		return s, atFailed("AT+CIND?", err)
	}
	ind := map[string]int{}
	for _, l := range vals {
		if rest, ok := strings.CutPrefix(l, "+CIND:"); ok {
			for i, v := range strings.Split(rest, ",") {
				if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && i < len(names) {
					ind[names[i]] = n
				}
			}
		}
	}
	if ind["call"] != 0 || ind["callsetup"] != 0 || ind["callheld"] != 0 {
		return networkState{}, errCallActive
	}
	if _, ok := ind["service"]; !ok {
		return s, &networkError{netUnreachable, errors.New("indicateur service absent")}
	}
	s.Service = ind["service"] != 0
	s.Roaming = ind["roam"] != 0
	if s.Service {
		s.Signal = min(max(ind["signal"], 0), 5)
	}
	if b, ok := ind["battchg"]; ok {
		pct := min(max(b, 0), 5) * 20
		s.Battery = &pct
	}
	id, _ := ctx.Value(identityKey{}).(*phoneIdentity)
	if id != nil {
		// Optional too: many Android phones answer an empty list.
		nums, err := cmd("AT+CNUM")
		if err != nil && !errors.Is(err, errATError) {
			return s, err
		}
		id.number = ownNumber(nums)
	}
	if !s.Service {
		return s, nil
	}
	// The operator is optional: a phone that refuses it keeps the state.
	if _, err := cmd("AT+COPS=3,0"); err != nil && !errors.Is(err, errATError) {
		return s, err
	}
	ops, err := cmd("AT+COPS?")
	if err != nil && !errors.Is(err, errATError) {
		return s, err
	}
	for _, l := range ops {
		if rest, ok := strings.CutPrefix(l, "+COPS:"); ok {
			if _, name, ok := strings.Cut(rest, `"`); ok {
				s.Operator = cleanOperator(strings.TrimSuffix(name, `"`))
			}
		}
	}
	if id != nil {
		// The numeric operator (MCC+MNC) gives the country of the network;
		// optional, so a failure keeps the state read.
		if _, err := cmd("AT+COPS=3,2"); err == nil {
			if ops, err := cmd("AT+COPS?"); err == nil {
				id.mcc = networkMCC(ops)
			}
		}
	}
	return s, nil
}

var errATError = errors.New("ERROR")

// phoneIdentity is what bsms setup alone asks atReadNetwork: the number of
// the phone (AT+CNUM), for its closing hint, and the country code of the
// network (MCC), to offer the country setting. Neither is ever logged, nor
// part of networkState.
type phoneIdentity struct {
	number string
	mcc    string
}

type identityKey struct{}

func withIdentity(ctx context.Context, id *phoneIdentity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

var copsNumRe = regexp.MustCompile(`^\+COPS:\s*\d+\s*,\s*2\s*,\s*"(\d{3})\d{2,3}"`)

// networkMCC reads the MCC of +COPS: mode,2,"54601"[,act].
func networkMCC(lines []string) string {
	for _, l := range lines {
		if m := copsNumRe.FindStringSubmatch(l); m != nil {
			return m[1]
		}
	}
	return ""
}

var cnumRe = regexp.MustCompile(`^\+CNUM:\s*(?:"[^"]*"|[^,]*),\s*"([^"]*)"\s*,\s*(\d+)`)

// ownNumber reads the first number of +CNUM: [alpha],"number",type; type
// 145 is international. Anything else than digits gives "".
func ownNumber(lines []string) string {
	for _, l := range lines {
		m := cnumRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		n := strings.TrimPrefix(m[1], "+")
		if len(n) < 3 || len(n) > 20 || strings.Trim(n, "0123456789") != "" {
			continue
		}
		if strings.HasPrefix(m[1], "+") || m[2] == "145" {
			n = "+" + n
		}
		return n
	}
	return ""
}

func atFailed(cmd string, err error) error {
	if errors.Is(err, errATError) {
		return &networkError{netRefused, fmt.Errorf("%s : refusé", cmd)}
	}
	return err
}

// indicatorNames lists the names of +CIND: ("service",(0,1)),… in order.
func indicatorNames(lines []string) []string {
	var names []string
	for _, l := range lines {
		if rest, ok := strings.CutPrefix(l, "+CIND:"); ok {
			for _, m := range cindNameRe.FindAllStringSubmatch(rest, -1) {
				names = append(names, strings.ToLower(m[1]))
			}
		}
	}
	return names
}

// cleanOperator keeps the printable characters, at most maxOperator.
func cleanOperator(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxOperator {
		s = string(r[:maxOperator])
	}
	return s
}

// splitATLines splits on CR or LF.
func splitATLines(data []byte, atEOF bool) (int, []byte, error) {
	for i, b := range data {
		if b == '\r' || b == '\n' {
			return i + 1, data[:i], nil
		}
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}
