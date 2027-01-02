package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// audioStack is the audio server of the session (research R9): it may hold
// the hands-free profile that bsms needs to read the network.
type audioStack struct {
	Server         string `json:"server,omitempty"`
	ServerVersion  string `json:"server_version,omitempty"`
	Manager        string `json:"manager,omitempty"`
	ManagerVersion string `json:"manager_version,omitempty"`
	// Handsfree is "free" or "reserved", from the last network reading.
	Handsfree string `json:"handsfree,omitempty"`
}

const (
	handsfreeFree     = "free"
	handsfreeReserved = "reserved"

	wireplumberConfName = "51-bsms-reseau.conf"
	// wireplumberConf takes hfp_hf out of the default roles of PipeWire
	// (research R10): the computer is no longer a hands-free kit.
	wireplumberConf = `# Écrit par bsms setup : le poste n'est plus kit mains-libres, bsms lit le réseau du téléphone.
# Supprimer ce fichier puis « systemctl --user restart wireplumber » pour revenir en arrière.
monitor.bluez.properties = {
  bluez5.roles = [ a2dp_sink a2dp_source bap_sink bap_source hfp_ag ]
}
`
	audioReconnect = 15 * time.Second
)

// audioSettle is the wait before asking for the connection again after the
// restart of WirePlumber; tests shorten it.
var audioSettle = 2 * time.Second

// audioProcs are the processes looked for, by their comm, with their name
// and role: server or session manager.
var audioProcs = []struct {
	comm, name string
	manager    bool
}{
	{"pipewire", "PipeWire", false},
	{"pulseaudio", "PulseAudio", false},
	{"wireplumber", "WirePlumber", true},
	{"pipewire-media-session", "pipewire-media-session", true},
}

// readAudio finds the audio server and its session manager among the
// processes, and asks their versions in parallel.
func readAudio(ctx context.Context) audioStack {
	entries, _ := os.ReadDir(probes.procRoot)
	found := map[string]string{} // comm → executable
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		dir := filepath.Join(probes.procRoot, e.Name())
		raw, err := os.ReadFile(filepath.Join(dir, "comm"))
		if err != nil {
			continue
		}
		comm := strings.TrimSpace(string(raw))
		for _, p := range audioProcs {
			if p.comm == comm && found[comm] == "" {
				exe, err := os.Readlink(filepath.Join(dir, "exe"))
				if err != nil {
					exe, _ = exec.LookPath(comm)
				}
				found[comm] = cmpOr(exe, "-")
			}
		}
	}
	var a audioStack
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, p := range audioProcs {
		exe := found[p.comm]
		if exe == "" {
			continue
		}
		name, version := &a.Server, &a.ServerVersion
		if p.manager {
			name, version = &a.Manager, &a.ManagerVersion
		}
		if *name != "" {
			continue
		}
		*name = p.name
		if exe == "-" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			v := audioVersion(ctx, exe)
			mu.Lock()
			*version = v
			mu.Unlock()
		}()
	}
	wg.Wait()
	return a
}

var linkedRe = regexp.MustCompile(`(?i)linked with \S+ ([0-9]+(\.[0-9]+)*)`)

// audioVersion runs "<bin> --version" for at most 300 ms: PipeWire and
// WirePlumber print their path first, then « Linked with libpipewire 1.6.2 ».
func audioVersion(ctx context.Context, bin string) string {
	ctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return ""
	}
	if m := linkedRe.FindStringSubmatch(string(out)); m != nil {
		return m[1]
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "/") {
			continue
		}
		if m := versionRe.FindAllString(l, -1); len(m) > 0 {
			return m[len(m)-1]
		}
	}
	return ""
}

// atLeast compares dotted versions: atLeast("0.5.13", 0, 5) is true.
func atLeast(version string, want ...int) bool {
	parts := strings.Split(version, ".")
	for i, w := range want {
		if i >= len(parts) {
			return false
		}
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return false
		}
		if n != w {
			return n > w
		}
	}
	return true
}

// wireplumberConfDir is where the user configuration of WirePlumber goes.
func wireplumberConfDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "wireplumber", "wireplumber.conf.d"), nil
}

// userRoles reports whether a user configuration already sets the Bluetooth
// roles: it is the user's choice, bsms never overrides it (research R10).
// The file bsms writes is not the user's.
func userRoles(dir string) bool {
	files, _ := filepath.Glob(filepath.Join(dir, "*.conf"))
	files = append(files, filepath.Join(filepath.Dir(dir), "wireplumber.conf"))
	for _, f := range files {
		if filepath.Base(f) == wireplumberConfName {
			continue
		}
		raw, err := os.ReadFile(f)
		if err == nil && strings.Contains(string(raw), "bluez5.roles") {
			return true
		}
	}
	return false
}

// canFreeHandsfree tells whether bsms setup may offer to free the hands-free
// profile, or why not (research R10).
func canFreeHandsfree(a audioStack) (dir string, why error) {
	if a.Manager != "WirePlumber" || !atLeast(a.ManagerVersion, 0, 5) {
		return "", errors.New("libération automatique prévue pour WirePlumber 0.5 ou plus récent")
	}
	dir, err := wireplumberConfDir()
	if err != nil {
		return "", err
	}
	if userRoles(dir) {
		return "", errors.New("ta configuration de WirePlumber fixe déjà bluez5.roles : retire hfp_hf de ces rôles")
	}
	if probes.userSystemd == nil || !probes.userSystemd() {
		return "", errors.New("systemctl --user indisponible : relance WirePlumber après avoir retiré hfp_hf des rôles")
	}
	return dir, nil
}

// freeHandsfree writes the WirePlumber configuration then restarts it: the
// phone disconnects for a few seconds.
func freeHandsfree(ctx context.Context, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, wireplumberConfName)
	if err := os.WriteFile(path, []byte(wireplumberConf), 0o644); err != nil {
		return "", err
	}
	return path, probes.restartAudio(ctx)
}

// hasUserSystemd reports whether systemctl --user can reach a user manager.
func hasUserSystemd() bool {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	return os.Getenv("XDG_RUNTIME_DIR") != "" || os.Getenv("DBUS_SESSION_BUS_ADDRESS") != ""
}

func restartWireplumber(ctx context.Context) error {
	out, err := exec.CommandContext(ctx, "systemctl", "--user", "restart", "wireplumber").CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return errors.New(msg)
		}
	}
	return err
}

// enableServeUnit starts bsms serve now and at each login (bsms setup
// --service), at user level only.
func enableServeUnit(ctx context.Context) error {
	out, err := exec.CommandContext(ctx, "systemctl", "--user", "enable", "--now", setupServeUnit).CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return errors.New(msg)
		}
	}
	return err
}

// enableLinger keeps the user's systemd manager running without a session,
// from boot on (loginctl enable-linger, allowed to oneself by polkit on most
// distributions).
func enableLinger(ctx context.Context) error {
	out, err := exec.CommandContext(ctx, "loginctl", "enable-linger").CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return errors.New(msg)
		}
	}
	return err
}
