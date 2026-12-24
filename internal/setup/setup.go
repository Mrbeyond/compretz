// Package setup discovers and installs the external image codecs.
package setup

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ToolStatus describes one resolved codec binary.
type ToolStatus struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Available bool   `json:"available"`
}

// ReleaseAsset optionally pins a download for one codec platform.
type ReleaseAsset struct {
	URL    string
	SHA256 string
}

// BinaryManifest may pin managed binaries; package managers are used as fallback.
var BinaryManifest = map[string]ReleaseAsset{}

// ManagedBinDir returns the platform-specific codec directory.
func ManagedBinDir() (string, error) {
	if runtime.GOOS == "windows" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base = os.TempDir()
		}
		return filepath.Join(base, "compretz", "bin"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "compretz", "bin"), nil
}

// ToolBinaryName adds the executable suffix on Windows.
func ToolBinaryName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// PrependManagedPath gives the managed directory priority in PATH.
func PrependManagedPath(binDir string) {
	current := os.Getenv("PATH")
	separator := string(os.PathListSeparator)
	if !strings.Contains(separator+current+separator, separator+binDir+separator) {
		_ = os.Setenv("PATH", binDir+separator+current)
	}
}

// FindTools reports supported codec availability.
func FindTools(binDir string) []ToolStatus {
	names := []string{"oxipng", "cwebp", "jpegtran", "pngquant", "dwebp"}
	statuses := make([]ToolStatus, 0, len(names))
	for _, name := range names {
		foundPath := ""
		if binDir != "" {
			candidate := filepath.Join(binDir, ToolBinaryName(name))
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				foundPath = candidate
			}
		}
		if foundPath == "" {
			if path, err := exec.LookPath(name); err == nil {
				foundPath = path
			}
		}
		statuses = append(statuses, ToolStatus{Name: name, Path: foundPath, Available: foundPath != ""})
	}
	return statuses
}

// NormalizePolicy converts setup-policy aliases.
func NormalizePolicy(policy string) string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "skip", "none", "no":
		return "skip"
	case "cleanup", "ephemeral", "temp", "delete":
		return "cleanup"
	case "keep", "install", "yes":
		return "keep"
	default:
		return ""
	}
}

// RequiredToolsForMode returns codecs required by a compression mode.
func RequiredToolsForMode(mode string) []string {
	switch NormalizeMode(mode) {
	case "smart":
		return []string{"oxipng", "cwebp", "jpegtran", "pngquant"}
	default:
		return []string{"oxipng", "cwebp", "jpegtran"}
	}
}

// NormalizeMode normalizes compression mode names.
func NormalizeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "smart", "lossy":
		return "smart"
	case "web", "near":
		return "web"
	default:
		return "lossless"
	}
}

// MissingRequiredTools identifies unavailable required codecs.
func MissingRequiredTools(statuses []ToolStatus, mode string) []string {
	required := make(map[string]bool)
	for _, name := range RequiredToolsForMode(mode) {
		required[name] = true
	}
	var missing []string
	for _, status := range statuses {
		if required[status.Name] && !status.Available {
			missing = append(missing, status.Name)
		}
	}
	return missing
}

// IsInteractiveStdin reports whether standard input is a terminal.
func IsInteractiveStdin() bool {
	info, err := os.Stdin.Stat()
	return err == nil && (info.Mode()&os.ModeCharDevice) != 0
}

// PromptSetupPolicyCLI asks an interactive CLI user to select installation retention.
func PromptSetupPolicyCLI(missing []string, binDir string) string {
	fmt.Printf("\nMissing required binaries: %s\n", strings.Join(missing, ", "))
	fmt.Printf("Target directory: %s\n", binDir)
	fmt.Println("Choose setup policy:")
	fmt.Println("  [1] Skip install (use existing tools only)")
	fmt.Println("  [2] Keep installation for future use")
	fmt.Println("  [3] Clean up when the app stops")
	fmt.Print("Select [1/2/3] (default 1): ")

	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	switch strings.TrimSpace(line) {
	case "2", "keep", "k":
		return "keep"
	case "3", "cleanup", "c", "temp":
		return "cleanup"
	default:
		return "skip"
	}
}

// InstallTools provisions missing codecs, falling back to OS package managers.
func InstallTools(ctx context.Context, missing []string, binDir string) ([]ToolStatus, error) {
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return nil, err
	}
	PrependManagedPath(binDir)

	var fallback []string
	var errs []string
	for _, tool := range missing {
		if err := installFromManifest(ctx, tool, binDir); err != nil {
			fallback = append(fallback, tool)
		}
	}
	if len(fallback) > 0 {
		if err := installViaPackageManager(ctx, fallback); err != nil {
			errs = append(errs, err.Error())
		}
	}
	statuses := FindTools(binDir)
	if len(errs) > 0 {
		return statuses, errors.New(strings.Join(errs, "; "))
	}
	return statuses, nil
}

func installFromManifest(ctx context.Context, tool, binDir string) error {
	key := fmt.Sprintf("%s/%s-%s", tool, runtime.GOOS, runtime.GOARCH)
	asset, ok := BinaryManifest[key]
	if !ok || asset.URL == "" {
		return fmt.Errorf("no manifest asset for %s", key)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %d", tool, resp.StatusCode)
	}

	dest := filepath.Join(binDir, ToolBinaryName(tool))
	tmp := dest + ".tmp"
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(file, hash), resp.Body); err != nil {
		file.Close()
		os.Remove(tmp)
		return err
	}
	if err := file.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if asset.SHA256 != "" {
		got := hex.EncodeToString(hash.Sum(nil))
		if !strings.EqualFold(got, asset.SHA256) {
			os.Remove(tmp)
			return fmt.Errorf("checksum mismatch for %s", tool)
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(tmp, 0o755); err != nil {
			os.Remove(tmp)
			return err
		}
	}
	return os.Rename(tmp, dest)
}

func installViaPackageManager(ctx context.Context, missing []string) error {
	switch runtime.GOOS {
	case "darwin":
		if _, err := exec.LookPath("brew"); err != nil {
			return errors.New("brew not found; install manually: brew install oxipng webp mozjpeg pngquant")
		}
		cmd := exec.CommandContext(ctx, "brew", append([]string{"install"}, MapBrewPackages(missing)...)...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	case "linux":
		if _, err := exec.LookPath("apt-get"); err == nil {
			update := exec.CommandContext(ctx, "sudo", "apt-get", "update")
			update.Stdout, update.Stderr = os.Stdout, os.Stderr
			_ = update.Run()
			var packages []string
			for _, name := range missing {
				switch name {
				case "cwebp", "dwebp":
					packages = append(packages, "webp")
				case "jpegtran":
					packages = append(packages, "libjpeg-turbo-progs")
				case "oxipng":
					packages = append(packages, "oxipng")
				case "pngquant":
					packages = append(packages, "pngquant")
				}
			}
			if len(packages) > 0 {
				cmd := exec.CommandContext(ctx, "sudo", append([]string{"apt-get", "install", "-y"}, packages...)...)
				cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
				return cmd.Run()
			}
		}
		return errors.New("auto-install unsupported on this Linux distro")
	case "windows":
		if _, err := exec.LookPath("winget"); err != nil {
			return errors.New("winget not found")
		}
		var errs []string
		for _, name := range missing {
			id := map[string]string{
				"oxipng":   "oxipng.oxipng",
				"cwebp":    "Google.WebP",
				"dwebp":    "Google.WebP",
				"jpegtran": "Mozilla.MozJPEG",
				"pngquant": "pngquant.pngquant",
			}[name]
			if id == "" {
				continue
			}
			cmd := exec.CommandContext(ctx, "winget", "install", "-e", "--id", id, "--silent")
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", name, err))
			}
		}
		if len(errs) > 0 {
			return errors.New(strings.Join(errs, "; "))
		}
		return nil
	default:
		return fmt.Errorf("unsupported OS: %s", runtime.GOOS)
	}
}

// MapBrewPackages translates codec names into Homebrew package names.
func MapBrewPackages(missing []string) []string {
	seen := make(map[string]bool)
	var packages []string
	add := func(packageName string) {
		if !seen[packageName] {
			seen[packageName] = true
			packages = append(packages, packageName)
		}
	}
	for _, name := range missing {
		switch name {
		case "oxipng":
			add("oxipng")
		case "cwebp", "dwebp":
			add("webp")
		case "jpegtran":
			add("mozjpeg")
		case "pngquant":
			add("pngquant")
		}
	}
	return packages
}

// CleanupManagedBinDir removes managed binaries.
func CleanupManagedBinDir(binDir string) error {
	if binDir == "" {
		return nil
	}
	return os.RemoveAll(binDir)
}
