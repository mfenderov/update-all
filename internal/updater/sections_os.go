package updater

import "os/exec"

// osSections returns the OS update sections for goos in canonical order.
func osSections(goos string) []Section {
	switch goos {
	case "linux":
		return []Section{
			commandSection("apt", "apt",
				commandStep("sudo", "apt", "update"),
				commandStep("sudo", "apt", "full-upgrade", "-y"),
				commandStep("sudo", "apt", "autoremove", "-y"),
			),
			releaseUpgradeSection(),
		}
	case "darwin":
		return []Section{
			commandSection("softwareupdate", "softwareupdate",
				commandStep("sudo", "softwareupdate", "-i", "-a"),
			),
			commandSection("mas", "mas",
				commandStep("mas", "upgrade"),
			),
		}
	default:
		return nil
	}
}

func releaseUpgradeSection() Section {
	return Section{
		ID:        "release-upgrade",
		Label:     "release-upgrade",
		Available: toolAvailable("do-release-upgrade"),
		Interactive: func() *exec.Cmd {
			return exec.Command("do-release-upgrade")
		},
	}
}

// RequiresSudo reports whether any section in sections needs a sudo password
// check.
func RequiresSudo(sections []Section) bool {
	for _, sec := range sections {
		if sec.ID == "apt" || sec.ID == "softwareupdate" {
			return true
		}
	}
	return false
}
