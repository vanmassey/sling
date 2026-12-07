package main

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed web/*
var assets embed.FS

const (
	maxUploadBytes        int64 = 100 << 20 // 100 MiB of stored files per session
	maxUploadRequestBytes int64 = maxUploadBytes + (1 << 20) // Allow multipart framing overhead
	maxUploadFiles              = 100
)

type transfer struct {
	path, name string
	size       int64
	created    time.Time
}
type store struct {
	mu    sync.RWMutex
	items []transfer
	bytes int64
}

func (s *store) add(t transfer) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) >= maxUploadFiles || t.size < 0 || s.bytes+t.size > maxUploadBytes {
		return false
	}
	s.items = append(s.items, t)
	s.bytes += t.size
	return true
}
func (s *store) list() []transfer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]transfer(nil), s.items...)
}

func randomCode() (string, error) {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return strings.ToUpper(hex.EncodeToString(b)), nil
}
func safeName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	parts := strings.Split(name, "/")
	safe := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || part == "." || part == ".." {
			continue
		}
		safe = append(safe, part)
	}
	if len(safe) == 0 {
		return "file"
	}
	return strings.Join(safe, "/")
}
func isMaxBytesError(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}
func uploadHandler(s *store, dir, code string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !authorize(w, r, code) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadRequestBytes)
		mr, err := r.MultipartReader()
		if err != nil {
			if isMaxBytesError(err) {
				http.Error(w, "upload request exceeds the allowed size", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "expected multipart upload", http.StatusBadRequest)
			return
		}
		count := 0
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				if isMaxBytesError(err) {
					http.Error(w, "upload exceeds the 100 MiB session limit", http.StatusRequestEntityTooLarge)
					return
				}
				http.Error(w, "could not read upload", http.StatusBadRequest)
				return
			}
			if part.FileName() == "" {
				part.Close()
				continue
			}
			name := safeName(part.FileName())
			f, e := os.CreateTemp(dir, "sling-*")
			if e != nil {
				part.Close()
				http.Error(w, "could not save upload", http.StatusInternalServerError)
				return
			}
			n, e := io.Copy(f, part)
			closeErr := f.Close()
			part.Close()
			if e != nil || closeErr != nil {
				os.Remove(f.Name())
				if isMaxBytesError(e) {
					http.Error(w, "upload exceeds the 100 MiB session limit", http.StatusRequestEntityTooLarge)
					return
				}
				http.Error(w, "upload incomplete", http.StatusBadRequest)
				return
			}
			if !s.add(transfer{path: f.Name(), name: name, size: n, created: time.Now()}) {
				os.Remove(f.Name())
				http.Error(w, "session limit reached (100 MiB or 100 files)", http.StatusRequestEntityTooLarge)
				return
			}
			count++
		}
		if count == 0 {
			http.Error(w, "no files received", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, "received %d file(s)\n", count)
	}
}
func downloadHandler(s *store, code string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !authorize(w, r, code) {
			return
		}
		items := s.list()
		if len(items) == 0 {
			http.Error(w, "nothing has been shared yet", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="sling-transfer.zip"`)
		zw := zip.NewWriter(w)
		defer zw.Close()
		for _, item := range items {
			h := &zip.FileHeader{Name: item.name, Method: zip.Store}
			h.SetMode(0644)
			out, err := zw.CreateHeader(h)
			if err != nil {
				return
			}
			in, err := os.Open(item.path)
			if err != nil {
				return
			}
			_, err = io.Copy(out, in)
			in.Close()
			if err != nil {
				return
			}
		}
	}
}
func authorize(w http.ResponseWriter, r *http.Request, code string) bool {
	if r.URL.Query().Get("code") != code {
		http.Error(w, "invalid or missing session code", http.StatusForbidden)
		return false
	}
	return true
}
func dashboard() http.Handler { return http.FileServer(http.FS(assets)) }
func localURLs(port string) []string {
	out := []string{"http://localhost:" + port}
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			ip, _, e := net.ParseCIDR(a.String())
			if e == nil && ip.To4() != nil {
				out = append(out, fmt.Sprintf("http://%s:%s", ip, port))
			}
		}
	}
	return out
}
func openBrowser(url string) {
	var c *exec.Cmd
	switch {
	case strings.Contains(strings.ToLower(os.Getenv("OS")), "windows"):
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case isDarwin():
		c = exec.Command("open", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	_ = c.Start()
}
func isDarwin() bool { return runtime.GOOS == "darwin" }
func serve() error {
	code, err := randomCode()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "sling-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	s := &store{}
	mux := http.NewServeMux()
	mux.Handle("/", dashboard())
	mux.HandleFunc("/api/upload", uploadHandler(s, dir, code))
	mux.HandleFunc("/api/download", downloadHandler(s, code))
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		if !authorize(w, r, code) {
			return
		}
		fmt.Fprintf(w, "{\"code\":\"%s\",\"files\":%d}", code, len(s.list()))
	})
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		return err
	}
	port := fmt.Sprint(ln.Addr().(*net.TCPAddr).Port)
	urls := localURLs(port)
	for i := range urls {
		urls[i] += "?code=" + code
	}
	log.Printf("Sling is ready. Open %s (session code %s)", urls[0], code)
	for _, u := range urls[1:] {
		log.Printf("Same Wi-Fi: %s", u)
	}
	openBrowser(urls[0])
	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Minute,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.Serve(ln) }()
	select {
	case err := <-done:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}
func main() {
	if err := serve(); err != nil {
		log.Print(err)
	}
}
