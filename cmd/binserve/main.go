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
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"binbrowse/pkg/target"
)

// appMeta caches only tiny metadata (~80 bytes per app variant) — never pins ELF bytes in Go heap.
// The OS page cache handles hot reads at RAM speed and frees them automatically under pressure.
type appMeta struct {
	modTime time.Time
	size    int64
	sha256  string
	target  target.Target
}

type appVariant struct {
	path string
	meta *appMeta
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

func (s *appStore) statAndHash(fullPath string, hintOS target.OS) (*appMeta, error) {
	fi, err := os.Stat(fullPath)
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return nil, os.ErrNotExist
	}

	s.mu.RLock()
	cur := s.meta[fullPath]
	s.mu.RUnlock()
	if cur != nil && cur.size == fi.Size() && cur.modTime.Equal(fi.ModTime()) {
		return cur, nil
	}

	info, err := target.InspectELF64File(fullPath)
	if err != nil {
		return nil, err
	}
	tgt, err := target.ResolveELFTarget(info, string(hintOS))
	if err != nil {
		return nil, err
	}

	f, err := os.Open(fullPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	entry := &appMeta{
		modTime: fi.ModTime(),
		size:    fi.Size(),
		sha256:  hex.EncodeToString(h.Sum(nil)),
		target:  tgt,
	}
	s.mu.Lock()
	s.meta[fullPath] = entry
	s.mu.Unlock()
	return entry, nil
}

// discoverVariants locates all compiled ELF binaries for appName (e.g. "home") across:
//  1. <appsDir>/<os>/<arch>/<app>.elf
//  2. <appsDir>/<arch>/<app>.elf
//  3. <appsDir>/<app>-<os>-<arch>.elf and <appsDir>/<app>-<arch>.elf
//  4. <appsDir>/<app>.elf (legacy flat layout, target auto-detected from ELF header)
func (s *appStore) discoverVariants(appName string) map[target.Target]appVariant {
	variants := make(map[target.Target]appVariant)
	fname := appName + ".elf"

	register := func(fullPath string, hintOS target.OS) {
		meta, err := s.statAndHash(fullPath, hintOS)
		if err != nil {
			return
		}
		if _, exists := variants[meta.target]; !exists {
			variants[meta.target] = appVariant{path: fullPath, meta: meta}
		}
	}

	// Scan top-level entries for <os>/<arch>/<app>.elf and <arch>/<app>.elf
	if entries, err := os.ReadDir(s.appsDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			if osVal, ok := target.ParseOS(name); ok {
				osDir := filepath.Join(s.appsDir, name)
				if archEntries, err := os.ReadDir(osDir); err == nil {
					for _, ae := range archEntries {
						if !ae.IsDir() {
							continue
						}
						if _, okA := target.ParseArch(ae.Name()); !okA {
							continue
						}
						register(filepath.Join(osDir, ae.Name(), fname), osVal)
					}
				}
				continue
			}
			if _, okA := target.ParseArch(name); okA {
				register(filepath.Join(s.appsDir, name, fname), "")
			}
		}
	}

	// Check named flat variants: <app>-<os>-<arch>.elf and <app>-<arch>.elf
	for _, osVal := range target.AllOSes() {
		for _, archVal := range target.AllArches() {
			for _, archAlias := range []string{string(archVal), archVal.GoArch()} {
				register(filepath.Join(s.appsDir, fmt.Sprintf("%s-%s-%s.elf", appName, osVal, archAlias)), osVal)
			}
		}
	}
	for _, archVal := range target.AllArches() {
		for _, archAlias := range []string{string(archVal), archVal.GoArch()} {
			register(filepath.Join(s.appsDir, fmt.Sprintf("%s-%s.elf", appName, archAlias)), "")
		}
	}

	// Legacy flat file: <appsDir>/<app>.elf (auto-detect OS & Arch from ELF header/notes)
	register(filepath.Join(s.appsDir, fname), "")

	return variants
}

var gzipSem = make(chan struct{}, 4)

func defaultRoutes() map[string]string {
	return map[string]string{
		"/":          "home",
		"/home":      "home",
		"/todo":      "todo",
		"/3d":        "3d",
		"/classic":   "classic",
		"/doom":      "doom",
		"/quake3":    "quake3",
		"/q3":        "quake3",
		"/voidworks": "voidworks",
		"/spacerpg":  "voidworks",
		"/paint":     "paint",
		"/life":      "life",
	}
}

func newServerMux(store *appStore, routes map[string]string) *http.ServeMux {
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

	mux.HandleFunc("/api/targets", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		out := make(map[string][]string, len(routes))
		for route, appName := range routes {
			vars := store.discoverVariants(appName)
			ts := make([]string, 0, len(vars))
			for t := range vars {
				ts = append(ts, t.String())
			}
			sort.Strings(ts)
			out[route] = ts
		}
		_ = json.NewEncoder(w).Encode(out)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		appName, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		variants := store.discoverVariants(appName)
		if len(variants) == 0 {
			log.Printf("[binserve] no ELF binaries found for app %q in %s", appName, store.appsDir)
			http.Error(w, "app binary unavailable", http.StatusInternalServerError)
			return
		}

		availTargets := make([]target.Target, 0, len(variants))
		availNames := make([]string, 0, len(variants))
		for t := range variants {
			availTargets = append(availTargets, t)
			availNames = append(availNames, t.String())
		}
		sort.Strings(availNames)
		availHeader := strings.Join(availNames, ", ")

		// Query parameters (?os=...&arch=...) take precedence over headers for easy testing/pinning.
		qArch := strings.TrimSpace(r.URL.Query().Get("arch"))
		qOS := strings.TrimSpace(r.URL.Query().Get("os"))
		var prefs []target.Preference
		var explicit bool
		if qArch != "" || qOS != "" {
			prefs, explicit = target.ParsePreferences("", qArch, qOS)
		} else {
			prefs, explicit = target.ParsePreferences(
				r.Header.Get("Accept"),
				r.Header.Get("X-BinBrowse-Arch"),
				r.Header.Get("X-BinBrowse-OS"),
			)
		}

		chosenTarget, matched := target.SelectBest(prefs, explicit, availTargets)
		if !matched {
			w.Header().Set("Vary", "Accept-Encoding, Accept, X-BinBrowse-Arch, X-BinBrowse-OS")
			w.Header().Set("X-BinBrowse-Available", availHeader)
			http.Error(w, fmt.Sprintf("no compatible ELF binary for requested target; available: %s", availHeader), http.StatusNotAcceptable)
			return
		}

		chosen := variants[chosenTarget]
		meta := chosen.meta
		fname := appName + ".elf"

		w.Header().Set("Content-Type", target.MediaTypeELF)
		w.Header().Set("X-BinBrowse-OS", string(meta.target.OS))
		w.Header().Set("X-BinBrowse-Arch", string(meta.target.Arch))
		w.Header().Set("X-BinBrowse-Target", meta.target.String())
		w.Header().Set("X-BinBrowse-Available", availHeader)
		w.Header().Set("X-BinBrowse-App", fname)
		w.Header().Set("X-BinBrowse-SHA256", meta.sha256)
		w.Header().Set("ETag", `"`+meta.sha256+`"`)
		w.Header().Set("Vary", "Accept-Encoding, Accept, X-BinBrowse-Arch, X-BinBrowse-OS")

		if r.Header.Get("If-None-Match") == `"`+meta.sha256+`"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}

		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", meta.size))
			w.WriteHeader(http.StatusOK)
			return
		}

		f, err := os.Open(chosen.path)
		if err != nil {
			log.Printf("[binserve] open error (%s): %v", chosen.path, err)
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
				log.Printf("[binserve] GET %s -> %s [%s] (streamed gzip of %dB, sha256=%s...)", r.URL.Path, fname, meta.target, meta.size, meta.sha256[:12])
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
		log.Printf("[binserve] GET %s -> %s [%s] (%d bytes, sha256=%s...)", r.URL.Path, fname, meta.target, meta.size, meta.sha256[:12])
		_, _ = io.Copy(w, f)
	})

	return mux
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address (use :0 for auto free port)")
	addrFile := flag.String("addr-file", "", "Optional file to write the local http://127.0.0.1:port URL")
	appsDir := flag.String("apps", "dist/apps", "Directory containing compiled static ELF web apps")
	flag.Parse()

	routes := defaultRoutes()
	store := newAppStore(*appsDir)

	// Pre-hash metadata only (< 1 KB per app) so first requests get instant ETags & target discovery.
	go func() {
		seen := make(map[string]bool)
		allTargets := make(map[string]bool)
		for _, appName := range routes {
			if seen[appName] {
				continue
			}
			seen[appName] = true
			for t := range store.discoverVariants(appName) {
				allTargets[t.String()] = true
			}
		}
		if len(allTargets) > 0 {
			var list []string
			for t := range allTargets {
				list = append(list, t)
			}
			sort.Strings(list)
			log.Printf("[binserve] discovered ELF targets: %s", strings.Join(list, ", "))
		}
	}()

	mux := newServerMux(store, routes)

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
	log.Printf("[binserve] serving multi-arch/OS ELF web apps from %s on %s", *appsDir, ln.Addr().String())
	if tcpAddr.IP == nil || tcpAddr.IP.IsUnspecified() {
		for _, ip := range lanIPv4s() {
			log.Printf("[binserve] LAN URL: http://%s:%d/", ip, tcpAddr.Port)
		}
	}
	log.Printf("[binserve] routes: / (home), /todo, /3d, /classic, /doom, /quake3, /voidworks, /paint, /life, /api/time, /api/targets")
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
