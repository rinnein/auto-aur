package whisrs

import (
	"fmt"
	"strings"

	"github.com/rinnein/auto-aur/internal/conf"
	"github.com/rinnein/auto-aur/internal/pkgbuild"
	"github.com/rinnein/auto-aur/repo"
)

const (
	releaseRepo = "rinnein/auto-aur"
	releaseTag  = "whisrs"

	pkgVulkan = "whisrs-vulkan-bin"
	pkgCUDA   = "whisrs-cuda-bin"

	virtualName = "whisrs"
	pkgURL      = "https://github.com/y0sif/whisrs"
	licenseName = "MIT"
	baseDesc    = "Linux-first voice-to-text dictation tool, written in Rust"
)

var (
	baseDepends = []string{"gcc-libs", "alsa-lib", "libxkbcommon"}
	conflicts   = []string{"whisrs", "whisrs-git"}
	binOptions  = []string{"!strip", "!debug"}
)

type backendSpec struct {
	pkgName      string
	descSuffix   string
	extraDepends []string
}

var (
	vulkanSpec = backendSpec{
		pkgName:      pkgVulkan,
		descSuffix:   "Vulkan, prebuilt binary",
		extraDepends: []string{"vulkan-icd-loader", "vulkan-driver"},
	}
	cudaSpec = backendSpec{
		pkgName:      pkgCUDA,
		descSuffix:   "NVIDIA CUDA, prebuilt binary",
		extraDepends: []string{"cuda", "nvidia-utils"},
	}
)

func init() {
	repo.Register(pkgVulkan, &Generator{spec: vulkanSpec})
	repo.Register(pkgCUDA, &Generator{spec: cudaSpec})
}

type Generator struct {
	spec       backendSpec
	maintainer string
}

func (g *Generator) Pkgname() string { return g.spec.pkgName }

func (g *Generator) Wanted() repo.Wanted {
	return repo.Wanted{Repo: releaseRepo, Tag: releaseTag}
}

func (g *Generator) WithMaintainer(m string, _ conf.Overrides) repo.Generator {
	cp := *g
	cp.maintainer = m
	return &cp
}

func (g *Generator) pkgdesc() string {
	return fmt.Sprintf("%s (%s)", baseDesc, g.spec.descSuffix)
}

func (g *Generator) depends() []string {
	out := make([]string, 0, len(baseDepends)+len(g.spec.extraDepends))
	out = append(out, baseDepends...)
	out = append(out, g.spec.extraDepends...)
	return out
}

func (g *Generator) releaseAsset(up repo.Upstream) (repo.Asset, error) {
	prefix := g.spec.pkgName + "-"
	const suffix = "-x86_64.pkg.tar.zst"
	for _, a := range up.Assets {
		if strings.HasPrefix(a.Name, prefix) && strings.HasSuffix(a.Name, suffix) {
			return a, nil
		}
	}
	return repo.Asset{}, fmt.Errorf("%s: release %s has no x86_64 .pkg.tar.zst asset", g.spec.pkgName, up.Tag)
}

func sumsAsset(up repo.Upstream) (repo.Asset, bool) {
	for _, a := range up.Assets {
		if a.Name == "SHA256SUMS" {
			return a, true
		}
	}
	return repo.Asset{}, false
}

func (g *Generator) Pkgver(up repo.Upstream) (string, error) {
	ver := up.Version
	if ver == "" {
		asset, err := g.releaseAsset(up)
		if err != nil {
			return "", err
		}
		v, ok := versionFromAsset(g.spec.pkgName, asset.Name)
		if !ok {
			return "", fmt.Errorf("%s: cannot determine a version for release %s", g.spec.pkgName, up.Tag)
		}
		ver = v
	}
	if err := checkPkgver(g.spec.pkgName, ver); err != nil {
		return "", err
	}
	return ver, nil
}

func checkPkgver(pkg, ver string) error {
	if ver == "" {
		return fmt.Errorf("%s: empty pkgver", pkg)
	}
	if strings.ContainsAny(ver, " \t\n/:-") {
		return fmt.Errorf("%s: upstream version %q cannot be a pkgver (contains a forbidden character)", pkg, ver)
	}
	for _, r := range ver {
		if r > 127 {
			return fmt.Errorf("%s: upstream version %q is not ASCII", pkg, ver)
		}
	}
	return nil
}

// versionFromAsset parses <pkg>-<ver>-<rel>-x86_64.pkg.tar.zst.
func versionFromAsset(pkg, name string) (string, bool) {
	prefix := pkg + "-"
	const suffix = "-x86_64.pkg.tar.zst"
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return "", false
	}
	verRel := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
	i := strings.LastIndex(verRel, "-")
	if i <= 0 {
		return "", false
	}
	return verRel[:i], true
}

func sumFromSums(sums, name string) string {
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		file := strings.TrimPrefix(fields[1], "*")
		if file == name {
			return fields[0]
		}
	}
	return ""
}

func checksum(pkg string, ctx repo.Context, asset repo.Asset) (string, error) {
	if sums, ok := sumsAsset(ctx.Upstream); ok && ctx.Net.Checksum != nil {
		if body, err := ctx.Net.Checksum(sums.URL); err == nil {
			if sum := sumFromSums(body, asset.Name); sum != "" {
				return sum, nil
			}
		}
	}
	if asset.SHA256 != "" {
		return asset.SHA256, nil
	}
	if ctx.Net.Digest != nil {
		sum, err := ctx.Net.Digest(asset.URL, "sha256")
		if err != nil {
			return "", fmt.Errorf("%s: checksum %s: %w", pkg, asset.Name, err)
		}
		return sum, nil
	}
	return "", fmt.Errorf("%s: no checksum available for %s", pkg, asset.Name)
}

func quoteAll(in []string) string {
	parts := make([]string, len(in))
	for i, p := range in {
		parts[i] = "'" + p + "'"
	}
	return strings.Join(parts, " ")
}

func (g *Generator) Render(ctx repo.Context) (repo.Generated, error) {
	asset, err := g.releaseAsset(ctx.Upstream)
	if err != nil {
		return repo.Generated{}, err
	}
	ver, err := g.Pkgver(ctx.Upstream)
	if err != nil {
		return repo.Generated{}, err
	}
	sum, err := checksum(g.spec.pkgName, ctx, asset)
	if err != nil {
		return repo.Generated{}, err
	}
	if len(sum) != 64 || strings.Trim(sum, "0123456789abcdef") != "" {
		return repo.Generated{}, fmt.Errorf("%s: unexpected sha256 %q for %s", g.spec.pkgName, sum, asset.Name)
	}

	pkgrel := ctx.Pkgrel
	if pkgrel == 0 {
		pkgrel = 1
	}
	desc := g.pkgdesc()
	deps := g.depends()

	var b strings.Builder
	fmt.Fprintf(&b, "# Maintainer: %s\n\n", g.maintainer)
	fmt.Fprintf(&b, "pkgname=%s\n", g.spec.pkgName)
	fmt.Fprintf(&b, "pkgver=%s\n", ver)
	fmt.Fprintf(&b, "pkgrel=%d\n", pkgrel)
	fmt.Fprintf(&b, "pkgdesc=\"%s\"\n", desc)
	b.WriteString("arch=('x86_64')\n")
	fmt.Fprintf(&b, "url=\"%s\"\n", pkgURL)
	fmt.Fprintf(&b, "license=('%s')\n", licenseName)
	fmt.Fprintf(&b, "depends=(%s)\n", quoteAll(deps))
	fmt.Fprintf(&b, "provides=('%s')\n", virtualName)
	fmt.Fprintf(&b, "conflicts=(%s)\n", quoteAll(conflicts))
	fmt.Fprintf(&b, "options=(%s)\n\n", quoteAll(binOptions))
	fmt.Fprintf(&b, "_archive=\"%s\"\n", asset.Name)
	fmt.Fprintf(&b, "source_x86_64=(\"${_archive}::%s\")\n", asset.URL)
	b.WriteString("noextract=(\"${_archive}\")\n")
	fmt.Fprintf(&b, "sha256sums_x86_64=('%s')\n", sum)
	b.WriteString(`
package() {
  bsdtar -xf "${srcdir}/${_archive}" -C "${pkgdir}" \
    --exclude .PKGINFO --exclude .BUILDINFO --exclude .MTREE --exclude .INSTALL --exclude .CHANGELOG
}
`)

	src := b.String()
	return repo.Generated{
		Pkgname:     g.spec.pkgName,
		Pkgver:      ver,
		Pkgrel:      pkgrel,
		PKGBUILD:    src,
		Fields:      pkgbuild.Parse(src),
		Fingerprint: ctx.Upstream.Fingerprint,
	}, nil
}
