package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeProcs makes a fake /proc with the given processes; each executable
// prints its path then a version line, like PipeWire does.
func fakeProcs(t *testing.T, procs map[string]string) {
	t.Helper()
	dir := t.TempDir()
	probes.procRoot = dir
	pid := 100
	for comm, version := range procs {
		pid++
		bin := filepath.Join(dir, comm+"-bin")
		script := "#!/bin/sh\necho " + bin + "\necho 'Linked with lib" + comm + " " + version + "'\n"
		if comm == "pulseaudio" {
			script = "#!/bin/sh\necho 'pulseaudio " + version + "'\n"
		}
		if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, strconv.Itoa(pid))
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "comm"), []byte(comm+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(bin, filepath.Join(p, "exe")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadAudio(t *testing.T) {
	newTestEnv(t) // fake probes, restored at the end
	for _, c := range []struct {
		procs map[string]string
		want  audioStack
		row   string
	}{
		{map[string]string{"pipewire": "1.6.2", "wireplumber": "0.5.13", "bash": "5.2"},
			audioStack{Server: "PipeWire", ServerVersion: "1.6.2", Manager: "WirePlumber", ManagerVersion: "0.5.13"},
			"PipeWire 1.6.2 · WirePlumber 0.5.13"},
		{map[string]string{"pulseaudio": "17.0"}, audioStack{Server: "PulseAudio", ServerVersion: "17.0"}, "PulseAudio 17.0"},
		{map[string]string{"pipewire": "0.3.48", "pipewire-media-session": "0.3.48"},
			audioStack{Server: "PipeWire", ServerVersion: "0.3.48", Manager: "pipewire-media-session", ManagerVersion: "0.3.48"},
			"PipeWire 0.3.48 · pipewire-media-session 0.3.48"},
		{nil, audioStack{}, "aucun serveur audio"},
	} {
		fakeProcs(t, c.procs)
		got := readAudio(context.Background())
		if got != c.want {
			t.Errorf("%v : %+v, attendu %+v", c.procs, got, c.want)
		}
		if row := audioRow(got); row != c.row {
			t.Errorf("%v : ligne %q, attendu %q", c.procs, row, c.row)
		}
	}
	a := audioStack{Server: "PipeWire", ServerVersion: "1.6.2", Manager: "WirePlumber", ManagerVersion: "0.5.13", Handsfree: handsfreeReserved}
	if row := audioRow(a); row != "PipeWire 1.6.2 · WirePlumber 0.5.13 · mains-libres réservé" {
		t.Errorf("réservé : %q", row)
	}
}

// about shows the audio stack and whether the last reading found the
// hands-free profile free, in its row and in --json.
func TestAboutAudio(t *testing.T) {
	e := newTestEnv(t)
	fakeProcs(t, map[string]string{"pipewire": "1.6.2", "wireplumber": "0.5.13"})
	st := e.open()
	e.clock.t = time.Now()
	if _, err := st.record(event{Event: "network_state", Network: &networkState{Service: true, Signal: 4, At: instant{e.clock.now()}}}); err != nil {
		t.Fatal(err)
	}
	f := &fakePhone{}
	out := e.mustRun(f, nil, "about")
	if !strings.Contains(out, "audio      PipeWire 1.6.2 · WirePlumber 0.5.13") {
		t.Errorf("ligne audio :\n%s", out)
	}
	if a := part2map(t, decode(t, e.mustRun(f, nil, "about", "--json")), "audio"); a["handsfree"] != handsfreeFree {
		t.Errorf("audio : %v", a)
	}
	if _, err := st.record(event{Event: "network_unavailable", Cause: netReserved}); err != nil {
		t.Fatal(err)
	}
	a := part2map(t, decode(t, e.mustRun(f, nil, "about", "--json")), "audio")
	if a["server"] != "PipeWire" || a["server_version"] != "1.6.2" || a["manager"] != "WirePlumber" ||
		a["manager_version"] != "0.5.13" || a["handsfree"] != handsfreeReserved {
		t.Errorf("audio : %v", a)
	}
}
