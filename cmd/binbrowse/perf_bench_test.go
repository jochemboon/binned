package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"binbrowse/pkg/proto"
)

func BenchmarkHandleGuestFramePresent(b *testing.B) {
	vm := &TabVM{
		width:        proto.DefaultWidth,
		height:       proto.DefaultHeight,
		shm:          make([]byte, proto.SHMTotalSize),
		outCh:        make(chan proto.Frame, 256),
		doneCh:       make(chan struct{}),
		gpuMeshes:    make(map[uint32]GPUMeshData),
		firstFrameCh: make(chan struct{}),
		startTime:    time.Now(),
	}
	payload := proto.EncodePresent(proto.PresentMsg{
		BufIdx: 0,
		Width:  proto.DefaultWidth,
		Height: proto.DefaultHeight,
		Seq:    1,
	})
	frame := proto.Frame{Type: proto.MsgPresent, Payload: payload}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		vm.handleGuestFrame(frame)
	}
}

func BenchmarkHandleGuestFrameGLSubmit(b *testing.B) {
	vm := &TabVM{
		width:        proto.DefaultWidth,
		height:       proto.DefaultHeight,
		shm:          make([]byte, proto.SHMTotalSize),
		outCh:        make(chan proto.Frame, 256),
		doneCh:       make(chan struct{}),
		gpuMeshes:    make(map[uint32]GPUMeshData),
		firstFrameCh: make(chan struct{}),
		startTime:    time.Now(),
	}
	const streamBytes = 256 * 1024 // 256 KiB realistic frame stream
	payload := proto.EncodeGLSubmit(proto.GLSubmitMsg{
		Slot:    0,
		ByteLen: streamBytes,
		Flags:   proto.GLSubmitFrame,
		Width:   proto.DefaultWidth,
		Height:  proto.DefaultHeight,
		Seq:     1,
	})
	frame := proto.Frame{Type: proto.MsgGLSubmit, Payload: payload}
	b.SetBytes(streamBytes)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		vm.handleGuestFrame(frame)
		vm.DrainGLStream()
	}
}

func BenchmarkHandleGuestFrameTitleLog(b *testing.B) {
	vm := &TabVM{
		width:        proto.DefaultWidth,
		height:       proto.DefaultHeight,
		outCh:        make(chan proto.Frame, 256),
		doneCh:       make(chan struct{}),
		gpuMeshes:    make(map[uint32]GPUMeshData),
		firstFrameCh: make(chan struct{}),
		startTime:    time.Now(),
	}
	titleFrame := proto.Frame{Type: proto.MsgSetTitle, Payload: []byte("Binned Home — MicroVM Workspace")}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		vm.handleGuestFrame(titleFrame)
	}
}

func BenchmarkBinaryCacheFetchWarm304(b *testing.B) {
	elfPath := filepath.Join("..", "..", "dist", "apps", "home.elf")
	raw, err := os.ReadFile(elfPath)
	if err != nil {
		b.Skipf("home.elf not built: %v", err)
	}
	sum := sha256.Sum256(raw)
	etag := `"` + hex.EncodeToString(sum[:]) + `"`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-binbrowse-elf")
		w.Header().Set("ETag", etag)
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(raw)
	}))
	defer srv.Close()

	dir := b.TempDir()
	bc, err := NewBinaryCache(dir)
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	// Prime cache
	if _, _, _, _, _, _, err := bc.FetchELFPath(ctx, srv.URL+"/home"); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _, _, hit, _, err := bc.FetchELFPath(ctx, srv.URL+"/home")
		if err != nil || !hit {
			b.Fatalf("expected cache hit, got hit=%v err=%v", hit, err)
		}
	}
}

func BenchmarkBinaryCacheFetchCold(b *testing.B) {
	elfPath := filepath.Join("..", "..", "dist", "apps", "home.elf")
	raw, err := os.ReadFile(elfPath)
	if err != nil {
		b.Skipf("home.elf not built: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/x-binbrowse-elf")
		_, _ = w.Write(raw)
	}))
	defer srv.Close()

	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		dir := b.TempDir()
		bc, err := NewBinaryCache(dir)
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if _, _, _, _, _, _, err := bc.FetchELFPath(context.Background(), srv.URL+"/home"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCapabilityFetch(b *testing.B) {
	prevLog := log.Writer()
	log.SetOutput(io.Discard)
	defer log.SetOutput(prevLog)

	body := []byte(`{"server_time":"12:00:00.000 UTC","request_num":1,"message":"ok"}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	vm := &TabVM{
		width:        proto.DefaultWidth,
		height:       proto.DefaultHeight,
		outCh:        make(chan proto.Frame, 256),
		doneCh:       make(chan struct{}),
		gpuMeshes:    make(map[uint32]GPUMeshData),
		firstFrameCh: make(chan struct{}),
		startTime:    time.Now(),
		stats: VMStats{
			URL:    srv.URL + "/",
			Origin: srv.URL,
		},
	}

	req := proto.FetchReqMsg{ReqID: 1, Path: "/api/time"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		vm.handleCapabilityFetch(req)
		select {
		case <-vm.outCh:
		default:
		}
	}
}

func BenchmarkProtoReadWriteFrame(b *testing.B) {
	payload := proto.EncodePresent(proto.PresentMsg{BufIdx: 1, Width: 1120, Height: 680, Seq: 42})
	var buf bytes.Buffer
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf.Reset()
		if err := proto.WriteFrame(&buf, proto.MsgPresent, payload); err != nil {
			b.Fatal(err)
		}
		if _, err := proto.ReadFrame(&buf); err != nil {
			b.Fatal(err)
		}
	}
}

// TestPerfEndToEnd measures real MicroVM snapshot creation, CoW restore + first-paint latency,
// and in-VM capability fetch round-trip. Run with BINNED_PERF_E2E=1.
func TestPerfEndToEnd(t *testing.T) {
	if os.Getenv("BINNED_PERF_E2E") != "1" {
		t.Skip("set BINNED_PERF_E2E=1 to run MicroVM E2E performance benchmark")
	}
	kernelPath, err := DetectKernel("")
	if err != nil {
		t.Fatalf("DetectKernel: %v", err)
	}
	homeELF, err := os.ReadFile(filepath.Join("..", "..", "dist", "apps", "home.elf"))
	if err != nil {
		t.Fatalf("read home.elf: %v", err)
	}
	todoELF, err := os.ReadFile(filepath.Join("..", "..", "dist", "apps", "todo.elf"))
	if err != nil {
		t.Fatalf("read todo.elf: %v", err)
	}
	homeSum := sha256.Sum256(homeELF)
	todoSum := sha256.Sum256(todoELF)
	homeETag := `"` + hex.EncodeToString(homeSum[:]) + `"`
	todoETag := `"` + hex.EncodeToString(todoSum[:]) + `"`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/time":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"server_time":"12:00:00","request_num":1}`))
		case "/todo":
			w.Header().Set("Content-Type", "application/x-binbrowse-elf")
			w.Header().Set("ETag", todoETag)
			if r.Header.Get("If-None-Match") == todoETag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			_, _ = w.Write(todoELF)
		default:
			w.Header().Set("Content-Type", "application/x-binbrowse-elf")
			w.Header().Set("ETag", homeETag)
			if r.Header.Get("If-None-Match") == homeETag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			_, _ = w.Write(homeELF)
		}
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	cache, err := NewBinaryCache(cacheDir)
	if err != nil {
		t.Fatalf("NewBinaryCache: %v", err)
	}
	snap := NewSnapshotManager(kernelPath, cache)
	ctx := context.Background()

	// 1. Measure snapshot creation time (cold template MicroVM boot + QMP save)
	tSnap := time.Now()
	if err := snap.EnsureSnapshot(ctx); err != nil {
		t.Fatalf("EnsureSnapshot: %v", err)
	}
	snapMs := time.Since(tSnap).Milliseconds()
	fmt.Printf("PERF_METRIC snapshot_create_ms=%d\n", snapMs)

	// 2. Measure 3 warm CoW snapshot restores for home.elf and 3 for todo.elf
	for _, tc := range []struct {
		name string
		path string
	}{
		{"home", "/"},
		{"todo", "/todo"},
	} {
		// Prime ELF cache once
		if _, _, _, _, _, _, err := cache.FetchELFPath(ctx, srv.URL+tc.path); err != nil {
			t.Fatalf("prime %s: %v", tc.name, err)
		}
		var sumWall, sumBoot, sumPaint, sumFetch int64
		const runs = 3
		for i := 0; i < runs; i++ {
			t0 := time.Now()
			fetchDone := make(chan int, 1)
			vm, err := LaunchTabVM(ctx, srv.URL+tc.path, kernelPath, cache, snap, proto.DefaultWidth, proto.DefaultHeight, VMCallbacks{
				OnFetch: func(path string, status int) {
					select {
					case fetchDone <- status:
					default:
					}
				},
			})
			if err != nil {
				t.Fatalf("launch %s run %d: %v", tc.name, i, err)
			}
			if err := vm.WaitFirstFrame(ctx, 30*time.Second); err != nil {
				vm.Close()
				t.Fatalf("first frame %s run %d: %v", tc.name, i, err)
			}
			wallMs := time.Since(t0).Milliseconds()
			st := vm.Stats()
			sumWall += wallMs
			sumBoot += st.BootMs
			sumPaint += st.FirstPaintMs
			sumFetch += st.FetchMs

			if tc.name == "home" && i == 0 {
				tf := time.Now()
				vm.SendMouseButton(160, 580, proto.MouseLeft, true)
				vm.SendMouseButton(160, 580, proto.MouseLeft, false)
				select {
				case stCode := <-fetchDone:
					fmt.Printf("PERF_METRIC in_vm_capability_fetch_ms=%d status=%d\n", time.Since(tf).Milliseconds(), stCode)
				case <-time.After(10 * time.Second):
					t.Errorf("in-VM capability fetch did not fire")
				}
			}
			vm.Close()
		}
		fmt.Printf("PERF_METRIC app=%s avg_wall_ms=%.1f avg_fetch_ms=%.1f avg_boot_ms=%.1f avg_first_paint_ms=%.1f\n",
			tc.name, float64(sumWall)/runs, float64(sumFetch)/runs, float64(sumBoot)/runs, float64(sumPaint)/runs)
	}
}
