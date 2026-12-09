#ifndef BINNED_SDL_SHIM_H
#define BINNED_SDL_SHIM_H

#include <stdint.h>
#include <stddef.h>

#define SDL_INIT_VIDEO 0x00000020u

static inline uint32_t SDL_WasInit(uint32_t flags) { (void)flags; return SDL_INIT_VIDEO; }
static inline char* SDL_GetClipboardText(void) { return NULL; }
static inline void SDL_free(void* p) { (void)p; }
static inline void SDL_Quit(void) {}
static inline const char* SDL_GetError(void) { return ""; }

#endif
