package updater

import (
	"context"
	"io"
	"os"
	"os/exec"
)

// SudoCheckInteractive runs sudo -v with the terminal attached so the user can
// enter a password.
func SudoCheckInteractive(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "sudo", "-v")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// SudoCheckNonInteractive runs sudo -n -v with stdin closed. It fails when sudo
// would need to prompt for a password.
func SudoCheckNonInteractive(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "sudo", "-n", "-v")
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Run()
}

// SudoInvalidate clears cached sudo credentials for the current user.
func SudoInvalidate(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "sudo", "-k")
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Run()
}
