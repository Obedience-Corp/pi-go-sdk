package pi

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestLocateBinaryEnvOverrideExecutableFile(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	t.Setenv(EnvBin, exe)
	t.Setenv(EnvBinObey, "")

	got, err := LocateBinary()
	if err != nil {
		t.Fatalf("LocateBinary: %v", err)
	}
	if got != exe {
		t.Fatalf("got %q, want %q", got, exe)
	}
}

func TestLocateBinaryEnvOverrideMissingFile(t *testing.T) {
	t.Setenv(EnvBin, "/nonexistent/path/pi")
	t.Setenv(EnvBinObey, "")

	_, err := LocateBinary()
	if err == nil {
		t.Fatal("expected an error for a missing override binary")
	}
	if !errors.Is(err, os.ErrNotExist) && !packagesKind(err, KindLocate) {
		t.Fatalf("want locate/not-exist error, got: %v", err)
	}
}

func TestLocateBinaryEmptyPATH(t *testing.T) {
	t.Setenv(EnvBin, "")
	t.Setenv(EnvBinObey, "")
	t.Setenv("PATH", "")

	_, err := LocateBinary()
	if err == nil {
		t.Fatal("expected an error with an empty PATH")
	}
	if !packagesKind(err, KindLocate) {
		t.Fatalf("want KindLocate, got: %v", err)
	}
}

func TestLocateBinaryBareNameResolvesOnPATH(t *testing.T) {
	if _, err := LocateBinary(); err != nil {
		// No pi on this machine's PATH and no override: ambient lookup must
		// fail cleanly rather than return a directory.
		if !packagesKind(err, KindLocate) {
			t.Fatalf("want KindLocate fallback, got: %v", err)
		}
	}
	t.Setenv(EnvBin, defaultBinName)
	t.Setenv(EnvBinObey, "")
	got, err := LocateBinary()
	if err != nil {
		t.Skipf("no pi on PATH to resolve the bare name against: %v", err)
	}
	for _, seg := range strings.Split(got, string(os.PathSeparator))[1:] {
		if seg == "" || seg == "." {
			t.Fatalf("resolved path has a degenerate segment: %q", got)
		}
	}
}

func packagesKind(err error, want Kind) bool {
	return IsKind(err, want)
}

func TestClientResolveBinaryRejectsNonExecutable(t *testing.T) {
	c := NewClient("/definitely/not/a/binary/pi")
	_, err := c.resolveBinary()
	if !IsKind(err, KindLocate) {
		t.Fatalf("want KindLocate, got: %v", err)
	}
}
