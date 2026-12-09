#ifndef BINBROWSE_GL_COMPOSITOR_H
#define BINBROWSE_GL_COMPOSITOR_H

#if defined(__has_include)
#  if __has_include(<SDL2/SDL.h>)
#    include <SDL2/SDL.h>
#  else
#    include <SDL.h>
#  endif
#else
#  include <SDL2/SDL.h>
#endif
#include <stddef.h>
#include <stdint.h>

typedef struct GLCompositor GLCompositor;

GLCompositor* glcomp_create(SDL_Window* win);
void glcomp_destroy(GLCompositor* g);
void glcomp_make_current(GLCompositor* g, SDL_Window* win);
void glcomp_set_vsync(GLCompositor* g, SDL_Window* win, int on);
const char* glcomp_renderer_name(GLCompositor* g);

void glcomp_begin_frame(GLCompositor* g, int winW, int winH);
void glcomp_end_frame(GLCompositor* g, SDL_Window* win);

// 2D textured layers (RGBA32 bytes in memory)
unsigned int glcomp_create_tex(void);
void glcomp_destroy_tex(unsigned int tex);
void glcomp_upload_tex(unsigned int tex, int w, int h, const void* rgba, int fullRealloc);
void glcomp_draw_quad(GLCompositor* g, unsigned int tex, int winW, int winH, int dx, int dy, int dw, int dh, int blendAlpha);

// Hardware 3D GPU mesh & scene rendering
void glcomp_clear_meshes(GLCompositor* g);
void glcomp_upload_mesh(GLCompositor* g, uint32_t meshID, uint32_t vertCount, const void* floats9);
void glcomp_render_3d(
    GLCompositor* g,
    int winW, int winH,
    int vx, int vy, int vw, int vh,
    uint32_t meshID, uint32_t flags,
    float rotX, float rotY, float rotZ,
    float camX, float camY, float camZ,
    float camDist, float fovDeg, float timeSec,
    float clearR, float clearG, float clearB
);

// Hardware OpenGL 3.3 Core GL-stream replay (for full 3D engines like Quake III Arena)
void glcomp_clear_glstream(GLCompositor* g);
void glcomp_exec_glstream(
    GLCompositor* g,
    int winW, int winH,
    int vx, int vy, int vw, int vh,
    int guestW, int guestH,
    const void* data, size_t byteLen,
    int mode // 0 = res+draw, 1 = res only, 2 = draw only (skip res)
);

// Offscreen capture helper for E2E verification
int glcomp_read_pixels(int w, int h, void* outRGBA);

#endif
