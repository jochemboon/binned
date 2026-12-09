/*
 * Binned MicroVM input driver for ioquake3.
 * Translates Binned virtio-serial keyboard/mouse/resize/shutdown events into
 * Quake III Arena SE_KEY / SE_CHAR / SE_MOUSE events with automatic FPS pointer-lock sync.
 */

#include <stdint.h>
#include <stddef.h>
#include <string.h>

#include "../client/client.h"
#include "../qcommon/qcommon.h"
#include "binned_proto.h"

static int g_mouse_locked = 0;
static int g_have_abs_mouse = 0;
static int g_last_abs_x = 0;
static int g_last_abs_y = 0;

static int map_sdl_keycode(uint32_t sym) {
    switch (sym) {
        case 8:          return K_BACKSPACE;
        case 9:          return K_TAB;
        case 13:         return K_ENTER;
        case 27:         return K_ESCAPE;
        case 32:         return K_SPACE;
        case 127:        return K_DEL;
        case '`':
        case '~':        return K_CONSOLE;

        case 1073741906: return K_UPARROW;
        case 1073741905: return K_DOWNARROW;
        case 1073741904: return K_LEFTARROW;
        case 1073741903: return K_RIGHTARROW;

        case 1073741897: return K_INS;
        case 1073741898: return K_HOME;
        case 1073741899: return K_PGUP;
        case 1073741901: return K_END;
        case 1073741902: return K_PGDN;
        case 1073741896: return K_PAUSE;
        case 1073741881: return K_CAPSLOCK;

        case 1073742048:
        case 1073742052: return K_CTRL;
        case 1073742049:
        case 1073742053: return K_SHIFT;
        case 1073742050:
        case 1073742054: return K_ALT;

        case 1073741912: return K_KP_ENTER;
        default: break;
    }
    if (sym >= 1073741882 && sym <= 1073741893) {
        return K_F1 + (int)(sym - 1073741882);
    }
    if (sym >= 32 && sym < 127) {
        if (sym >= 'A' && sym <= 'Z') sym += 32;
        return (int)sym;
    }
    return 0;
}

void IN_Init(void* windowData) {
    (void)windowData;
    g_mouse_locked = 0;
    g_have_abs_mouse = 0;
}

void IN_Shutdown(void) {
    if (g_mouse_locked) {
        g_mouse_locked = 0;
        Binned_SetMouseLock(0);
    }
}

void IN_Restart(void) {
    IN_Shutdown();
    IN_Init(NULL);
}

void IN_Frame(void) {
    if (g_binned_shutdown) {
        Com_Quit_f();
        return;
    }

    int catcher = Key_GetCatcher();
    int inUIOrConsole = (catcher & (KEYCATCH_UI | KEYCATCH_CONSOLE)) != 0;

    // Automatically release host pointer lock when Q3 opens the menu or console
    if (inUIOrConsole && g_mouse_locked) {
        g_mouse_locked = 0;
        g_have_abs_mouse = 0;
        Binned_SetMouseLock(0);
    }

    BinnedInputEvent ev;
    int now = Sys_Milliseconds();
    while (Binned_PopInput(&ev)) {
        switch (ev.type) {
        case BINNED_MSG_MOUSE_MOVE: {
            if (g_mouse_locked) {
                if (ev.x != 0 || ev.y != 0) {
                    Com_QueueEvent(now, SE_MOUSE, ev.x, ev.y, 0, NULL);
                }
            } else {
                // Unlocked cursor (Q3 menus): compute relative delta from host window coords
                if (!g_have_abs_mouse) {
                    g_last_abs_x = ev.x;
                    g_last_abs_y = ev.y;
                    g_have_abs_mouse = 1;
                } else {
                    int dx = ev.x - g_last_abs_x;
                    int dy = ev.y - g_last_abs_y;
                    g_last_abs_x = ev.x;
                    g_last_abs_y = ev.y;
                    if (dx != 0 || dy != 0) {
                        Com_QueueEvent(now, SE_MOUSE, dx, dy, 0, NULL);
                    }
                }
            }
            break;
        }
        case BINNED_MSG_MOUSE_BUTTON: {
            int curCatcher = Key_GetCatcher();
            int curInUI = (curCatcher & (KEYCATCH_UI | KEYCATCH_CONSOLE)) != 0;
            // Clicking inside the 3D arena engages relative FPS pointer lock
            if (!curInUI && !g_mouse_locked && ev.down && ev.button == 1) {
                g_mouse_locked = 1;
                g_have_abs_mouse = 0;
                Binned_SetMouseLock(1);
                break;
            }
            int k = 0;
            if (ev.button == 1) k = K_MOUSE1;
            else if (ev.button == 4) k = K_MOUSE2;
            else if (ev.button == 2) k = K_MOUSE3;
            if (k) {
                Com_QueueEvent(now, SE_KEY, k, ev.down ? qtrue : qfalse, 0, NULL);
            }
            break;
        }
        case BINNED_MSG_KEY: {
            if (ev.keycode == 0) {
                // Pure SDL_TEXTINPUT character event
                if (ev.down && ev.rune >= 32 && ev.rune < 127) {
                    Com_QueueEvent(now, SE_CHAR, (int)ev.rune, 0, 0, NULL);
                }
                break;
            }
            if (ev.down && ev.keycode == 27 && g_mouse_locked) {
                // Host already released pointer lock on Escape
                g_mouse_locked = 0;
                g_have_abs_mouse = 0;
            }
            int qk = map_sdl_keycode(ev.keycode);
            if (qk != 0) {
                Com_QueueEvent(now, SE_KEY, qk, ev.down ? qtrue : qfalse, 0, NULL);
                if (ev.down) {
                    if (qk == K_BACKSPACE) {
                        Com_QueueEvent(now, SE_CHAR, 8, 0, 0, NULL);
                    } else if (qk == K_ENTER) {
                        Com_QueueEvent(now, SE_CHAR, 13, 0, 0, NULL);
                    }
                }
            }
            break;
        }
        case BINNED_MSG_RESIZE: {
            if (ev.x > 0 && ev.y > 0) {
                g_binned_width = ev.x;
                g_binned_height = ev.y;
            }
            break;
        }
        default:
            break;
        }
    }
}
