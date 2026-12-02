package ui

import "github.com/charmbracelet/lipgloss"

// Palette. Colours are picked to read well on dark terminals; lipgloss
// degrades them to 256 or 16 colours when needed.
var (
	cBase      = lipgloss.Color("#1E1E2E")
	cSurface   = lipgloss.Color("#26263A")
	cOverlay   = lipgloss.Color("#313147")
	cLine      = lipgloss.Color("#3B3B54")
	cMuted     = lipgloss.Color("#6C7086")
	cSubtle    = lipgloss.Color("#9399B2")
	cText      = lipgloss.Color("#CDD6F4")
	cBright    = lipgloss.Color("#FFFFFF")
	cAccent    = lipgloss.Color("#7D56F4")
	cAccentDim = lipgloss.Color("#2E2850")
	cPink      = lipgloss.Color("#F25D94")
	cTeal      = lipgloss.Color("#8BD5CA")
	cBlue      = lipgloss.Color("#89B4FA")
	cSky       = lipgloss.Color("#89DCEB")
	cGreen     = lipgloss.Color("#A6E3A1")
	cYellow    = lipgloss.Color("#F9E2AF")
	cPeach     = lipgloss.Color("#FAB387")
	cRed       = lipgloss.Color("#F38BA8")
	cLavender  = lipgloss.Color("#CBA6F7")

	cEditBg   = lipgloss.Color("#4A3F22")
	cInsertBg = lipgloss.Color("#1D3B2A")
	cDeleteBg = lipgloss.Color("#45222E")
)

type styles struct {
	app lipgloss.Style

	logo      lipgloss.Style
	tab       lipgloss.Style
	tabActive lipgloss.Style
	topInfo   lipgloss.Style

	paneTitle        lipgloss.Style
	paneTitleFocused lipgloss.Style

	sideItem       lipgloss.Style
	sideItemActive lipgloss.Style
	sideItemCursor lipgloss.Style
	sideSchema     lipgloss.Style
	sideCount      lipgloss.Style
	sideMatch      lipgloss.Style

	header       lipgloss.Style
	headerActive lipgloss.Style
	headerType   lipgloss.Style
	gutter       lipgloss.Style
	gutterActive lipgloss.Style
	grid         lipgloss.Style

	cell       lipgloss.Style
	cellRow    lipgloss.Style
	cellActive lipgloss.Style
	null       lipgloss.Style
	number     lipgloss.Style
	boolTrue   lipgloss.Style
	boolFalse  lipgloss.Style
	timeVal    lipgloss.Style
	jsonVal    lipgloss.Style
	uuidVal    lipgloss.Style
	bytesVal   lipgloss.Style
	defaultVal lipgloss.Style
	loading    lipgloss.Style

	edited   lipgloss.Style
	inserted lipgloss.Style
	deleted  lipgloss.Style

	statusBar  lipgloss.Style
	modeNormal lipgloss.Style
	modeInsert lipgloss.Style
	modeFilter lipgloss.Style
	modeSQL    lipgloss.Style
	modeCmd    lipgloss.Style
	pillWarn   lipgloss.Style
	pillRO     lipgloss.Style
	statusText lipgloss.Style
	statusDim  lipgloss.Style

	helpKey  lipgloss.Style
	helpDesc lipgloss.Style
	helpSep  lipgloss.Style

	chip      lipgloss.Style
	chipLabel lipgloss.Style
	sortChip  lipgloss.Style

	msgInfo  lipgloss.Style
	msgError lipgloss.Style
	msgOK    lipgloss.Style

	modal      lipgloss.Style
	modalTitle lipgloss.Style
	modalDim   lipgloss.Style

	sqlKeyword lipgloss.Style
	sqlString  lipgloss.Style
	sqlNumber  lipgloss.Style
	sqlComment lipgloss.Style

	jsonKey   lipgloss.Style
	jsonStr   lipgloss.Style
	jsonNum   lipgloss.Style
	jsonLit   lipgloss.Style
	jsonPunct lipgloss.Style
}

func newStyles() styles {
	s := lipgloss.NewStyle
	pill := func(bg lipgloss.Color) lipgloss.Style {
		return s().Background(bg).Foreground(cBase).Bold(true).Padding(0, 1)
	}
	return styles{
		app: s().Foreground(cText),

		logo:      s().Background(cAccent).Foreground(cBright).Bold(true).Padding(0, 1),
		tab:       s().Foreground(cMuted).Padding(0, 1),
		tabActive: s().Foreground(cBright).Background(cOverlay).Bold(true).Padding(0, 1),
		topInfo:   s().Foreground(cMuted),

		paneTitle:        s().Foreground(cMuted).Bold(true),
		paneTitleFocused: s().Foreground(cAccent).Bold(true),

		sideItem:       s().Foreground(cText),
		sideItemActive: s().Foreground(cLavender).Bold(true),
		sideItemCursor: s().Background(cAccentDim).Foreground(cBright).Bold(true),
		sideSchema:     s().Foreground(cMuted).Bold(true),
		sideCount:      s().Foreground(cMuted),
		sideMatch:      s().Foreground(cPink).Bold(true),

		header:       s().Foreground(cLavender).Bold(true),
		headerActive: s().Foreground(cBright).Background(cAccent).Bold(true),
		headerType:   s().Foreground(cMuted),
		gutter:       s().Foreground(cMuted),
		gutterActive: s().Foreground(cYellow).Bold(true),
		grid:         s().Foreground(cLine),

		cell:       s().Foreground(cText),
		cellRow:    s().Background(cSurface),
		cellActive: s().Background(cAccent).Foreground(cBright).Bold(true),
		null:       s().Foreground(cMuted).Italic(true),
		number:     s().Foreground(cTeal),
		boolTrue:   s().Foreground(cGreen),
		boolFalse:  s().Foreground(cRed),
		timeVal:    s().Foreground(cYellow),
		jsonVal:    s().Foreground(cLavender),
		uuidVal:    s().Foreground(cBlue),
		bytesVal:   s().Foreground(cPeach),
		defaultVal: s().Foreground(cMuted).Italic(true),
		loading:    s().Foreground(cLine),

		edited:   s().Background(cEditBg).Foreground(cYellow),
		inserted: s().Background(cInsertBg).Foreground(cGreen),
		deleted:  s().Background(cDeleteBg).Foreground(cRed).Strikethrough(true),

		statusBar:  s().Background(cSurface).Foreground(cSubtle),
		modeNormal: pill(cAccent).Foreground(cBright),
		modeInsert: pill(cYellow),
		modeFilter: pill(cSky),
		modeSQL:    pill(cPeach),
		modeCmd:    pill(cSubtle),
		pillWarn:   pill(cYellow),
		pillRO:     pill(cRed),
		statusText: s().Background(cSurface).Foreground(cText),
		statusDim:  s().Background(cSurface).Foreground(cMuted),

		helpKey:  s().Foreground(cSubtle).Bold(true),
		helpDesc: s().Foreground(cMuted),
		helpSep:  s().Foreground(cLine),

		chip:      s().Background(cOverlay).Foreground(cSky).Padding(0, 1),
		chipLabel: s().Foreground(cMuted),
		sortChip:  s().Background(cOverlay).Foreground(cPeach).Padding(0, 1),

		msgInfo:  s().Foreground(cSubtle),
		msgError: s().Foreground(cRed).Bold(true),
		msgOK:    s().Foreground(cGreen),

		modal: s().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).
			Padding(0, 1).Background(cBase),
		modalTitle: s().Foreground(cAccent).Bold(true),
		modalDim:   s().Foreground(cMuted),

		sqlKeyword: s().Foreground(cPink).Bold(true),
		sqlString:  s().Foreground(cGreen),
		sqlNumber:  s().Foreground(cPeach),
		sqlComment: s().Foreground(cMuted).Italic(true),

		jsonKey:   s().Foreground(cBlue),
		jsonStr:   s().Foreground(cGreen),
		jsonNum:   s().Foreground(cPeach),
		jsonLit:   s().Foreground(cLavender),
		jsonPunct: s().Foreground(cSubtle),
	}
}
