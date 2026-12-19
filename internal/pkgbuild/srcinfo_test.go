package pkgbuild

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func requireMakepkg(t *testing.T) {
	t.Helper()
	required := os.Getenv("AUTO_AUR_REQUIRE_MAKEPKG") != ""
	missing := func(why string) {
		if required {
			t.Fatalf("AUTO_AUR_REQUIRE_MAKEPKG is set but %s", why)
		}
		t.Skip(why)
	}
	if _, err := exec.LookPath("makepkg"); err != nil {
		missing("makepkg is not installed")
	}
	if os.Geteuid() == 0 {
		missing("makepkg refuses to run as root")
	}
}

func TestSrcinfoRunsMakepkg(t *testing.T) {
	requireMakepkg(t)

	src, err := Render(base())
	if err != nil {
		t.Fatal(err)
	}
	got, err := Srcinfo(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"pkgbase = demo-bin\n",
		"\tpkgver = v1.2.3\n",
		"\tpkgrel = 1\n",
		"\tdepends = glibc\n",
		"\tprovides = demo\n",
		"\npkgname = demo-bin\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in .SRCINFO:\n%s", want, got)
		}
	}
}
