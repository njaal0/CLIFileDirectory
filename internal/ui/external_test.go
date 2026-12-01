package ui

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func needSh(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("needs sh")
	}
}

func TestOpenerReportsOnlyQuickFailures(t *testing.T) {
	needSh(t)
	if err := runOpener(exec.Command("sh", "-c", "exit 3"), time.Minute); err == nil {
		t.Error("a failure wasn't reported")
	}
	if err := runOpener(exec.Command("sh", "-c", "exit 3"), 0); err != nil {
		t.Errorf("closing an app later isn't a failure to open: %v", err)
	}
	if err := runOpener(exec.Command("sh", "-c", "exit 0"), time.Minute); err != nil {
		t.Error(err)
	}
	if err := runOpener(exec.Command("no-such-opener"), time.Minute); err == nil || !strings.Contains(err.Error(), "no-such-opener isn't installed") {
		t.Errorf("err = %v", err)
	}
	cmd := exec.Command("sh", "-c", "exit 0")
	detach(cmd)
	if err := runOpener(cmd, time.Minute); err != nil {
		t.Errorf("detached: %v", err)
	}

	m, _ := newTestModel(t, 1)
	m.Update(openFailedMsg{"a.txt", fmt.Errorf("no app could open it")})
	if !m.messageErr || m.message != "can't open a.txt: no app could open it" {
		t.Errorf("msg %q", m.message)
	}
}

func TestClipboardCommands(t *testing.T) {
	for _, c := range []struct {
		goos string
		env  map[string]string
		want []string
	}{
		{"darwin", nil, []string{"pbcopy"}},
		{"linux", nil, nil}, // for instance over SSH
		{"linux", map[string]string{"DISPLAY": ":0"}, []string{"xclip", "xsel"}},
		{"linux", map[string]string{"DISPLAY": ":0", "WAYLAND_DISPLAY": "wayland-0"}, []string{"wl-copy", "xclip", "xsel"}},
	} {
		var got []string
		for _, args := range clipboardCommands(c.goos, func(k string) string { return c.env[k] }) {
			got = append(got, args[0])
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %v: got %v, want %v", c.goos, c.env, got, c.want)
		}
	}
}

func TestRunClipboard(t *testing.T) {
	needSh(t)
	out := filepath.Join(t.TempDir(), "out")
	// Like xclip, this leaves something running in the background.
	start := time.Now()
	if err := runClipboard([]string{"sh", "-c", `cat > "$0"; sleep 5 &`, out}, "/a b/blåbær", time.Minute); err != nil {
		t.Error(err)
	}
	if got, _ := os.ReadFile(out); string(got) != "/a b/blåbær" {
		t.Errorf("got %q", got)
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("waited %v for the background program", d)
	}
	if runClipboard([]string{"sh", "-c", "exec sleep 30"}, "x", 50*time.Millisecond) == nil {
		t.Error("a program that hangs should fail")
	}
	if runClipboard([]string{"no-such-clipboard"}, "x", time.Second) == nil {
		t.Error("a missing program should fail")
	}
}

func TestCopyMessageIsHonest(t *testing.T) {
	m, _ := newTestModel(t, 0)
	m.Update(copiedMsg{path: "/a"})
	if m.message != "copied /a" {
		t.Errorf("msg %q", m.message)
	}
	m.Update(copiedMsg{path: "/a", viaTerminal: true})
	if !strings.HasPrefix(m.message, "asked the terminal") || m.messageErr {
		t.Errorf("msg %q", m.message)
	}
}

// luminance and contrast follow the WCAG definitions.
func luminance(t *testing.T, color string) float64 {
	t.Helper()
	n, err := strconv.Atoi(color)
	if err != nil || n < 16 {
		t.Fatalf("not a fixed 256-color: %q", color)
	}
	rgb := termenv.ConvertToRGB(termenv.ANSI256Color(n))
	lin := func(c float64) float64 {
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(rgb.R) + 0.7152*lin(rgb.G) + 0.0722*lin(rgb.B)
}

func contrast(a, b float64) float64 { return (max(a, b) + 0.05) / (min(a, b) + 0.05) }

func TestLightThemeIsReadable(t *testing.T) {
	for name, color := range map[string]lipgloss.AdaptiveColor{
		"accent": colAccent, "dir": colDir, "text": colText, "strong": colStrong, "muted": colMuted, "warn": colWarn,
	} {
		if c := contrast(luminance(t, color.Light), 1); c < 4.5 {
			t.Errorf("%s on white has a contrast of %.1f, want at least 4.5", name, c)
		}
	}
	if c := contrast(luminance(t, colStrong.Light), luminance(t, colInputBg.Light)); c < 4.5 {
		t.Errorf("typed text has a contrast of %.1f", c)
	}
	if c := contrast(luminance(t, string(colSelectFg)), luminance(t, string(colSelectBg))); c < 4.5 {
		t.Errorf("the selected row has a contrast of %.1f", c)
	}
}

func TestThemeSetting(t *testing.T) {
	profile, dark := renderer.ColorProfile(), renderer.HasDarkBackground()
	renderer.SetColorProfile(termenv.ANSI256)
	defer func() {
		renderer.SetColorProfile(profile)
		renderer.SetHasDarkBackground(dark)
	}()
	for theme, code := range map[string]string{"light": "38;5;235m", "DARK": "38;5;252m"} {
		t.Setenv("NAVCD_THEME", theme)
		DetectTheme()
		if got := fileStyle.Render("x"); !strings.Contains(got, code) {
			t.Errorf("%s: got %q", theme, got)
		}
	}
}
