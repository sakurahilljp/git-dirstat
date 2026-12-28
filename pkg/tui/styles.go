package tui

import "github.com/charmbracelet/lipgloss"

var (
	// Colors
	colorPrimary    = lipgloss.Color("39")  // Blue / Cyan
	colorSecondary  = lipgloss.Color("245") // Dim Gray
	colorGreen      = lipgloss.Color("42")  // Green
	colorRed        = lipgloss.Color("196") // Red
	colorHighlight  = lipgloss.Color("212") // Pink / Magenta
	colorSelected   = lipgloss.Color("237") // Dark Gray background
	colorSameCommit = lipgloss.Color("24")  // Muted steel-blue background for matching commit lines

	// Header Styles
	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("15")).
			Background(colorPrimary).
			Padding(0, 1)

	drillTitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("15")).
			Background(lipgloss.Color("172")).
			Padding(0, 1)

	headerInfoStyle = lipgloss.NewStyle().
			Foreground(colorSecondary)

	headerRangeStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("252"))

	// Tree Pane Styles
	paneStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("240")).
			Padding(0, 1)

	focusedPaneStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorPrimary).
				Padding(0, 1)

	paneTitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorPrimary)

	// Tree Row Styles
	cursorStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("15")).
			Background(colorSelected)

	dirStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("75"))

	fileStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("252"))

	addedStyle = lipgloss.NewStyle().
			Foreground(colorGreen)

	deletedStyle = lipgloss.NewStyle().
			Foreground(colorRed)

	riskHighStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorRed)

	riskMedStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("214"))

	riskLowStyle = lipgloss.NewStyle().
			Foreground(colorSecondary)

	signalHighStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("231")).
			Background(lipgloss.Color("160"))

	signalWarnStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("231")).
			Background(lipgloss.Color("172"))

	riskMetricStyle = lipgloss.NewStyle().
			Foreground(colorSecondary)

	// File Change Status Badge Styles (main tree, detail pane & commit drill-down)
	statusAddedStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorGreen)

	statusModifiedStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("214"))

	statusDeletedStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorRed)

	statusBinaryStyle = lipgloss.NewStyle().
				Foreground(colorSecondary)

	// Detail Pane Styles
	detailHeaderStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("15"))

	// Diff Content Styles
	diffFileHeaderStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("15"))

	diffHunkHeaderStyle = lipgloss.NewStyle().
				Foreground(colorPrimary)

	diffAddedStyle = lipgloss.NewStyle().
			Foreground(colorGreen)

	diffDeletedStyle = lipgloss.NewStyle().
				Foreground(colorRed)

	diffContextStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("252"))

	diffMetaStyle = lipgloss.NewStyle().
			Foreground(colorSecondary)

	// Diff Blame Gutter Styles
	diffBlameHashStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("214")) // Amber/Yellow for short hash

	diffBlameDateStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("109")) // Muted cyan-gray for YYYY-MM-DD

	diffBlameAuthorStyle = lipgloss.NewStyle().
				Foreground(colorSecondary)

	diffBlameLocalStyle = lipgloss.NewStyle().
				Foreground(colorSecondary).
				Italic(true)

	diffBlameSepStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("240"))

	blameLineNoStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("243"))

	// Commit Detail Sub-pane Styles
	commitDetailSepStyle = lipgloss.NewStyle().
				Foreground(colorPrimary)

	commitDetailHeaderStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("214"))

	commitDetailMetaStyle = lipgloss.NewStyle().
				Foreground(colorSecondary)

	commitDetailBodyStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("252"))

	// Active right-pane row background fill (matches left-pane cursorStyle background).
	activeRowFillStyle = lipgloss.NewStyle().
				Background(colorSelected)

	// Same-commit line highlight styles in full-file blame view.
	sameCommitRowFillStyle = lipgloss.NewStyle().
				Background(colorSameCommit)

	sameCommitHashStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("221")).
				Background(colorSameCommit)

	// Detail Search Match Highlight Styles
	searchMatchActiveStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("16")).
				Background(lipgloss.Color("214"))

	searchMatchStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("16")).
				Background(lipgloss.Color("186"))

	// Status / Footer Bar Styles
	statusBarStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("250")).
			Background(lipgloss.Color("236")).
			Padding(0, 1)

	keyHintBarStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("246")).
			Background(lipgloss.Color("234")).
			Padding(0, 1)

	helpKeyStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorPrimary)

	helpDescStyle = lipgloss.NewStyle().
			Foreground(colorSecondary)

	// Overlay / Help Modal Styles
	helpModalBg = lipgloss.Color("235")

	helpModalStyle = lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(colorPrimary).
			Background(helpModalBg).
			Padding(1, 2)

	helpTitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("15")).
			Background(helpModalBg)

	helpTabActiveBorderStyle = lipgloss.NewStyle().
					Bold(true).
					Foreground(colorPrimary).
					Background(helpModalBg)

	helpTabActiveLabelStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("15")).
				Background(helpModalBg)

	helpTabInactiveStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("244")).
				Background(helpModalBg)

	helpBodyStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("252")).
			Background(helpModalBg)

	helpAddedStyle = lipgloss.NewStyle().
			Foreground(colorGreen).
			Background(helpModalBg)

	helpDeletedStyle = lipgloss.NewStyle().
				Foreground(colorRed).
				Background(helpModalBg)

	helpModifiedStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("214")).
				Background(helpModalBg)

	helpRiskHighStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorRed).
				Background(helpModalBg)

	helpRiskMedStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("214")).
				Background(helpModalBg)

	helpFooterStyle = lipgloss.NewStyle().
			Foreground(colorSecondary).
			Background(helpModalBg)
)
