// Package cli implements compretz command-line workflows.
package cli

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/mrbeyond/compretz/internal/compress"
	"github.com/mrbeyond/compretz/internal/setup"
)

// Input is one source image selected for CLI compression.
type Input struct {
	SrcPath string
	RelPath string
}

// ParseAllowedTypes normalizes comma-separated image extensions.
func ParseAllowedTypes(typeSpec string) (map[string]bool, error) {
	normalized := strings.ToLower(strings.TrimSpace(typeSpec))
	if normalized == "" {
		normalized = "png,jpg,jpeg,webp"
	}
	allowed := make(map[string]bool)
	for _, typeName := range strings.Split(normalized, ",") {
		typeName = strings.TrimSpace(typeName)
		typeName = strings.TrimPrefix(typeName, "*")
		typeName = strings.TrimPrefix(typeName, ".")
		if typeName != "" {
			allowed["."+typeName] = true
		}
	}
	if len(allowed) == 0 {
		return nil, fmt.Errorf("-t must include at least one image extension")
	}
	return allowed, nil
}

// CollectSources expands files, globs, and first-level folder contents.
func CollectSources(sourceSpec, typeSpec string, limit int) ([]Input, error) {
	allowed, err := ParseAllowedTypes(typeSpec)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(sourceSpec) == "" {
		return nil, fmt.Errorf("-s is required")
	}
	if limit < 0 {
		return nil, fmt.Errorf("-limit must be zero or greater")
	}

	var inputs []Input
	seen := make(map[string]bool)
	folderTaken := 0
	addFile := func(path string) {
		clean := filepath.Clean(path)
		if seen[clean] {
			return
		}
		if !allowed[strings.ToLower(filepath.Ext(clean))] {
			return
		}
		seen[clean] = true
		inputs = append(inputs, Input{SrcPath: clean, RelPath: filepath.Base(clean)})
	}

	for _, source := range strings.Split(sourceSpec, ",") {
		source = strings.TrimSpace(source)
		if source == "" {
			continue
		}
		info, statErr := os.Stat(source)
		if statErr == nil && info.IsDir() {
			entries, err := os.ReadDir(source)
			if err != nil {
				return nil, fmt.Errorf("read source folder %s: %w", source, err)
			}
			for _, entry := range entries {
				if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
					continue
				}
				if limit > 0 && folderTaken >= limit {
					break
				}
				before := len(inputs)
				addFile(filepath.Join(source, entry.Name()))
				if len(inputs) > before {
					folderTaken++
				}
			}
			continue
		}

		matches, err := filepath.Glob(source)
		if err != nil {
			return nil, fmt.Errorf("invalid source pattern %q: %w", source, err)
		}
		if len(matches) == 0 && statErr != nil {
			return nil, fmt.Errorf("source not found: %s", source)
		}
		for _, match := range matches {
			info, err := os.Stat(match)
			if err != nil || info.IsDir() {
				continue
			}
			addFile(match)
		}
	}
	if len(inputs) == 0 {
		return nil, fmt.Errorf("no supported images found")
	}
	return inputs, nil
}

// Run parses CLI options and compresses the selected sources.
func Run(args []string) error {
	flags := flag.NewFlagSet("compretz", flag.ContinueOnError)
	source := flags.String("s", "", "source folder, file, comma-separated files, or glob")
	outputDir := flags.String("o", "", "output directory")
	replace := flags.Bool("replace", false, "replace source files and ignore -o")
	typeSpec := flags.String("t", "png,jpg,jpeg,webp", "allowed extensions")
	limit := flags.Int("limit", 20, "maximum first-level folder images; 0 is unlimited")
	workers := flags.Int("j", 4, "worker concurrency")
	mode := flags.String("m", "smart", "mode: smart|web|lossless")
	stripMeta := flags.Bool("strip-meta", false, "strip metadata")
	policyFlag := flags.String("p", "", "setup policy: skip|keep|cleanup")
	cleanupFlag := flags.Bool("c", false, "clean up managed binaries after the run")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*source) == "" && len(flags.Args()) > 0 {
		*source = strings.Join(flags.Args(), ",")
	}
	if strings.TrimSpace(*source) == "" {
		return fmt.Errorf("usage: compretz -s <folder|file|comma-separated-files|glob> [-o dir] [-replace] [-t png,jpg,jpeg,webp] [-limit 20]")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	binDir, err := setup.ManagedBinDir()
	if err != nil {
		return fmt.Errorf("managed bin dir: %w", err)
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	setup.PrependManagedPath(binDir)

	activeMode := setup.NormalizeMode(*mode)
	statuses := setup.FindTools(binDir)
	missing := setup.MissingRequiredTools(statuses, activeMode)
	policy := setup.NormalizePolicy(*policyFlag)
	if policy == "" && *cleanupFlag {
		policy = "cleanup"
	}

	cleanupOnExit := false
	if len(missing) > 0 {
		if policy == "" {
			if setup.IsInteractiveStdin() {
				policy = setup.PromptSetupPolicyCLI(missing, binDir)
			} else {
				policy = "skip"
			}
		}
		switch policy {
		case "keep":
			statuses, err = setup.InstallTools(ctx, missing, binDir)
			if err != nil {
				log.Printf("install warning: %v", err)
			}
		case "cleanup":
			cleanupOnExit = true
			statuses, err = setup.InstallTools(ctx, missing, binDir)
			if err != nil {
				log.Printf("install warning: %v", err)
			}
		default:
			log.Printf("skipping install for missing tools: %s", strings.Join(missing, ", "))
		}
	} else if *cleanupFlag || policy == "cleanup" {
		cleanupOnExit = true
	}
	if cleanupOnExit {
		defer func() {
			if err := setup.CleanupManagedBinDir(binDir); err != nil {
				log.Printf("cleanup warning: %v", err)
			}
		}()
	}

	inputs, err := CollectSources(*source, *typeSpec, *limit)
	if err != nil {
		return err
	}
	if *replace {
		*outputDir = ""
	}
	if *outputDir != "" {
		if err := os.MkdirAll(*outputDir, 0o755); err != nil {
			return fmt.Errorf("create output dir: %w", err)
		}
	}
	if *workers <= 0 {
		*workers = 1
	}

	if *outputDir != "" {
		destinations := make(map[string]string)
		for _, input := range inputs {
			destination, err := filepath.Abs(filepath.Join(*outputDir, filepath.Base(input.SrcPath)))
			if err != nil {
				return err
			}
			if previous, exists := destinations[destination]; exists {
				return fmt.Errorf("multiple sources map to output %s: %s and %s", destination, previous, input.SrcPath)
			}
			destinations[destination] = input.SrcPath
		}
	}

	var wait sync.WaitGroup
	var resultMutex sync.Mutex
	hadFailure := false
	semaphore := make(chan struct{}, *workers)
	for _, input := range inputs {
		wait.Add(1)
		go func(input Input) {
			defer wait.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			data, err := os.ReadFile(input.SrcPath)
			if err != nil {
				log.Printf("%s: read error: %v", input.SrcPath, err)
				resultMutex.Lock()
				hadFailure = true
				resultMutex.Unlock()
				return
			}
			result := compress.Image(ctx, filepath.Base(input.SrcPath), data, activeMode, *stripMeta)
			if result.Error != "" {
				log.Printf("%s: compression error: %v", input.SrcPath, result.Error)
				resultMutex.Lock()
				hadFailure = true
				resultMutex.Unlock()
				return
			}
			outputPath := input.SrcPath
			if *outputDir != "" {
				outputPath = filepath.Join(*outputDir, input.RelPath)
			}
			if err := os.WriteFile(outputPath, result.Data, 0o644); err != nil {
				log.Printf("%s: write error: %v", outputPath, err)
				resultMutex.Lock()
				hadFailure = true
				resultMutex.Unlock()
				return
			}
			log.Printf("%s -> %s (%d -> %d bytes, mode=%s, kept_orig=%v)",
				input.SrcPath, outputPath, result.OriginalSize, result.FinalSize, result.Mode, result.KeptOriginal)
		}(input)
	}
	wait.Wait()
	if hadFailure {
		return fmt.Errorf("one or more images could not be compressed")
	}
	return nil
}
