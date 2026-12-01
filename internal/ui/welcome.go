package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/fatih/color"
)

func PrintWelcome(welcome, version, exitHint, upgradeHint string) {
	titleLine := fmt.Sprintf("%s %s", welcome, version)
	sep := SeparatorLineWidth(max(lipgloss.Width(titleLine), lipgloss.Width(exitHint)))
	fmt.Println(sep)
	color.New(color.Bold).Println(titleLine)
	keyHintStyle.Println(exitHint)
	fmt.Println(sep)
	PrintRegionEnd()

	if upgradeHint == "" {
		return
	}
	for _, line := range strings.Split(upgradeHint, "\n") {
		color.Yellow("%s", line)
	}
	PrintRegionEnd()
}
