//go:build ignore

// Release packaging and Gitea/Forgejo release publishing helper.
// Uses only the Go standard library so CI/release runners don't depend on
// external zip/tar/jq/curl binaries.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type target struct {
	GOOS   string
	GOARCH string
}

var targets = []target{
	{GOOS: "linux", GOARCH: "amd64"},
	{GOOS: "linux", GOARCH: "arm64"},
	{GOOS: "windows", GOARCH: "amd64"},
	{GOOS: "windows", GOARCH: "arm64"},
	{GOOS: "darwin", GOARCH: "amd64"},
	{GOOS: "darwin", GOARCH: "arm64"},
}

func main() {
	if len(os.Args) < 2 {
		fatalf("usage: go run scripts/release.go <package|publish-gitea> ...")
	}
	switch os.Args[1] {
	case "package":
		if len(os.Args) != 5 {
			fatalf("usage: go run scripts/release.go package <tag> <commit> <build-date>")
		}
		if err := cmdPackage(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			fatalf("package failed: %v", err)
		}
	case "package-desktop":
		if len(os.Args) != 5 {
			fatalf("usage: go run scripts/release.go package-desktop <tag> <commit> <build-date>")
		}
		if err := cmdPackageDesktop(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			fatalf("package-desktop failed: %v", err)
		}
	case "publish-gitea":
		if len(os.Args) != 5 {
			fatalf("usage: go run scripts/release.go publish-gitea <tag> <sha> <prerelease:true|false>")
		}
		if err := cmdPublishGitea(os.Args[2], os.Args[3], os.Args[4] == "true"); err != nil {
			fatalf("publish-gitea failed: %v", err)
		}
	default:
		fatalf("unknown subcommand %q", os.Args[1])
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func cmdPackage(tag, commit, buildDate string) error {
	const pkg = "github.com/jaylen/factorio-modpackmanager/internal/cli"
	distDir := "dist"
	if err := os.RemoveAll(distDir); err != nil {
		return err
	}
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		return err
	}

	ldflags := fmt.Sprintf("-s -w -X %s.Version=%s -X %s.Commit=%s -X %s.BuildDate=%s",
		pkg, tag, pkg, commit, pkg, buildDate)

	var oxipngAssets []ghAsset
	if os.Getenv("SKIP_OXIPNG_BUNDLE") != "1" {
		var oxiTag string
		var oxiErr error
		oxiTag, oxipngAssets, oxiErr = fetchLatestOxipngAssets()
		if oxiErr != nil {
			fmt.Fprintf(os.Stderr, "Warning: could not fetch oxipng release metadata (%v); packaging fmm without bundled oxipng.\n", oxiErr)
		} else {
			fmt.Printf("Bundling oxipng %s alongside fmm in each platform archive\n", oxiTag)
		}
	}
	oxipngCache := make(map[string][]byte) // asset download URL -> extracted oxipng binary bytes

	type buildVariant struct {
		prefix string
		tags   string
	}
	variants := []buildVariant{
		{prefix: "fmm", tags: ""},          // All-in-One: CLI + TUI + embedded Web UI
		{prefix: "fmm-cli", tags: "noweb"}, // Standalone CLI + TUI only (no embedded Web UI)
	}

	var archives []string
	for _, t := range targets {
		for _, v := range variants {
			name := fmt.Sprintf("%s_%s_%s_%s", v.prefix, tag, t.GOOS, t.GOARCH)
			stageDir := filepath.Join(distDir, name)
			if err := os.MkdirAll(stageDir, 0o755); err != nil {
				return err
			}

			ext := ""
			if t.GOOS == "windows" {
				ext = ".exe"
			}
			binName := "fmm" + ext
			binPath := filepath.Join(stageDir, binName)

			fmt.Printf("Building %s (%s/%s) -> %s\n", v.prefix, t.GOOS, t.GOARCH, name)
			buildArgs := []string{"build", "-trimpath"}
			if v.tags != "" {
				buildArgs = append(buildArgs, "-tags", v.tags)
			}
			buildArgs = append(buildArgs, "-ldflags", ldflags, "-o", binPath, "./cmd/fmm")
			cmd := exec.Command("go", buildArgs...)
			cmd.Env = append(os.Environ(),
				"CGO_ENABLED=0",
				"GOOS="+t.GOOS,
				"GOARCH="+t.GOARCH,
			)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("go build %s %s/%s: %w", v.prefix, t.GOOS, t.GOARCH, err)
			}

			filesToPack := []string{binName}
			execFiles := map[string]bool{binName: true}

			// Bundle matching oxipng binary right next to fmm so lossless PNG optimization works out of the box!
			if len(oxipngAssets) > 0 {
				if asset, ok := matchOxipngAsset(oxipngAssets, t.GOOS, t.GOARCH); ok {
					oxiName := "oxipng" + ext
					binBytes, cached := oxipngCache[asset.DownloadURL]
					if !cached {
						var dlErr error
						binBytes, dlErr = downloadAndExtractOxipng(asset.DownloadURL, oxiName)
						if dlErr != nil {
							fmt.Fprintf(os.Stderr, "Warning: failed to bundle %s for %s/%s: %v\n", asset.Name, t.GOOS, t.GOARCH, dlErr)
						} else {
							oxipngCache[asset.DownloadURL] = binBytes
						}
					}
					if len(binBytes) > 0 {
						if err := os.WriteFile(filepath.Join(stageDir, oxiName), binBytes, 0o755); err != nil {
							return err
						}
						filesToPack = append(filesToPack, oxiName)
						execFiles[oxiName] = true
						fmt.Printf("  + bundled %s (%s)\n", oxiName, asset.Name)
					}
				}
			}

			// Copy README.md and LICENSE (if present) into staging directory.
			for _, extra := range []string{"README.md", "LICENSE"} {
				if data, err := os.ReadFile(extra); err == nil {
					if err := os.WriteFile(filepath.Join(stageDir, extra), data, 0o644); err != nil {
						return err
					}
					filesToPack = append(filesToPack, extra)
				}
			}

			var archiveName string
			if t.GOOS == "windows" {
				archiveName = name + ".zip"
				if err := writeZip(filepath.Join(distDir, archiveName), name, stageDir, filesToPack); err != nil {
					return err
				}
			} else {
				archiveName = name + ".tar.gz"
				if err := writeTarGz(filepath.Join(distDir, archiveName), name, stageDir, filesToPack, execFiles); err != nil {
					return err
				}
			}
			archives = append(archives, archiveName)
			if err := os.RemoveAll(stageDir); err != nil {
				return err
			}
		}
	}

	sort.Strings(archives)
	var sumBuf bytes.Buffer
	for _, a := range archives {
		h, err := sha256File(filepath.Join(distDir, a))
		if err != nil {
			return err
		}
		fmt.Fprintf(&sumBuf, "%s  %s\n", h, a)
	}
	checksumPath := filepath.Join(distDir, "checksums.txt")
	if err := os.WriteFile(checksumPath, sumBuf.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Printf("\nGenerated %s:\n%s", checksumPath, sumBuf.String())
	return nil
}

// cmdPackageDesktop builds the native Wails desktop binary (`fmm-desktop`) for the current host OS/arch,
// bundles matching oxipng + a Linux .desktop launcher, writes the archive into dist/, and updates dist/checksums.txt.
func cmdPackageDesktop(tag, commit, buildDate string) error {
	distDir := "dist"
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		return err
	}

	goos, goarch := runtime.GOOS, runtime.GOARCH
	name := fmt.Sprintf("fmm-desktop_%s_%s_%s", tag, goos, goarch)
	stageDir := filepath.Join(distDir, name)
	if err := os.RemoveAll(stageDir); err != nil {
		return err
	}
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return err
	}

	ext := ""
	tags := "desktop,production"
	if goos == "windows" {
		ext = ".exe"
	} else if goos == "linux" {
		tags = "desktop,production,webkit2_41"
	}
	binName := "fmm-desktop" + ext
	absBinPath, err := filepath.Abs(filepath.Join(stageDir, binName))
	if err != nil {
		return err
	}

	fmt.Printf("Building fmm-desktop (%s/%s) -> %s\n", goos, goarch, name)
	cmd := exec.Command("go", "build", "-trimpath", "-tags", tags, "-ldflags", "-s -w", "-o", absBinPath, ".")
	cmd.Dir = "desktop"
	cmd.Env = append(os.Environ(), "CGO_ENABLED=1")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build fmm-desktop: %w", err)
	}

	filesToPack := []string{binName}
	execFiles := map[string]bool{binName: true}

	if os.Getenv("SKIP_OXIPNG_BUNDLE") != "1" {
		if _, oxipngAssets, oxiErr := fetchLatestOxipngAssets(); oxiErr == nil && len(oxipngAssets) > 0 {
			if asset, ok := matchOxipngAsset(oxipngAssets, goos, goarch); ok {
				oxiName := "oxipng" + ext
				if binBytes, dlErr := downloadAndExtractOxipng(asset.DownloadURL, oxiName); dlErr == nil && len(binBytes) > 0 {
					if err := os.WriteFile(filepath.Join(stageDir, oxiName), binBytes, 0o755); err != nil {
						return err
					}
					filesToPack = append(filesToPack, oxiName)
					execFiles[oxiName] = true
					fmt.Printf("  + bundled %s (%s)\n", oxiName, asset.Name)
				}
			}
		}
	}

	if goos == "linux" {
		desktopFile := "[Desktop Entry]\nType=Application\nName=FMM — Factorio ModPack Manager\nComment=Prism-style external Factorio ModPack Manager\nExec=fmm-desktop\nTerminal=false\nCategories=Game;Utility;\n"
		if err := os.WriteFile(filepath.Join(stageDir, "fmm-desktop.desktop"), []byte(desktopFile), 0o644); err != nil {
			return err
		}
		filesToPack = append(filesToPack, "fmm-desktop.desktop")
	}

	for _, extra := range []string{"README.md", "LICENSE"} {
		if data, err := os.ReadFile(extra); err == nil {
			if err := os.WriteFile(filepath.Join(stageDir, extra), data, 0o644); err != nil {
				return err
			}
			filesToPack = append(filesToPack, extra)
		}
	}

	var archiveName string
	if goos == "windows" {
		archiveName = name + ".zip"
		if err := writeZip(filepath.Join(distDir, archiveName), name, stageDir, filesToPack); err != nil {
			return err
		}
	} else {
		archiveName = name + ".tar.gz"
		if err := writeTarGz(filepath.Join(distDir, archiveName), name, stageDir, filesToPack, execFiles); err != nil {
			return err
		}
	}
	_ = os.RemoveAll(stageDir)

	h, err := sha256File(filepath.Join(distDir, archiveName))
	if err != nil {
		return err
	}
	checksumPath := filepath.Join(distDir, "checksums.txt")
	existing, _ := os.ReadFile(checksumPath)
	line := fmt.Sprintf("%s  %s\n", h, archiveName)
	if !strings.Contains(string(existing), archiveName) {
		existing = append(existing, []byte(line)...)
		if err := os.WriteFile(checksumPath, existing, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("Packaged %s (%s)\n", archiveName, h)
	return nil
}

func writeTarGz(outPath, rootPrefix, stageDir string, files []string, execFiles map[string]bool) error {
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz := gzip.NewWriter(f)
	defer gz.Close()

	tw := tar.NewWriter(gz)
	defer tw.Close()

	for _, rel := range files {
		full := filepath.Join(stageDir, rel)
		info, err := os.Stat(full)
		if err != nil {
			return err
		}
		mode := int64(0o644)
		if execFiles[rel] {
			mode = 0o755
		}
		hdr := &tar.Header{
			Name:    rootPrefix + "/" + rel,
			Size:    info.Size(),
			Mode:    mode,
			ModTime: info.ModTime(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		src, err := os.Open(full)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, src)
		src.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func writeZip(outPath, rootPrefix, stageDir string, files []string) error {
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	defer zw.Close()

	for _, rel := range files {
		full := filepath.Join(stageDir, rel)
		info, err := os.Stat(full)
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = rootPrefix + "/" + rel
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		src, err := os.Open(full)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, src)
		src.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type giteaRelease struct {
	ID      int64        `json:"id"`
	TagName string       `json:"tag_name"`
	Assets  []giteaAsset `json:"assets"`
}

type giteaAsset struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func cmdPublishGitea(tag, sha string, prerelease bool) error {
	apiURL := strings.TrimRight(os.Getenv("GITHUB_API_URL"), "/")
	if apiURL == "" {
		if srv := strings.TrimRight(os.Getenv("GITHUB_SERVER_URL"), "/"); srv != "" {
			apiURL = srv + "/api/v1"
		}
	}
	repo := strings.TrimSpace(os.Getenv("GITHUB_REPOSITORY"))
	token := strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
	if apiURL == "" || repo == "" || token == "" {
		return fmt.Errorf("missing required env vars GITHUB_API_URL=%q GITHUB_REPOSITORY=%q GITHUB_TOKEN(set=%v)", apiURL, repo, token != "")
	}

	client := &http.Client{Timeout: 5 * time.Minute}

	// 1. Check if a release for this tag already exists.
	var rel giteaRelease
	getURL := fmt.Sprintf("%s/repos/%s/releases/tags/%s", apiURL, repo, url.PathEscape(tag))
	req, err := http.NewRequest(http.MethodGet, getURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+token)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("lookup release: %w", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.Unmarshal(body, &rel); err != nil {
			return fmt.Errorf("decode existing release: %w", err)
		}
		fmt.Printf("Found existing release #%d for tag %s\n", rel.ID, tag)
	case http.StatusNotFound:
		notes := fmt.Sprintf(`Pre-built **FMM %s** binaries (no Go toolchain required):

| Platform | Architecture | Download |
| --- | --- | --- |
| **Linux** | x86_64 (`+"`amd64`"+`) | `+"`fmm_%s_linux_amd64.tar.gz`"+` |
| **Linux** | ARM64 (`+"`arm64`"+`) | `+"`fmm_%s_linux_arm64.tar.gz`"+` |
| **Windows** | x86_64 (`+"`amd64`"+`) | `+"`fmm_%s_windows_amd64.zip`"+` |
| **Windows** | ARM64 (`+"`arm64`"+`) | `+"`fmm_%s_windows_arm64.zip`"+` |
| **macOS** | Apple Silicon (`+"`arm64`"+`) | `+"`fmm_%s_darwin_arm64.tar.gz`"+` |
| **macOS** | Intel (`+"`amd64`"+`) | `+"`fmm_%s_darwin_amd64.tar.gz`"+` |

SHA-256 checksums for all archives are in `+"`checksums.txt`"+`.`, tag, tag, tag, tag, tag, tag, tag)
		payload := map[string]any{
			"tag_name":         tag,
			"target_commitish": sha,
			"name":             "FMM " + tag,
			"body":             notes,
			"draft":            false,
			"prerelease":       prerelease,
		}
		raw, _ := json.Marshal(payload)
		createURL := fmt.Sprintf("%s/repos/%s/releases", apiURL, repo)
		creq, err := http.NewRequest(http.MethodPost, createURL, bytes.NewReader(raw))
		if err != nil {
			return err
		}
		creq.Header.Set("Authorization", "token "+token)
		creq.Header.Set("Content-Type", "application/json")
		cresp, err := client.Do(creq)
		if err != nil {
			return fmt.Errorf("create release: %w", err)
		}
		cbody, _ := io.ReadAll(cresp.Body)
		cresp.Body.Close()
		if cresp.StatusCode < 200 || cresp.StatusCode >= 300 {
			return fmt.Errorf("create release HTTP %d: %s", cresp.StatusCode, strings.TrimSpace(string(cbody)))
		}
		if err := json.Unmarshal(cbody, &rel); err != nil {
			return fmt.Errorf("decode created release: %w", err)
		}
		fmt.Printf("Created release #%d for tag %s\n", rel.ID, tag)
	default:
		return fmt.Errorf("lookup release HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	existingAssets := make(map[string]int64, len(rel.Assets))
	for _, a := range rel.Assets {
		existingAssets[a.Name] = a.ID
	}

	// 2. Upload every file in dist/.
	entries, err := os.ReadDir("dist")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		full := filepath.Join("dist", name)

		// Delete existing asset of the same name so re-runs replace cleanly.
		if oldID, ok := existingAssets[name]; ok {
			delURL := fmt.Sprintf("%s/repos/%s/releases/%d/assets/%d", apiURL, repo, rel.ID, oldID)
			dreq, _ := http.NewRequest(http.MethodDelete, delURL, nil)
			dreq.Header.Set("Authorization", "token "+token)
			if dresp, derr := client.Do(dreq); derr == nil {
				dresp.Body.Close()
			}
		}

		if err := uploadGiteaAsset(client, apiURL, repo, token, rel.ID, name, full); err != nil {
			return err
		}
		fmt.Printf("Uploaded %s\n", name)
	}
	return nil
}

func uploadGiteaAsset(client *http.Client, apiURL, repo, token string, releaseID int64, name, filePath string) error {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("attachment", name)
	if err != nil {
		return err
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(part, f)
	f.Close()
	if copyErr != nil {
		return copyErr
	}
	if err := mw.Close(); err != nil {
		return err
	}

	uploadURL := fmt.Sprintf("%s/repos/%s/releases/%d/assets?name=%s", apiURL, repo, releaseID, url.QueryEscape(name))
	req, err := http.NewRequest(http.MethodPost, uploadURL, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("upload %s: %w", name, err)
	}
	respBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("upload %s HTTP %d: %s", name, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

type ghReleaseResp struct {
	TagName string    `json:"tag_name"`
	Assets  []ghAsset `json:"assets"`
}

type ghAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
}

func fetchLatestOxipngAssets() (string, []ghAsset, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/repos/oxipng/oxipng/releases/latest", nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", "fmm-release-packager")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("github api HTTP %d", resp.StatusCode)
	}
	var rel ghReleaseResp
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", nil, err
	}
	return rel.TagName, rel.Assets, nil
}

func matchOxipngAsset(assets []ghAsset, goos, goarch string) (ghAsset, bool) {
	var patterns []string
	switch goos + "/" + goarch {
	case "linux/amd64":
		patterns = []string{"x86_64-unknown-linux-musl.tar.gz", "x86_64-unknown-linux-gnu.tar.gz"}
	case "linux/arm64":
		patterns = []string{"aarch64-unknown-linux-musl.tar.gz", "aarch64-unknown-linux-gnu.tar.gz"}
	case "windows/amd64":
		patterns = []string{"x86_64-pc-windows-msvc.zip"}
	case "windows/arm64":
		patterns = []string{"aarch64-pc-windows-msvc.zip", "x86_64-pc-windows-msvc.zip"}
	case "darwin/amd64":
		patterns = []string{"x86_64-apple-darwin.tar.gz", "universal-apple-darwin.tar.gz"}
	case "darwin/arm64":
		patterns = []string{"aarch64-apple-darwin.tar.gz", "universal-apple-darwin.tar.gz"}
	}
	for _, pat := range patterns {
		for _, a := range assets {
			if strings.HasSuffix(strings.ToLower(a.Name), pat) {
				return a, true
			}
		}
	}
	return ghAsset{}, false
}

func downloadAndExtractOxipng(downloadURL, wantFileName string) ([]byte, error) {
	client := &http.Client{Timeout: 2 * time.Minute}
	req, err := http.NewRequest(http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "fmm-release-packager")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download HTTP %d", resp.StatusCode)
	}
	archiveBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if strings.HasSuffix(strings.ToLower(downloadURL), ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if !f.FileInfo().IsDir() && strings.EqualFold(filepath.Base(f.Name), wantFileName) {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				data, rerr := io.ReadAll(rc)
				rc.Close()
				return data, rerr
			}
		}
		return nil, fmt.Errorf("%s not found inside zip", wantFileName)
	}

	gz, err := gzip.NewReader(bytes.NewReader(archiveBytes))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag == tar.TypeReg && strings.EqualFold(filepath.Base(hdr.Name), wantFileName) {
			return io.ReadAll(tr)
		}
	}
	return nil, fmt.Errorf("%s not found inside tar.gz", wantFileName)
}
