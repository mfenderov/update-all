package main

import "io"

// runRun is a temporary placeholder for Task 5; Task 6 replaces it with the
// full run implementation.
func runRun(args []string, stdout, stderr io.Writer) int {
	return writeCLIError(stderr, false, cliError{Code: "usage", Message: "run is not available yet"})
}
