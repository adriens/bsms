package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const cindTest = `+CIND: ("call",(0,1)),("callsetup",(0-3)),("service",(0-1)),("signal",(0-5)),("roam",(0,1)),` +
	`("battchg",(0-5)),("callheld",(0-2))`

// atPhone answers the AT commands with the script; "CMD#2" answers the
// second CMD only. A command without answer is never answered (timeout). It returns the commands received.
func atPhone(t *testing.T, script map[string]string) (net.Conn, func() []string) {
	t.Helper()
	pc, phone := net.Pipe()
	var (
		mu   sync.Mutex
		cmds []string
	)
	go func() {
		r := bufio.NewReader(phone)
		seen := map[string]int{}
		for {
			cmd, err := r.ReadString('\r')
			if err != nil {
				return
			}
			cmd = strings.TrimSpace(cmd)
			mu.Lock()
			cmds = append(cmds, cmd)
			mu.Unlock()
			seen[cmd]++
			resp, ok := script[fmt.Sprintf("%s#%d", cmd, seen[cmd])]
			if !ok {
				resp, ok = script[cmd]
			}
			if ok {
				if _, err := phone.Write([]byte(resp)); err != nil {
					return
				}
			}
		}
	}()
	t.Cleanup(func() { pc.Close(); phone.Close() })
	return pc, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(cmds)
	}
}

func atScript(cind, cops string) map[string]string {
	return map[string]string{
		"AT+BRSF=0":   "\r\n+BRSF: 871\r\n\r\nOK\r\n",
		"AT+CIND=?":   "\r\n" + cindTest + "\r\n\r\nOK\r\n",
		"AT+CIND?":    "\r\n+CIND: " + cind + "\r\n\r\nOK\r\n",
		"AT+COPS=3,0": "\r\nOK\r\n",
		"AT+COPS?":    cops,
	}
}

func TestATReadNetwork(t *testing.T) {
	conn, cmds := atPhone(t, atScript("0,0,1,4,1,3,0", "\r\n+COPS: 0,0,\"Démo Télécom\"\r\n\r\nOK\r\n"))
	s, err := atReadNetwork(context.Background(), conn, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Service || s.Signal != 4 || !s.Roaming || s.Operator != "Démo Télécom" || s.Battery == nil || *s.Battery != 60 {
		t.Fatalf("état : %+v", s)
	}
	want := []string{"AT+BRSF=0", "AT+CIND=?", "AT+CIND?", "AT+COPS=3,0", "AT+COPS?"}
	if got := cmds(); !slices.Equal(got, want) {
		t.Errorf("commandes : %v", got)
	}
}

func TestATNeverServiceLevel(t *testing.T) {
	conn, cmds := atPhone(t, atScript("0,0,0,3,0,2,0", "\r\nERROR\r\n"))
	s, err := atReadNetwork(context.Background(), conn, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if s.Service || s.Signal != 0 || s.Operator != "" {
		t.Errorf("sans service : %+v", s)
	}
	for _, c := range cmds() {
		if strings.HasPrefix(c, "AT+CMER") || strings.HasPrefix(c, "AT+BAC") || strings.HasPrefix(c, "AT+CHLD") {
			t.Errorf("commande interdite : %s", c)
		}
	}
}

func TestATCallInProgress(t *testing.T) {
	for _, cind := range []string{"1,0,1,4,0,3,0", "0,1,1,4,0,3,0", "0,0,1,4,0,3,1"} {
		conn, cmds := atPhone(t, atScript(cind, "\r\n+COPS: 0,0,\"X\"\r\n\r\nOK\r\n"))
		_, err := atReadNetwork(context.Background(), conn, time.Second)
		if !errors.Is(err, errCallActive) {
			t.Errorf("%s : %v", cind, err)
		}
		if slices.Contains(cmds(), "AT+COPS?") {
			t.Errorf("%s : lecture poursuivie pendant un appel", cind)
		}
	}
}

func TestATTimeout(t *testing.T) {
	script := atScript("0,0,1,4,0,3,0", "")
	delete(script, "AT+CIND?")
	conn, _ := atPhone(t, script)
	start := time.Now()
	_, err := atReadNetwork(context.Background(), conn, 50*time.Millisecond)
	if networkCause(err) != netUnreachable || time.Since(start) > time.Second {
		t.Errorf("délai : %v en %s", err, time.Since(start))
	}
}

func TestATOperatorCleaned(t *testing.T) {
	long := strings.Repeat("Ô", 40)
	conn, _ := atPhone(t, atScript("0,0,1,9,0,7,0", "\r\n+COPS: 0,0,\"\x07"+long+"\"\r\n\r\nOK\r\n"))
	s, err := atReadNetwork(context.Background(), conn, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if s.Operator != strings.Repeat("Ô", 32) || s.Signal != 5 || *s.Battery != 100 {
		t.Errorf("bornes : %+v", s)
	}
}

func TestATOwnNumber(t *testing.T) {
	for _, c := range []struct{ resp, want string }{
		{"\r\n+CNUM: ,\"+687000009\",145,,4\r\n\r\nOK\r\n", "+687000009"},
		{"\r\n+CNUM: \"Moi\",\"687000009\",145\r\n\r\nOK\r\n", "+687000009"},
		{"\r\n+CNUM: ,\"0612345678\",129\r\n\r\nOK\r\n", "0612345678"},
		{"\r\nOK\r\n", ""},
		{"\r\nERROR\r\n", ""},
		{"\r\n+CNUM: ,\"abc\",129\r\n\r\nOK\r\n", ""},
	} {
		script := atScript("0,0,1,4,0,3,0", "\r\n+COPS: 0,0,\"X\"\r\n\r\nOK\r\n")
		script["AT+CNUM"] = c.resp
		conn, _ := atPhone(t, script)
		var id phoneIdentity
		s, err := atReadNetwork(withIdentity(context.Background(), &id), conn, time.Second)
		if err != nil || id.number != c.want || s.Operator != "X" {
			t.Errorf("%q : %q, %+v, %v", c.resp, id.number, s, err)
		}
	}
}

func TestATNetworkMCC(t *testing.T) {
	for _, c := range []struct{ setFmt, resp, want string }{
		{"\r\nOK\r\n", "\r\n+COPS: 0,2,\"54601\",7\r\n\r\nOK\r\n", "546"},
		{"\r\nOK\r\n", "\r\n+COPS: 0,2,\"310260\"\r\n\r\nOK\r\n", "310"},
		{"\r\nOK\r\n", "\r\n+COPS: 0,0,\"X\"\r\n\r\nOK\r\n", ""},
		{"\r\nERROR\r\n", "", ""},
		{"\r\nOK\r\n", "", ""}, // no answer: the state stays
	} {
		script := atScript("0,0,1,4,0,3,0", "\r\n+COPS: 0,0,\"X\"\r\n\r\nOK\r\n")
		script["AT+CNUM"] = "\r\nOK\r\n"
		script["AT+COPS=3,2"] = c.setFmt
		script["AT+COPS?#2"] = c.resp
		conn, _ := atPhone(t, script)
		var id phoneIdentity
		s, err := atReadNetwork(withIdentity(context.Background(), &id), conn, 100*time.Millisecond)
		if err != nil || id.mcc != c.want || s.Operator != "X" {
			t.Errorf("%q : %q, %+v, %v", c.resp, id.mcc, s, err)
		}
	}
	conn, cmds := atPhone(t, atScript("0,0,1,4,0,3,0", "\r\n+COPS: 0,0,\"X\"\r\n\r\nOK\r\n"))
	if _, err := atReadNetwork(context.Background(), conn, time.Second); err != nil || slices.Contains(cmds(), "AT+COPS=3,2") {
		t.Errorf("MCC lu sans demande : %v %v", cmds(), err)
	}
}
