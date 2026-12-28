package updater

import "os/exec"

// osSections returns the OS update sections for goos in canonical order.
func osSections(goos string) []Section {
	switch goos {
	case "linux":
		return []Section{
			withOSMetadata(commandSection("apt", "apt",
				commandStep("sudo", "apt", "update"),
				commandStep("sudo", "apt", "full-upgrade", "-y"),
				commandStep("sudo", "apt", "autoremove", "-y"),
			), goos, "apt", true),
			withOSMetadata(releaseUpgradeSection(), goos, "do-release-upgrade", false),
		}
	case "darwin":
		return []Section{
			withOSMetadata(commandSection("softwareupdate", "softwareupdate",
				commandStep("sudo", "softwareupdate", "-i", "-a"),
			), goos, "softwareupdate", true),
			withOSMetadata(commandSection("mas", "mas",
				commandStep("mas", "upgrade"),
			), goos, "mas", false),
		}
	default:
		return nil
	}
}

func withOSMetadata(sec Section, goos, require string, sudo bool) Section {
	sec.Source = SourceBuiltin
	sec.Platform = []string{goos}
	sec.Require = require
	sec.Sudo = sudo
	sec.Editable = false
	return sec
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
		if sec.Sudo {
			return true
		}
	}
	return false
}
