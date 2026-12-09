#ifndef BINNED_SDL_VERSION_SHIM_H
#define BINNED_SDL_VERSION_SHIM_H

#define SDL_MAJOR_VERSION 2
#define SDL_MINOR_VERSION 0
#define SDL_PATCHLEVEL    22
#define SDL_VERSIONNUM(X, Y, Z) ((X)*1000 + (Y)*100 + (Z))
#define SDL_VERSION_ATLEAST(X, Y, Z) \
    ((SDL_MAJOR_VERSION > (X)) || \
     (SDL_MAJOR_VERSION == (X) && SDL_MINOR_VERSION > (Y)) || \
     (SDL_MAJOR_VERSION == (X) && SDL_MINOR_VERSION == (Y) && SDL_PATCHLEVEL >= (Z)))

typedef struct SDL_version {
    unsigned char major;
    unsigned char minor;
    unsigned char patch;
} SDL_version;

static inline void SDL_GetVersion(SDL_version* ver) {
    if (ver) {
        ver->major = SDL_MAJOR_VERSION;
        ver->minor = SDL_MINOR_VERSION;
        ver->patch = SDL_PATCHLEVEL;
    }
}

#endif
