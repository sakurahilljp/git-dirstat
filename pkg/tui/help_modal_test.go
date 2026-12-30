package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestAppModel_HelpOverlayWideFixedTabText(t *testing.T) {
	for _, noColor := range []bool{true, false} {
		t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
			if !noColor {
				setTrueColorProfile(t)
			}
			app := NewAppModel(createTestTreeReport(), Options{NoColor: noColor})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
			view := app.View()

			const wantTabLine = "  Tab           Switch focus between Tree and Diff/Blame/Log (fixed >=160 cols)"
			if !strings.Contains(view, wantTabLine) {
				t.Errorf("help overlay missing %q:\n%s", wantTabLine, view)
			}
			if strings.Contains(view, "(60:40)") || strings.Contains(view, "(30:70)") {
				t.Errorf("help overlay still contains legacy ratio text:\n%s", view)
			}
		})
	}
}

func TestAppModel_HelpOverlayTwoPages(t *testing.T) {
	extractModal := func(t *testing.T, view string) (lines []string, footerIdx int, width int) {
		t.Helper()
		footerIdx = -1
		for _, raw := range strings.Split(view, "\n") {
			plain := ansiEscapePattern.ReplaceAllString(raw, "")
			trimmed := strings.TrimSpace(plain)
			if strings.HasPrefix(trimmed, "╔") || strings.HasPrefix(trimmed, "║") || strings.HasPrefix(trimmed, "╚") {
				lines = append(lines, trimmed)
				if strings.Contains(trimmed, "Switch tab") {
					footerIdx = len(lines) - 1
				}
			}
		}
		if len(lines) == 0 {
			t.Fatalf("failed to extract modal box lines from view:\n%s", view)
		}
		width = lipgloss.Width(lines[0])
		for i, l := range lines {
			if w := lipgloss.Width(l); w != width {
				t.Errorf("modal line %d width=%d, want %d (%q)", i, w, width, l)
			}
		}
		if footerIdx < 0 {
			t.Errorf("modal missing footer line containing 'Switch tab'")
		}
		return lines, footerIdx, width
	}

	assertFixedModalSize := func(t *testing.T, view1, view2 string) {
		t.Helper()
		m1, f1, w1 := extractModal(t, view1)
		m2, f2, w2 := extractModal(t, view2)
		if len(m1) != len(m2) {
			t.Errorf("modal height changed across tabs: tab1=%d lines, tab2=%d lines", len(m1), len(m2))
		}
		if w1 != w2 {
			t.Errorf("modal width changed across tabs: tab1=%d cols, tab2=%d cols", w1, w2)
		}
		if f1 != f2 {
			t.Errorf("modal footer line index changed across tabs: tab1=%d, tab2=%d", f1, f2)
		}
	}

	t.Run("navigation_connected_tabs_fixed_size_nocolor", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 70})

		// Open help: starts on Tab 1 (Keybindings).
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if !app.showHelp || app.helpPage != helpPageKeys {
			t.Fatalf("expected showHelp=true helpPage=%d, got showHelp=%v helpPage=%d", helpPageKeys, app.showHelp, app.helpPage)
		}
		p1 := app.View()
		if ansiEscapePattern.MatchString(p1) {
			t.Errorf("expected zero ANSI escapes on tab 1 in NoColor mode")
		}
		for _, want := range []string{
			"1 Keybindings",
			"2 Risk Scoring",
			"╭──────────────────╮ ╭──────────────────╮",
			"──╯                  ╰─┴──────────────────┴",
			"[Tab / ← / → / 1 / 2] Switch tab   [Esc / ?] Close",
		} {
			if !strings.Contains(p1, want) {
				t.Errorf("help tab 1 missing %q:\n%s", want, p1)
			}
		}

		// Tab switches to Tab 2 (Risk Scoring) without shifting pane focus.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyTab})
		if app.helpPage != helpPageRisk || app.focus != focusTree {
			t.Fatalf("after Tab: expected helpPage=%d focus=focusTree, got helpPage=%d focus=%v", helpPageRisk, app.helpPage, app.focus)
		}
		p2 := app.View()
		if ansiEscapePattern.MatchString(p2) {
			t.Errorf("expected zero ANSI escapes on tab 2 in NoColor mode")
		}
		for _, want := range []string{
			"1 Keybindings",
			"2 Risk Scoring",
			"──┴──────────────────┴─╯                  ╰",
			"last 90 days",
			"200",
			"Commits",
			"Authors",
			"Fix commits",
			"Revert",
			"Diff lines",
			">= 6",
			"3-5",
			"0-2",
			"Directory Rollup",
			"docs/tui-risk-guide.md",
			"[Tab / ← / → / 1 / 2] Switch tab   [Esc / ?] Close",
		} {
			if !strings.Contains(p2, want) {
				t.Errorf("help tab 2 missing %q:\n%s", want, p2)
			}
		}

		// Modal dimensions and footer row index must be identical across tabs.
		assertFixedModalSize(t, p1, p2)

		// Test all tab-switch keys while help modal is open (none alter app.focus).
		steps := []struct {
			key      tea.KeyMsg
			wantPage int
		}{
			{tea.KeyMsg{Type: tea.KeyShiftTab}, helpPageKeys},
			{tea.KeyMsg{Type: tea.KeyRight}, helpPageRisk},
			{tea.KeyMsg{Type: tea.KeyLeft}, helpPageKeys},
			{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}}, helpPageRisk},
			{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}}, helpPageKeys},
			{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}}, helpPageRisk},
			{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}}, helpPageKeys},
			{tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}}, helpPageRisk},
		}
		for i, st := range steps {
			_, _ = app.Update(st.key)
			if app.helpPage != st.wantPage {
				t.Errorf("step %d (%q): helpPage=%d, want %d", i, st.key.String(), app.helpPage, st.wantPage)
			}
			if app.focus != focusTree {
				t.Errorf("step %d (%q): focus changed unexpectedly to %v", i, st.key.String(), app.focus)
			}
		}

		// Esc closes and resets to tab 1.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if app.showHelp || app.helpPage != helpPageKeys {
			t.Errorf("after Esc: expected showHelp=false helpPage=%d, got showHelp=%v helpPage=%d", helpPageKeys, app.showHelp, app.helpPage)
		}

		// Re-open, switch to tab 2, close with '?', re-open -> lands on tab 1.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if app.showHelp || app.helpPage != helpPageKeys {
			t.Errorf("after '?': expected showHelp=false helpPage=%d, got showHelp=%v helpPage=%d", helpPageKeys, app.showHelp, app.helpPage)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if app.helpPage != helpPageKeys {
			t.Errorf("re-open '?': expected helpPage=%d, got %d", helpPageKeys, app.helpPage)
		}
	})

	t.Run("color_mode_valid_ansi_and_fixed_size", func(t *testing.T) {
		setTrueColorProfile(t)
		app := NewAppModel(createTestTreeReport(), Options{NoColor: false})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 70})

		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		v1 := app.View()
		assertValidANSISequences(t, v1)

		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
		v2 := app.View()
		assertValidANSISequences(t, v2)
		if !strings.Contains(ansiEscapePattern.ReplaceAllString(v2, ""), "──┴──────────────────┴─╯                  ╰") {
			t.Errorf("color mode tab 2 missing active connected border")
		}
		assertFixedModalSize(t, v1, v2)
	})
}

func TestAppModel_HelpTabBarAndPageWrapping(t *testing.T) {
	for _, noColor := range []bool{true, false} {
		t.Run(fmt.Sprintf("noColor_%v", noColor), func(t *testing.T) {
			if !noColor {
				setTrueColorProfile(t)
			}
			app := NewAppModel(createTestTreeReport(), Options{NoColor: noColor})
			_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 50})

			bar0 := app.renderHelpTabBar(helpPageKeys, 80)
			bar1 := app.renderHelpTabBar(helpPageRisk, 80)
			if len(bar0) != 3 || len(bar1) != 3 {
				t.Fatalf("expected 3 tab bar lines, got %d and %d", len(bar0), len(bar1))
			}
			for i := 0; i < 3; i++ {
				if noColor {
					if ansiEscapePattern.MatchString(bar0[i]) || ansiEscapePattern.MatchString(bar1[i]) {
						t.Errorf("unexpected ANSI escape in NoColor tab bar row %d", i)
					}
				} else {
					assertValidANSISequences(t, bar0[i])
					assertValidANSISequences(t, bar1[i])
				}
				w0 := lipgloss.Width(ansiEscapePattern.ReplaceAllString(bar0[i], ""))
				w1 := lipgloss.Width(ansiEscapePattern.ReplaceAllString(bar1[i], ""))
				if w0 != 80 || w1 != 80 {
					t.Errorf("tab bar row %d widths: page0=%d page1=%d, want 80", i, w0, w1)
				}
			}

			// Narrower innerWidth (no right fill) still renders cleanly.
			narrowBar := app.renderHelpTabBar(helpPageKeys, 30)
			if len(narrowBar) != 3 {
				t.Fatalf("expected 3 lines for narrow tab bar, got %d", len(narrowBar))
			}
			if !noColor {
				for _, line := range narrowBar {
					assertValidANSISequences(t, line)
				}
			}

			// renderHelpOverlay fixed-size invariant across pages.
			app.helpPage = helpPageKeys
			ov0 := app.renderHelpOverlay()
			app.helpPage = helpPageRisk
			ov1 := app.renderHelpOverlay()
			if noColor {
				if ansiEscapePattern.MatchString(ov0) || ansiEscapePattern.MatchString(ov1) {
					t.Errorf("unexpected ANSI escape in NoColor renderHelpOverlay")
				}
			} else {
				assertValidANSISequences(t, ov0)
				assertValidANSISequences(t, ov1)
			}
			lines0 := strings.Split(ov0, "\n")
			lines1 := strings.Split(ov1, "\n")
			if len(lines0) != len(lines1) {
				t.Fatalf("overlay line count mismatch: page0=%d page1=%d", len(lines0), len(lines1))
			}
			for i := range lines0 {
				w0 := lipgloss.Width(ansiEscapePattern.ReplaceAllString(lines0[i], ""))
				w1 := lipgloss.Width(ansiEscapePattern.ReplaceAllString(lines1[i], ""))
				if w0 != w1 {
					t.Errorf("overlay line %d width mismatch: page0=%d page1=%d", i, w0, w1)
				}
			}
		})
	}

	t.Run("wrap_transitions", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if app.helpPage != helpPageKeys {
			t.Fatalf("expected initial helpPage=0, got %d", app.helpPage)
		}

		steps := []struct {
			name     string
			key      tea.KeyMsg
			wantPage int
		}{
			{"shift_tab_from_0_wraps_to_1", tea.KeyMsg{Type: tea.KeyShiftTab}, helpPageRisk},
			{"right_from_1_wraps_to_0", tea.KeyMsg{Type: tea.KeyRight}, helpPageKeys},
			{"left_from_0_wraps_to_1", tea.KeyMsg{Type: tea.KeyLeft}, helpPageRisk},
			{"l_from_1_wraps_to_0", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}}, helpPageKeys},
			{"h_from_0_wraps_to_1", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}}, helpPageRisk},
			{"tab_from_1_wraps_to_0", tea.KeyMsg{Type: tea.KeyTab}, helpPageKeys},
		}
		for _, st := range steps {
			_, _ = app.Update(st.key)
			if app.helpPage != st.wantPage {
				t.Errorf("%s: helpPage=%d, want %d", st.name, app.helpPage, st.wantPage)
			}
			if app.focus != focusTree {
				t.Errorf("%s: focus changed unexpectedly to %v", st.name, app.focus)
			}
		}
	})
}

func TestAppModel_HelpModalClampingAndBounds(t *testing.T) {
	sizes := []struct {
		width  int
		height int
	}{
		{80, 24},
		{100, 30},
		{30, 14},
		{10, 8},
	}

	for _, sz := range sizes {
		for _, page := range []int{helpPageKeys, helpPageRisk} {
			for _, noColor := range []bool{true, false} {
				name := fmt.Sprintf("%dx%d_page%d_noColor_%v", sz.width, sz.height, page, noColor)
				t.Run(name, func(t *testing.T) {
					if !noColor {
						setTrueColorProfile(t)
					}
					app := NewAppModel(createTestTreeReport(), Options{NoColor: noColor})
					_, _ = app.Update(tea.WindowSizeMsg{Width: sz.width, Height: sz.height})
					app.showHelp = true
					app.helpPage = page

					overlay := app.renderHelpOverlay()
					if noColor {
						if strings.ContainsRune(overlay, '\x1b') {
							t.Errorf("unexpected ESC in NoColor help overlay")
						}
					} else {
						assertValidANSISequences(t, overlay)
					}

					lines := strings.Split(overlay, "\n")
					if len(lines) > sz.height {
						t.Errorf("help overlay height = %d lines, exceeds terminal height %d", len(lines), sz.height)
					}
					for i, raw := range lines {
						plain := ansiEscapePattern.ReplaceAllString(raw, "")
						if w := lipgloss.Width(plain); w > sz.width {
							t.Errorf("line %d display width = %d, exceeds terminal width %d (%q)", i, w, sz.width, plain)
						}
					}
				})
			}
		}
	}
}

func TestAppModel_HelpModalScrollingAndFooter(t *testing.T) {
	extractModalText := func(t *testing.T, view string) string {
		t.Helper()
		return ansiEscapePattern.ReplaceAllString(view, "")
	}

	t.Run("scrollable_keys_and_bounds_clamping", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})

		_, bodyHeight := app.helpModalDims()
		keysLines := helpPageBodyLines(helpPageKeys)
		riskLines := helpPageBodyLines(helpPageRisk)
		maxKeysScroll := len(keysLines) - bodyHeight
		maxRiskScroll := len(riskLines) - bodyHeight
		if maxKeysScroll <= 0 || maxRiskScroll <= 0 {
			t.Fatalf("expected both pages scrollable at 100x24: bodyHeight=%d keys=%d risk=%d",
				bodyHeight, len(keysLines), len(riskLines))
		}

		// Footer switches to helpModalScrollFoot when scrollable.
		initial := extractModalText(t, app.renderHelpOverlay())
		if !strings.Contains(initial, helpModalScrollFoot) {
			t.Errorf("expected scroll footer %q when scrollable:\n%s", helpModalScrollFoot, initial)
		}
		if strings.Contains(initial, helpModalFooter) {
			t.Errorf("did not expect non-scroll footer when scrollable:\n%s", initial)
		}

		// Cannot scroll above 0.
		for _, k := range []tea.KeyMsg{
			{Type: tea.KeyRunes, Runes: []rune{'k'}},
			{Type: tea.KeyUp},
			{Type: tea.KeyRunes, Runes: []rune{'u'}},
			{Type: tea.KeyCtrlU},
			{Type: tea.KeyPgUp},
			{Type: tea.KeyRunes, Runes: []rune{'g'}},
			{Type: tea.KeyHome},
		} {
			_, _ = app.Update(k)
			if app.helpScrollOffset != 0 {
				t.Errorf("key %q scrolled above 0: offset=%d", k.String(), app.helpScrollOffset)
			}
		}

		// Line-by-line down: j, down; back up: k, up.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		if app.helpScrollOffset != 1 {
			t.Errorf("after j: offset=%d, want 1", app.helpScrollOffset)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
		if app.helpScrollOffset != 2 {
			t.Errorf("after down: offset=%d, want 2", app.helpScrollOffset)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
		if app.helpScrollOffset != 1 {
			t.Errorf("after k: offset=%d, want 1", app.helpScrollOffset)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyUp})
		if app.helpScrollOffset != 0 {
			t.Errorf("after up: offset=%d, want 0", app.helpScrollOffset)
		}

		// Half-page: d, ctrl+d, u, ctrl+u.
		half := bodyHeight / 2
		if half < 1 {
			half = 1
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
		if app.helpScrollOffset != half {
			t.Errorf("after d: offset=%d, want %d", app.helpScrollOffset, half)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
		if app.helpScrollOffset != 2*half {
			t.Errorf("after ctrl+d: offset=%d, want %d", app.helpScrollOffset, 2*half)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
		if app.helpScrollOffset != half {
			t.Errorf("after u: offset=%d, want %d", app.helpScrollOffset, half)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
		if app.helpScrollOffset != 0 {
			t.Errorf("after ctrl+u: offset=%d, want 0", app.helpScrollOffset)
		}

		// Full-page: pgdown, pgup.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgDown})
		if app.helpScrollOffset != bodyHeight {
			t.Errorf("after pgdown: offset=%d, want %d", app.helpScrollOffset, bodyHeight)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyPgUp})
		if app.helpScrollOffset != 0 {
			t.Errorf("after pgup: offset=%d, want 0", app.helpScrollOffset)
		}

		// G reaches bottom line and clamps; extra j/d/pgdown stay clamped.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
		if app.helpScrollOffset != maxKeysScroll {
			t.Errorf("after G: offset=%d, want %d", app.helpScrollOffset, maxKeysScroll)
		}
		bottomView := extractModalText(t, app.renderHelpOverlay())
		lastKeyLine := strings.TrimSpace(keysLines[len(keysLines)-1])
		if !strings.Contains(bottomView, lastKeyLine) {
			t.Errorf("bottom view missing last keybindings line %q:\n%s", lastKeyLine, bottomView)
		}
		for _, k := range []tea.KeyMsg{
			{Type: tea.KeyRunes, Runes: []rune{'j'}},
			{Type: tea.KeyRunes, Runes: []rune{'d'}},
			{Type: tea.KeyPgDown},
			{Type: tea.KeyEnd},
		} {
			_, _ = app.Update(k)
			if app.helpScrollOffset != maxKeysScroll {
				t.Errorf("key %q exceeded maxKeysScroll=%d: offset=%d", k.String(), maxKeysScroll, app.helpScrollOffset)
			}
		}

		// g and home reset to 0; end reaches bottom.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
		if app.helpScrollOffset != 0 {
			t.Errorf("after g: offset=%d, want 0", app.helpScrollOffset)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnd})
		if app.helpScrollOffset != maxKeysScroll {
			t.Errorf("after end: offset=%d, want %d", app.helpScrollOffset, maxKeysScroll)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyHome})
		if app.helpScrollOffset != 0 {
			t.Errorf("after home: offset=%d, want 0", app.helpScrollOffset)
		}

		// Tab-switching keys reset helpScrollOffset to 0.
		tabResetKeys := []tea.KeyMsg{
			{Type: tea.KeyTab},
			{Type: tea.KeyShiftTab},
			{Type: tea.KeyRight},
			{Type: tea.KeyLeft},
			{Type: tea.KeyRunes, Runes: []rune{'l'}},
			{Type: tea.KeyRunes, Runes: []rune{'h'}},
			{Type: tea.KeyRunes, Runes: []rune{'2'}},
			{Type: tea.KeyRunes, Runes: []rune{'1'}},
		}
		for _, tk := range tabResetKeys {
			_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
			if app.helpScrollOffset == 0 {
				t.Fatalf("expected non-zero offset before tab switch key %q", tk.String())
			}
			_, _ = app.Update(tk)
			if app.helpScrollOffset != 0 {
				t.Errorf("tab switch key %q did not reset helpScrollOffset: got %d", tk.String(), app.helpScrollOffset)
			}
		}

		// Risk page also scrolls all the way to its final reference line.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
		if app.helpScrollOffset != maxRiskScroll {
			t.Errorf("risk page G: offset=%d, want %d", app.helpScrollOffset, maxRiskScroll)
		}
		riskBottom := extractModalText(t, app.renderHelpOverlay())
		if !strings.Contains(riskBottom, "Reference: docs/tui-risk-guide.md") {
			t.Errorf("risk page bottom missing reference line:\n%s", riskBottom)
		}

		// Esc resets offset to 0.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if app.showHelp || app.helpScrollOffset != 0 {
			t.Errorf("after esc: showHelp=%v offset=%d, want false/0", app.showHelp, app.helpScrollOffset)
		}

		// ? toggle resets offset to 0 both on close and re-open.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if app.showHelp || app.helpScrollOffset != 0 {
			t.Errorf("after closing with '?': showHelp=%v offset=%d, want false/0", app.showHelp, app.helpScrollOffset)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
		if !app.showHelp || app.helpScrollOffset != 0 {
			t.Errorf("after reopening with '?': showHelp=%v offset=%d, want true/0", app.showHelp, app.helpScrollOffset)
		}

		// Growing window clamps offset down on render.
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 70})
		tall := extractModalText(t, app.renderHelpOverlay())
		if app.helpScrollOffset != 0 {
			t.Errorf("expected helpScrollOffset clamped to 0 after growing window, got %d", app.helpScrollOffset)
		}
		if !strings.Contains(tall, helpModalFooter) || strings.Contains(tall, helpModalScrollFoot) {
			t.Errorf("expected non-scroll footer when entire page fits:\n%s", tall)
		}
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
		if app.helpScrollOffset != 0 {
			t.Errorf("expected G to keep offset=0 when page fits, got %d", app.helpScrollOffset)
		}
	})

	t.Run("footer_reflects_active_page_scrollability", func(t *testing.T) {
		app := NewAppModel(createTestTreeReport(), Options{NoColor: true})
		// At height 45 (bodyHeight=33): Keys (~49 lines) scrolls, Risk (~30 lines) fits.
		_, _ = app.Update(tea.WindowSizeMsg{Width: 120, Height: 45})
		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})

		keysView := extractModalText(t, app.renderHelpOverlay())
		if !strings.Contains(keysView, helpModalScrollFoot) {
			t.Errorf("expected keys page at height 45 to show scroll footer:\n%s", keysView)
		}

		_, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
		riskView := extractModalText(t, app.renderHelpOverlay())
		if !strings.Contains(riskView, helpModalFooter) || strings.Contains(riskView, helpModalScrollFoot) {
			t.Errorf("expected risk page at height 45 to show non-scroll footer:\n%s", riskView)
		}
	})
}
