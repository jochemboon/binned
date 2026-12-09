package main

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// appMeta caches only tiny metadata (~64 bytes per app) — never pins ELF bytes in Go heap.
// The OS page cache handles hot reads at RAM speed and frees them automatically under pressure.
type appMeta struct {
	modTime time.Time
	size    int64
	sha256  string
}

type appStore struct {
	appsDir string
	mu      sync.RWMutex
	meta    map[string]*appMeta
}

var gzipPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return w
	},
}

func newAppStore(dir string) *appStore {
	return &appStore{
		appsDir: dir,
		meta:    make(map[string]*appMeta),
	}
}

func (s *appStore) statAndHash(fname string) (string, *appMeta, error) {
	fullPath := filepath.Join(s.appsDir, fname)
	fi, err := os.Stat(fullPath)
	if err != nil {
		return "", nil, err
	}

	s.mu.RLock()
	cur := s.meta[fname]
	s.mu.RUnlock()
	if cur != nil && cur.size == fi.Size() && cur.modTime.Equal(fi.ModTime()) {
		return fullPath, cur, nil
	}

	f, err := os.Open(fullPath)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", nil, err
	}
	entry := &appMeta{
		modTime: fi.ModTime(),
		size:    fi.Size(),
		sha256:  hex.EncodeToString(h.Sum(nil)),
	}
	s.mu.Lock()
	s.meta[fname] = entry
	s.mu.Unlock()
	return fullPath, entry, nil
}

var gzipSem = make(chan struct{}, 4)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address (use :0 for auto free port)")
	addrFile := flag.String("addr-file", "", "Optional file to write the local http://127.0.0.1:port URL")
	appsDir := flag.String("apps", "dist/apps", "Directory containing compiled static ELF web apps")
	flag.Parse()

	routes := map[string]string{
		"/":        "home.elf",
		"/home":    "home.elf",
		"/todo":    "todo.elf",
		"/3d":      "3d.elf",
		"/classic": "classic.elf",
		"/doom":    "doom.elf",
		"/quake3":    "quake3.elf",
		"/q3":        "quake3.elf",
		"/voidworks": "voidworks.elf",
		"/spacerpg":  "voidworks.elf",
		"/paint":     "paint.elf",
		"/life":    "life.elf",
	}

	store := newAppStore(*appsDir)
	// Pre-hash metadata only (< 1 KB total RAM) so first requests get instant ETags.
	go func() {
		seen := make(map[string]bool)
		for _, fname := range routes {
			if seen[fname] {
				continue
			}
			seen[fname] = true
			_, _, _ = store.statAndHash(fname)
		}
	}()

	var apiHits atomic.Uint64

	mux := http.NewServeMux()
	mux.HandleFunc("/api/time", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		n := apiHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"server_time": time.Now().Format("15:04:05.000 MST"),
			"request_num": n,
			"message":     "Proxied safely through Browser Host capability IPC!",
		})
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		fname, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fullPath, meta, err := store.statAndHash(fname)
		if err != nil {
			log.Printf("[binserve] app lookup error (%s): %v", fname, err)
			http.Error(w, "app binary unavailable", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/x-binbrowse-elf")
		w.Header().Set("X-BinBrowse-Arch", "x86_64")
		w.Header().Set("X-BinBrowse-App", fname)
		w.Header().Set("X-BinBrowse-SHA256", meta.sha256)
		w.Header().Set("ETag", `"`+meta.sha256+`"`)
		w.Header().Set("Vary", "Accept-Encoding")

		if r.Header.Get("If-None-Match") == `"`+meta.sha256+`"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}

		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", meta.size))
			w.WriteHeader(http.StatusOK)
			return
		}

		f, err := os.Open(fullPath)
		if err != nil {
			log.Printf("[binserve] open error (%s): %v", fname, err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		defer f.Close()

		// Stream on-the-fly gzip for compressible ELFs (< 16 MiB) with bounded concurrency.
		if meta.size < 16*1024*1024 && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			select {
			case gzipSem <- struct{}{}:
				defer func() { <-gzipSem }()
				w.Header().Set("Content-Encoding", "gzip")
				log.Printf("[binserve] GET %s -> %s (streamed gzip of %dB, sha256=%s...)", r.URL.Path, fname, meta.size, meta.sha256[:12])
				zw := gzipPool.Get().(*gzip.Writer)
				zw.Reset(w)
				_, _ = io.Copy(zw, f)
				_ = zw.Close()
				gzipPool.Put(zw)
				return
			default:
				// Gzip concurrency saturated: fall through to raw zero-copy response.
			}
		}

		w.Header().Set("Content-Length", fmt.Sprintf("%d", meta.size))
		log.Printf("[binserve] GET %s -> %s (%d bytes, sha256=%s...)", r.URL.Path, fname, meta.size, meta.sha256[:12])
		_, _ = io.Copy(w, f)
	})

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		if *addr == "0.0.0.0:8080" || *addr == "127.0.0.1:8080" {
			host, _, _ := net.SplitHostPort(*addr)
			ln, err = net.Listen("tcp", net.JoinHostPort(host, "0"))
		}
		if err != nil {
			log.Fatal(err)
		}
	}
	tcpAddr := ln.Addr().(*net.TCPAddr)
	localURL := fmt.Sprintf("http://127.0.0.1:%d", tcpAddr.Port)
	if *addrFile != "" {
		af, err := os.OpenFile(*addrFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = af.WriteString(localURL + "\n")
			_ = af.Close()
		} else {
			log.Printf("[binserve] failed to write addr-file %s: %v", *addrFile, err)
		}
	}
	log.Printf("[binserve] serving ELF web apps from %s on %s", *appsDir, ln.Addr().String())
	if tcpAddr.IP == nil || tcpAddr.IP.IsUnspecified() {
		for _, ip := range lanIPv4s() {
			log.Printf("[binserve] LAN URL: http://%s:%d/", ip, tcpAddr.Port)
		}
	}
	log.Printf("[binserve] routes: / (home.elf), /todo (todo.elf), /3d (3d.elf), /classic (classic.elf), /doom (doom.elf), /quake3 (quake3.elf), /voidworks (voidworks.elf), /paint (paint.elf), /life (life.elf), /api/time")
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}
	if err := srv.Serve(ln); err != nil {
		log.Fatal(err)
	}
}

func lanIPv4s() []string {
	var out []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
				out = append(out, ipnet.IP.String())
			}
		}
	}
	return out
}
