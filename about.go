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
	brewCask   = "adriens/tap/bsms"
	dockerRepo = "rastadidi/bsms"
)

var logo = []string{
	"█▄▄ █▀ █▀▄▀█ █▀",
	"█▄█ ▄█ █ ▀ █ ▄█",
}

// buildInfo describes the running binary.
type buildInfo struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	Commit     string `json:"commit,omitempty"`
	Date       string `json:"date,omitempty"`
	Go         string `json:"go"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	Repository string `json:"repository"`
	Homebrew   string `json:"homebrew"`
	Docker     string `json:"docker"`
}

// currentBuild reads the version set by -ldflags and the VCS data that the
// Go toolchain stamps in the binary.
func currentBuild() buildInfo {
	b := buildInfo{Name: "bsms", Version: displayVersion(version), Go: runtime.Version(),
		OS: runtime.GOOS, Arch: runtime.GOARCH, Repository: repoURL, Homebrew: brewCask, Docker: dockerRepo}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				b.Commit = s.Value[:min(7, len(s.Value))]
			case "vcs.time":
				b.Date = s.Value[:min(10, len(s.Value))]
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

func newVersionCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "version",
		Short:   "Affiche la version de bsms",
		Example: "  bsms version\n  bsms version --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			v := displayVersion(version)
			if a.opts.json {
				return printJSON(a.stdout, map[string]string{"version": v})
			}
			_, err := fmt.Fprintln(a.stdout, "bsms", v)
			return err
		},
	}
}

func newAboutCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "about",
		Short:   "Présente bsms : version, build, liens",
		Example: "  bsms about\n  bsms about --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			b := currentBuild()
			if a.opts.json {
				return printJSON(a.stdout, b)
			}
			if tuiTerminal(a.stdin, a.stdout) && os.Getenv("TERM") != "dumb" {
				p := tea.NewProgram(newAboutAnim(b.Version), tea.WithContext(cmd.Context()),
					tea.WithInput(a.stdin), tea.WithOutput(a.stdout))
				m, err := p.Run()
				if err != nil && cmd.Context().Err() == nil {
					return err
				}
				dark := true
				if am, ok := m.(aboutAnim); ok {
					dark = am.dark
				}
				printHuman(a.stdout, aboutCard(b, newStyles(dark)))
				return nil
			}
			printHuman(a.stdout, aboutCard(b, humanStyles(a.stdout)))
			return nil
		},
	}
}

const (
	animTrack  = 34 // cells between the computer and the phone
	animTravel = 26 // frames for the bubble to cross
	animHold   = 9  // frames showing "livré" before the card
	animTick   = 40 * time.Millisecond
)

type animTickMsg struct{}

// aboutAnim sends a bubble carrying the version from the computer to the
// phone over Bluetooth waves, then shows it delivered. Any key skips it.
type aboutAnim struct {
	bubble string
	frame  int
	done   bool
	dark   bool // terminal background, reused by the card
}

func newAboutAnim(v string) aboutAnim {
	return aboutAnim{bubble: "◖ " + versionLabel(v) + " ◗", dark: true}
}

func animTickCmd() tea.Cmd {
	return tea.Tick(animTick, func(time.Time) tea.Msg { return animTickMsg{} })
}

func (m aboutAnim) Init() tea.Cmd { return tea.Batch(animTickCmd(), tea.RequestBackgroundColor) }

func (m aboutAnim) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
	case tea.KeyPressMsg:
		m.done = true
		return m, tea.Quit
	case animTickMsg:
		m.frame++
		if m.frame >= animTravel+animHold {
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
	animGreen  = lipgloss.Color("#02BF87")
	animGrey   = lipgloss.Color("#6C6C6C")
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
	pos := min(m.frame, animTravel) * (animTrack - bw) / animTravel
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
	if m.frame >= animTravel {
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
func gradientLogo() []string {
	ramp := lipgloss.Blend1D(logoWidth, animPurple, animPink)
	lines := make([]string, len(logo))
	for i, l := range logo {
		var sb strings.Builder
		for j, r := range []rune(l) {
			sb.WriteString(lipgloss.NewStyle().Foreground(ramp[j]).Render(string(r)))
		}
		lines[i] = sb.String()
	}
	return lines
}

// aboutCard renders the logo in a gradient next to the version, then the
// build details and links, in a rounded frame.
func aboutCard(b buildInfo, st styles) string {
	lines := gradientLogo()
	lines[len(lines)-1] += "   " + st.key.Bold(true).Render(versionLabel(b.Version))
	lines = append(lines, st.header.Render("SMS depuis Linux, via un téléphone en Bluetooth"), "")

	build := b.Go + " · " + b.OS + "/" + b.Arch
	rows := [][2]string{}
	if b.Commit != "" {
		commit := b.Commit
		if b.Date != "" {
			commit += " · " + b.Date
		}
		rows = append(rows, [2]string{"commit", commit})
	}
	rows = append(rows,
		[2]string{"build", build},
		[2]string{"repo", strings.TrimPrefix(b.Repository, "https://")},
		[2]string{"brew", "brew install --cask " + b.Homebrew},
		[2]string{"docker", "docker pull " + b.Docker})
	for _, r := range rows {
		lines = append(lines, st.border.Render(fmt.Sprintf("%-7s", r[0]))+"  "+r[1])
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(animPurple).
		Padding(1, 3).Render(strings.Join(lines, "\n"))
}
