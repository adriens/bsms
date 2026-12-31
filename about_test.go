package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestVersionAndAbout(t *testing.T) {
	defer func(v string) { version = v }(version)
	version = "v1.2.3"

	out, _, code := runCLI(t, &fakePhone{}, nil, "version")
	if code != 0 || !strings.HasPrefix(out, "bsms 1.2.3\n") {
		t.Errorf("version : code %d, %q", code, out)
	}
	for _, want := range []string{repoURL, "\nversion         1.2.3\n", "\ncompilateur     gc\n", "\nplateforme      "} {
		if !strings.Contains(out, want) {
			t.Errorf("version : %q absent de %q", want, out)
		}
	}
	out, _, _ = runCLI(t, &fakePhone{}, nil, "version", "--json")
	if m := decode(t, out); m["version"] != "1.2.3" || m["compiler"] != "gc" || m["os"] == "" {
		t.Errorf("version --json : %v", m)
	}

	out, _, code = runCLI(t, &fakePhone{}, nil, "about")
	for _, want := range []string{"v1.2.3", "github.com/adriens/bsms", "adriens/tap/bsms", "rastadidi/bsms"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("about : code %d, %q absent de %q", code, want, out)
		}
	}
	out, _, _ = runCLI(t, &fakePhone{}, nil, "about", "--json")
	if m := decode(t, out); m["version"] != "1.2.3" || m["repository"] != repoURL || m["go"] == "" {
		t.Errorf("about --json : %v", m)
	}

	version = ""
	out, _, _ = runCLI(t, &fakePhone{}, nil, "about")
	if !strings.Contains(out, " dev ") || strings.Contains(out, "vdev") {
		t.Errorf("about sans version : %q", out)
	}
}

func TestAboutAnim(t *testing.T) {
	var m tea.Model = newAboutAnim("1.2.3")
	if s := m.(aboutAnim).scene(); !strings.Contains(s, "◖ v1.2.3 ◗") || !strings.Contains(s, "envoi") {
		t.Errorf("départ : %q", s)
	}
	m, _ = m.Update(tea.BackgroundColorMsg{})
	var cmd tea.Cmd
	for i := 0; i < animTravel; i++ {
		m, cmd = m.Update(animTickMsg{})
	}
	if s := m.(aboutAnim).scene(); !strings.Contains(s, "livré") || cmd == nil {
		t.Errorf("arrivée : %q", s)
	}
	for i := 0; i < animHold; i++ {
		m, _ = m.Update(animTickMsg{})
	}
	if !m.(aboutAnim).done || m.View().Content != "" {
		t.Error("l'animation ne se termine pas")
	}

	m, _ = newAboutAnim("1.2.3").Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if !m.(aboutAnim).done {
		t.Error("une touche ne saute pas l'animation")
	}
}
