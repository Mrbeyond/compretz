// Package compress validates and optimizes PNG, JPEG, and WebP images.
package compress

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	MaxUploadBytes int64 = 128 << 20
	MaxFileBytes   int64 = 32 << 20
	MaxPixels      int64 = 64_000_000
	JobTimeout           = 45 * time.Second
)

// Result describes the outcome for one image.
type Result struct {
	Filename     string `json:"filename"`
	Format       string `json:"format"`
	Mode         string `json:"mode"`
	OriginalSize int    `json:"original_size"`
	FinalSize    int    `json:"final_size"`
	KeptOriginal bool   `json:"kept_original"`
	Error        string `json:"error,omitempty"`
	Data         []byte `json:"-"`
}

// NormalizeMode converts compression-mode aliases.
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

// DetectFormat identifies a supported image by signature or filename.
func DetectFormat(filename string, data []byte) string {
	if len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n" {
		return "png"
	}
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "jpeg"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "webp"
	}
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".png":
		return "png"
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".webp":
		return "webp"
	default:
		return ""
	}
}

// CheckDimensions validates decoded raster dimensions against the pixel limit.
func CheckDimensions(format string, data []byte) error {
	if format == "webp" {
		width, height, ok := WebPDimensions(data)
		if !ok {
			return nil
		}
		if width <= 0 || height <= 0 {
			return errors.New("invalid image dimensions")
		}
		if int64(width)*int64(height) > MaxPixels {
			return fmt.Errorf("dimensions %dx%d exceed pixel limit", width, height)
		}
		return nil
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	if config.Width <= 0 || config.Height <= 0 {
		return errors.New("invalid image dimensions")
	}
	if int64(config.Width)*int64(config.Height) > MaxPixels {
		return fmt.Errorf("dimensions %dx%d exceed pixel limit", config.Width, config.Height)
	}
	return nil
}

// WebPDimensions reads dimensions from RIFF VP8X, VP8L, or VP8 chunks.
func WebPDimensions(data []byte) (width, height int, ok bool) {
	if len(data) < 30 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, false
	}
	for i := 12; i+8 <= len(data); {
		chunkType := string(data[i : i+4])
		chunkSize := int(data[i+4]) | int(data[i+5])<<8 | int(data[i+6])<<16 | int(data[i+7])<<24
		start := i + 8
		end := start + chunkSize
		if end > len(data) {
			return 0, 0, false
		}
		switch chunkType {
		case "VP8X":
			if chunkSize >= 10 {
				width = int(data[start+4]) | int(data[start+5])<<8 | int(data[start+6])<<16
				height = int(data[start+7]) | int(data[start+8])<<8 | int(data[start+9])<<16
				width++
				height++
				return width, height, true
			}
		case "VP8L":
			if chunkSize >= 5 && data[start] == 0x2f {
				bits := uint32(data[start+1]) |
					uint32(data[start+2])<<8 |
					uint32(data[start+3])<<16 |
					uint32(data[start+4])<<24
				width = int(bits&0x3fff) + 1
				height = int((bits>>14)&0x3fff) + 1
				return width, height, true
			}
		case "VP8 ":
			if chunkSize >= 10 && start+9 < len(data) &&
				data[start] == 0x9d && data[start+1] == 0x01 && data[start+2] == 0x2a {
				width = int(data[start+6]) | int(data[start+7])<<8
				width &= 0x3fff
				height = int(data[start+8]) | int(data[start+9])<<8
				height &= 0x3fff
				return width, height, true
			}
		}
		i = end + (chunkSize & 1)
	}
	return 0, 0, false
}

func runCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.CombinedOutput()
}

// Image validates and optimizes one image using the selected codec mode.
func Image(ctx context.Context, filename string, data []byte, mode string, stripMeta bool) Result {
	mode = NormalizeMode(mode)
	result := Result{
		Filename:     filename,
		Mode:         mode,
		OriginalSize: len(data),
		FinalSize:    len(data),
		KeptOriginal: true,
		Data:         data,
	}
	if int64(len(data)) > MaxFileBytes {
		result.Error = "file exceeds max size limit"
		return result
	}
	format := DetectFormat(filename, data)
	result.Format = format
	if format == "" {
		result.Error = "unsupported format (expected png, jpeg, or webp)"
		return result
	}
	if err := CheckDimensions(format, data); err != nil {
		result.Error = err.Error()
		return result
	}

	tempDir, err := os.MkdirTemp("", "compretz-*")
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer os.RemoveAll(tempDir)

	jobContext, cancel := context.WithTimeout(ctx, JobTimeout)
	defer cancel()

	var candidates [][]byte
	var lastError string
	addCandidate := func(path string) {
		candidate, err := os.ReadFile(path)
		if err == nil && len(candidate) > 0 {
			candidates = append(candidates, candidate)
		}
	}

	switch format {
	case "png":
		inputPath := filepath.Join(tempDir, "input.png")
		if err := os.WriteFile(inputPath, data, 0o600); err != nil {
			result.Error = err.Error()
			return result
		}
		if mode == "smart" {
			quantizedPath := filepath.Join(tempDir, "quant.png")
			args := []string{"--quality=65-85", "--speed", "1", "--output", quantizedPath}
			if stripMeta {
				args = append(args, "--strip")
			}
			args = append(args, inputPath)
			if output, err := runCommand(jobContext, "pngquant", args...); err == nil {
				optimizedPath := filepath.Join(tempDir, "smart.png")
				args = []string{"-o", "4", "--out", optimizedPath}
				if stripMeta {
					args = append(args, "--strip", "safe")
				}
				args = append(args, quantizedPath)
				if _, err := runCommand(jobContext, "oxipng", args...); err == nil {
					addCandidate(optimizedPath)
				}
				addCandidate(quantizedPath)
			} else {
				lastError = strings.TrimSpace(string(output))
			}
		}
		outputPath := filepath.Join(tempDir, "optimized.png")
		args := []string{"-o", "4", "--out", outputPath}
		if stripMeta {
			args = append(args, "--strip", "safe")
		}
		args = append(args, inputPath)
		if output, err := runCommand(jobContext, "oxipng", args...); err == nil {
			addCandidate(outputPath)
		} else if lastError == "" {
			lastError = fmt.Sprintf("%s: %s", err.Error(), strings.TrimSpace(string(output)))
		}
	case "jpeg":
		inputPath := filepath.Join(tempDir, "input.jpg")
		if err := os.WriteFile(inputPath, data, 0o600); err != nil {
			result.Error = err.Error()
			return result
		}
		outputPath := filepath.Join(tempDir, "lossless.jpg")
		args := []string{"-optimize", "-progressive"}
		if stripMeta {
			args = append(args, "-copy", "none")
		}
		args = append(args, "-outfile", outputPath, inputPath)
		if output, err := runCommand(jobContext, "jpegtran", args...); err == nil {
			addCandidate(outputPath)
		} else {
			lastError = fmt.Sprintf("%s: %s", err.Error(), strings.TrimSpace(string(output)))
		}
	case "webp":
		inputPath := filepath.Join(tempDir, "input.webp")
		if err := os.WriteFile(inputPath, data, 0o600); err != nil {
			result.Error = err.Error()
			return result
		}
		outputPath := filepath.Join(tempDir, "output.webp")
		var args []string
		switch mode {
		case "smart":
			args = []string{"-q", "82", "-m", "6", "-mt", inputPath, "-o", outputPath}
		case "web":
			args = []string{"-lossless", "-near_lossless", "60", "-m", "6", "-mt", inputPath, "-o", outputPath}
		default:
			args = []string{"-lossless", "-m", "6", "-mt", inputPath, "-o", outputPath}
		}
		if output, err := runCommand(jobContext, "cwebp", args...); err == nil {
			addCandidate(outputPath)
		} else {
			lastError = fmt.Sprintf("%s: %s", err.Error(), strings.TrimSpace(string(output)))
		}
	}

	best := data
	for _, candidate := range candidates {
		if len(candidate) > 0 && len(candidate) < len(best) {
			best = candidate
		}
	}
	if len(best) < len(data) {
		result.Data = best
		result.FinalSize = len(best)
		result.KeptOriginal = false
		return result
	}
	if len(candidates) == 0 && lastError != "" {
		result.Error = lastError
	}
	return result
}
