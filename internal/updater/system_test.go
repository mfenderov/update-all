package updater

import (
	"context"
	"testing"
)

func TestSudoCheckNonInteractive(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "sudo", "")

		if err := SudoCheckNonInteractive(context.Background()); err != nil {
			t.Fatalf("SudoCheckNonInteractive() = %v, want nil", err)
		}
		assertLog(t, env.logPath, "sudo -n -v")
	})

	t.Run("failure", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "sudo", "exit 1")

		if err := SudoCheckNonInteractive(context.Background()); err == nil {
			t.Fatal("SudoCheckNonInteractive() = nil, want error")
		}
		assertLog(t, env.logPath, "sudo -n -v")
	})
}

func TestSudoCheckInteractive(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "sudo", "")

	if err := SudoCheckInteractive(context.Background()); err != nil {
		t.Fatalf("SudoCheckInteractive() = %v, want nil", err)
	}
	assertLog(t, env.logPath, "sudo -v")
}

func TestSudoInvalidate(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "sudo", "")
		if err := SudoInvalidate(context.Background()); err != nil {
			t.Fatalf("SudoInvalidate() = %v, want nil", err)
		}
		assertLog(t, env.logPath, "sudo -k")
	})
	t.Run("failure", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "sudo", "exit 1")
		if err := SudoInvalidate(context.Background()); err == nil {
			t.Fatal("SudoInvalidate() = nil, want error")
		}
		assertLog(t, env.logPath, "sudo -k")
	})
}
