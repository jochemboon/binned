//go:build cgo

package main

/*
#cgo linux freebsd openbsd netbsd pkg-config: sdl2 gl
#cgo linux freebsd openbsd netbsd LDFLAGS: -lm
#cgo darwin pkg-config: sdl2
#cgo darwin LDFLAGS: -framework OpenGL -lm
#cgo windows pkg-config: sdl2
#cgo windows LDFLAGS: -lopengl32 -lm
#if defined(__has_include)
#  if __has_include(<SDL2/SDL.h>)
#    include <SDL2/SDL.h>
#  else
#    include <SDL.h>
#  endif
#else
#  include <SDL2/SDL.h>
#endif
#include <stdlib.h>
#include <string.h>
#include "gl_compositor.h"

static int sdl_init_video(int preferX11) {
#if defined(__linux__) || defined(__FreeBSD__) || defined(__OpenBSD__) || defined(__NetBSD__)
    if (preferX11 && !getenv("SDL_VIDEODRIVER") && getenv("DISPLAY")) {
        if (SDL_InitSubSystem(SDL_INIT_EVENTS) == 0 && SDL_VideoInit("x11") == 0) {
            return 0;
        }
        SDL_Quit();
    }
#else
    (void)preferX11;
#endif
    return SDL_Init(SDL_INIT_VIDEO);
}

static const char* sdl_video_driver(void) {
    const char* d = SDL_GetCurrentVideoDriver();
    return d ? d : "unknown";
}

static SDL_Window* sdl_create_gl_window_at(const char* title, int x, int y, int w, int h, int hidden) {
    SDL_GL_SetAttribute(SDL_GL_CONTEXT_MAJOR_VERSION, 3);
    SDL_GL_SetAttribute(SDL_GL_CONTEXT_MINOR_VERSION, 3);
    SDL_GL_SetAttribute(SDL_GL_CONTEXT_PROFILE_MASK, SDL_GL_CONTEXT_PROFILE_CORE);
#if defined(__APPLE__)
    SDL_GL_SetAttribute(SDL_GL_CONTEXT_FLAGS, SDL_GL_CONTEXT_FORWARD_COMPATIBLE_FLAG);
#else
    SDL_GL_SetAttribute(SDL_GL_CONTEXT_FLAGS, SDL_GL_CONTEXT_ROBUST_ACCESS_FLAG);
#endif
    SDL_GL_SetAttribute(SDL_GL_DOUBLEBUFFER, 1);
    SDL_GL_SetAttribute(SDL_GL_DEPTH_SIZE, 24);
    SDL_GL_SetAttribute(SDL_GL_MULTISAMPLEBUFFERS, 1);
    SDL_GL_SetAttribute(SDL_GL_MULTISAMPLESAMPLES, 2);

    Uint32 flags = SDL_WINDOW_OPENGL | SDL_WINDOW_RESIZABLE;
    flags |= hidden ? SDL_WINDOW_HIDDEN : SDL_WINDOW_SHOWN;
    SDL_Window* win = SDL_CreateWindow(title, x, y, w, h, flags);
    if (!win) {
        SDL_GL_SetAttribute(SDL_GL_MULTISAMPLEBUFFERS, 0);
        SDL_GL_SetAttribute(SDL_GL_MULTISAMPLESAMPLES, 0);
        win = SDL_CreateWindow(title, x, y, w, h, flags);
    }
    if (win && !hidden) {
        SDL_SetWindowMinimumSize(win, 640, 440);
    }
    return win;
}

static Uint32 sdl_window_id(SDL_Window* win) { return SDL_GetWindowID(win); }
static void sdl_raise_window(SDL_Window* win) { SDL_RaiseWindow(win); }
static void sdl_set_fullscreen(SDL_Window* win, int on) {
    SDL_SetWindowFullscreen(win, on ? SDL_WINDOW_FULLSCREEN_DESKTOP : 0);
}
static void sdl_get_window_size(SDL_Window* win, int* w, int* h) {
    SDL_GetWindowSize(win, w, h);
}
static void sdl_get_window_pos(SDL_Window* win, int* x, int* y) {
    SDL_GetWindowPosition(win, x, y);
}
static void sdl_get_global_mouse(int* x, int* y) {
    SDL_GetGlobalMouseState(x, y);
}
static void sdl_capture_mouse(int on) {
    SDL_CaptureMouse(on ? SDL_TRUE : SDL_FALSE);
}
static void sdl_set_relative_mouse(int on) {
    SDL_SetRelativeMouseMode(on ? SDL_TRUE : SDL_FALSE);
}

static int sdl_poll_event(SDL_Event* ev) { return SDL_PollEvent(ev); }
static Uint32 sdl_event_type(const SDL_Event* ev) { return ev->type; }
static Uint8 sdl_win_event(const SDL_Event* ev) { return ev->window.event; }
static Uint32 sdl_win_event_id(const SDL_Event* ev) { return ev->window.windowID; }
static Uint32 sdl_motion_win_id(const SDL_Event* ev) { return ev->motion.windowID; }
static int sdl_motion_x(const SDL_Event* ev) { return ev->motion.x; }
static int sdl_motion_y(const SDL_Event* ev) { return ev->motion.y; }
static int sdl_motion_xrel(const SDL_Event* ev) { return ev->motion.xrel; }
static int sdl_motion_yrel(const SDL_Event* ev) { return ev->motion.yrel; }
static Uint32 sdl_motion_state(const SDL_Event* ev) { return ev->motion.state; }
static Uint32 sdl_button_win_id(const SDL_Event* ev) { return ev->button.windowID; }
static int sdl_button_x(const SDL_Event* ev) { return ev->button.x; }
static int sdl_button_y(const SDL_Event* ev) { return ev->button.y; }
static Uint8 sdl_button_btn(const SDL_Event* ev) { return ev->button.button; }
static Uint32 sdl_wheel_win_id(const SDL_Event* ev) { return ev->wheel.windowID; }
static int sdl_wheel_x(const SDL_Event* ev) { return ev->wheel.x; }
static int sdl_wheel_y(const SDL_Event* ev) { return ev->wheel.y; }
static Uint32 sdl_wheel_dir(const SDL_Event* ev) { return ev->wheel.direction; }
static Uint32 sdl_key_win_id(const SDL_Event* ev) { return ev->key.windowID; }
static Uint32 sdl_key_sym(const SDL_Event* ev) { return (Uint32)ev->key.keysym.sym; }
static Uint16 sdl_key_mod(const SDL_Event* ev) { return ev->key.keysym.mod; }
static Uint8 sdl_key_repeat(const SDL_Event* ev) { return ev->key.repeat; }
static Uint32 sdl_text_win_id(const SDL_Event* ev) { return ev->text.windowID; }
static const char* sdl_text_input(const SDL_Event* ev) { return ev->text.text; }
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"binbrowse/pkg/gfx"
	"binbrowse/pkg/proto"
)

// BrowserTab owns one independent browser tab with its own isolated MicroVM & navigation history.
type BrowserTab struct {
	ID          uint64
	VM          *TabVM
	Title       string
	URL         string
	History     []string
	HistIdx     int
	Loading     bool
	LoadStarted time.Time
	StatusMsg   string
	ErrMsg      string
	NavGen      uint64
	NavCancel   context.CancelFunc

	// User activation & pointer-lock cooldown state (HIGH-5)
	LastViewportClick time.Time
	EscUnlockAt       time.Time
}

// BrowserWindow owns one OS SDL2/OpenGL window and its strip of MicroVM tabs.
type BrowserWindow struct {
	sdlWin   *C.SDL_Window
	sdlID    uint32
	glc      *C.GLCompositor
	chromeTx C.uint
	devTx    C.uint
	vpTx     C.uint

	winW, winH int
	vpW, vpH   int
	fullscreen bool

	tabs      []*BrowserTab
	activeIdx int

	chrome      *ChromeUI
	chromeDirty bool
	devDirty    bool
	titleDirty  bool

	// Per-window render caches (owned by the main SDL thread)
	chromeCanvas      *gfx.Canvas
	chromeTexW        int
	devCanvas         *gfx.Canvas
	devTexW           int
	vpTexW, vpTexH    int
	lastVPSeq         uint64
	lastVPTabID       uint64
	lastVPVM          *TabVM
	lastVPWasPlacehld bool
	lastMeshVM        *TabVM
	lastMeshVer       uint64
	lastGLStreamVM    *TabVM
	placeholderCanvas *gfx.Canvas
	lastDevRender     time.Time
	lastHoverKey      string
	heldKeys          map[uint32]bool
	heldButtons       map[uint8]bool
}

type tabDragState struct {
	srcWin    *BrowserWindow
	tabID     uint64
	startX    int
	startY    int
	activated bool
	targetWin *BrowserWindow
	insertIdx int
	tearOff   bool
}

type BrowserApp struct {
	rtCfg      *RuntimeConfig
	cache      *BinaryCache
	snaps      *SnapshotPool
	homeOrigin string
	gpuName    string

	mu        sync.Mutex
	windows   []*BrowserWindow
	nextTabID uint64
	logs      []string

	// Main-thread drag & FPS pointer-lock state
	drag            *tabDragState
	mouseLockWin    *BrowserWindow
	wantMouseLock   bool
	wantMouseLockID uint64
}

type navRequest struct {
	tabID   uint64
	url     string
	push    bool
	histIdx int
}

func RunSDLBrowser(initialURL string, rtCfg *RuntimeConfig, cache *BinaryCache) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if C.sdl_init_video(1) != 0 {
		return fmt.Errorf("SDL_Init failed: %s", C.GoString(C.SDL_GetError()))
	}
	defer C.SDL_Quit()

	origin := "http://127.0.0.1:8080"
	if u, err := url.Parse(initialURL); err == nil && u.Scheme != "" && u.Host != "" {
		origin = u.Scheme + "://" + u.Host
	}

	snaps := NewSnapshotPool(rtCfg, cache)

	app := &BrowserApp{
		rtCfg:      rtCfg,
		cache:      cache,
		snaps:      snaps,
		homeOrigin: origin,
	}

	// Create first Binned window + initial tab.
	firstWin, err := app.createWindow(C.SDL_WINDOWPOS_CENTERED, C.SDL_WINDOWPOS_CENTERED, proto.DefaultWidth, proto.DefaultHeight+ChromeHeight, initialURL, nil)
	if err != nil {
		return err
	}
	app.appendLog(fmt.Sprintf("[host] Binned (%s/%s, %s) | GPU: %s", runtime.GOOS, rtCfg.HostArch, C.GoString(C.sdl_video_driver()), app.gpuName))
	app.appendLog("[host] Drag tabs to reorder, tear off into new window, or merge windows!")
	app.openNewTabInWindow(firstWin, initialURL, true)

	C.SDL_StartTextInput()
	defer C.SDL_StopTextInput()

	// Cleanly shut down every window and MicroVM synchronously on exit (MED-4).
	defer func() {
		app.mu.Lock()
		wins := append([]*BrowserWindow(nil), app.windows...)
		app.windows = nil
		app.mu.Unlock()
		for _, bw := range wins {
			app.destroyWindowResources(bw, true, true)
		}
	}()

	var ev C.SDL_Event
	running := true
	hostFPS := 0.0
	fpsWindowStart := time.Now()
	fpsWindowFrames := 0

	for running {
		frameStart := time.Now()
		var lockRelX, lockRelY int
		var lockBtns uint8
		hasLockMove := false
		flushLockMove := func() {
			if !hasLockMove || app.mouseLockWin == nil {
				hasLockMove = false
				lockRelX, lockRelY = 0, 0
				return
			}
			if vm := app.windowCurrentVM(app.mouseLockWin); vm != nil {
				vm.SendMouseMove(lockRelX, lockRelY, lockBtns)
			}
			hasLockMove = false
			lockRelX, lockRelY = 0, 0
		}

		for C.sdl_poll_event(&ev) != 0 {
			switch C.sdl_event_type(&ev) {
			case C.SDL_QUIT:
				running = false

			case C.SDL_WINDOWEVENT:
				wid := uint32(C.sdl_win_event_id(&ev))
				bw := app.findWindowBySDLID(wid)
				if bw == nil {
					continue
				}
				switch C.sdl_win_event(&ev) {
				case C.SDL_WINDOWEVENT_SIZE_CHANGED, C.SDL_WINDOWEVENT_RESIZED:
					app.syncWindowLayout(bw, true)
				case C.SDL_WINDOWEVENT_FOCUS_LOST, C.SDL_WINDOWEVENT_MINIMIZED, C.SDL_WINDOWEVENT_HIDDEN:
					flushLockMove()
					app.releaseWindowInputs(bw, true)
				case C.SDL_WINDOWEVENT_CLOSE:
					if app.closeWindow(bw, true) {
						running = false
					}
				}

			case C.SDL_MOUSEMOTION:
				wid := uint32(C.sdl_motion_win_id(&ev))
				bw := app.findWindowBySDLID(wid)
				mx := int(C.sdl_motion_x(&ev))
				my := int(C.sdl_motion_y(&ev))
				st := uint32(C.sdl_motion_state(&ev))

				if app.drag != nil {
					if st&C.SDL_BUTTON_LMASK == 0 {
						app.finishTabDrag()
					} else {
						app.updateTabDrag(mx, my)
					}
					continue
				}
				if app.mouseLockWin != nil {
					lockRelX += int(C.sdl_motion_xrel(&ev))
					lockRelY += int(C.sdl_motion_yrel(&ev))
					var btns uint8
					if st&C.SDL_BUTTON_LMASK != 0 {
						btns |= proto.MouseLeft
					}
					if st&C.SDL_BUTTON_MMASK != 0 {
						btns |= proto.MouseMiddle
					}
					if st&C.SDL_BUTTON_RMASK != 0 {
						btns |= proto.MouseRight
					}
					lockBtns = btns
					hasLockMove = true
					continue
				}
				if bw == nil {
					continue
				}
				topH, vpYEnd := app.windowViewportBounds(bw)
				if topH > 0 && my < topH {
					app.mu.Lock()
					bw.chrome.HoverX = mx
					bw.chrome.HoverY = my
					hk := app.chromeHoverKeyLocked(bw, mx, my)
					if hk != bw.lastHoverKey {
						bw.lastHoverKey = hk
						bw.chromeDirty = true
					}
					app.mu.Unlock()
				} else if bw.lastHoverKey != "" {
					app.mu.Lock()
					bw.chrome.HoverX = -1
					bw.chrome.HoverY = -1
					bw.lastHoverKey = ""
					bw.chromeDirty = true
					app.mu.Unlock()
				}

				if my >= topH && my < vpYEnd {
					var btns uint8
					if st&C.SDL_BUTTON_LMASK != 0 {
						btns |= proto.MouseLeft
					}
					if st&C.SDL_BUTTON_MMASK != 0 {
						btns |= proto.MouseMiddle
					}
					if st&C.SDL_BUTTON_RMASK != 0 {
						btns |= proto.MouseRight
					}
					if vm := app.windowCurrentVM(bw); vm != nil {
						vm.SendMouseMove(mx, my-topH, btns)
					}
				}

			case C.SDL_MOUSEBUTTONDOWN, C.SDL_MOUSEBUTTONUP:
				down := C.sdl_event_type(&ev) == C.SDL_MOUSEBUTTONDOWN
				wid := uint32(C.sdl_button_win_id(&ev))
				bw := app.findWindowBySDLID(wid)
				mx := int(C.sdl_button_x(&ev))
				my := int(C.sdl_button_y(&ev))
				btn := mapSDLButton(uint8(C.sdl_button_btn(&ev)))

				if !down && btn == proto.MouseLeft && app.drag != nil {
					app.finishTabDrag()
					continue
				}
				if app.mouseLockWin != nil {
					flushLockMove()
					if down {
						app.mouseLockWin.heldButtons[btn] = true
					} else {
						delete(app.mouseLockWin.heldButtons, btn)
					}
					if vm := app.windowCurrentVM(app.mouseLockWin); vm != nil {
						vm.SendMouseButton(mx, my, btn, down)
					}
					continue
				}
				if bw == nil {
					continue
				}
				topH, vpYEnd := app.windowViewportBounds(bw)
				if topH > 0 && my < topH {
					if down {
						action := app.handleChromeClick(bw, mx, my, btn)
						switch action {
						case "devtools":
							app.toggleDevTools(bw)
						case "fullscreen":
							app.toggleFullscreen(bw)
						case "close-window":
							if app.closeWindow(bw, true) {
								running = false
							}
						}
					}
				} else if my >= topH && my < vpYEnd {
					app.mu.Lock()
					if bw.chrome.URLFocused {
						bw.chrome.URLFocused = false
						bw.chromeDirty = true
					}
					if down {
						if active := bw.activeTabLocked(); active != nil {
							active.LastViewportClick = time.Now()
						}
					}
					app.mu.Unlock()
					if down {
						bw.heldButtons[btn] = true
					} else {
						delete(bw.heldButtons, btn)
					}
					if vm := app.windowCurrentVM(bw); vm != nil {
						vm.SendMouseButton(mx, my-topH, btn, down)
					}
				}

			case C.SDL_MOUSEWHEEL:
				wid := uint32(C.sdl_wheel_win_id(&ev))
				bw := app.findWindowBySDLID(wid)
				if bw == nil {
					continue
				}
				wx := int(C.sdl_wheel_x(&ev))
				wy := int(C.sdl_wheel_y(&ev))
				if C.sdl_wheel_dir(&ev) == C.SDL_MOUSEWHEEL_FLIPPED {
					wx = -wx
					wy = -wy
				}
				if wx != 0 || wy != 0 {
					if vm := app.windowCurrentVM(bw); vm != nil {
						vm.SendMouseWheel(wx, wy)
					}
				}

			case C.SDL_TEXTINPUT:
				if app.mouseLockWin != nil {
					continue
				}
				wid := uint32(C.sdl_text_win_id(&ev))
				bw := app.findWindowBySDLID(wid)
				if bw == nil {
					continue
				}
				txt := C.GoString(C.sdl_text_input(&ev))
				app.mu.Lock()
				focused := bw.chrome.URLFocused && !bw.fullscreen
				if focused {
					bw.chrome.URLInput += txt
					bw.chromeDirty = true
				}
				app.mu.Unlock()
				if !focused {
					if vm := app.windowCurrentVM(bw); vm != nil {
						for _, r := range txt {
							vm.SendKey(0, r, true, 0)
						}
					}
				}

			case C.SDL_KEYDOWN, C.SDL_KEYUP:
				down := C.sdl_event_type(&ev) == C.SDL_KEYDOWN
				wid := uint32(C.sdl_key_win_id(&ev))
				bw := app.findWindowBySDLID(wid)
				if bw == nil {
					continue
				}
				sym := uint32(C.sdl_key_sym(&ev))
				mod := uint16(C.sdl_key_mod(&ev))

				if down {
					if mod&C.KMOD_ALT != 0 && sym == C.SDLK_TAB {
						// OS Alt+Tab window switch: immediately release any held inputs.
						flushLockMove()
						app.releaseWindowInputs(bw, true)
						continue
					}
					if sym == C.SDLK_ESCAPE && app.mouseLockWin != nil {
						flushLockMove()
						// Record Esc unlock timestamp so guest cannot immediately re-lock without a fresh user click (HIGH-5).
						app.mu.Lock()
						if active := app.mouseLockWin.activeTabLocked(); active != nil {
							active.EscUnlockAt = time.Now()
						}
						app.mouseLockWin.chrome.PointerLockNotice = ""
						app.mouseLockWin.chromeDirty = true
						app.mu.Unlock()
						app.releaseWindowInputs(app.mouseLockWin, false)
						continue
					}
					// Emergency exit shortcut works even while pointer-locked (HIGH-5).
					primaryMod := (mod&C.KMOD_CTRL != 0) || (runtime.GOOS == "darwin" && mod&C.KMOD_GUI != 0)
					if primaryMod && mod&C.KMOD_SHIFT != 0 && sym == C.SDLK_q {
						flushLockMove()
						app.releaseWindowInputs(bw, false)
						running = false
						continue
					}
					if sym == C.SDLK_F11 {
						app.toggleFullscreen(bw)
						continue
					}
					if sym == C.SDLK_F12 {
						app.toggleDevTools(bw)
						continue
					}
					// While pointer-locked in a game (e.g. DOOM where Ctrl=Fire & W=Forward),
					// forward Ctrl+* straight to the MicroVM instead of triggering Ctrl+W / Ctrl+Q!
					// Press Esc first to unlock the cursor and re-enable browser shortcuts.
					if primaryMod && app.mouseLockWin == nil {
						switch sym {
						case C.SDLK_q:
							app.releaseWindowInputs(bw, false)
							running = false
							continue
						case C.SDLK_n:
							app.releaseWindowInputs(bw, false)
							if nw, err := app.createWindow(C.SDL_WINDOWPOS_CENTERED, C.SDL_WINDOWPOS_CENTERED, proto.DefaultWidth, proto.DefaultHeight+ChromeHeight, app.homeOrigin+"/", nil); err == nil {
								app.openNewTabInWindow(nw, app.homeOrigin+"/", true)
							}
							continue
						case C.SDLK_t:
							app.releaseWindowInputs(bw, false)
							app.openNewTabInWindow(bw, app.homeOrigin+"/", true)
							continue
						case C.SDLK_w:
							app.releaseWindowInputs(bw, false)
							if app.closeActiveTab(bw) {
								if app.closeWindow(bw, false) {
									running = false
								}
							}
							continue
						case C.SDLK_TAB:
							app.releaseWindowInputs(bw, false)
							dir := 1
							if mod&C.KMOD_SHIFT != 0 {
								dir = -1
							}
							app.cycleTab(bw, dir)
							continue
						case C.SDLK_l:
							app.releaseWindowInputs(bw, false)
							app.mu.Lock()
							if !bw.fullscreen {
								bw.chrome.URLFocused = true
								bw.chromeDirty = true
							}
							app.mu.Unlock()
							continue
						case C.SDLK_r:
							app.releaseWindowInputs(bw, false)
							app.reloadActiveTab(bw)
							continue
						}
					}
				}

				app.mu.Lock()
				focused := bw.chrome.URLFocused && !bw.fullscreen
				if focused && down {
					switch sym {
					case C.SDLK_BACKSPACE:
						if len(bw.chrome.URLInput) > 0 {
							bw.chrome.URLInput = bw.chrome.URLInput[:len(bw.chrome.URLInput)-1]
							bw.chromeDirty = true
						}
					case C.SDLK_RETURN, C.SDLK_KP_ENTER:
						target := strings.TrimSpace(bw.chrome.URLInput)
						bw.chrome.URLFocused = false
						bw.chromeDirty = true
						tabID := bw.activeTabIDLocked()
						app.mu.Unlock()
						if target != "" && tabID != 0 {
							app.requestNavigate(tabID, target, true)
						}
						continue
					case C.SDLK_ESCAPE:
						bw.chrome.URLFocused = false
						bw.chromeDirty = true
					}
					app.mu.Unlock()
					continue
				}
				app.mu.Unlock()

				if app.mouseLockWin != nil && down && C.sdl_key_repeat(&ev) != 0 {
					continue
				}
				if down {
					bw.heldKeys[sym] = true
				} else {
					delete(bw.heldKeys, sym)
				}
				if vm := app.windowCurrentVM(bw); vm != nil {
					// Forward keydown/keyup keycodes (Rune=0 so text apps relying on SDL_TEXTINPUT never duplicate).
					vm.SendKey(sym, 0, down, uint8(mod&0xff))
				}
			}
		}
		flushLockMove()

		// Sync pointer lock requests from guest apps onto the SDL main thread.
		app.syncMouseLock()

		// Render every open Binned window on its OpenGL 3.3 Core context.
		app.mu.Lock()
		wins := append([]*BrowserWindow(nil), app.windows...)
		totalTabs := app.totalTabCountLocked()
		app.mu.Unlock()

		if len(wins) == 0 {
			break
		}

		for _, bw := range wins {
			app.renderWindow(bw, hostFPS, totalTabs)
		}

		fpsWindowFrames++
		if dt := time.Since(fpsWindowStart); dt >= 500*time.Millisecond {
			hostFPS = float64(fpsWindowFrames) / dt.Seconds()
			fpsWindowStart = time.Now()
			fpsWindowFrames = 0
		}

		if time.Since(frameStart) < 500*time.Microsecond {
			time.Sleep(time.Millisecond)
		}
	}
	return nil
}

func (app *BrowserApp) createWindow(x, y, w, h int, initialURL string, initialTab *BrowserTab) (*BrowserWindow, error) {
	cTitle := C.CString("Binned")
	win := C.sdl_create_gl_window_at(cTitle, C.int(x), C.int(y), C.int(w), C.int(h), 0)
	C.free(unsafe.Pointer(cTitle))
	if win == nil {
		return nil, fmt.Errorf("SDL_CreateWindow(GL) failed: %s", C.GoString(C.SDL_GetError()))
	}
	glc := C.glcomp_create(win)
	if glc == nil {
		C.SDL_DestroyWindow(win)
		return nil, errors.New("failed to initialize OpenGL 3.3 Core compositor")
	}

	if app.gpuName == "" {
		app.gpuName = C.GoString(C.glcomp_renderer_name(glc))
		log.Printf("[binned] OpenGL 3.3 Core compositor active on: %s (driver=%s)", app.gpuName, C.GoString(C.sdl_video_driver()))
	}

	bw := &BrowserWindow{
		sdlWin:      win,
		sdlID:       uint32(C.sdl_window_id(win)),
		glc:         glc,
		chromeTx:    C.glcomp_create_tex(),
		devTx:       C.glcomp_create_tex(),
		vpTx:        C.glcomp_create_tex(),
		winW:        w,
		winH:        h,
		vpW:         w,
		vpH:         max(proto.MinHeight, h-ChromeHeight),
		chrome:      NewChromeUI(w, initialURL),
		chromeDirty: true,
		devDirty:    true,
		titleDirty:  true,
		heldKeys:    make(map[uint32]bool),
		heldButtons: make(map[uint8]bool),
	}

	if initialTab != nil {
		bw.tabs = []*BrowserTab{initialTab}
		bw.activeIdx = 0
		bw.chrome.URLInput = initialTab.URL
		bw.chrome.Layout(w, 1)
	}

	app.mu.Lock()
	app.windows = append(app.windows, bw)
	app.mu.Unlock()

	app.rebalanceVSync()
	app.syncWindowLayout(bw, initialTab != nil)
	C.sdl_raise_window(win)
	return bw, nil
}

// rebalanceVSync enables VSync only on window 0 so multiple open windows still run at full 120Hz.
func (app *BrowserApp) rebalanceVSync() {
	app.mu.Lock()
	wins := append([]*BrowserWindow(nil), app.windows...)
	app.mu.Unlock()
	for i, bw := range wins {
		if i == 0 {
			C.glcomp_set_vsync(bw.glc, bw.sdlWin, 1)
		} else {
			C.glcomp_set_vsync(bw.glc, bw.sdlWin, 0)
		}
	}
}

func (app *BrowserApp) destroyWindowResources(bw *BrowserWindow, closeTabs bool, syncClose bool) {
	if closeTabs {
		var wg sync.WaitGroup
		for _, t := range bw.tabs {
			if t.NavCancel != nil {
				t.NavCancel()
			}
			if t.VM != nil {
				vm := t.VM
				if syncClose {
					wg.Add(1)
					go func() {
						defer wg.Done()
						vm.Close()
					}()
				} else {
					go vm.Close()
				}
			}
		}
		if syncClose {
			wg.Wait()
		}
	}
	C.glcomp_make_current(bw.glc, bw.sdlWin)
	C.glcomp_destroy_tex(bw.chromeTx)
	C.glcomp_destroy_tex(bw.devTx)
	C.glcomp_destroy_tex(bw.vpTx)
	C.glcomp_destroy(bw.glc)
	C.SDL_DestroyWindow(bw.sdlWin)
}

func (app *BrowserApp) closeWindow(bw *BrowserWindow, closeTabs bool) bool {
	if app.drag != nil && (app.drag.srcWin == bw || app.drag.targetWin == bw) {
		C.sdl_capture_mouse(0)
		app.drag = nil
	}
	app.mu.Lock()
	idx := -1
	for i, w := range app.windows {
		if w == bw {
			idx = i
			break
		}
	}
	if idx >= 0 {
		app.windows = append(app.windows[:idx], app.windows[idx+1:]...)
	}
	remaining := len(app.windows)
	app.mu.Unlock()

	app.destroyWindowResources(bw, closeTabs, remaining == 0)
	if remaining > 0 {
		app.rebalanceVSync()
	}
	return remaining == 0
}

func (app *BrowserApp) renderWindow(bw *BrowserWindow, hostFPS float64, totalTabs int) {
	C.glcomp_make_current(bw.glc, bw.sdlWin)

	app.mu.Lock()
	curWinW, curWinH := bw.winW, bw.winH
	curVPW, curVPH := bw.vpW, bw.vpH
	fs := bw.fullscreen
	devOpen := bw.chrome.DevToolsOpen && !fs

	activeTab := bw.activeTabLocked()
	var vm *TabVM
	var activeTabID uint64
	var loading bool
	var statusMsg, errMsg string
	var loadStarted time.Time
	var wantTitle string
	if activeTab != nil {
		vm = activeTab.VM
		activeTabID = activeTab.ID
		loading = activeTab.Loading
		statusMsg = activeTab.StatusMsg
		errMsg = activeTab.ErrMsg
		loadStarted = activeTab.LoadStarted
		bw.chrome.CanBack = activeTab.HistIdx > 0
		bw.chrome.CanFwd = activeTab.HistIdx >= 0 && activeTab.HistIdx < len(activeTab.History)-1
		bw.chrome.Loading = loading
		bw.chrome.LoadStarted = loadStarted
		bw.chrome.StatusMsg = statusMsg
		bw.chrome.ErrMsg = errMsg
		if !bw.chrome.URLFocused {
			bw.chrome.URLInput = activeTab.URL
		}
		if bw.titleDirty {
			wantTitle = activeTab.Title
			if wantTitle == "" {
				wantTitle = "Binned"
			} else {
				wantTitle += " — Binned"
			}
			bw.titleDirty = false
		}
	}

	var st VMStats
	if vm != nil {
		st = vm.Stats()
	}

	anyTabLoading := false
	tabViews := make([]TabView, len(bw.tabs))
	for i, t := range bw.tabs {
		if t.Loading {
			anyTabLoading = true
		}
		tabViews[i] = TabView{
			ID:          t.ID,
			Title:       t.Title,
			URL:         t.URL,
			Active:      i == bw.activeIdx,
			Loading:     t.Loading,
			LoadStarted: t.LoadStarted,
			Accent:      tabAccentForURL(t.URL),
		}
	}

	needChrome := !fs && (bw.chromeDirty || anyTabLoading || bw.chromeTexW != curWinW)
	if needChrome {
		if bw.chromeCanvas == nil || bw.chromeCanvas.W != curWinW {
			bw.chromeCanvas = gfx.NewCanvas(curWinW, ChromeHeight, nil)
		}
		bw.chrome.Layout(curWinW, len(bw.tabs))
		bw.chrome.RenderChrome(bw.chromeCanvas, tabViews, st)
		bw.chromeDirty = false
	}

	needDev := devOpen && (bw.devDirty || bw.devTexW != curWinW || time.Since(bw.lastDevRender) >= 200*time.Millisecond)
	var logsSnap []string
	if needDev {
		logsSnap = append([]string(nil), app.logs...)
		bw.devDirty = false
	}
	app.mu.Unlock()

	if wantTitle != "" {
		safeTitle := sanitizeGuestString(wantTitle, maxTitleBytes)
		if safeTitle == "" {
			safeTitle = "Binned"
		}
		ct := C.CString(safeTitle)
		C.SDL_SetWindowTitle(bw.sdlWin, ct)
		C.free(unsafe.Pointer(ct))
	}

	C.glcomp_begin_frame(bw.glc, C.int(curWinW), C.int(curWinH))

	topH := 0
	if !fs {
		topH = ChromeHeight
		if needChrome {
			full := 0
			if bw.chromeTexW != curWinW {
				full = 1
				bw.chromeTexW = curWinW
			}
			C.glcomp_upload_tex(bw.chromeTx, C.int(curWinW), C.int(ChromeHeight), unsafe.Pointer(&bw.chromeCanvas.Pix[0]), C.int(full))
		}
		C.glcomp_draw_quad(bw.glc, bw.chromeTx, C.int(curWinW), C.int(curWinH), 0, 0, C.int(curWinW), C.int(ChromeHeight), 0)
	}

	vpDestH := curWinH - topH
	if devOpen {
		vpDestH -= DevToolsH
	}
	if vpDestH < 1 {
		vpDestH = 1
	}

	gpuRendered := false
	var gpuFlags uint32
	if vm != nil && errMsg == "" {
		if vm != bw.lastMeshVM {
			C.glcomp_clear_meshes(bw.glc)
			bw.lastMeshVM = vm
			bw.lastMeshVer = 0
		}
		gpuActive, scene, newMeshes, curVer := vm.GPUSnapshot(bw.lastMeshVer)
		for _, m := range newMeshes {
			if len(m.RawFloats) > 0 {
				C.glcomp_upload_mesh(bw.glc, C.uint32_t(m.MeshID), C.uint32_t(m.VertCount), unsafe.Pointer(&m.RawFloats[0]))
			} else {
				C.glcomp_upload_mesh(bw.glc, C.uint32_t(m.MeshID), 0, nil)
			}
		}
		bw.lastMeshVer = curVer

		if gpuActive {
			gpuFlags = scene.Flags
			C.glcomp_render_3d(
				bw.glc,
				C.int(curWinW), C.int(curWinH),
				0, C.int(topH), C.int(curWinW), C.int(vpDestH),
				C.uint32_t(scene.MeshID), C.uint32_t(scene.Flags),
				C.float(scene.RotX), C.float(scene.RotY), C.float(scene.RotZ),
				C.float(scene.CamX), C.float(scene.CamY), C.float(scene.CamZ),
				C.float(scene.CamDist), C.float(scene.FOVDeg), C.float(scene.TimeSec),
				C.float(scene.ClearR), C.float(scene.ClearG), C.float(scene.ClearB),
			)
			gpuRendered = true
		}

		if glsActive, resPkts, frameData, fw, fh, skipRes := vm.DrainGLStream(); glsActive {
			if vm != bw.lastGLStreamVM {
				C.glcomp_clear_glstream(bw.glc)
				bw.lastGLStreamVM = vm
			}
			for _, rp := range resPkts {
				if len(rp) > 0 {
					C.glcomp_exec_glstream(
						bw.glc,
						C.int(curWinW), C.int(curWinH),
						0, C.int(topH), C.int(curWinW), C.int(vpDestH),
						C.int(fw), C.int(fh),
						unsafe.Pointer(&rp[0]), C.size_t(len(rp)),
						1,
					)
				}
			}
			if len(frameData) > 0 {
				execMode := C.int(0)
				if skipRes {
					execMode = 2
				}
				C.glcomp_exec_glstream(
					bw.glc,
					C.int(curWinW), C.int(curWinH),
					0, C.int(topH), C.int(curWinW), C.int(vpDestH),
					C.int(fw), C.int(fh),
					unsafe.Pointer(&frameData[0]), C.size_t(len(frameData)),
					execMode,
				)
				gpuRendered = true
			}
		}
	}

	want2D := !gpuRendered || (gpuFlags&proto.GPUFlagOverlay2D != 0)
	blitted2D := false
	if want2D && vm != nil && errMsg == "" && st.PresentSeq > 0 {
		blend := 0
		if gpuRendered {
			blend = 1
		}
		needUpload := st.PresentSeq != bw.lastVPSeq || vm != bw.lastVPVM || activeTabID != bw.lastVPTabID || bw.vpTexW == 0 || bw.vpTexH == 0 || bw.lastVPWasPlacehld
		if needUpload {
			blitted2D = vm.WithFrontPixels(func(pix []byte, fw, fh int) {
				if len(pix) == 0 || fw <= 0 || fh <= 0 {
					return
				}
				full := 0
				if bw.vpTexW != fw || bw.vpTexH != fh {
					full = 1
					bw.vpTexW = fw
					bw.vpTexH = fh
				}
				C.glcomp_upload_tex(bw.vpTx, C.int(fw), C.int(fh), unsafe.Pointer(&pix[0]), C.int(full))
				bw.lastVPSeq = st.PresentSeq
				bw.lastVPVM = vm
				bw.lastVPTabID = activeTabID
				bw.lastVPWasPlacehld = false
				C.glcomp_draw_quad(bw.glc, bw.vpTx, C.int(curWinW), C.int(curWinH), 0, C.int(topH), C.int(curWinW), C.int(vpDestH), C.int(blend))
			})
		} else {
			C.glcomp_draw_quad(bw.glc, bw.vpTx, C.int(curWinW), C.int(curWinH), 0, C.int(topH), C.int(curWinW), C.int(vpDestH), C.int(blend))
			blitted2D = true
		}
	}

	if !gpuRendered && !blitted2D {
		if bw.placeholderCanvas == nil || bw.placeholderCanvas.W != curVPW || bw.placeholderCanvas.H != curVPH {
			bw.placeholderCanvas = gfx.NewCanvas(curVPW, curVPH, nil)
		}
		RenderPlaceholderViewport(bw.placeholderCanvas, "Connecting...", statusMsg, errMsg, loadStarted)
		full := 0
		if bw.vpTexW != curVPW || bw.vpTexH != curVPH {
			full = 1
			bw.vpTexW = curVPW
			bw.vpTexH = curVPH
		}
		C.glcomp_upload_tex(bw.vpTx, C.int(curVPW), C.int(curVPH), unsafe.Pointer(&bw.placeholderCanvas.Pix[0]), C.int(full))
		bw.lastVPWasPlacehld = true
		C.glcomp_draw_quad(bw.glc, bw.vpTx, C.int(curWinW), C.int(curWinH), 0, C.int(topH), C.int(curWinW), C.int(vpDestH), 0)
	}

	if devOpen {
		if needDev {
			if bw.devCanvas == nil || bw.devCanvas.W != curWinW {
				bw.devCanvas = gfx.NewCanvas(curWinW, DevToolsH, nil)
			}
			RenderDevTools(bw.devCanvas, st, hostFPS, app.gpuName, totalTabs, loading, loadStarted, statusMsg, errMsg, logsSnap)
			full := 0
			if bw.devTexW != curWinW {
				full = 1
				bw.devTexW = curWinW
			}
			C.glcomp_upload_tex(bw.devTx, C.int(curWinW), C.int(DevToolsH), unsafe.Pointer(&bw.devCanvas.Pix[0]), C.int(full))
			bw.lastDevRender = time.Now()
		}
		C.glcomp_draw_quad(bw.glc, bw.devTx, C.int(curWinW), C.int(curWinH), 0, C.int(topH+vpDestH), C.int(curWinW), C.int(DevToolsH), 0)
	}

	C.glcomp_end_frame(bw.glc, bw.sdlWin)
}

// --- Tab Dragging: Reorder, Tear-Off into New Window, and Merge Across Windows ---

func (app *BrowserApp) updateTabDrag(localX, localY int) {
	d := app.drag
	if d == nil {
		return
	}
	if !d.activated {
		dx := localX - d.startX
		dy := localY - d.startY
		if dx*dx+dy*dy < 36 {
			return
		}
		d.activated = true
		C.sdl_capture_mouse(1)
	}

	var gx, gy C.int
	C.sdl_get_global_mouse(&gx, &gy)
	globX, globY := int(gx), int(gy)

	// Clear previous target highlights
	app.mu.Lock()
	for _, w := range app.windows {
		if w.chrome.DropInsertIdx != -1 || w.chrome.DragHint != "" || w.chrome.DraggingTabID != 0 {
			w.chrome.DropInsertIdx = -1
			w.chrome.DragHint = ""
			w.chrome.DraggingTabID = 0
			w.chromeDirty = true
		}
	}
	wins := append([]*BrowserWindow(nil), app.windows...)
	srcTabs := len(d.srcWin.tabs)
	app.mu.Unlock()

	// 1. Check if cursor is hovering over ANOTHER Binned window's chrome/tab strip (merge target!)
	var mergeTarget *BrowserWindow
	mergeIdx := -1
	for _, w := range wins {
		if w == d.srcWin || w.fullscreen {
			continue
		}
		var wx, wy, ww, wh C.int
		C.sdl_get_window_pos(w.sdlWin, &wx, &wy)
		C.sdl_get_window_size(w.sdlWin, &ww, &wh)
		rx := globX - int(wx)
		ry := globY - int(wy)
		if rx >= 0 && rx <= int(ww) && ry >= -24 && ry <= ChromeHeight+20 {
			mergeTarget = w
			mergeIdx = computeInsertIndex(w, rx)
			break
		}
	}

	d.targetWin = mergeTarget
	d.insertIdx = mergeIdx
	d.tearOff = false

	if mergeTarget != nil {
		app.mu.Lock()
		mergeTarget.chrome.DropInsertIdx = mergeIdx
		mergeTarget.chrome.DragHint = "Drop to merge tab here"
		mergeTarget.chromeDirty = true
		d.srcWin.chrome.DraggingTabID = d.tabID
		d.srcWin.chrome.DragHint = "Release to merge window"
		d.srcWin.chromeDirty = true
		app.mu.Unlock()
		return
	}

	// 2. Check cursor relative to source window
	var swx, swy, sww, swh C.int
	C.sdl_get_window_pos(d.srcWin.sdlWin, &swx, &swy)
	C.sdl_get_window_size(d.srcWin.sdlWin, &sww, &swh)
	relX := globX - int(swx)
	relY := globY - int(swy)

	inStrip := relX >= -20 && relX <= int(sww)+20 && relY >= -32 && relY <= TabStripH+34

	app.mu.Lock()
	d.srcWin.chrome.DraggingTabID = d.tabID
	if inStrip {
		// Live horizontal tab reordering inside srcWin!
		curIdx := d.srcWin.indexOfTabIDLocked(d.tabID)
		if curIdx >= 0 && len(d.srcWin.tabs) > 1 {
			newIdx := curIdx
			for i, box := range d.srcWin.chrome.TabBoxes {
				mid := box.TabRect.X + box.TabRect.W/2
				if i < curIdx && relX < mid {
					newIdx = i
					break
				}
				if i > curIdx && relX > mid {
					newIdx = i
				}
			}
			if newIdx != curIdx {
				t := d.srcWin.tabs[curIdx]
				d.srcWin.tabs = append(d.srcWin.tabs[:curIdx], d.srcWin.tabs[curIdx+1:]...)
				d.srcWin.tabs = append(d.srcWin.tabs[:newIdx], append([]*BrowserTab{t}, d.srcWin.tabs[newIdx:]...)...)
				d.srcWin.activeIdx = newIdx
				d.srcWin.chrome.Layout(d.srcWin.winW, len(d.srcWin.tabs))
			}
		}
		if srcTabs > 1 {
			d.srcWin.chrome.DragHint = "Drag out to break into new window"
		} else if len(wins) > 1 {
			d.srcWin.chrome.DragHint = "Drag onto another window to merge"
		}
	} else if srcTabs > 1 {
		d.tearOff = true
		d.srcWin.chrome.DragHint = "Release to open in new window"
	} else if len(wins) > 1 {
		d.srcWin.chrome.DragHint = "Drop onto another window's tab bar"
	}
	d.srcWin.chromeDirty = true
	app.mu.Unlock()
}

func computeInsertIndex(w *BrowserWindow, relX int) int {
	n := len(w.chrome.TabBoxes)
	for i, box := range w.chrome.TabBoxes {
		if relX < box.TabRect.X+box.TabRect.W/2 {
			return i
		}
	}
	return n
}

func (app *BrowserApp) finishTabDrag() {
	d := app.drag
	app.drag = nil
	if d == nil {
		return
	}
	if d.activated {
		C.sdl_capture_mouse(0)
	}

	app.mu.Lock()
	for _, w := range app.windows {
		w.chrome.DraggingTabID = 0
		w.chrome.DropInsertIdx = -1
		w.chrome.DragHint = ""
		w.chromeDirty = true
	}
	app.mu.Unlock()

	if !d.activated {
		return
	}

	// Case 1: Merge tab into targetWin!
	if d.targetWin != nil && d.targetWin != d.srcWin {
		tab, srcEmpty := app.detachTab(d.srcWin, d.tabID)
		if tab == nil {
			return
		}
		app.attachTab(d.targetWin, tab, d.insertIdx)
		C.sdl_raise_window(d.targetWin.sdlWin)
		app.appendLog(fmt.Sprintf("[tab] merged tab #%d into another window (0ms VM transfer)", tab.ID))
		if srcEmpty {
			app.closeWindow(d.srcWin, false)
		}
		return
	}

	// Case 2: Tear off tab into a brand-new Binned window right at the drop location!
	if d.tearOff {
		var gx, gy C.int
		C.sdl_get_global_mouse(&gx, &gy)
		tab, srcEmpty := app.detachTab(d.srcWin, d.tabID)
		if tab == nil {
			return
		}
		nx := max(0, int(gx)-120)
		ny := max(0, int(gy)-20)
		nw, err := app.createWindow(nx, ny, d.srcWin.winW, d.srcWin.winH, tab.URL, tab)
		if err != nil {
			// Put it back if window creation failed.
			app.attachTab(d.srcWin, tab, len(d.srcWin.tabs))
			return
		}
		app.appendLog(fmt.Sprintf("[tab] tore off tab #%d into new window (live MicroVM preserved)", tab.ID))
		if tab.VM != nil {
			tab.VM.SendResize(nw.vpW, nw.vpH)
		}
		if srcEmpty {
			app.closeWindow(d.srcWin, false)
		}
	}
}

func (app *BrowserApp) detachTab(src *BrowserWindow, tabID uint64) (*BrowserTab, bool) {
	app.mu.Lock()
	idx := src.indexOfTabIDLocked(tabID)
	if idx < 0 {
		app.mu.Unlock()
		return nil, false
	}
	tab := src.tabs[idx]
	src.tabs = append(src.tabs[:idx], src.tabs[idx+1:]...)
	empty := len(src.tabs) == 0
	var nextVM *TabVM
	var nextW, nextH int
	if !empty {
		if src.activeIdx >= len(src.tabs) {
			src.activeIdx = len(src.tabs) - 1
		} else if idx < src.activeIdx {
			src.activeIdx--
		}
		active := src.tabs[src.activeIdx]
		src.chrome.URLInput = active.URL
		src.chrome.Layout(src.winW, len(src.tabs))
		src.chromeDirty = true
		src.devDirty = true
		src.titleDirty = true
		nextVM = active.VM
		nextW, nextH = src.vpW, src.vpH
	}
	app.mu.Unlock()

	if nextVM != nil {
		nextVM.SendResize(nextW, nextH)
	}
	return tab, empty
}

func (app *BrowserApp) attachTab(dst *BrowserWindow, tab *BrowserTab, idx int) {
	app.mu.Lock()
	if idx < 0 || idx > len(dst.tabs) {
		idx = len(dst.tabs)
	}
	dst.tabs = append(dst.tabs[:idx], append([]*BrowserTab{tab}, dst.tabs[idx:]...)...)
	dst.activeIdx = idx
	dst.chrome.URLInput = tab.URL
	dst.chrome.URLFocused = false
	dst.chrome.Layout(dst.winW, len(dst.tabs))
	dst.chromeDirty = true
	dst.devDirty = true
	dst.titleDirty = true
	vm := tab.VM
	w, h := dst.vpW, dst.vpH
	app.mu.Unlock()

	if vm != nil {
		vm.SendResize(w, h)
	}
}

// --- Window & Tab Helpers ---

func (bw *BrowserWindow) activeTabLocked() *BrowserTab {
	if bw.activeIdx < 0 || bw.activeIdx >= len(bw.tabs) {
		return nil
	}
	return bw.tabs[bw.activeIdx]
}

func (bw *BrowserWindow) activeTabIDLocked() uint64 {
	if t := bw.activeTabLocked(); t != nil {
		return t.ID
	}
	return 0
}

func (bw *BrowserWindow) indexOfTabIDLocked(id uint64) int {
	for i, t := range bw.tabs {
		if t.ID == id {
			return i
		}
	}
	return -1
}

func (app *BrowserApp) findWindowBySDLID(id uint32) *BrowserWindow {
	app.mu.Lock()
	defer app.mu.Unlock()
	for _, w := range app.windows {
		if w.sdlID == id {
			return w
		}
	}
	return nil
}

func (app *BrowserApp) findTabAndWindowLocked(tabID uint64) (*BrowserWindow, *BrowserTab) {
	for _, w := range app.windows {
		for _, t := range w.tabs {
			if t.ID == tabID {
				return w, t
			}
		}
	}
	return nil, nil
}

func (app *BrowserApp) totalTabCountLocked() int {
	n := 0
	for _, w := range app.windows {
		n += len(w.tabs)
	}
	return n
}

func (app *BrowserApp) syncWindowLayout(bw *BrowserWindow, notifyGuest bool) {
	var cw, ch C.int
	C.sdl_get_window_size(bw.sdlWin, &cw, &ch)
	w := max(320, int(cw))
	h := max(240, int(ch))

	app.mu.Lock()
	bw.winW = w
	bw.winH = h
	topH := ChromeHeight
	botH := 0
	if bw.fullscreen {
		topH = 0
	} else if bw.chrome.DevToolsOpen {
		botH = DevToolsH
	}
	newVPW := max(proto.MinWidth, min(proto.MaxWidth, w))
	newVPH := max(proto.MinHeight, min(proto.MaxHeight, h-topH-botH))
	for newVPW*newVPH*4 > proto.SHMSlotSize {
		newVPW = (newVPW * 9) / 10
		newVPH = (newVPH * 9) / 10
	}
	changed := newVPW != bw.vpW || newVPH != bw.vpH
	bw.vpW = newVPW
	bw.vpH = newVPH
	bw.chrome.Layout(w, len(bw.tabs))
	bw.chromeDirty = true
	bw.devDirty = true
	var vm *TabVM
	if t := bw.activeTabLocked(); t != nil {
		vm = t.VM
	}
	app.mu.Unlock()

	if notifyGuest && changed && vm != nil {
		vm.SendResize(newVPW, newVPH)
	}
}

func (app *BrowserApp) toggleFullscreen(bw *BrowserWindow) {
	app.mu.Lock()
	bw.fullscreen = !bw.fullscreen
	fs := bw.fullscreen
	if fs {
		bw.chrome.URLFocused = false
	}
	bw.chromeDirty = true
	app.mu.Unlock()
	if fs {
		C.sdl_set_fullscreen(bw.sdlWin, 1)
	} else {
		C.sdl_set_fullscreen(bw.sdlWin, 0)
	}
	app.syncWindowLayout(bw, true)
}

func (app *BrowserApp) toggleDevTools(bw *BrowserWindow) {
	app.mu.Lock()
	if bw.fullscreen {
		app.mu.Unlock()
		return
	}
	bw.chrome.DevToolsOpen = !bw.chrome.DevToolsOpen
	bw.chromeDirty = true
	bw.devDirty = true
	app.mu.Unlock()
	app.syncWindowLayout(bw, true)
}

func (app *BrowserApp) windowViewportBounds(bw *BrowserWindow) (topH, bottomY int) {
	app.mu.Lock()
	defer app.mu.Unlock()
	if bw.fullscreen {
		return 0, bw.winH
	}
	topH = ChromeHeight
	bottomY = bw.winH
	if bw.chrome.DevToolsOpen {
		bottomY -= DevToolsH
	}
	return topH, bottomY
}

func (app *BrowserApp) windowCurrentVM(bw *BrowserWindow) *TabVM {
	app.mu.Lock()
	defer app.mu.Unlock()
	if t := bw.activeTabLocked(); t != nil {
		return t.VM
	}
	return nil
}

func (app *BrowserApp) windowCurrentOrigin(bw *BrowserWindow) string {
	app.mu.Lock()
	defer app.mu.Unlock()
	if t := bw.activeTabLocked(); t != nil {
		if t.VM != nil {
			if o := t.VM.Stats().Origin; o != "" {
				return o
			}
		}
		if u, err := url.Parse(t.URL); err == nil && u.Scheme != "" && u.Host != "" {
			return u.Scheme + "://" + u.Host
		}
	}
	return app.homeOrigin
}

func (app *BrowserApp) appendLog(line string) {
	ts := time.Now().Format("15:04:05")
	entry := fmt.Sprintf("%s %s", ts, line)
	app.mu.Lock()
	app.logs = append(app.logs, entry)
	if len(app.logs) > 64 {
		app.logs = app.logs[len(app.logs)-64:]
	}
	for _, w := range app.windows {
		w.devDirty = true
	}
	app.mu.Unlock()
}

func (app *BrowserApp) openNewTabInWindow(bw *BrowserWindow, rawURL string, activate bool) {
	if !strings.Contains(rawURL, "://") {
		rawURL = "http://" + rawURL
	}
	app.mu.Lock()
	app.nextTabID++
	tab := &BrowserTab{
		ID:      app.nextTabID,
		Title:   "New Tab",
		URL:     rawURL,
		HistIdx: -1,
	}
	bw.tabs = append(bw.tabs, tab)
	if activate {
		bw.activeIdx = len(bw.tabs) - 1
		bw.chrome.URLInput = rawURL
		bw.chrome.URLFocused = false
		bw.titleDirty = true
	}
	bw.chrome.Layout(bw.winW, len(bw.tabs))
	bw.chromeDirty = true
	bw.devDirty = true
	app.mu.Unlock()

	app.appendLog(fmt.Sprintf("[tab] opened tab #%d -> %s", tab.ID, rawURL))
	app.startNavigate(navRequest{tabID: tab.ID, url: rawURL, push: true})
}

func (app *BrowserApp) switchTab(bw *BrowserWindow, idx int) {
	app.releaseWindowInputs(bw, false)
	app.mu.Lock()
	if idx < 0 || idx >= len(bw.tabs) || idx == bw.activeIdx {
		app.mu.Unlock()
		return
	}
	bw.activeIdx = idx
	t := bw.tabs[idx]
	bw.chrome.URLInput = t.URL
	bw.chrome.URLFocused = false
	bw.chromeDirty = true
	bw.devDirty = true
	bw.titleDirty = true
	vm := t.VM
	w, h := bw.vpW, bw.vpH
	app.mu.Unlock()

	if vm != nil {
		vm.SendResize(w, h)
	}
}

func (app *BrowserApp) cycleTab(bw *BrowserWindow, delta int) {
	app.mu.Lock()
	n := len(bw.tabs)
	cur := bw.activeIdx
	app.mu.Unlock()
	if n <= 1 {
		return
	}
	app.switchTab(bw, (cur+delta+n)%n)
}

func (app *BrowserApp) closeTabInWindow(bw *BrowserWindow, idx int) bool {
	app.mu.Lock()
	if idx < 0 || idx >= len(bw.tabs) {
		app.mu.Unlock()
		return false
	}
	closing := bw.tabs[idx]
	bw.tabs = append(bw.tabs[:idx], bw.tabs[idx+1:]...)

	if len(bw.tabs) == 0 {
		app.mu.Unlock()
		if closing.NavCancel != nil {
			closing.NavCancel()
		}
		if closing.VM != nil {
			go closing.VM.Close()
		}
		return true
	}

	if bw.activeIdx >= len(bw.tabs) {
		bw.activeIdx = len(bw.tabs) - 1
	} else if idx < bw.activeIdx {
		bw.activeIdx--
	}
	active := bw.tabs[bw.activeIdx]
	bw.chrome.URLInput = active.URL
	bw.chrome.URLFocused = false
	bw.chrome.Layout(bw.winW, len(bw.tabs))
	bw.chromeDirty = true
	bw.devDirty = true
	bw.titleDirty = true
	vm := active.VM
	w, h := bw.vpW, bw.vpH
	app.mu.Unlock()

	app.appendLog(fmt.Sprintf("[tab] closed tab #%d (MicroVM destroyed)", closing.ID))
	if closing.NavCancel != nil {
		closing.NavCancel()
	}
	if closing.VM != nil {
		go closing.VM.Close()
	}
	if vm != nil {
		vm.SendResize(w, h)
	}
	return false
}

func (app *BrowserApp) closeActiveTab(bw *BrowserWindow) bool {
	app.mu.Lock()
	idx := bw.activeIdx
	app.mu.Unlock()
	return app.closeTabInWindow(bw, idx)
}

func (app *BrowserApp) reloadActiveTab(bw *BrowserWindow) {
	app.mu.Lock()
	t := bw.activeTabLocked()
	if t == nil {
		app.mu.Unlock()
		return
	}
	req := navRequest{tabID: t.ID, url: t.URL, push: false, histIdx: t.HistIdx}
	app.mu.Unlock()
	app.startNavigate(req)
}

func (app *BrowserApp) chromeHoverKeyLocked(bw *BrowserWindow, mx, my int) string {
	c := bw.chrome
	for i, box := range c.TabBoxes {
		if box.CloseRect.Contains(mx, my) {
			return fmt.Sprintf("tab-close-%d", i)
		}
		if box.TabRect.Contains(mx, my) {
			return fmt.Sprintf("tab-%d", i)
		}
	}
	switch {
	case c.BtnNewTab.Contains(mx, my):
		return "newtab"
	case c.BtnBack.Contains(mx, my):
		return "back"
	case c.BtnFwd.Contains(mx, my):
		return "fwd"
	case c.BtnReload.Contains(mx, my):
		return "reload"
	case c.BtnDevTools.Contains(mx, my):
		return "dev"
	case c.BtnFullscr.Contains(mx, my):
		return "full"
	case c.BmHome.Contains(mx, my):
		return "bm-home"
	case c.BmTodo.Contains(mx, my):
		return "bm-todo"
	case c.Bm3D.Contains(mx, my):
		return "bm-3d"
	case c.BmClassic.Contains(mx, my):
		return "bm-classic"
	case c.BmDoom.Contains(mx, my):
		return "bm-doom"
	case c.BmQuake3.Contains(mx, my):
		return "bm-quake3"
	case c.BmVoidworks.Contains(mx, my):
		return "bm-voidworks"
	case c.BmPaint.Contains(mx, my):
		return "bm-paint"
	case c.BmLife.Contains(mx, my):
		return "bm-life"
	}
	return "chrome"
}

func (app *BrowserApp) handleChromeClick(bw *BrowserWindow, mx, my int, btn uint8) string {
	app.mu.Lock()
	c := bw.chrome

	// Row 1: Tab strip (close, middle-click close, left-click activate + start drag!)
	for i, box := range c.TabBoxes {
		if box.CloseRect.Contains(mx, my) && btn == proto.MouseLeft {
			app.mu.Unlock()
			if app.closeTabInWindow(bw, i) {
				return "close-window"
			}
			return ""
		}
		if box.TabRect.Contains(mx, my) {
			tabID := uint64(0)
			if i < len(bw.tabs) {
				tabID = bw.tabs[i].ID
			}
			app.mu.Unlock()
			if btn == proto.MouseMiddle {
				if app.closeTabInWindow(bw, i) {
					return "close-window"
				}
				return ""
			}
			if btn == proto.MouseLeft && tabID != 0 {
				app.switchTab(bw, i)
				app.drag = &tabDragState{
					srcWin: bw,
					tabID:  tabID,
					startX: mx,
					startY: my,
				}
			}
			return ""
		}
	}
	if c.BtnNewTab.Contains(mx, my) && btn == proto.MouseLeft {
		origin := app.homeOrigin
		app.mu.Unlock()
		app.openNewTabInWindow(bw, origin+"/", true)
		return ""
	}

	// Bookmarks (left-click = current tab, middle-click = new tab!)
	bmTarget := ""
	switch {
	case c.BmHome.Contains(mx, my):
		bmTarget = "/"
	case c.BmTodo.Contains(mx, my):
		bmTarget = "/todo"
	case c.Bm3D.Contains(mx, my):
		bmTarget = "/3d"
	case c.BmClassic.Contains(mx, my):
		bmTarget = "/classic"
	case c.BmDoom.Contains(mx, my):
		bmTarget = "/doom"
	case c.BmQuake3.Contains(mx, my):
		bmTarget = "/quake3"
	case c.BmVoidworks.Contains(mx, my):
		bmTarget = "/voidworks"
	case c.BmPaint.Contains(mx, my):
		bmTarget = "/paint"
	case c.BmLife.Contains(mx, my):
		bmTarget = "/life"
	}
	if bmTarget != "" {
		tabID := bw.activeTabIDLocked()
		origin := app.homeOrigin
		app.mu.Unlock()
		full := origin + bmTarget
		if btn == proto.MouseMiddle {
			app.openNewTabInWindow(bw, full, true)
		} else if btn == proto.MouseLeft && tabID != 0 {
			app.requestNavigate(tabID, full, true)
		}
		return ""
	}

	if btn != proto.MouseLeft {
		app.mu.Unlock()
		return ""
	}

	active := bw.activeTabLocked()
	switch {
	case active != nil && c.BtnBack.Contains(mx, my) && active.HistIdx > 0:
		idx := active.HistIdx - 1
		req := navRequest{tabID: active.ID, url: active.History[idx], push: false, histIdx: idx}
		app.mu.Unlock()
		app.startNavigate(req)
		return ""
	case active != nil && c.BtnFwd.Contains(mx, my) && active.HistIdx >= 0 && active.HistIdx < len(active.History)-1:
		idx := active.HistIdx + 1
		req := navRequest{tabID: active.ID, url: active.History[idx], push: false, histIdx: idx}
		app.mu.Unlock()
		app.startNavigate(req)
		return ""
	case active != nil && c.BtnReload.Contains(mx, my):
		if active.Loading && active.NavCancel != nil {
			active.NavCancel()
			active.NavCancel = nil
			active.Loading = false
			active.StatusMsg = "Stopped"
			bw.chromeDirty = true
			app.mu.Unlock()
			app.appendLog("[nav] stopped in-flight navigation")
			return ""
		}
		req := navRequest{tabID: active.ID, url: active.URL, push: false, histIdx: active.HistIdx}
		app.mu.Unlock()
		app.startNavigate(req)
		return ""
	case c.URLBox.Contains(mx, my):
		c.URLFocused = true
		bw.chromeDirty = true
		app.mu.Unlock()
		return ""
	case c.BtnDevTools.Contains(mx, my):
		app.mu.Unlock()
		return "devtools"
	case c.BtnFullscr.Contains(mx, my):
		app.mu.Unlock()
		return "fullscreen"
	}
	if c.URLFocused {
		c.URLFocused = false
		bw.chromeDirty = true
	}
	app.mu.Unlock()
	return ""
}

func (app *BrowserApp) requestNavigate(tabID uint64, rawURL string, push bool) {
	if !strings.Contains(rawURL, "://") {
		rawURL = "http://" + rawURL
	}
	app.startNavigate(navRequest{tabID: tabID, url: rawURL, push: push})
}

func (app *BrowserApp) startNavigate(req navRequest) {
	ctx, cancel := context.WithCancel(context.Background())

	app.mu.Lock()
	bw, tab := app.findTabAndWindowLocked(req.tabID)
	if tab == nil || bw == nil {
		app.mu.Unlock()
		cancel()
		return
	}
	if tab.NavCancel != nil {
		tab.NavCancel()
	}
	tab.NavCancel = cancel
	tab.NavGen++
	gen := tab.NavGen
	bootW, bootH := bw.vpW, bw.vpH

	tab.URL = req.url
	tab.Loading = true
	tab.LoadStarted = time.Now()
	tab.ErrMsg = ""
	tab.StatusMsg = "Fetching " + req.url
	if req.push {
		if tab.HistIdx >= 0 && tab.HistIdx < len(tab.History)-1 {
			tab.History = tab.History[:tab.HistIdx+1]
		}
		tab.History = append(tab.History, req.url)
		tab.HistIdx = len(tab.History) - 1
	} else if req.histIdx >= 0 && req.histIdx < len(tab.History) {
		tab.HistIdx = req.histIdx
	}
	if bw.activeTabLocked() == tab {
		bw.chrome.URLInput = req.url
	}
	bw.chromeDirty = true
	bw.devDirty = true
	app.mu.Unlock()

	app.appendLog(fmt.Sprintf("[nav tab#%d] loading %s", req.tabID, req.url))

	go func() {
		defer cancel()

		vm, err := LaunchTabVMForRuntime(ctx, req.url, app.rtCfg, app.cache, app.snaps, bootW, bootH, VMCallbacks{
			OnStatus: func(s string) {
				app.mu.Lock()
				if w, t := app.findTabAndWindowLocked(req.tabID); t != nil && t.NavGen == gen {
					t.StatusMsg = s
					w.devDirty = true
				}
				app.mu.Unlock()
			},
			OnTitle: func(title string) {
				app.mu.Lock()
				if w, t := app.findTabAndWindowLocked(req.tabID); t != nil && t.NavGen == gen {
					t.Title = title
					w.chromeDirty = true
					if w.activeTabLocked() == t {
						w.titleDirty = true
					}
				}
				app.mu.Unlock()
			},
			OnNavigate: func(target string) {
				app.mu.Lock()
				_, t := app.findTabAndWindowLocked(req.tabID)
				stale := t == nil || t.NavGen != gen
				app.mu.Unlock()
				if stale {
					return
				}
				app.requestNavigate(req.tabID, target, true)
			},
			OnFetch: func(path string, status int) {
				app.appendLog(fmt.Sprintf("[fetch tab#%d] GET %s -> HTTP %d", req.tabID, sanitizeGuestString(path, 256), status))
			},
			OnLog: func(line string) {
				app.appendLog(sanitizeGuestString(line, maxLogBytes))
			},
			OnMouseLock: func(locked bool) {
				app.mu.Lock()
				defer app.mu.Unlock()
				w, t := app.findTabAndWindowLocked(req.tabID)
				if t == nil || w == nil || t.NavGen != gen || w.activeTabLocked() != t {
					return
				}
				if locked {
					now := time.Now()
					// Require recent viewport user click (within 5s) AND a fresh click after any Esc unlock (HIGH-5).
					if t.LastViewportClick.IsZero() || now.Sub(t.LastViewportClick) > 5*time.Second {
						return
					}
					if !t.EscUnlockAt.IsZero() && (!t.LastViewportClick.After(t.EscUnlockAt) || now.Sub(t.EscUnlockAt) < 1200*time.Millisecond) {
						return
					}
					app.wantMouseLock = true
					app.wantMouseLockID = req.tabID
				} else if app.wantMouseLockID == req.tabID {
					app.wantMouseLock = false
					app.wantMouseLockID = 0
				}
			},
		})
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			log.Printf("[nav] error loading %s: %v", req.url, err)
			app.appendLog("[nav] error: " + err.Error())
			app.mu.Lock()
			if w, t := app.findTabAndWindowLocked(req.tabID); t != nil && t.NavGen == gen {
				t.Loading = false
				t.ErrMsg = err.Error()
				w.chromeDirty = true
				w.devDirty = true
			}
			app.mu.Unlock()
			return
		}

		if err := vm.WaitFirstFrame(ctx, 20*time.Second); err != nil {
			go vm.Close()
			if errors.Is(err, context.Canceled) {
				return
			}
			log.Printf("[nav] first frame timeout for %s: %v", req.url, err)
			app.appendLog("[nav] timeout waiting for first frame")
			app.mu.Lock()
			if w, t := app.findTabAndWindowLocked(req.tabID); t != nil && t.NavGen == gen {
				t.Loading = false
				t.ErrMsg = err.Error()
				w.chromeDirty = true
				w.devDirty = true
			}
			app.mu.Unlock()
			return
		}

		app.mu.Lock()
		w, t := app.findTabAndWindowLocked(req.tabID)
		if t == nil || w == nil || t.NavGen != gen {
			app.mu.Unlock()
			go vm.Close()
			return
		}
		oldVM := t.VM
		t.VM = vm
		t.Loading = false
		t.StatusMsg = "Running"
		// Sync tab URL & address bar to the final post-redirect URL reported by LaunchTabVM (HIGH-4).
		finalURL := vm.Stats().URL
		if finalURL != "" && finalURL != t.URL {
			t.URL = finalURL
			if t.HistIdx >= 0 && t.HistIdx < len(t.History) {
				t.History[t.HistIdx] = finalURL
			}
			if w.activeTabLocked() == t && !w.chrome.URLFocused {
				w.chrome.URLInput = finalURL
			}
		}
		curW, curH := w.vpW, w.vpH
		w.chromeDirty = true
		w.devDirty = true
		w.titleDirty = true
		app.mu.Unlock()

		if curW != bootW || curH != bootH {
			vm.SendResize(curW, curH)
		}
		st := vm.Stats()
		app.appendLog(fmt.Sprintf("[vm tab#%d] ready in %dms (paint %dms, %s)", req.tabID, st.BootMs, st.FirstPaintMs, st.Accel))

		if oldVM != nil {
			go oldVM.Close()
		}
	}()
}

// RenderOffscreen3DShot renders a hardware-accelerated OpenGL 3D screenshot + Binned chrome + F12 DevTools!
func RenderOffscreen3DShot(vm *TabVM, st VMStats, path string, devOpen bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if C.sdl_init_video(1) != 0 {
		return fmt.Errorf("SDL_Init offscreen failed: %s", C.GoString(C.SDL_GetError()))
	}
	defer C.SDL_Quit()

	vw, vh := proto.DefaultWidth, proto.DefaultHeight
	totalH := ChromeHeight + vh
	if devOpen {
		totalH += DevToolsH
	}

	cTitle := C.CString("Binned Offscreen")
	win := C.sdl_create_gl_window_at(cTitle, 0, 0, C.int(vw), C.int(totalH), 1)
	C.free(unsafe.Pointer(cTitle))
	if win == nil {
		return fmt.Errorf("hidden GL window failed: %s", C.GoString(C.SDL_GetError()))
	}
	defer C.SDL_DestroyWindow(win)

	glc := C.glcomp_create(win)
	if glc == nil {
		return errors.New("glcomp_create offscreen failed")
	}
	defer C.glcomp_destroy(glc)

	gpuName := C.GoString(C.glcomp_renderer_name(glc))
	_, scene, meshes, _ := vm.GPUSnapshot(0)
	for _, m := range meshes {
		if len(m.RawFloats) > 0 {
			C.glcomp_upload_mesh(glc, C.uint32_t(m.MeshID), C.uint32_t(m.VertCount), unsafe.Pointer(&m.RawFloats[0]))
		}
	}

	chromeTex := C.glcomp_create_tex()
	vpTex := C.glcomp_create_tex()
	devTex := C.glcomp_create_tex()
	defer func() {
		C.glcomp_destroy_tex(chromeTex)
		C.glcomp_destroy_tex(vpTex)
		C.glcomp_destroy_tex(devTex)
	}()

	C.glcomp_begin_frame(glc, C.int(vw), C.int(totalH))

	ui := NewChromeUI(vw, st.URL)
	ui.DevToolsOpen = devOpen
	tabs := []TabView{
		{ID: 1, Title: "Notes", URL: st.Origin + "/todo", Active: false, Accent: gfx.Hex(0x6366F1)},
		{ID: 2, Title: st.Title, URL: st.URL, Active: true, Accent: gfx.Hex(0xA855F7)},
	}
	ui.Layout(vw, len(tabs))
	chromeC := gfx.NewCanvas(vw, ChromeHeight, nil)
	ui.RenderChrome(chromeC, tabs, st)
	C.glcomp_upload_tex(chromeTex, C.int(vw), C.int(ChromeHeight), unsafe.Pointer(&chromeC.Pix[0]), 1)
	C.glcomp_draw_quad(glc, chromeTex, C.int(vw), C.int(totalH), 0, 0, C.int(vw), C.int(ChromeHeight), 0)

	if glsActive, resPkts, frameData, fw, fh, _ := vm.DrainGLStream(); glsActive {
		for _, rp := range resPkts {
			if len(rp) > 0 {
				C.glcomp_exec_glstream(
					glc,
					C.int(vw), C.int(totalH),
					0, C.int(ChromeHeight), C.int(vw), C.int(vh),
					C.int(fw), C.int(fh),
					unsafe.Pointer(&rp[0]), C.size_t(len(rp)),
					1,
				)
			}
		}
		if len(frameData) > 0 {
			C.glcomp_exec_glstream(
				glc,
				C.int(vw), C.int(totalH),
				0, C.int(ChromeHeight), C.int(vw), C.int(vh),
				C.int(fw), C.int(fh),
				unsafe.Pointer(&frameData[0]), C.size_t(len(frameData)),
				0,
			)
		}
	} else {
		C.glcomp_render_3d(
			glc,
			C.int(vw), C.int(totalH),
			0, C.int(ChromeHeight), C.int(vw), C.int(vh),
			C.uint32_t(scene.MeshID), C.uint32_t(scene.Flags),
			C.float(scene.RotX), C.float(scene.RotY), C.float(scene.RotZ),
			C.float(scene.CamX), C.float(scene.CamY), C.float(scene.CamZ),
			C.float(scene.CamDist), C.float(scene.FOVDeg), C.float(scene.TimeSec),
			C.float(scene.ClearR), C.float(scene.ClearG), C.float(scene.ClearB),
		)

		vm.WithFrontPixels(func(pix []byte, fw, fh int) {
			if len(pix) == 0 || fw <= 0 || fh <= 0 {
				return
			}
			C.glcomp_upload_tex(vpTex, C.int(fw), C.int(fh), unsafe.Pointer(&pix[0]), 1)
			C.glcomp_draw_quad(glc, vpTex, C.int(vw), C.int(totalH), 0, C.int(ChromeHeight), C.int(vw), C.int(vh), 1)
		})
	}

	if devOpen {
		devC := gfx.NewCanvas(vw, DevToolsH, nil)
		sampleLogs := []string{
			"09:28:01 [host] Binned | GPU: " + gpuName,
			"09:28:01 [tab] opened tab #2 -> " + st.URL,
			fmt.Sprintf("09:28:05 [guest] Uploaded %d hardware GPU meshes (%d tris)", st.GPUMeshes, st.GPUTriangles),
			fmt.Sprintf("09:28:06 [vm] streaming 120Hz GPU scene commands (%.1f FPS)", st.GuestFPS),
		}
		RenderDevTools(devC, st, 120.0, gpuName, 2, false, time.Now(), "Running (Hardware GPU)", "", sampleLogs)
		C.glcomp_upload_tex(devTex, C.int(vw), C.int(DevToolsH), unsafe.Pointer(&devC.Pix[0]), 1)
		C.glcomp_draw_quad(glc, devTex, C.int(vw), C.int(totalH), 0, C.int(ChromeHeight+vh), C.int(vw), C.int(DevToolsH), 0)
	}

	outPix := make([]byte, vw*totalH*4)
	if C.glcomp_read_pixels(C.int(vw), C.int(totalH), unsafe.Pointer(&outPix[0])) != 0 {
		return errors.New("glcomp_read_pixels failed")
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, &image.RGBA{
		Pix:    outPix,
		Stride: vw * 4,
		Rect:   image.Rect(0, 0, vw, totalH),
	})
}

// RenderOffscreenVoidworksSequence captures a sequence of live Voidworks gameplay frames
// (Launch screen, Join form, Exploration system map via embedded local server, and 3D Shipwalk)
// on a single offscreen OpenGL 3.3 Core context so uploaded textures remain bound across shots.
func RenderOffscreenVoidworksSequence(vm *TabVM, shotDir string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if C.sdl_init_video(1) != 0 {
		return fmt.Errorf("SDL_Init offscreen failed: %s", C.GoString(C.SDL_GetError()))
	}
	defer C.SDL_Quit()

	vw, vh := proto.DefaultWidth, proto.DefaultHeight
	totalH := ChromeHeight + vh

	cTitle := C.CString("Binned Offscreen Voidworks")
	win := C.sdl_create_gl_window_at(cTitle, 0, 0, C.int(vw), C.int(totalH), 1)
	C.free(unsafe.Pointer(cTitle))
	if win == nil {
		return fmt.Errorf("hidden GL window failed: %s", C.GoString(C.SDL_GetError()))
	}
	defer C.SDL_DestroyWindow(win)

	glc := C.glcomp_create(win)
	if glc == nil {
		return errors.New("glcomp_create offscreen failed")
	}
	defer C.glcomp_destroy(glc)

	chromeTex := C.glcomp_create_tex()
	defer C.glcomp_destroy_tex(chromeTex)

	capture := func(filename string) error {
		st := vm.Stats()
		C.glcomp_begin_frame(glc, C.int(vw), C.int(totalH))
		ui := NewChromeUI(vw, st.URL)
		tabs := []TabView{
			{ID: 1, Title: st.Title, URL: st.URL, Active: true, Accent: tabAccentForURL(st.URL)},
		}
		ui.Layout(vw, len(tabs))
		chromeC := gfx.NewCanvas(vw, ChromeHeight, nil)
		ui.RenderChrome(chromeC, tabs, st)
		C.glcomp_upload_tex(chromeTex, C.int(vw), C.int(ChromeHeight), unsafe.Pointer(&chromeC.Pix[0]), 1)
		C.glcomp_draw_quad(glc, chromeTex, C.int(vw), C.int(totalH), 0, 0, C.int(vw), C.int(ChromeHeight), 0)

		if glsActive, resPkts, frameData, fw, fh, skipRes := vm.DrainGLStream(); glsActive {
			for _, rp := range resPkts {
				if len(rp) > 0 {
					C.glcomp_exec_glstream(glc, C.int(vw), C.int(totalH), 0, C.int(ChromeHeight), C.int(vw), C.int(vh), C.int(fw), C.int(fh), unsafe.Pointer(&rp[0]), C.size_t(len(rp)), 1)
				}
			}
			if len(frameData) > 0 {
				mode := C.int(0)
				if skipRes {
					mode = 2
				}
				C.glcomp_exec_glstream(glc, C.int(vw), C.int(totalH), 0, C.int(ChromeHeight), C.int(vw), C.int(vh), C.int(fw), C.int(fh), unsafe.Pointer(&frameData[0]), C.size_t(len(frameData)), mode)
			}
		}

		rgba := make([]byte, vw*totalH*4)
		if C.glcomp_read_pixels(C.int(vw), C.int(totalH), unsafe.Pointer(&rgba[0])) != 0 {
			return errors.New("glcomp_read_pixels failed")
		}
		outPath := filepath.Join(shotDir, filename)
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return err
		}
		f, err := os.Create(outPath)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := png.Encode(f, &image.RGBA{Pix: rgba, Stride: vw * 4, Rect: image.Rect(0, 0, vw, totalH)}); err != nil {
			return err
		}
		log.Printf("Saved Voidworks screenshot -> %s (frames=%d fps=%.1f)", outPath, st.PresentSeq, st.GuestFPS)
		return nil
	}

	tapKey := func(sym uint32) {
		vm.SendKey(sym, 0, true, 0)
		time.Sleep(80 * time.Millisecond)
		vm.SendKey(sym, 0, false, 0)
	}

	clickAt := func(x, y int) {
		vm.SendMouseMove(x, y, 0)
		time.Sleep(40 * time.Millisecond)
		vm.SendMouseButton(x, y, proto.MouseLeft, true)
		time.Sleep(60 * time.Millisecond)
		vm.SendMouseButton(x, y, proto.MouseLeft, false)
	}

	rightClickAt := func(x, y int) {
		vm.SendMouseMove(x, y, 0)
		time.Sleep(40 * time.Millisecond)
		vm.SendMouseButton(x, y, proto.MouseRight, true)
		time.Sleep(60 * time.Millisecond)
		vm.SendMouseButton(x, y, proto.MouseRight, false)
	}

	waitFrames := func(minDelta uint64, maxWait time.Duration) {
		startSeq := vm.Stats().PresentSeq
		deadline := time.Now().Add(maxWait)
		for time.Now().Before(deadline) {
			if vm.Stats().PresentSeq >= startSeq+minDelta {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	// 1. Launch screen
	if err := capture("voidworks-launch.png"); err != nil {
		return err
	}

	// 2. Press Enter -> Join page, let embedded TCG SQLite server finish startup, then click "Join Server"
	tapKey(13)
	waitFrames(6, 2*time.Second)
	if err := capture("voidworks-join.png"); err != nil {
		return err
	}
	time.Sleep(2000 * time.Millisecond)
	clickAt(vw/2-100, 465)
	time.Sleep(1500 * time.Millisecond)
	waitFrames(6, 6*time.Second)
	if err := capture("voidworks-system.png"); err != nil {
		return err
	}

	// 2b. Right-click "Azura Local Gate" in the OBJECTS panel (X=120, Y=254) to verify
	// macroquad TTF context menu text renders completely without dropped glyph atlas updates!
	rightClickAt(120, 254)
	waitFrames(6, 3*time.Second)
	if err := capture("voidworks-context-menu.png"); err != nil {
		return err
	}
	// Right-click empty space to dismiss context menu cleanly
	rightClickAt(400, 340)
	waitFrames(4, 2*time.Second)

	// 3. Press 'f' to inspect Fleet Overview (with hull sprites + hardpoints!)
	tapKey('f')
	waitFrames(4, 4*time.Second)
	if err := capture("voidworks-fleet.png"); err != nil {
		return err
	}
	tapKey(27) // Esc back to System Map
	waitFrames(3, 3*time.Second)

	// 4. Press 'v' to board the flagship in 3D first-person walkthrough!
	tapKey('v')
	time.Sleep(1500 * time.Millisecond)
	waitFrames(5, 8*time.Second)
	if err := capture("voidworks-shipwalk.png"); err != nil {
		return err
	}
	return nil
}

func (app *BrowserApp) releaseMouseLock() {
	app.mu.Lock()
	app.wantMouseLock = false
	app.wantMouseLockID = 0
	app.mu.Unlock()
	if app.mouseLockWin != nil {
		app.mouseLockWin = nil
		C.sdl_set_relative_mouse(0)
	}
}

// releaseWindowInputs synthesizes key-up / button-up events for any currently held inputs
// when a window loses focus (e.g. Alt+Tab), minimizes, unlocks pointer capture, or switches tabs.
func (app *BrowserApp) releaseWindowInputs(bw *BrowserWindow, notifyUnlock bool) {
	if bw == nil {
		return
	}
	vm := app.windowCurrentVM(bw)
	for btn := range bw.heldButtons {
		if vm != nil {
			vm.SendMouseButton(0, 0, btn, false)
		}
		delete(bw.heldButtons, btn)
	}
	for sym := range bw.heldKeys {
		if vm != nil {
			vm.SendKey(sym, 0, false, 0)
		}
		delete(bw.heldKeys, sym)
	}
	if app.mouseLockWin == bw {
		app.releaseMouseLock()
		if notifyUnlock && vm != nil {
			vm.SendKey(C.SDLK_ESCAPE, 0, true, 0)
			vm.SendKey(C.SDLK_ESCAPE, 0, false, 0)
		}
	}
}

func (app *BrowserApp) syncMouseLock() {
	app.mu.Lock()
	want := app.wantMouseLock
	tabID := app.wantMouseLockID
	var targetWin *BrowserWindow
	if want && tabID != 0 {
		if w, t := app.findTabAndWindowLocked(tabID); w != nil && t != nil && w.activeTabLocked() == t {
			targetWin = w
		}
	}
	app.mu.Unlock()

	if targetWin != nil && app.mouseLockWin != targetWin {
		app.mouseLockWin = targetWin
		C.sdl_set_relative_mouse(1)
		app.mu.Lock()
		targetWin.chrome.PointerLockNotice = "Pointer locked (Esc or Ctrl+Shift+Q)"
		targetWin.chromeDirty = true
		app.mu.Unlock()
	} else if targetWin == nil && app.mouseLockWin != nil {
		prev := app.mouseLockWin
		app.mouseLockWin = nil
		C.sdl_set_relative_mouse(0)
		app.mu.Lock()
		prev.chrome.PointerLockNotice = ""
		prev.chromeDirty = true
		app.mu.Unlock()
	}
}

func mapSDLButton(b uint8) uint8 {
	switch b {
	case C.SDL_BUTTON_LEFT:
		return proto.MouseLeft
	case C.SDL_BUTTON_MIDDLE:
		return proto.MouseMiddle
	case C.SDL_BUTTON_RIGHT:
		return proto.MouseRight
	default:
		return 0
	}
}
