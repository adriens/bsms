package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"
)

const (
	repoURL    = "https://github.com/adriens/bsms"
	tagline    = "Un PC Linux, un téléphone : ta passerelle SMS."
	subline    = "Pur Go · Bluetooth · API compatible SMS Gateway"
	brewCask   = "adriens/tap/bsms"
	dockerRepo = "rastadidi/bsms"
	licenseID  = "AGPL-3.0-only"
	// licenseNote is the AGPL "appropriate legal notice" shown by about.
	licenseNote = licenseID + " · © adriens · sans garantie"
	// interfacesNote lists the ways to use bsms, with the subcommands of the TUI and the API.
	interfacesNote = "cli · tui (console) · api + web (serve)"
)

// interfaces are the ways to use bsms, in the JSON of about.
var interfaces = []string{"cli", "tui", "api", "web"}

var logo = []string{
	"█▄▄ █▀ █▀▄▀█ █▀",
	"█▄█ ▄█ █ ▀ █ ▄█",
}

// aboutLogo draws the b as the Bluetooth rune (ᛒ), in its first three
// cells, for bsms about where there is room for four lines; it has the
// width of logo.
var aboutLogo = []string{
	" ┃╲            ",
	"╲┃╱ █▀ █▀▄▀█ █▀",
	"╱┃╲ ▄█ █ ▀ █ ▄█",
	" ┃╱            ",
}

// buildInfo describes the running binary.
type buildInfo struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	Commit     string `json:"commit,omitempty"`
	Date       string `json:"date,omitempty"`
	Revision   string `json:"revision,omitempty"`
	CommitTime string `json:"commit_time,omitempty"`
	Modified   *bool  `json:"modified,omitempty"`
	BuiltBy    string `json:"built_by,omitempty"`
	Go         string `json:"go"`
	Compiler   string `json:"compiler"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	Repository string `json:"repository"`
	Homebrew   string `json:"homebrew"`
	Docker     string `json:"docker"`
	Masked     bool   `json:"masked,omitempty"` // --mask / BSMS_MASK (014)
}

// currentBuild reads the version set by -ldflags and the VCS data that the
// Go toolchain stamps in the binary.
func currentBuild() buildInfo {
	b := buildInfo{Name: "bsms", Version: displayVersion(version), BuiltBy: builtBy, Go: runtime.Version(),
		Compiler: runtime.Compiler, OS: runtime.GOOS, Arch: runtime.GOARCH, Repository: repoURL,
		Homebrew: brewCask, Docker: dockerRepo}
	if info, ok := debug.ReadBuildInfo(); ok {
		// go install module@v1.2.3 sets no -ldflags, but records the version.
		if version == "" && strings.HasPrefix(info.Main.Version, "v") {
			b.Version = displayVersion(info.Main.Version)
		}
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				b.Revision, b.Commit = s.Value, s.Value[:min(7, len(s.Value))]
			case "vcs.time":
				b.CommitTime, b.Date = s.Value, s.Value[:min(10, len(s.Value))]
			case "vcs.modified":
				modified := s.Value == "true"
				b.Modified = &modified
			}
		}
	}
	return b
}

func displayVersion(v string) string {
	if v == "" {
		return "dev"
	}
	return strings.TrimPrefix(v, "v")
}

// versionLabel prefixes a release number with "v" ("v0.8.0", but "dev").
func versionLabel(v string) string {
	if v == "dev" {
		return v
	}
	return "v" + v
}

const maskedNote = "masqué (--mask / BSMS_MASK)"

func newVersionCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "version",
		Short:   "Affiche la version de bsms",
		Example: "  bsms version\n  bsms version --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			b := currentBuild()
			b.Masked = a.opts.mask
			if a.opts.json {
				return printJSON(a.stdout, b)
			}
			_, err := fmt.Fprint(a.stdout, versionText(b))
			return err
		},
	}
}

// versionText lays out the build like goreleaser and other Go tools: name,
// description and link, then one aligned line per detail. The first line,
// "bsms 1.2.3", stays the one scripts read.
func versionText(b buildInfo) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s %s\n%s\n%s\n\n", b.Name, b.Version, tagline, b.Repository)
	tree := ""
	if b.Modified != nil {
		tree = map[bool]string{false: "propre", true: "modifié"}[*b.Modified]
	}
	for _, r := range [][2]string{
		{"version", b.Version},
		{"commit", b.Revision},
		{"arbre", tree},
		{"date du commit", b.CommitTime},
		{"construit par", b.BuiltBy},
		{"go", b.Go},
		{"compilateur", b.Compiler},
		{"plateforme", b.OS + "/" + b.Arch},
		{"affichage", map[bool]string{true: maskedNote}[b.Masked]},
	} {
		if r[1] != "" {
			fmt.Fprintf(&sb, "%-15s %s\n", r[0], r[1])
		}
	}
	return sb.String()
}

func newAboutCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "about",
		Short: "Présente bsms et son état : système, Bluetooth, téléphone, file, service",
		Long: "Présente bsms façon fastfetch : le logo, puis une ligne par information locale :\n" +
			"version et build, système (distribution et noyau), bureau et type de session, pile Bluetooth (BlueZ et adaptateur, obexd, bus D-Bus,\n" +
			"bibliothèque godbus), téléphone retenu (connecté, jauge de batterie si BlueZ la connaît) et son numéro,\n" +
			"réseau du téléphone (dernier relevé de bsms serve : opérateur, signal, itinérance),\n" +
			"audio (PipeWire ou PulseAudio, WirePlumber, profil mains-libres libre ou réservé),\n" +
			"base, file, SMS reçus, service bsms serve, journal, licence et liens.\n\n" +
			"Tout est lu localement, en moins d'une seconde : rien n'est envoyé, la commande ne\n" +
			"contacte ni le téléphone ni le réseau, ne crée ni ne modifie la base, et réussit même si\n" +
			"une information manque (« — » ou un conseil). Aucun texte de SMS ni numéro en clair : la\n" +
			"ligne numéro donne l'indicatif, le pays (ISO 3166-1 alpha-3) et le numéro du téléphone\n" +
			"masqué au format de son pays (+687 84.••.••, réglages phone.number et country). --mask\n" +
			"cache le téléphone et ce numéro (pas l'opérateur ni le pays) ; --json ajoute\n" +
			"une partie par domaine (available, reason) aux champs de bsms version.",
		Example: "  bsms about\n  bsms about --json\n  bsms about --mask\n  bsms about | cat",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			dbPath, _ := storePath()
			collect := func() snapshot {
				s := collectSnapshot(cmd.Context(), a.phone, a.opts.device, dbPath)
				s.Masked = a.opts.mask
				if s.Masked {
					s.Number.v.Number = ""
				}
				return s
			}
			if a.opts.json {
				return printJSON(a.stdout, collect())
			}
			var snap snapshot
			ready := make(chan struct{})
			go func() { snap = collect(); close(ready) }()
			color := isTerminal(a.stdout) && os.Getenv("TERM") != "dumb" && os.Getenv("NO_COLOR") == ""
			st := humanStyles(a.stdout)
			if color && tuiTerminal(a.stdin, a.stdout) {
				p := tea.NewProgram(newAboutAnim(currentBuild().Version, ready), tea.WithContext(cmd.Context()),
					tea.WithInput(a.stdin), tea.WithOutput(a.stdout))
				m, err := p.Run()
				if err != nil && cmd.Context().Err() == nil {
					return err
				}
				if am, ok := m.(aboutAnim); ok {
					st = newStyles(am.dark)
				}
			}
			<-ready
			printHuman(a.stdout, renderAbout(snap, termWidth(a.stdout), a.show(), st, color, time.Now()))
			if snap.Masked {
				printHuman(a.stdout, "affichage "+maskedNote)
			}
			return nil
		},
	}
}

const (
	animTrack = 34 // cells between the computer and the phone
	animMin   = 8  // frames shown at least (about 300 ms)
	animMax   = 25 // frames shown at most (1 s)
	animHold  = 3  // frames showing "livré" before the presentation
	animTick  = 40 * time.Millisecond
)

type animTickMsg struct{}

type animReadyMsg struct{}

// aboutAnim sends a bubble carrying the version from the computer to the
// phone over Bluetooth waves while the snapshot is collected, then shows it
// delivered once ready is closed: at least animMin frames, at most animMax
// (research R9). Any key skips it.
type aboutAnim struct {
	bubble  string
	ready   <-chan struct{}
	frame   int
	arrived int // frame of the arrival, 0 before
	isReady bool
	done    bool
	dark    bool // terminal background, reused by the presentation
}

func newAboutAnim(v string, ready <-chan struct{}) aboutAnim {
	return aboutAnim{bubble: "◖ " + versionLabel(v) + " ◗", ready: ready, dark: true}
}

func animTickCmd() tea.Cmd {
	return tea.Tick(animTick, func(time.Time) tea.Msg { return animTickMsg{} })
}

func (m aboutAnim) Init() tea.Cmd {
	cmds := []tea.Cmd{animTickCmd(), tea.RequestBackgroundColor}
	if m.ready != nil {
		ready := m.ready
		cmds = append(cmds, func() tea.Msg { <-ready; return animReadyMsg{} })
	}
	return tea.Batch(cmds...)
}

func (m aboutAnim) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
	case tea.KeyPressMsg:
		m.done = true
		return m, tea.Quit
	case animReadyMsg:
		m.isReady = true
	case animTickMsg:
		m.frame++
		if m.isReady && m.arrived == 0 && m.frame >= animMin {
			m.arrived = m.frame
		}
		if (m.arrived > 0 && m.frame >= m.arrived+animHold) || m.frame >= animMax {
			m.done = true
			return m, tea.Quit
		}
		return m, animTickCmd()
	}
	return m, nil
}

var (
	animPurple = lipgloss.Color("#6B50FF")
	animPink   = lipgloss.Color("#FF4FD8")

	// bluetoothBlue is the blue of the Bluetooth logo.
	bluetoothBlue = lipgloss.Color("#0082FC")
	animGreen     = lipgloss.Color("#02BF87")
	animGrey      = lipgloss.Color("#6C6C6C")
)

func (m aboutAnim) View() tea.View {
	if m.done {
		return tea.NewView("")
	}
	return tea.NewView(m.scene())
}

// scene draws the three lines of the current frame.
func (m aboutAnim) scene() string {
	dev := lipgloss.NewStyle().Foreground(animPurple)
	bw := lipgloss.Width(m.bubble)
	pos := min(m.frame, animMax) * (animTrack - bw) / animMax
	if m.arrived > 0 {
		pos = animTrack - bw
	}
	var track strings.Builder
	for i := 0; i < animTrack; {
		if i == pos {
			track.WriteString(lipgloss.NewStyle().Bold(true).Foreground(animPink).Render(m.bubble))
			i += bw
			continue
		}
		c, col := "·", animGrey
		if i < pos {
			c = " "
			if (pos-i+m.frame)%6 < 3 {
				c, col = ")", animPurple
			}
		}
		track.WriteString(lipgloss.NewStyle().Foreground(col).Render(c))
		i++
	}
	status := lipgloss.NewStyle().Foreground(animGrey).Render("✓ envoi…")
	if m.arrived > 0 {
		status = lipgloss.NewStyle().Bold(true).Foreground(animGreen).Render("✓✓ livré")
	}
	pad := strings.Repeat(" ", animTrack+2)
	return "\n" +
		dev.Render("  ╭────╮") + pad + dev.Render("╭──╮") + "\n" +
		dev.Render("  │ PC │") + " " + track.String() + " " + dev.Render("│▒▒│") + "  " + status + "\n" +
		dev.Render("  ╰────╯") + pad + dev.Render("╰──╯") + "\n"
}

// logoWidth is the width of the bsms logo, in cells.
var logoWidth = len([]rune(logo[0]))

// gradientLogo colors the logo from purple to pink, column by column.
func gradientLogo() []string { return gradient(logo, 0) }

// gradient colors art from purple to pink, column by column, after its first
// blue cells, drawn in Bluetooth blue.
func gradient(art []string, blue int) []string {
	ramp := lipgloss.Blend1D(logoWidth-blue, animPurple, animPink)
	bt := lipgloss.NewStyle().Foreground(bluetoothBlue)
	lines := make([]string, len(art))
	for i, l := range art {
		var sb strings.Builder
		for j, r := range []rune(l) {
			if j < blue {
				sb.WriteString(bt.Render(string(r)))
				continue
			}
			sb.WriteString(lipgloss.NewStyle().Foreground(ramp[j-blue]).Render(string(r)))
		}
		lines[i] = sb.String()
	}
	return lines
}
