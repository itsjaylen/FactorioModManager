package tui

import "github.com/charmbracelet/lipgloss"

var (
	colorAmber     = lipgloss.Color("#E59838")
	colorAmberDim  = lipgloss.Color("#B06D1F")
	colorBgDark    = lipgloss.Color("#1A1C1E")
	colorSurface   = lipgloss.Color("#23262A")
	colorBorder    = lipgloss.Color("#3D424A")
	colorText      = lipgloss.Color("#E6E8EB")
	colorMuted     = lipgloss.Color("#8B929E")
	colorGreen     = lipgloss.Color("#4EC978")
	colorRed       = lipgloss.Color("#E05A5A")
	colorCyan      = lipgloss.Color("#56B6C2")
	colorPurple    = lipgloss.Color("#C678DD")
	colorYellow    = lipgloss.Color("#E5C07B")

	headerStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorBgDark).
			Background(colorAmber).
			Padding(0, 1)

	headerMetaStyle = lipgloss.NewStyle().
			Foreground(colorText).
			Background(colorSurface).
			Padding(0, 1)

	paneStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorBorder).
			Padding(0, 1)

	activePaneStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorAmber).
			Padding(0, 1)

	paneTitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorAmber)

	tabActiveStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorBgDark).
			Background(colorAmber).
			Padding(0, 1)

	tabInactiveStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Background(colorSurface).
			Padding(0, 1)

	selectedRowStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorText).
			Background(lipgloss.Color("#323842"))

	normalRowStyle = lipgloss.NewStyle().
			Foreground(colorText)

	mutedStyle = lipgloss.NewStyle().
			Foreground(colorMuted)

	badgeEnabledStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorGreen)

	badgeDisabledStyle = lipgloss.NewStyle().
			Foreground(colorMuted)

	badgePortalStyle = lipgloss.NewStyle().
			Foreground(colorCyan)

	badgeLocalStyle = lipgloss.NewStyle().
			Foreground(colorPurple)

	badgeBuiltinStyle = lipgloss.NewStyle().
			Foreground(colorYellow)

	badgeErrorStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorRed)

	badgeActivePackStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorAmber)

	statusBarStyle = lipgloss.NewStyle().
			Foreground(colorText).
			Background(colorSurface).
			Padding(0, 1)

	helpBarStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Padding(0, 1)

	modalBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(colorAmber).
			Background(colorBgDark).
			Padding(1, 2)
)
