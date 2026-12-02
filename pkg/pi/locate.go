package pi

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Environment variables the SDK reads when locating the pi binary. They are
// SDK-level launcher overrides and are deliberately distinct from pi's own
// PI_CODING_AGENT_* configuration variables.
const (
	EnvBin     = "PI_BIN"      // explicit path or command name
	EnvBinObey = "OBEY_PI_BIN" // Obedience Corp workspace fallback
)

const defaultBinName = "pi"

// LocateBinary resolves the pi binary. Precedence:
//
//  1. $PI_BIN
//  2. $OBEY_PI_BIN
//  3. the command `pi` on $PATH
//
// A path-style override must point at an executable file (directories are
// rejected). A bare command name is re-resolved against PATH. The PATH search
// skips entries that are directories named `pi`, which os/exec.LookPath
// otherwise accepts.
func LocateBinary() (string, error) {
	for _, key := range []string{EnvBin, EnvBinObey} {
		raw := strings.TrimSpace(os.Getenv(key))
		if raw == "" {
			continue
		}
		resolved, err := resolveExecutable(raw)
		if err != nil {
			return "", &Error{
				Kind:    KindLocate,
				Message: fmt.Sprintf("$%s=%q does not point at an executable file", key, raw),
				Err:     err,
			}
		}
		return resolved, nil
	}

	candidates := []string{defaultBinName}
	if runtime.GOOS == "windows" {
		candidates = []string{"pi.exe", "pi.cmd", "pi.bat", "pi"}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			dir = "."
		}
		for _, name := range candidates {
			cand := filepath.Join(dir, name)
			if isExecutableFile(cand) {
				return cand, nil
			}
		}
	}
	if p, err := exec.LookPath(candidates[0]); err == nil && isExecutableFile(p) {
		return p, nil
	}
	return "", &Error{
		Kind:    KindLocate,
		Message: "pi binary not found on PATH; install pi or set PI_BIN",
		Err:     exec.ErrNotFound,
	}
}

func resolveExecutable(bin string) (string, error) {
	if strings.ContainsRune(bin, filepath.Separator) || (filepath.Separator != '/' && strings.ContainsRune(bin, '/')) {
		if isExecutableFile(bin) {
			return bin, nil
		}
		return "", os.ErrNotExist
	}
	// Bare command name: resolve on PATH with the same directory guard.
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			dir = "."
		}
		cand := filepath.Join(dir, bin)
		if isExecutableFile(cand) {
			return cand, nil
		}
	}
	return "", exec.ErrNotFound
}

func isExecutableFile(path string) bool {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return fi.Mode().Perm()&0o111 != 0
}
