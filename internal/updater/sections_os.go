package updater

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
