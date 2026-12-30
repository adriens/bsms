package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"charm.land/fang/v2"
)

type fakePhone struct {
	devices    []device
	devicesErr error
	openErr    error
	folders    []string
	sendErr    error

	opened  int
	sent    []string // number + "|" + text
	verbose io.Writer
}

func (f *fakePhone) Devices(context.Context) ([]device, error) { return f.devices, f.devicesErr }

func (f *fakePhone) Open(context.Context, string) (session, error) {
	f.opened++
	if f.openErr != nil {
		return nil, f.openErr
	}
	return fakeSession{f}, nil
}

type fakeSession struct{ f *fakePhone }

func (s fakeSession) Folders(context.Context) ([]string, error) { return s.f.folders, nil }
func (s fakeSession) Close()                                    {}
func (s fakeSession) Send(_ context.Context, number, text string) error {
	s.f.sent = append(s.f.sent, number+"|"+text)
	return s.f.sendErr
}

var onePhone = []device{{Address: "AA:BB:CC:DD:EE:FF", Name: "Pixel", Connected: true}}

// runCLI runs bsms like main does, with a fake phone. A nil stdin is an
// empty pipe.
func runCLI(t *testing.T, f *fakePhone, stdin io.Reader, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	t.Setenv("BSMS_DEVICE", "")
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	var out, errOut bytes.Buffer
	opts := &options{json: wantsJSON(args)}
	root := newRootCmd(func(w io.Writer) phone { f.verbose = w; return f }, opts, stdin, &out, &errOut)
	root.SetArgs(args)
	err := fang.Execute(context.Background(), root, fang.WithErrorHandler(errorHandler(opts, &out, &errOut)))
	return out.String(), errOut.String(), exitCode(err)
}

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("JSON invalide %q : %v", s, err)
	}
	return m
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"bogus"},
		{"send", "--bogus", "+687123456", "x"},
		{"send"},
		{"send", "+687123456", "a", "b"},
		{"check", "extra"},
		{"devices", "extra"},
	} {
		f := &fakePhone{devices: onePhone}
		if _, _, code := runCLI(t, f, nil, args...); code != 2 {
			t.Errorf("%q : code %d, attendu 2", args, code)
		}
		if f.opened != 0 {
			t.Errorf("%q : téléphone ouvert", args)
		}
	}
}

func TestUsageErrorJSON(t *testing.T) {
	for _, args := range [][]string{
		{"send", "--bogus", "--json"},
		{"--json", "bogus"},
		{"send", "12+34", "x", "--json"},
	} {
		out, errOut, code := runCLI(t, &fakePhone{}, nil, args...)
		if code != 2 || errOut != "" {
			t.Errorf("%q : code %d, stderr %q", args, code, errOut)
		}
		if m := decode(t, out); m["code"] != 2.0 || m["error"] == "" {
			t.Errorf("%q : %v", args, m)
		}
	}
}

func TestVerboseWriter(t *testing.T) {
	f := &fakePhone{devices: onePhone}
	runCLI(t, f, nil, "devices")
	if f.verbose != nil {
		t.Error("writer verbose sans --verbose")
	}
	_, errOut, _ := runCLI(t, f, nil, "check", "--verbose")
	if f.verbose == nil || !strings.Contains(errOut, "téléphone choisi : AA:BB:CC:DD:EE:FF") {
		t.Errorf("--verbose : writer %v, stderr %q", f.verbose, errOut)
	}
}

func TestSend(t *testing.T) {
	tests := []struct {
		name  string
		stdin io.Reader
		args  []string
		sent  string
	}{
		{"argument", nil, []string{"send", "06 12.34-56.78", "hello"}, "0612345678|hello"},
		{"options after args", nil, []string{"send", "+687123456", "hello", "--timeout", "5s"}, "+687123456|hello"},
		{"double dash", nil, []string{"send", "+687123456", "--", "-1 °C"}, "+687123456|-1 °C"},
		{"pipe", strings.NewReader("up 3 days\n"), []string{"send", "+687123456"}, "+687123456|up 3 days"},
		{"dash", strings.NewReader("a\nb"), []string{"send", "+687123456", "-"}, "+687123456|a\r\nb"},
	}
	for _, tt := range tests {
		f := &fakePhone{devices: onePhone}
		out, _, code := runCLI(t, f, tt.stdin, tt.args...)
		if code != 0 || len(f.sent) != 1 || f.sent[0] != tt.sent {
			t.Errorf("%s : code %d, envoyé %q", tt.name, code, f.sent)
		}
		if !strings.Contains(out, "accepté par le téléphone") || strings.Contains(out, "\x1b[") {
			t.Errorf("%s : stdout %q", tt.name, out)
		}
	}
}

func TestSendRejectedBeforePhone(t *testing.T) {
	tests := []struct {
		name  string
		stdin io.Reader
		args  []string
		msg   string
	}{
		{"empty stdin", nil, []string{"send", "+687123456"}, "texte vide"},
		{"invalid number", nil, []string{"send", "12+34", "x"}, "numéro invalide"},
		{"too long", nil, []string{"send", "+687123456", strings.Repeat("a", 460)}, "texte trop long : 4 SMS (maximum 3)"},
	}
	for _, tt := range tests {
		f := &fakePhone{devices: onePhone}
		_, errOut, code := runCLI(t, f, tt.stdin, tt.args...)
		if code != 2 || f.opened != 0 || !strings.Contains(errOut, tt.msg) {
			t.Errorf("%s : code %d, ouvert %d, stderr %q", tt.name, code, f.opened, errOut)
		}
	}
}

func TestSendOutcomes(t *testing.T) {
	for _, tt := range []struct {
		err    error
		code   int
		result string
	}{
		{errUnknown, 3, "unknown"},
		{errRefused, 1, "refused"},
	} {
		f := &fakePhone{devices: onePhone, sendErr: tt.err}
		if _, _, code := runCLI(t, f, nil, "send", "+687123456", "x"); code != tt.code {
			t.Errorf("%v : code %d", tt.err, code)
		}
		out, _, code := runCLI(t, f, nil, "send", "+687123456", "x", "--json")
		m := decode(t, out)
		if code != tt.code || m["result"] != tt.result || m["code"] != float64(tt.code) ||
			m["device"] != "AA:BB:CC:DD:EE:FF" || m["number"] != "+687123456" || m["segments"] != 1.0 {
			t.Errorf("%v : code %d, JSON %v", tt.err, code, m)
		}
	}
}

func TestSendDryRun(t *testing.T) {
	f := &fakePhone{}
	out, _, code := runCLI(t, f, nil, "send", "--dry-run", "+687123456", "hello")
	if code != 0 || out != bmessage("+687123456", "hello") || f.opened != 0 {
		t.Errorf("code %d, ouvert %d, stdout %q", code, f.opened, out)
	}
	out, _, _ = runCLI(t, f, nil, "send", "--dry-run", "--json", "+687123456", "hello")
	m := decode(t, out)
	if m["dry_run"] != true || m["encoding"] != "gsm7" || m["bmessage"] != bmessage("+687123456", "hello") {
		t.Errorf("JSON %v", m)
	}
}

func TestSendJSON(t *testing.T) {
	out, errOut, code := runCLI(t, &fakePhone{devices: onePhone}, nil, "send", "--json", "+687123456", "hello")
	want := `{"result":"accepted","device":"AA:BB:CC:DD:EE:FF","number":"+687123456","encoding":"gsm7","segments":1}` + "\n"
	if code != 0 || out != want || errOut != "" {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestSendWarning(t *testing.T) {
	_, errOut, code := runCLI(t, &fakePhone{devices: onePhone}, nil, "send", "+687123456", strings.Repeat("ê", 71))
	if code != 0 || !strings.Contains(errOut, "avertissement : texte de 2 SMS (ucs2), découpé par le téléphone") {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
}

func TestCheck(t *testing.T) {
	f := &fakePhone{devices: onePhone, folders: []string{"inbox", "outbox"}}
	out, _, code := runCLI(t, f, nil, "check")
	if code != 0 || out != "AA:BB:CC:DD:EE:FF : accès aux messages OK (dossiers : inbox, outbox)\n" {
		t.Errorf("code %d, stdout %q", code, out)
	}
	out, _, _ = runCLI(t, f, nil, "check", "--json")
	if out != `{"device":"AA:BB:CC:DD:EE:FF","folders":["inbox","outbox"]}`+"\n" {
		t.Errorf("JSON %q", out)
	}
	two := append([]device{{Address: "00:11:22:33:44:55"}}, onePhone...)
	for name, f := range map[string]*fakePhone{
		"none":        {},
		"two":         {devices: two},
		"open failed": {devices: onePhone, openErr: errors.New("refus")},
	} {
		if _, errOut, code := runCLI(t, f, nil, "check"); code != 1 || errOut == "" {
			t.Errorf("%s : code %d, stderr %q", name, code, errOut)
		}
	}
	if _, _, code := runCLI(t, &fakePhone{devices: two}, nil, "check", "--device", "00:11:22:33:44:55"); code != 0 {
		t.Errorf("--device : code %d", code)
	}
}

func TestDevices(t *testing.T) {
	f := &fakePhone{devices: []device{
		{Address: "00:11:22:33:44:55", Name: "Vieux"},
		{Address: "AA:BB:CC:DD:EE:FF", Name: "Pixel", Connected: true},
	}}
	out, _, code := runCLI(t, f, nil, "devices")
	want := "00:11:22:33:44:55\tVieux\tdéconnecté\nAA:BB:CC:DD:EE:FF\tPixel\tconnecté\n"
	if code != 0 || out != want {
		t.Errorf("code %d, stdout %q", code, out)
	}
	out, _, _ = runCLI(t, f, nil, "devices", "--json")
	if !strings.HasPrefix(out, `{"devices":[{"address":"00:11:22:33:44:55","name":"Vieux","connected":false},`) {
		t.Errorf("JSON %q", out)
	}
	out, _, code = runCLI(t, &fakePhone{}, nil, "devices", "--json")
	if m := decode(t, out); code != 1 || m["error"] != "aucun téléphone appairé compatible" {
		t.Errorf("aucun : code %d, %v", code, m)
	}
}
