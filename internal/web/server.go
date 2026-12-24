// Package web serves the embedded browser interface and JSON APIs.
package web

import (
	"archive/zip"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mrbeyond/compretz/internal/compress"
	"github.com/mrbeyond/compretz/internal/download"
	"github.com/mrbeyond/compretz/internal/setup"
)

//go:embed static/*
var assets embed.FS

const (
	maxUploadBytes = compress.MaxUploadBytes
	maxFileBytes   = compress.MaxFileBytes
)

type Config struct {
	Address           string
	Mode              string
	StripMetadata     bool
	SetupPolicy       string
	CleanupOnShutdown bool
}

type handlerState struct {
	mu               sync.Mutex
	cleanupOnExit    bool
	binDir           string
	defaultMode      string
	defaultStripMeta bool
	downloads        *download.Store
}

// Run starts the web server until ctx is canceled.
func Run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	address := flags.String("a", "127.0.0.1:8080", "listen address")
	mode := flags.String("m", "smart", "default mode: smart|web|lossless")
	stripMeta := flags.Bool("strip-meta", false, "default strip metadata")
	policyFlag := flags.String("p", "", "setup policy: skip|keep|cleanup")
	cleanupFlag := flags.Bool("c", false, "cleanup managed binaries on shutdown")
	if err := flags.Parse(args); err != nil {
		return err
	}

	binDir, err := setup.ManagedBinDir()
	if err != nil {
		return fmt.Errorf("managed bin dir: %w", err)
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	setup.PrependManagedPath(binDir)

	policy := setup.NormalizePolicy(*policyFlag)
	if policy == "" && *cleanupFlag {
		policy = "cleanup"
	}
	cleanupOnExit := policy == "cleanup"

	if policy == "keep" || policy == "cleanup" {
		missing := setup.MissingRequiredTools(setup.FindTools(binDir), setup.NormalizeMode(*mode))
		if len(missing) > 0 {
			if _, err := setup.InstallTools(ctx, missing, binDir); err != nil {
				log.Printf("install warning: %v", err)
			}
		}
	}

	handlerContext, cancelHandler := context.WithCancel(ctx)
	defer cancelHandler()
	handler, cleanupState, err := NewHandler(Config{
		Address:           *address,
		Mode:              setup.NormalizeMode(*mode),
		StripMetadata:     *stripMeta,
		CleanupOnShutdown: cleanupOnExit,
	}, binDir, cancelHandler)
	if err != nil {
		return err
	}

	server := &http.Server{Addr: *address, Handler: handler}
	go func() {
		<-handlerContext.Done()
		shutdownContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownContext)
	}()

	log.Printf("Listening on http://%s", *address)
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	stateCleanup := cleanupState()
	if cleanupOnExit || stateCleanup {
		if cleanupErr := setup.CleanupManagedBinDir(binDir); cleanupErr != nil {
			log.Printf("cleanup warning: %v", cleanupErr)
		}
	}
	return err
}

// NewHandler creates the web mux for testing or embedding in another server.
func NewHandler(config Config, binDir string, cancel context.CancelFunc) (http.Handler, func() bool, error) {
	state := &handlerState{
		cleanupOnExit:    config.CleanupOnShutdown,
		binDir:           binDir,
		defaultMode:      setup.NormalizeMode(config.Mode),
		defaultStripMeta: config.StripMetadata,
		downloads:        download.New(),
	}

	static, err := fs.Sub(assets, "static")
	if err != nil {
		return nil, nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(static)))
	registerAPI(mux, state, cancel)
	cleanupState := func() bool {
		state.mu.Lock()
		defer state.mu.Unlock()
		return state.cleanupOnExit
	}
	return mux, cleanupState, nil
}

func readMultipartFile(header *multipart.FileHeader) ([]byte, error) {
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, maxFileBytes+1))
}

func isSameOrigin(request *http.Request) bool {
	origin := request.Header.Get("Origin")
	if origin == "" {
		return true
	}
	scheme := "http"
	if request.TLS != nil {
		scheme = "https"
	}
	return origin == fmt.Sprintf("%s://%s", scheme, request.Host)
}

func registerAPI(mux *http.ServeMux, state *handlerState, cancel context.CancelFunc) {
	mux.HandleFunc("/api/tools", func(w http.ResponseWriter, request *http.Request) {
		state.mu.Lock()
		cleanup := state.cleanupOnExit
		state.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			BinDir        string             `json:"bin_dir"`
			CleanupOnExit bool               `json:"cleanup_on_exit"`
			Tools         []setup.ToolStatus `json:"tools"`
		}{
			BinDir:        state.binDir,
			CleanupOnExit: cleanup,
			Tools:         setup.FindTools(state.binDir),
		})
	})

	mux.HandleFunc("/api/close", func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !isSameOrigin(request) {
			http.Error(w, "cross-origin request rejected", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "Closing compretz."})
		go func() {
			time.Sleep(100 * time.Millisecond)
			cancel()
		}()
	})

	mux.HandleFunc("/api/setup", func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !isSameOrigin(request) {
			http.Error(w, "cross-origin request rejected", http.StatusForbidden)
			return
		}
		var payload struct {
			Policy string `json:"policy"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		policy := setup.NormalizePolicy(payload.Policy)
		if policy == "" {
			http.Error(w, "policy must be skip, keep, or cleanup", http.StatusBadRequest)
			return
		}

		state.mu.Lock()
		switch policy {
		case "cleanup":
			state.cleanupOnExit = true
		case "keep":
			state.cleanupOnExit = false
		}
		cleanup := state.cleanupOnExit
		state.mu.Unlock()

		message := "Setup policy updated."
		var installError string
		if policy == "keep" || policy == "cleanup" {
			missing := setup.MissingRequiredTools(setup.FindTools(state.binDir), "smart")
			if len(missing) > 0 {
				if _, err := setup.InstallTools(request.Context(), missing, state.binDir); err != nil {
					installError = err.Error()
				} else {
					message = "Missing binaries installed."
				}
			}
		} else {
			message = "Skipped installation; using existing binaries."
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Message       string             `json:"message"`
			Error         string             `json:"error,omitempty"`
			CleanupOnExit bool               `json:"cleanup_on_exit"`
			Tools         []setup.ToolStatus `json:"tools"`
		}{
			Message:       message,
			Error:         installError,
			CleanupOnExit: cleanup,
			Tools:         setup.FindTools(state.binDir),
		})
	})

	mux.HandleFunc("/api/download", func(w http.ResponseWriter, request *http.Request) {
		id := request.URL.Query().Get("id")
		entry, ok := state.downloads.Get(id)
		if !ok {
			http.Error(w, "download expired or not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", entry.ContentType)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(entry.Filename)))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(entry.Data)))
		_, _ = w.Write(entry.Data)
	})

	mux.HandleFunc("/api/zip", func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var payload struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil || len(payload.IDs) == 0 {
			http.Error(w, "invalid download list", http.StatusBadRequest)
			return
		}
		var zipBuffer bytes.Buffer
		zipWriter := zip.NewWriter(&zipBuffer)
		used := make(map[string]bool)
		for _, id := range payload.IDs {
			entry, ok := state.downloads.Get(id)
			if !ok || len(entry.Data) == 0 {
				continue
			}
			name := filepath.Base(entry.Filename)
			if used[strings.ToLower(name)] {
				continue
			}
			used[strings.ToLower(name)] = true
			file, err := zipWriter.Create(name)
			if err == nil {
				_, _ = file.Write(entry.Data)
			}
		}
		if err := zipWriter.Close(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		token, err := state.downloads.Put("compressed-images.zip", "application/zip", zipBuffer.Bytes(), 5*time.Minute)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"download_url": "/api/download?id=" + token})
	})

	mux.HandleFunc("/api/compress", func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		request.Body = http.MaxBytesReader(w, request.Body, maxUploadBytes)
		if err := request.ParseMultipartForm(32 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		headers := request.MultipartForm.File["files"]
		if len(headers) == 0 {
			http.Error(w, "no files uploaded", http.StatusBadRequest)
			return
		}
		strip := state.defaultStripMeta || request.FormValue("strip_meta") == "on"
		mode := request.FormValue("mode")
		if mode == "" {
			mode = state.defaultMode
		}

		results := make([]compress.Result, len(headers))
		var wait sync.WaitGroup
		semaphore := make(chan struct{}, 4)
		for index, header := range headers {
			wait.Add(1)
			go func(index int, header *multipart.FileHeader) {
				defer wait.Done()
				semaphore <- struct{}{}
				defer func() { <-semaphore }()
				name := filepath.Base(header.Filename)
				data, err := readMultipartFile(header)
				if err != nil {
					results[index] = compress.Result{Filename: name, Error: err.Error()}
					return
				}
				if int64(len(data)) > maxFileBytes {
					results[index] = compress.Result{
						Filename:     name,
						OriginalSize: len(data),
						FinalSize:    len(data),
						KeptOriginal: true,
						Error:        "file exceeds max size limit",
					}
					return
				}
				results[index] = compress.Image(request.Context(), name, data, mode, strip)
			}(index, header)
		}
		wait.Wait()

		downloadURLs := make([]string, len(results))
		for index, result := range results {
			if result.Error != "" || len(result.Data) == 0 {
				continue
			}
			token, err := state.downloads.Put(result.Filename, "application/octet-stream", result.Data, 5*time.Minute)
			if err == nil {
				downloadURLs[index] = "/api/download?id=" + token
			}
		}

		var zipData []byte
		var downloadName, downloadType string
		if len(results) > 1 {
			var zipBuffer bytes.Buffer
			zipWriter := zip.NewWriter(&zipBuffer)
			for _, result := range results {
				if result.Error != "" || len(result.Data) == 0 {
					continue
				}
				file, err := zipWriter.Create(result.Filename)
				if err == nil {
					_, _ = file.Write(result.Data)
				}
			}
			_ = zipWriter.Close()
			zipData = zipBuffer.Bytes()
			downloadName = "compressed-images.zip"
			downloadType = "application/zip"
		} else {
			zipData = results[0].Data
			downloadName = results[0].Filename
			downloadType = "application/octet-stream"
		}
		token, err := state.downloads.Put(downloadName, downloadType, zipData, 5*time.Minute)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Results          []compress.Result `json:"results"`
			DownloadURL      string            `json:"download_url"`
			DownloadFilename string            `json:"download_filename"`
			DownloadURLs     []string          `json:"download_urls"`
		}{
			Results:          results,
			DownloadURL:      "/api/download?id=" + token,
			DownloadFilename: downloadName,
			DownloadURLs:     downloadURLs,
		})
	})
}
