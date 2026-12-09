#ifndef BINNED_SDL_CPUINFO_SHIM_H
#define BINNED_SDL_CPUINFO_SHIM_H

static inline int SDL_HasRDTSC(void) { return 1; }
static inline int SDL_HasMMX(void) { return 1; }
static inline int SDL_HasSSE(void) { return 1; }
static inline int SDL_HasSSE2(void) { return 1; }
static inline int SDL_HasAltiVec(void) { return 0; }
static inline int SDL_Has3DNow(void) { return 0; }

#endif
