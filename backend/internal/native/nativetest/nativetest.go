// Package nativetest helps tests that run real tools.
package nativetest

import (
	"os"
	"testing"

	"tinypdf/internal/native"
)

// Sandbox gives a sandbox in which every one of tools can run. Where one can't,
// the test is skipped, or fails when TINYPDF_REQUIRE_TOOLS is set, as it is in
// the image CI tests in.
//
// The sandbox starts the test binary, so the TestMain of the package has to call
// native.Dispatch(os.Args) first.
func Sandbox(t testing.TB, tools ...native.Tool) *native.Sandbox {
	t.Helper()
	s := native.NewSandbox()
	err := s.Check()
	for _, tool := range tools {
		if err == nil {
			err = s.Available(tool)
		}
	}
	switch {
	case err == nil:
	case os.Getenv("TINYPDF_REQUIRE_TOOLS") != "":
		t.Fatal(err)
	default:
		t.Skip(err)
	}
	return s
}
