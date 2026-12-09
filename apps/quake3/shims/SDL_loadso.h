#ifndef BINNED_SDL_LOADSO_SHIM_H
#define BINNED_SDL_LOADSO_SHIM_H

#include <stddef.h>

static inline void* SDL_LoadObject(const char* sofile) { (void)sofile; return NULL; }
static inline void* SDL_LoadFunction(void* handle, const char* name) { (void)handle; (void)name; return NULL; }
static inline void  SDL_UnloadObject(void* handle) { (void)handle; }

#endif
