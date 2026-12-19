package pkgbuild

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Srcinfo generates .SRCINFO from PKGBUILD content using makepkg --printsrcinfo.
func Srcinfo(pkgbuild string) (string, error) {
	if _, err := exec.LookPath("makepkg"); err != nil {
		return "", fmt.Errorf("pkgbuild: makepkg is not installed: %w", err)
	}
	if os.Geteuid() == 0 {
		return "", fmt.Errorf("pkgbuild: makepkg refuses to run as root")
	}
	dir, err := os.MkdirTemp("", "auto-aur-srcinfo-*")
	if err != nil {
		return "", fmt.Errorf("pkgbuild: create temp dir: %w", err)
	}
	defer os.RemoveAll(dir)

	if err := os.WriteFile(filepath.Join(dir, "PKGBUILD"), []byte(pkgbuild), 0o644); err != nil {
		return "", fmt.Errorf("pkgbuild: write PKGBUILD: %w", err)
	}

	cmd := exec.Command("makepkg", "--printsrcinfo")
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return "", fmt.Errorf("pkgbuild: makepkg --printsrcinfo: %w: %s", err, msg)
		}
		return "", fmt.Errorf("pkgbuild: makepkg --printsrcinfo: %w", err)
	}
	return stdout.String(), nil
}
