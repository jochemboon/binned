/*
 * Binned MicroVM OpenGL 1.1 + ARB_multitexture streaming backend for ioquake3 (renderergl1).
 * Encodes all textures, state transitions, and geometry into zero-copy ivshmem GL slots
 * for native OpenGL 3.3 Core replay on the Binned browser host GPU.
 */

#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <stdio.h>
#include <math.h>
#include <unistd.h>

#include "../renderergl1/tr_local.h"
#include "binned_proto.h"

int qglMajorVersion = 1;
int qglMinorVersion = 4;
int qglesMajorVersion = 0;
int qglesMinorVersion = 0;

void (APIENTRYP qglActiveTextureARB)(GLenum texture);
void (APIENTRYP qglClientActiveTextureARB)(GLenum texture);
void (APIENTRYP qglMultiTexCoord2fARB)(GLenum target, GLfloat s, GLfloat t);
void (APIENTRYP qglLockArraysEXT)(GLint first, GLsizei count);
void (APIENTRYP qglUnlockArraysEXT)(void);

#define GLE(ret, name, ...) ret (APIENTRYP qgl##name)(__VA_ARGS__);
QGL_1_1_PROCS;
QGL_1_1_FIXED_FUNCTION_PROCS;
QGL_DESKTOP_1_1_PROCS;
QGL_DESKTOP_1_1_FIXED_FUNCTION_PROCS;
QGL_ES_1_1_PROCS;
QGL_ES_1_1_FIXED_FUNCTION_PROCS;
QGL_1_3_PROCS;
QGL_1_5_PROCS;
QGL_2_0_PROCS;
QGL_3_0_PROCS;
QGL_ARB_occlusion_query_PROCS;
QGL_ARB_framebuffer_object_PROCS;
QGL_ARB_vertex_array_object_PROCS;
QGL_EXT_direct_state_access_PROCS;
#undef GLE

typedef struct {
    float   x, y, z;
    float   u0, v0;
    float   u1, v1;
    uint8_t r, g, b, a;
} GLStreamVert;

#define MAX_TEX_TRACK 8192
typedef struct {
    uint32_t minFilter;
    uint32_t magFilter;
    uint32_t wrapS;
    uint32_t wrapT;
    uint8_t  used;
} TexParams;

static TexParams g_tex_params[MAX_TEX_TRACK];
static uint32_t  g_next_tex_id = 1;

// Ping-pong ivshmem command buffer state
static uint64_t g_gl_seq = 0;
static uint32_t g_cur_slot = 0;
static uint32_t g_cmd_pos = 0;
static int      g_has_res = 0;

static uint8_t* gl_slot_ptr(uint32_t slot) {
    if (!g_binned_shm) return NULL;
    return g_binned_shm + (slot == 0 ? BINNED_SHM_GL_SLOT0_OFF : BINNED_SHM_GL_SLOT1_OFF);
}

static void gl_wait_slot_free(uint64_t needConsumed) {
    if (!g_binned_shm || needConsumed == 0) return;
    volatile uint64_t* consumed = (volatile uint64_t*)(g_binned_shm + BINNED_SHM_GL_CONSUMED_OFF);
    int spins = 0;
    while (__atomic_load_n(consumed, __ATOMIC_ACQUIRE) < needConsumed) {
        if (g_binned_shutdown) return;
        if (++spins > 200) {
            usleep(100);
        }
    }
}

static void gl_submit_slot(int isEndFrame) {
    if (!g_binned_shm) return;
    if (g_cmd_pos == 0 && !isEndFrame) return;

    uint32_t flags = 0;
    if (g_has_res) flags |= BINNED_GL_SUBMIT_RESOURCE;
    if (isEndFrame) flags |= BINNED_GL_SUBMIT_FRAME;

    uint64_t seq = ++g_gl_seq;
    uint8_t payload[28];
    uint32_t slot = g_cur_slot;
    uint32_t blen = g_cmd_pos;
    uint32_t w = (uint32_t)(glConfig.vidWidth > 0 ? glConfig.vidWidth : g_binned_width);
    uint32_t h = (uint32_t)(glConfig.vidHeight > 0 ? glConfig.vidHeight : g_binned_height);

    memcpy(payload + 0,  &slot, 4);
    memcpy(payload + 4,  &blen, 4);
    memcpy(payload + 8,  &flags, 4);
    memcpy(payload + 12, &w, 4);
    memcpy(payload + 16, &h, 4);
    memcpy(payload + 20, &seq, 8);

    __atomic_thread_fence(__ATOMIC_RELEASE);
    Binned_SendFrame(BINNED_MSG_GL_SUBMIT, payload, sizeof(payload));

    // True asynchronous double-buffering: flip to the OTHER ping-pong slot and only wait
    // if the host has not yet copied the PREVIOUS submission (seq - 1) from that slot!
    g_cur_slot ^= 1u;
    g_cmd_pos = 0;
    g_has_res = 0;
    if (seq >= 2) {
        gl_wait_slot_free(seq - 1);
    }
}

static uint8_t* gl_alloc_cmd(uint8_t op, uint32_t payloadLen, int isRes) {
    uint32_t padded = (payloadLen + 3u) & ~3u;
    uint32_t total = 8u + padded;
    if (total > BINNED_SHM_GL_SLOT_SIZE) return NULL;
    if (g_cmd_pos + total > BINNED_SHM_GL_SLOT_SIZE) {
        gl_submit_slot(0);
    }
    if (isRes) g_has_res = 1;
    uint8_t* dst = gl_slot_ptr(g_cur_slot) + g_cmd_pos;
    dst[0] = op;
    dst[1] = 0;
    dst[2] = 0;
    dst[3] = 0;
    memcpy(dst + 4, &payloadLen, 4);
    if (padded > payloadLen) {
        memset(dst + 8 + payloadLen, 0, padded - payloadLen);
    }
    g_cmd_pos += total;
    return dst + 8;
}

// --- OpenGL 1.1 state shadow ---

#define MV_STACK_MAX   32
#define PROJ_STACK_MAX 8

static float g_mv_stack[MV_STACK_MAX][16];
static int   g_mv_top = 0;
static float g_proj_stack[PROJ_STACK_MAX][16];
static int   g_proj_top = 0;
static GLenum g_mat_mode = GL_MODELVIEW;

static float    g_clip_plane[4] = {0, 0, 0, 1};
static uint32_t g_state_flags = (1u << 9) | (1u << 12) | (1u << 13) | (1u << 14) | (1u << 15); // depthMask + colorMask RGBA
static uint32_t g_bound_tex[2] = {0, 0};
static uint32_t g_tex_env[2] = {0, 0}; // 0=MODULATE, 1=REPLACE, 2=DECAL, 3=ADD
static int      g_active_tmu = 0;
static int      g_client_tmu = 0;
static uint32_t g_blend_src = GL_ONE;
static uint32_t g_blend_dst = GL_ZERO;
static uint32_t g_depth_func = GL_LESS;
static uint32_t g_alpha_func = 0;
static float    g_alpha_ref = 0.0f;
static float    g_depth_near = 0.0f;
static float    g_depth_far = 1.0f;
static float    g_poly_factor = 0.0f;
static float    g_poly_units = 0.0f;

static float    g_clear_col[4] = {0, 0, 0, 1};
static float    g_clear_depth = 1.0f;
static int32_t  g_clear_stencil = 0;

static int32_t  g_vp[4] = {0, 0, 1120, 680};
static int32_t  g_sc[4] = {0, 0, 1120, 680};
static int      g_state_dirty = 1;
static int      g_vp_dirty = 1;
static int      g_sc_dirty = 1;

// Client arrays
static int         g_arr_vert_on = 0;
static int         g_arr_col_on = 0;
static int         g_arr_tc_on[2] = {0, 0};

static GLint       g_v_size = 3;
static GLenum      g_v_type = GL_FLOAT;
static GLsizei     g_v_stride = 0;
static const void* g_v_ptr = NULL;

static GLint       g_c_size = 4;
static GLenum      g_c_type = GL_UNSIGNED_BYTE;
static GLsizei     g_c_stride = 0;
static const void* g_c_ptr = NULL;

static GLint       g_t_size[2] = {2, 2};
static GLenum      g_t_type[2] = {GL_FLOAT, GL_FLOAT};
static GLsizei     g_t_stride[2] = {0, 0};
static const void* g_t_ptr[2] = {NULL, NULL};

static uint8_t     g_cur_col[4] = {255, 255, 255, 255};
static float       g_cur_tc[2][2] = {{0, 0}, {0, 0}};

// Immediate mode accumulation buffer
static int           g_in_begin = 0;
static GLenum        g_begin_mode = GL_TRIANGLES;
static GLStreamVert* g_imm_verts = NULL;
static uint32_t      g_imm_count = 0;
static uint32_t      g_imm_cap = 0;

static void mat4_ident(float m[16]) {
    memset(m, 0, 64);
    m[0] = m[5] = m[10] = m[15] = 1.0f;
}

static void mat4_mul(float out[16], const float a[16], const float b[16]) {
    float r[16];
    for (int c = 0; c < 4; c++) {
        for (int row = 0; row < 4; row++) {
            r[c*4 + row] =
                a[0*4 + row] * b[c*4 + 0] +
                a[1*4 + row] * b[c*4 + 1] +
                a[2*4 + row] * b[c*4 + 2] +
                a[3*4 + row] * b[c*4 + 3];
        }
    }
    memcpy(out, r, 64);
}

static float* cur_matrix(void) {
    if (g_mat_mode == GL_PROJECTION) return g_proj_stack[g_proj_top];
    return g_mv_stack[g_mv_top];
}

static void emit_vp_sc_if_dirty(void) {
    if (g_vp_dirty) {
        uint8_t* p = gl_alloc_cmd(GLOP_VIEWPORT, 16, 0);
        if (p) memcpy(p, g_vp, 16);
        g_vp_dirty = 0;
    }
    if (g_sc_dirty) {
        uint8_t* p = gl_alloc_cmd(GLOP_SCISSOR, 16, 0);
        if (p) memcpy(p, g_sc, 16);
        g_sc_dirty = 0;
    }
}

static void emit_state_if_dirty(void) {
    emit_vp_sc_if_dirty();
    if (!g_state_dirty) return;
    uint8_t* p = gl_alloc_cmd(GLOP_STATE, 200, 0);
    if (!p) return;
    memcpy(p + 0,   g_proj_stack[g_proj_top], 64);
    memcpy(p + 64,  g_mv_stack[g_mv_top], 64);
    memcpy(p + 128, g_clip_plane, 16);
    memcpy(p + 144, &g_state_flags, 4);
    memcpy(p + 148, &g_bound_tex[0], 4);
    memcpy(p + 152, &g_bound_tex[1], 4);
    memcpy(p + 156, &g_tex_env[0], 4);
    memcpy(p + 160, &g_tex_env[1], 4);
    memcpy(p + 164, &g_blend_src, 4);
    memcpy(p + 168, &g_blend_dst, 4);
    memcpy(p + 172, &g_depth_func, 4);
    memcpy(p + 176, &g_alpha_func, 4);
    memcpy(p + 180, &g_alpha_ref, 4);
    memcpy(p + 184, &g_depth_near, 4);
    memcpy(p + 188, &g_depth_far, 4);
    memcpy(p + 192, &g_poly_factor, 4);
    memcpy(p + 196, &g_poly_units, 4);
    g_state_dirty = 0;
}

static void emit_tex_params(uint32_t texID) {
    if (texID == 0 || texID >= MAX_TEX_TRACK) return;
    TexParams* tp = &g_tex_params[texID];
    uint8_t* p = gl_alloc_cmd(GLOP_TEX_PARAM, 20, 1);
    if (!p) return;
    memcpy(p + 0,  &texID, 4);
    memcpy(p + 4,  &tp->minFilter, 4);
    memcpy(p + 8,  &tp->magFilter, 4);
    memcpy(p + 12, &tp->wrapS, 4);
    memcpy(p + 16, &tp->wrapT, 4);
}

static uint8_t clamp_u8(float f) {
    if (f <= 0.0f) return 0;
    if (f >= 1.0f) return 255;
    return (uint8_t)(f * 255.0f + 0.5f);
}

static void fetch_array_vert(uint32_t idx, GLStreamVert* out) {
    // Position
    out->x = out->y = out->z = 0.0f;
    if (g_arr_vert_on && g_v_ptr && g_v_type == GL_FLOAT) {
        size_t stride = g_v_stride ? (size_t)g_v_stride : (size_t)g_v_size * sizeof(float);
        const float* fp = (const float*)((const uint8_t*)g_v_ptr + (size_t)idx * stride);
        if (g_v_size >= 2) { out->x = fp[0]; out->y = fp[1]; }
        if (g_v_size >= 3) { out->z = fp[2]; }
    }
    // TexCoord 0
    if (g_arr_tc_on[0] && g_t_ptr[0] && g_t_type[0] == GL_FLOAT) {
        size_t stride = g_t_stride[0] ? (size_t)g_t_stride[0] : (size_t)g_t_size[0] * sizeof(float);
        const float* tp = (const float*)((const uint8_t*)g_t_ptr[0] + (size_t)idx * stride);
        out->u0 = tp[0]; out->v0 = tp[1];
    } else {
        out->u0 = g_cur_tc[0][0]; out->v0 = g_cur_tc[0][1];
    }
    // TexCoord 1
    if (g_arr_tc_on[1] && g_t_ptr[1] && g_t_type[1] == GL_FLOAT) {
        size_t stride = g_t_stride[1] ? (size_t)g_t_stride[1] : (size_t)g_t_size[1] * sizeof(float);
        const float* tp = (const float*)((const uint8_t*)g_t_ptr[1] + (size_t)idx * stride);
        out->u1 = tp[0]; out->v1 = tp[1];
    } else {
        out->u1 = g_cur_tc[1][0]; out->v1 = g_cur_tc[1][1];
    }
    // Color
    if (g_arr_col_on && g_c_ptr) {
        if (g_c_type == GL_UNSIGNED_BYTE) {
            size_t stride = g_c_stride ? (size_t)g_c_stride : (size_t)g_c_size;
            const uint8_t* cp = (const uint8_t*)g_c_ptr + (size_t)idx * stride;
            out->r = cp[0]; out->g = cp[1]; out->b = cp[2];
            out->a = (g_c_size >= 4) ? cp[3] : 255;
        } else if (g_c_type == GL_FLOAT) {
            size_t stride = g_c_stride ? (size_t)g_c_stride : (size_t)g_c_size * sizeof(float);
            const float* cp = (const float*)((const uint8_t*)g_c_ptr + (size_t)idx * stride);
            out->r = clamp_u8(cp[0]); out->g = clamp_u8(cp[1]); out->b = clamp_u8(cp[2]);
            out->a = (g_c_size >= 4) ? clamp_u8(cp[3]) : 255;
        } else {
            out->r = g_cur_col[0]; out->g = g_cur_col[1]; out->b = g_cur_col[2]; out->a = g_cur_col[3];
        }
    } else {
        out->r = g_cur_col[0]; out->g = g_cur_col[1]; out->b = g_cur_col[2]; out->a = g_cur_col[3];
    }
}

static uint32_t map_prim(GLenum mode) {
    switch (mode) {
        case GL_TRIANGLES:      return 0;
        case GL_TRIANGLE_STRIP: return 1;
        case GL_TRIANGLE_FAN:   return 2;
        case GL_POLYGON:        return 2;
        case GL_LINES:          return 3;
        case GL_LINE_STRIP:     return 4;
        case GL_POINTS:         return 5;
        default:                return 0;
    }
}

static void imm_push_vert(const GLStreamVert* v) {
    if (g_imm_count >= g_imm_cap) {
        uint32_t ncap = g_imm_cap ? g_imm_cap * 2u : 256u;
        GLStreamVert* nv = (GLStreamVert*)realloc(g_imm_verts, (size_t)ncap * sizeof(GLStreamVert));
        if (!nv) return;
        g_imm_verts = nv;
        g_imm_cap = ncap;
    }
    g_imm_verts[g_imm_count++] = *v;
}

// --- qgl* implementations ---

static void APIENTRY bgl_ActiveTextureARB(GLenum texture) {
    int unit = (texture == GL_TEXTURE1_ARB) ? 1 : 0;
    g_active_tmu = unit;
}
static void APIENTRY bgl_ClientActiveTextureARB(GLenum texture) {
    g_client_tmu = (texture == GL_TEXTURE1_ARB) ? 1 : 0;
}
static void APIENTRY bgl_MultiTexCoord2fARB(GLenum target, GLfloat s, GLfloat t) {
    int unit = (target == GL_TEXTURE1_ARB) ? 1 : 0;
    g_cur_tc[unit][0] = s;
    g_cur_tc[unit][1] = t;
}
static void APIENTRY bgl_LockArraysEXT(GLint first, GLsizei count) { (void)first; (void)count; }
static void APIENTRY bgl_UnlockArraysEXT(void) {}

static void APIENTRY bgl_GenTextures(GLsizei n, GLuint* textures) {
    for (GLsizei i = 0; i < n; i++) {
        uint32_t id = g_next_tex_id++;
        if (id >= MAX_TEX_TRACK) {
            // Recycle unused slot if needed
            for (uint32_t s = 1; s < MAX_TEX_TRACK; s++) {
                if (!g_tex_params[s].used) { id = s; break; }
            }
        }
        if (id < MAX_TEX_TRACK) {
            g_tex_params[id].used = 1;
            g_tex_params[id].minFilter = GL_LINEAR;
            g_tex_params[id].magFilter = GL_LINEAR;
            g_tex_params[id].wrapS = GL_REPEAT;
            g_tex_params[id].wrapT = GL_REPEAT;
        }
        textures[i] = id;
    }
}

static void APIENTRY bgl_DeleteTextures(GLsizei n, const GLuint* textures) {
    if (n <= 0 || !textures) return;
    for (GLsizei i = 0; i < n; i++) {
        if (textures[i] < MAX_TEX_TRACK) g_tex_params[textures[i]].used = 0;
    }
    uint8_t* p = gl_alloc_cmd(GLOP_DELETE_TEX, 4u + (uint32_t)n * 4u, 1);
    if (!p) return;
    uint32_t cnt = (uint32_t)n;
    memcpy(p, &cnt, 4);
    memcpy(p + 4, textures, (size_t)n * 4u);
}

static void APIENTRY bgl_BindTexture(GLenum target, GLuint texture) {
    (void)target;
    if (texture >= MAX_TEX_TRACK) texture = 0;
    if (texture > 0 && !g_tex_params[texture].used) {
        g_tex_params[texture].used = 1;
        g_tex_params[texture].minFilter = GL_LINEAR;
        g_tex_params[texture].magFilter = GL_LINEAR;
        g_tex_params[texture].wrapS = GL_REPEAT;
        g_tex_params[texture].wrapT = GL_REPEAT;
    }
    if (g_bound_tex[g_active_tmu] != texture) {
        g_bound_tex[g_active_tmu] = texture;
        g_state_dirty = 1;
    }
}

static int is_opaque_internal_fmt(GLint internalFormat) {
    return internalFormat == GL_RGB || internalFormat == GL_RGB8 ||
           internalFormat == GL_RGB5 || internalFormat == 3 ||
           internalFormat == GL_LUMINANCE || internalFormat == GL_LUMINANCE8;
}

static void copy_rgba_pixels(uint8_t* dst, const void* src, int w, int h, GLenum fmt, int forceOpaqueAlpha) {
    size_t n = (size_t)w * (size_t)h;
    if (!src) {
        memset(dst, 0, n * 4);
        return;
    }
    const uint8_t* s = (const uint8_t*)src;
    if (fmt == GL_RGBA) {
        memcpy(dst, s, n * 4);
        if (forceOpaqueAlpha) {
            for (size_t i = 0; i < n; i++) dst[i * 4 + 3] = 255;
        }
    } else if (fmt == GL_RGB) {
        for (size_t i = 0; i < n; i++) {
            dst[i * 4 + 0] = s[i * 3 + 0];
            dst[i * 4 + 1] = s[i * 3 + 1];
            dst[i * 4 + 2] = s[i * 3 + 2];
            dst[i * 4 + 3] = 255;
        }
    } else {
        for (size_t i = 0; i < n; i++) {
            dst[i * 4 + 0] = s[i];
            dst[i * 4 + 1] = s[i];
            dst[i * 4 + 2] = s[i];
            dst[i * 4 + 3] = 255;
        }
    }
}

static void APIENTRY bgl_TexImage2D(GLenum target, GLint level, GLint internalFormat, GLsizei width, GLsizei height, GLint border, GLenum format, GLenum type, const GLvoid* pixels) {
    (void)target; (void)border; (void)type;
    if (width <= 0 || height <= 0) return;
    uint32_t texID = g_bound_tex[g_active_tmu];
    size_t pixBytes = (size_t)width * (size_t)height * 4u;
    uint8_t* p = gl_alloc_cmd(GLOP_TEX_IMAGE, 16u + (uint32_t)pixBytes, 1);
    if (!p) return;
    memcpy(p + 0,  &texID, 4);
    memcpy(p + 4,  &level, 4);
    memcpy(p + 8,  &width, 4);
    memcpy(p + 12, &height, 4);
    copy_rgba_pixels(p + 16, pixels, width, height, format, is_opaque_internal_fmt(internalFormat));
    g_state_dirty = 1;
}

static void APIENTRY bgl_TexSubImage2D(GLenum target, GLint level, GLint xoffset, GLint yoffset, GLsizei width, GLsizei height, GLenum format, GLenum type, const GLvoid* pixels) {
    (void)target; (void)type;
    if (width <= 0 || height <= 0) return;
    uint32_t texID = g_bound_tex[g_active_tmu];
    size_t pixBytes = (size_t)width * (size_t)height * 4u;
    uint8_t* p = gl_alloc_cmd(GLOP_TEX_SUBIMAGE, 24u + (uint32_t)pixBytes, 1);
    if (!p) return;
    memcpy(p + 0,  &texID, 4);
    memcpy(p + 4,  &level, 4);
    memcpy(p + 8,  &xoffset, 4);
    memcpy(p + 12, &yoffset, 4);
    memcpy(p + 16, &width, 4);
    memcpy(p + 20, &height, 4);
    copy_rgba_pixels(p + 24, pixels, width, height, format, 0);
    g_state_dirty = 1;
}

static void APIENTRY bgl_TexParameteri(GLenum target, GLenum pname, GLint param) {
    (void)target;
    uint32_t texID = g_bound_tex[g_active_tmu];
    if (texID == 0 || texID >= MAX_TEX_TRACK) return;
    TexParams* tp = &g_tex_params[texID];
    int changed = 0;
    uint32_t up = (uint32_t)param;
    if (up == GL_CLAMP) up = GL_CLAMP_TO_EDGE;
    switch (pname) {
        case GL_TEXTURE_MIN_FILTER: tp->minFilter = up; changed = 1; break;
        case GL_TEXTURE_MAG_FILTER: tp->magFilter = up; changed = 1; break;
        case GL_TEXTURE_WRAP_S:     tp->wrapS = up;     changed = 1; break;
        case GL_TEXTURE_WRAP_T:     tp->wrapT = up;     changed = 1; break;
        default: break;
    }
    if (changed) emit_tex_params(texID);
}

static void APIENTRY bgl_TexParameterf(GLenum target, GLenum pname, GLfloat param) {
    bgl_TexParameteri(target, pname, (GLint)param);
}

static void APIENTRY bgl_TexEnvf(GLenum target, GLenum pname, GLfloat param) {
    (void)target; (void)pname;
    uint32_t mode = 0;
    GLenum ep = (GLenum)(int)param;
    if (ep == GL_REPLACE) mode = 1;
    else if (ep == GL_DECAL) mode = 2;
    else if (ep == GL_ADD) mode = 3;
    else mode = 0; // GL_MODULATE
    if (g_tex_env[g_active_tmu] != mode) {
        g_tex_env[g_active_tmu] = mode;
        g_state_dirty = 1;
    }
}

static void set_cap(GLenum cap, int on) {
    uint32_t bit = 0;
    switch (cap) {
        case GL_BLEND:               bit = 1u << 0; break;
        case GL_DEPTH_TEST:          bit = 1u << 1; break;
        case GL_CULL_FACE:           bit = 1u << 2; break;
        case GL_SCISSOR_TEST:        bit = 1u << 3; break;
        case GL_POLYGON_OFFSET_FILL: bit = 1u << 4; break;
        case GL_ALPHA_TEST:          bit = 1u << 5; break;
        case GL_CLIP_PLANE0:         bit = 1u << 6; break;
        case GL_TEXTURE_2D:          bit = (g_active_tmu == 0) ? (1u << 7) : (1u << 8); break;
        case GL_STENCIL_TEST:        bit = 1u << 16; break;
        default: return;
    }
    uint32_t next = on ? (g_state_flags | bit) : (g_state_flags & ~bit);
    if (next != g_state_flags) {
        g_state_flags = next;
        g_state_dirty = 1;
    }
}

static void APIENTRY bgl_Enable(GLenum cap)  { set_cap(cap, 1); }
static void APIENTRY bgl_Disable(GLenum cap) { set_cap(cap, 0); }

static void APIENTRY bgl_BlendFunc(GLenum sfactor, GLenum dfactor) {
    if (g_blend_src != sfactor || g_blend_dst != dfactor) {
        g_blend_src = sfactor;
        g_blend_dst = dfactor;
        g_state_dirty = 1;
    }
}

static void APIENTRY bgl_AlphaFunc(GLenum func, GLclampf ref) {
    uint32_t af = 0;
    if (func == GL_GREATER) af = 1;
    else if (func == GL_LESS) af = 2;
    else if (func == GL_GEQUAL) af = 3;
    if (g_alpha_func != af || g_alpha_ref != ref) {
        g_alpha_func = af;
        g_alpha_ref = ref;
        g_state_dirty = 1;
    }
}

static void APIENTRY bgl_DepthFunc(GLenum func) {
    if (g_depth_func != func) { g_depth_func = func; g_state_dirty = 1; }
}
static void APIENTRY bgl_DepthMask(GLboolean flag) {
    uint32_t next = flag ? (g_state_flags | (1u << 9)) : (g_state_flags & ~(1u << 9));
    if (next != g_state_flags) { g_state_flags = next; g_state_dirty = 1; }
}
static void APIENTRY bgl_DepthRange(GLclampd n, GLclampd f) {
    float fn = (float)n, ff = (float)f;
    if (g_depth_near != fn || g_depth_far != ff) { g_depth_near = fn; g_depth_far = ff; g_state_dirty = 1; }
}
static void APIENTRY bgl_CullFace(GLenum mode) {
    uint32_t next = (mode == GL_FRONT) ? (g_state_flags | (1u << 10)) : (g_state_flags & ~(1u << 10));
    if (next != g_state_flags) { g_state_flags = next; g_state_dirty = 1; }
}
static void APIENTRY bgl_PolygonMode(GLenum face, GLenum mode) {
    (void)face;
    uint32_t next = (mode == GL_LINE) ? (g_state_flags | (1u << 11)) : (g_state_flags & ~(1u << 11));
    if (next != g_state_flags) { g_state_flags = next; g_state_dirty = 1; }
}
static void APIENTRY bgl_PolygonOffset(GLfloat factor, GLfloat units) {
    if (g_poly_factor != factor || g_poly_units != units) {
        g_poly_factor = factor; g_poly_units = units; g_state_dirty = 1;
    }
}
static void APIENTRY bgl_ColorMask(GLboolean r, GLboolean g, GLboolean b, GLboolean a) {
    uint32_t mask = (r ? (1u << 12) : 0) | (g ? (1u << 13) : 0) | (b ? (1u << 14) : 0) | (a ? (1u << 15) : 0);
    uint32_t next = (g_state_flags & ~(0xFu << 12)) | mask;
    if (next != g_state_flags) { g_state_flags = next; g_state_dirty = 1; }
}

static void APIENTRY bgl_Viewport(GLint x, GLint y, GLsizei w, GLsizei h) {
    g_vp[0] = x; g_vp[1] = y; g_vp[2] = w; g_vp[3] = h;
    g_vp_dirty = 1;
}
static void APIENTRY bgl_Scissor(GLint x, GLint y, GLsizei w, GLsizei h) {
    g_sc[0] = x; g_sc[1] = y; g_sc[2] = w; g_sc[3] = h;
    g_sc_dirty = 1;
}

static void APIENTRY bgl_ClearColor(GLclampf r, GLclampf g, GLclampf b, GLclampf a) {
    g_clear_col[0] = r; g_clear_col[1] = g; g_clear_col[2] = b; g_clear_col[3] = a;
}
static void APIENTRY bgl_ClearDepth(GLclampd d) { g_clear_depth = (float)d; }
static void APIENTRY bgl_ClearStencil(GLint s) { g_clear_stencil = s; }

static void APIENTRY bgl_Clear(GLbitfield mask) {
    emit_vp_sc_if_dirty();
    uint32_t m = 0;
    if (mask & GL_COLOR_BUFFER_BIT)   m |= 1u;
    if (mask & GL_DEPTH_BUFFER_BIT)   m |= 2u;
    if (mask & GL_STENCIL_BUFFER_BIT) m |= 4u;
    if (!m) return;
    uint8_t* p = gl_alloc_cmd(GLOP_CLEAR, 28, 0);
    if (!p) return;
    memcpy(p + 0,  &m, 4);
    memcpy(p + 4,  g_clear_col, 16);
    memcpy(p + 20, &g_clear_depth, 4);
    memcpy(p + 24, &g_clear_stencil, 4);
}

static void APIENTRY bgl_MatrixMode(GLenum mode) { g_mat_mode = mode; }
static void APIENTRY bgl_LoadIdentity(void) { mat4_ident(cur_matrix()); g_state_dirty = 1; }
static void APIENTRY bgl_LoadMatrixf(const GLfloat* m) {
    if (m) {
        float* dst = cur_matrix();
        if (memcmp(dst, m, 64) != 0) {
            memcpy(dst, m, 64);
            g_state_dirty = 1;
        }
    }
}
static void APIENTRY bgl_PushMatrix(void) {
    if (g_mat_mode == GL_PROJECTION) {
        if (g_proj_top + 1 < PROJ_STACK_MAX) {
            memcpy(g_proj_stack[g_proj_top + 1], g_proj_stack[g_proj_top], 64);
            g_proj_top++;
        }
    } else {
        if (g_mv_top + 1 < MV_STACK_MAX) {
            memcpy(g_mv_stack[g_mv_top + 1], g_mv_stack[g_mv_top], 64);
            g_mv_top++;
        }
    }
}
static void APIENTRY bgl_PopMatrix(void) {
    if (g_mat_mode == GL_PROJECTION) {
        if (g_proj_top > 0) { g_proj_top--; g_state_dirty = 1; }
    } else {
        if (g_mv_top > 0) { g_mv_top--; g_state_dirty = 1; }
    }
}

static void APIENTRY bgl_Ortho(GLdouble l, GLdouble r, GLdouble b, GLdouble t, GLdouble n, GLdouble f) {
    float m[16];
    mat4_ident(m);
    m[0]  = (float)(2.0 / (r - l));
    m[5]  = (float)(2.0 / (t - b));
    m[10] = (float)(-2.0 / (f - n));
    m[12] = (float)(-(r + l) / (r - l));
    m[13] = (float)(-(t + b) / (t - b));
    m[14] = (float)(-(f + n) / (f - n));
    mat4_mul(cur_matrix(), cur_matrix(), m);
    g_state_dirty = 1;
}

static void APIENTRY bgl_Frustum(GLdouble l, GLdouble r, GLdouble b, GLdouble t, GLdouble n, GLdouble f) {
    float m[16];
    memset(m, 0, 64);
    m[0]  = (float)((2.0 * n) / (r - l));
    m[5]  = (float)((2.0 * n) / (t - b));
    m[8]  = (float)((r + l) / (r - l));
    m[9]  = (float)((t + b) / (t - b));
    m[10] = (float)(-(f + n) / (f - n));
    m[11] = -1.0f;
    m[14] = (float)((-2.0 * f * n) / (f - n));
    mat4_mul(cur_matrix(), cur_matrix(), m);
    g_state_dirty = 1;
}

static void APIENTRY bgl_Translatef(GLfloat x, GLfloat y, GLfloat z) {
    float m[16];
    mat4_ident(m);
    m[12] = x; m[13] = y; m[14] = z;
    mat4_mul(cur_matrix(), cur_matrix(), m);
    g_state_dirty = 1;
}

static void APIENTRY bgl_ClipPlane(GLenum plane, const GLdouble* eq) {
    (void)plane;
    if (!eq) return;
    // Transform object-space plane by current ModelView (Q3 loads orthonormal s_flipMatrix before ClipPlane).
    const float* mv = g_mv_stack[g_mv_top];
    float a = (float)eq[0], b = (float)eq[1], c = (float)eq[2], d = (float)eq[3];
    // For rigid/orthonormal MV = [R t; 0 1], invTranspose(MV) = [R 0; -R^T t 1].
    float nx = mv[0]*a + mv[4]*b + mv[8]*c;
    float ny = mv[1]*a + mv[5]*b + mv[9]*c;
    float nz = mv[2]*a + mv[6]*b + mv[10]*c;
    float nd = d - (nx*mv[12] + ny*mv[13] + nz*mv[14]);
    g_clip_plane[0] = nx;
    g_clip_plane[1] = ny;
    g_clip_plane[2] = nz;
    g_clip_plane[3] = nd;
    g_state_dirty = 1;
}

static void APIENTRY bgl_EnableClientState(GLenum cap) {
    if (cap == GL_VERTEX_ARRAY) g_arr_vert_on = 1;
    else if (cap == GL_COLOR_ARRAY) g_arr_col_on = 1;
    else if (cap == GL_TEXTURE_COORD_ARRAY) g_arr_tc_on[g_client_tmu] = 1;
}
static void APIENTRY bgl_DisableClientState(GLenum cap) {
    if (cap == GL_VERTEX_ARRAY) g_arr_vert_on = 0;
    else if (cap == GL_COLOR_ARRAY) g_arr_col_on = 0;
    else if (cap == GL_TEXTURE_COORD_ARRAY) g_arr_tc_on[g_client_tmu] = 0;
}
static void APIENTRY bgl_VertexPointer(GLint size, GLenum type, GLsizei stride, const GLvoid* ptr) {
    g_v_size = size; g_v_type = type; g_v_stride = stride; g_v_ptr = ptr;
}
static void APIENTRY bgl_ColorPointer(GLint size, GLenum type, GLsizei stride, const GLvoid* ptr) {
    g_c_size = size; g_c_type = type; g_c_stride = stride; g_c_ptr = ptr;
}
static void APIENTRY bgl_TexCoordPointer(GLint size, GLenum type, GLsizei stride, const GLvoid* ptr) {
    g_t_size[g_client_tmu] = size;
    g_t_type[g_client_tmu] = type;
    g_t_stride[g_client_tmu] = stride;
    g_t_ptr[g_client_tmu] = ptr;
}

static void APIENTRY bgl_DrawElements(GLenum mode, GLsizei count, GLenum type, const GLvoid* indices) {
    if (count <= 0 || !indices || !g_arr_vert_on || !g_v_ptr) return;
    uint32_t minIdx = 0xFFFFFFFFu, maxIdx = 0;
    if (type == GL_UNSIGNED_INT) {
        const uint32_t* ip = (const uint32_t*)indices;
        for (GLsizei i = 0; i < count; i++) {
            uint32_t idx = ip[i];
            if (idx < minIdx) minIdx = idx;
            if (idx > maxIdx) maxIdx = idx;
        }
    } else {
        const uint16_t* ip = (const uint16_t*)indices;
        for (GLsizei i = 0; i < count; i++) {
            uint32_t idx = ip[i];
            if (idx < minIdx) minIdx = idx;
            if (idx > maxIdx) maxIdx = idx;
        }
    }
    uint32_t vCnt = maxIdx - minIdx + 1u;
    uint32_t iCnt = (uint32_t)count;
    uint32_t prim = map_prim(mode);
    uint32_t vBytes = vCnt * 32u;
    uint32_t iBytes = iCnt * 4u;

    emit_state_if_dirty();
    uint8_t* p = gl_alloc_cmd(GLOP_DRAW, 12u + vBytes + iBytes, 0);
    if (!p) return;
    memcpy(p + 0, &prim, 4);
    memcpy(p + 4, &vCnt, 4);
    memcpy(p + 8, &iCnt, 4);
    GLStreamVert* vout = (GLStreamVert*)(p + 12);

    // Fast path for Quake III Arena's tr_shade.c layout (float xyz, optional float uv0/uv1, ubyte4 rgba)
    if (g_v_type == GL_FLOAT && g_v_size >= 3 &&
        (!g_arr_tc_on[0] || g_t_type[0] == GL_FLOAT) &&
        (!g_arr_tc_on[1] || g_t_type[1] == GL_FLOAT) &&
        (!g_arr_col_on || (g_c_type == GL_UNSIGNED_BYTE && g_c_size == 4))) {
        size_t vStride  = g_v_stride ? (size_t)g_v_stride : (size_t)g_v_size * 4u;
        size_t t0Stride = g_t_stride[0] ? (size_t)g_t_stride[0] : (size_t)g_t_size[0] * 4u;
        size_t t1Stride = g_t_stride[1] ? (size_t)g_t_stride[1] : (size_t)g_t_size[1] * 4u;
        size_t cStride  = g_c_stride ? (size_t)g_c_stride : 4u;
        const uint8_t* vp  = (const uint8_t*)g_v_ptr + (size_t)minIdx * vStride;
        const uint8_t* t0p = (g_arr_tc_on[0] && g_t_ptr[0]) ? ((const uint8_t*)g_t_ptr[0] + (size_t)minIdx * t0Stride) : NULL;
        const uint8_t* t1p = (g_arr_tc_on[1] && g_t_ptr[1]) ? ((const uint8_t*)g_t_ptr[1] + (size_t)minIdx * t1Stride) : NULL;
        const uint8_t* cp  = (g_arr_col_on && g_c_ptr)      ? ((const uint8_t*)g_c_ptr + (size_t)minIdx * cStride) : NULL;
        float defU0 = g_cur_tc[0][0], defV0 = g_cur_tc[0][1];
        float defU1 = g_cur_tc[1][0], defV1 = g_cur_tc[1][1];
        uint32_t defCol;
        memcpy(&defCol, g_cur_col, 4);

        for (uint32_t v = 0; v < vCnt; v++) {
            const float* fp = (const float*)vp;
            vout[v].x = fp[0];
            vout[v].y = fp[1];
            vout[v].z = fp[2];
            vp += vStride;
            if (t0p) {
                const float* tp = (const float*)t0p;
                vout[v].u0 = tp[0]; vout[v].v0 = tp[1];
                t0p += t0Stride;
            } else {
                vout[v].u0 = defU0; vout[v].v0 = defV0;
            }
            if (t1p) {
                const float* tp = (const float*)t1p;
                vout[v].u1 = tp[0]; vout[v].v1 = tp[1];
                t1p += t1Stride;
            } else {
                vout[v].u1 = defU1; vout[v].v1 = defV1;
            }
            if (cp) {
                memcpy(&vout[v].r, cp, 4);
                cp += cStride;
            } else {
                memcpy(&vout[v].r, &defCol, 4);
            }
        }
    } else {
        for (uint32_t v = 0; v < vCnt; v++) {
            fetch_array_vert(minIdx + v, &vout[v]);
        }
    }

    uint32_t* iout = (uint32_t*)(p + 12 + vBytes);
    if (type == GL_UNSIGNED_INT) {
        const uint32_t* ip = (const uint32_t*)indices;
        if (minIdx == 0) {
            memcpy(iout, ip, iBytes);
        } else {
            for (GLsizei i = 0; i < count; i++) iout[i] = ip[i] - minIdx;
        }
    } else {
        const uint16_t* ip = (const uint16_t*)indices;
        for (GLsizei i = 0; i < count; i++) iout[i] = (uint32_t)ip[i] - minIdx;
    }
}

static void APIENTRY bgl_DrawArrays(GLenum mode, GLint first, GLsizei count) {
    if (count <= 0 || !g_arr_vert_on || !g_v_ptr) return;
    uint32_t vCnt = (uint32_t)count;
    uint32_t iCnt = 0;
    uint32_t prim = map_prim(mode);
    emit_state_if_dirty();
    uint8_t* p = gl_alloc_cmd(GLOP_DRAW, 12u + vCnt * 32u, 0);
    if (!p) return;
    memcpy(p + 0, &prim, 4);
    memcpy(p + 4, &vCnt, 4);
    memcpy(p + 8, &iCnt, 4);
    GLStreamVert* vout = (GLStreamVert*)(p + 12);
    for (uint32_t i = 0; i < vCnt; i++) {
        fetch_array_vert((uint32_t)first + i, &vout[i]);
    }
}

static void APIENTRY bgl_Color3f(GLfloat r, GLfloat g, GLfloat b) {
    g_cur_col[0] = clamp_u8(r); g_cur_col[1] = clamp_u8(g); g_cur_col[2] = clamp_u8(b); g_cur_col[3] = 255;
}
static void APIENTRY bgl_Color4f(GLfloat r, GLfloat g, GLfloat b, GLfloat a) {
    g_cur_col[0] = clamp_u8(r); g_cur_col[1] = clamp_u8(g); g_cur_col[2] = clamp_u8(b); g_cur_col[3] = clamp_u8(a);
}
static void APIENTRY bgl_Color4ubv(const GLubyte* v) {
    if (v) { g_cur_col[0] = v[0]; g_cur_col[1] = v[1]; g_cur_col[2] = v[2]; g_cur_col[3] = v[3]; }
}
static void APIENTRY bgl_TexCoord2f(GLfloat s, GLfloat t) {
    g_cur_tc[0][0] = s; g_cur_tc[0][1] = t;
}
static void APIENTRY bgl_TexCoord2fv(const GLfloat* v) {
    if (v) { g_cur_tc[0][0] = v[0]; g_cur_tc[0][1] = v[1]; }
}

static void APIENTRY bgl_Begin(GLenum mode) {
    g_in_begin = 1;
    g_begin_mode = mode;
    g_imm_count = 0;
}

static void APIENTRY bgl_Vertex3f(GLfloat x, GLfloat y, GLfloat z) {
    if (!g_in_begin) return;
    GLStreamVert v;
    v.x = x; v.y = y; v.z = z;
    v.u0 = g_cur_tc[0][0]; v.v0 = g_cur_tc[0][1];
    v.u1 = g_cur_tc[1][0]; v.v1 = g_cur_tc[1][1];
    v.r = g_cur_col[0]; v.g = g_cur_col[1]; v.b = g_cur_col[2]; v.a = g_cur_col[3];
    imm_push_vert(&v);
}
static void APIENTRY bgl_Vertex2f(GLfloat x, GLfloat y) { bgl_Vertex3f(x, y, 0.0f); }
static void APIENTRY bgl_Vertex3fv(const GLfloat* v) { if (v) bgl_Vertex3f(v[0], v[1], v[2]); }
static void APIENTRY bgl_ArrayElement(GLint i) {
    if (!g_in_begin) return;
    GLStreamVert v;
    fetch_array_vert((uint32_t)i, &v);
    imm_push_vert(&v);
}

static void APIENTRY bgl_End(void) {
    if (!g_in_begin) return;
    g_in_begin = 0;
    if (g_imm_count == 0) return;

    emit_state_if_dirty();
    if (g_begin_mode == GL_QUADS) {
        uint32_t quads = g_imm_count / 4u;
        if (quads == 0) return;
        uint32_t vCnt = quads * 4u;
        uint32_t iCnt = quads * 6u;
        uint32_t prim = 0; // GL_TRIANGLES
        uint8_t* p = gl_alloc_cmd(GLOP_DRAW, 12u + vCnt * 32u + iCnt * 4u, 0);
        if (!p) return;
        memcpy(p + 0, &prim, 4);
        memcpy(p + 4, &vCnt, 4);
        memcpy(p + 8, &iCnt, 4);
        memcpy(p + 12, g_imm_verts, vCnt * 32u);
        uint32_t* idx = (uint32_t*)(p + 12 + vCnt * 32u);
        for (uint32_t q = 0; q < quads; q++) {
            uint32_t b = q * 4u;
            idx[q * 6 + 0] = b + 0;
            idx[q * 6 + 1] = b + 1;
            idx[q * 6 + 2] = b + 2;
            idx[q * 6 + 3] = b + 0;
            idx[q * 6 + 4] = b + 2;
            idx[q * 6 + 5] = b + 3;
        }
        return;
    }

    uint32_t prim = map_prim(g_begin_mode);
    uint32_t vCnt = g_imm_count;
    uint32_t iCnt = 0;
    uint8_t* p = gl_alloc_cmd(GLOP_DRAW, 12u + vCnt * 32u, 0);
    if (!p) return;
    memcpy(p + 0, &prim, 4);
    memcpy(p + 4, &vCnt, 4);
    memcpy(p + 8, &iCnt, 4);
    memcpy(p + 12, g_imm_verts, vCnt * 32u);
}

static GLenum APIENTRY bgl_GetError(void) { return GL_NO_ERROR; }
static const GLubyte* APIENTRY bgl_GetString(GLenum name) {
    switch (name) {
        case GL_VENDOR:     return (const GLubyte*)"Binned MicroVM";
        case GL_RENDERER:   return (const GLubyte*)"Binned Host OpenGL 3.3 Core Stream";
        case GL_VERSION:    return (const GLubyte*)"1.4 Binned";
        case GL_EXTENSIONS: return (const GLubyte*)"GL_ARB_multitexture GL_EXT_texture_env_add GL_EXT_texture_edge_clamp";
        default:            return (const GLubyte*)"";
    }
}
static void APIENTRY bgl_GetIntegerv(GLenum pname, GLint* params) {
    if (!params) return;
    switch (pname) {
        case GL_MAX_TEXTURE_SIZE:      *params = 2048; break;
        case GL_MAX_TEXTURE_UNITS_ARB: *params = 2; break;
        default:                       *params = 0; break;
    }
}
static void APIENTRY bgl_GetBooleanv(GLenum pname, GLboolean* params) {
    if (!params) return;
    if (pname == GL_COLOR_WRITEMASK) {
        params[0] = (g_state_flags & (1u << 12)) != 0;
        params[1] = (g_state_flags & (1u << 13)) != 0;
        params[2] = (g_state_flags & (1u << 14)) != 0;
        params[3] = (g_state_flags & (1u << 15)) != 0;
    } else {
        *params = GL_FALSE;
    }
}

static void APIENTRY bgl_Finish(void) {}
static void APIENTRY bgl_Flush(void) {}
static void APIENTRY bgl_DrawBuffer(GLenum mode) { (void)mode; }
static void APIENTRY bgl_ShadeModel(GLenum mode) { (void)mode; }
static void APIENTRY bgl_LineWidth(GLfloat w) { (void)w; }
static void APIENTRY bgl_StencilFunc(GLenum f, GLint r, GLuint m) { (void)f; (void)r; (void)m; }
static void APIENTRY bgl_StencilMask(GLuint m) { (void)m; }
static void APIENTRY bgl_StencilOp(GLenum a, GLenum b, GLenum c) { (void)a; (void)b; (void)c; }
static void APIENTRY bgl_ReadPixels(GLint x, GLint y, GLsizei w, GLsizei h, GLenum f, GLenum t, GLvoid* p) {
    (void)x; (void)y; (void)f; (void)t;
    if (p && w > 0 && h > 0) memset(p, 0, (size_t)w * (size_t)h);
}
static void APIENTRY bgl_CopyTexSubImage2D(GLenum t, GLint l, GLint xo, GLint yo, GLint x, GLint y, GLsizei w, GLsizei h) {
    (void)t; (void)l; (void)xo; (void)yo; (void)x; (void)y; (void)w; (void)h;
}

// --- GLimp_* public interface called by ioquake3 renderergl1 ---

void GLimp_Init(qboolean fixedFunction) {
    (void)fixedFunction;

    mat4_ident(g_mv_stack[0]);
    mat4_ident(g_proj_stack[0]);
    g_mv_top = 0;
    g_proj_top = 0;
    g_state_dirty = 1;
    g_vp_dirty = 1;
    g_sc_dirty = 1;

    // Bind all qgl* function pointers
    qglActiveTextureARB       = bgl_ActiveTextureARB;
    qglClientActiveTextureARB = bgl_ClientActiveTextureARB;
    qglMultiTexCoord2fARB     = bgl_MultiTexCoord2fARB;
    qglLockArraysEXT          = bgl_LockArraysEXT;
    qglUnlockArraysEXT        = bgl_UnlockArraysEXT;

    qglBindTexture            = bgl_BindTexture;
    qglBlendFunc              = bgl_BlendFunc;
    qglClearColor             = bgl_ClearColor;
    qglClear                  = bgl_Clear;
    qglClearStencil           = bgl_ClearStencil;
    qglColorMask              = bgl_ColorMask;
    qglCopyTexSubImage2D      = bgl_CopyTexSubImage2D;
    qglCullFace               = bgl_CullFace;
    qglDeleteTextures         = bgl_DeleteTextures;
    qglDepthFunc              = bgl_DepthFunc;
    qglDepthMask              = bgl_DepthMask;
    qglDisable                = bgl_Disable;
    qglDrawArrays             = bgl_DrawArrays;
    qglDrawElements           = bgl_DrawElements;
    qglEnable                 = bgl_Enable;
    qglFinish                 = bgl_Finish;
    qglFlush                  = bgl_Flush;
    qglGenTextures            = bgl_GenTextures;
    qglGetBooleanv            = bgl_GetBooleanv;
    qglGetError               = bgl_GetError;
    qglGetIntegerv            = bgl_GetIntegerv;
    qglGetString              = bgl_GetString;
    qglGetStringi             = NULL;
    qglLineWidth              = bgl_LineWidth;
    qglPolygonOffset          = bgl_PolygonOffset;
    qglReadPixels             = bgl_ReadPixels;
    qglScissor                = bgl_Scissor;
    qglStencilFunc            = bgl_StencilFunc;
    qglStencilMask            = bgl_StencilMask;
    qglStencilOp              = bgl_StencilOp;
    qglTexImage2D             = bgl_TexImage2D;
    qglTexParameterf          = bgl_TexParameterf;
    qglTexParameteri          = bgl_TexParameteri;
    qglTexSubImage2D          = bgl_TexSubImage2D;
    qglViewport               = bgl_Viewport;

    qglAlphaFunc              = bgl_AlphaFunc;
    qglColor4f                = bgl_Color4f;
    qglColorPointer           = bgl_ColorPointer;
    qglDisableClientState     = bgl_DisableClientState;
    qglEnableClientState      = bgl_EnableClientState;
    qglLoadIdentity           = bgl_LoadIdentity;
    qglLoadMatrixf            = bgl_LoadMatrixf;
    qglMatrixMode             = bgl_MatrixMode;
    qglPopMatrix              = bgl_PopMatrix;
    qglPushMatrix             = bgl_PushMatrix;
    qglShadeModel             = bgl_ShadeModel;
    qglTexCoordPointer        = bgl_TexCoordPointer;
    qglTexEnvf                = bgl_TexEnvf;
    qglTranslatef             = bgl_Translatef;
    qglVertexPointer          = bgl_VertexPointer;

    qglClearDepth             = bgl_ClearDepth;
    qglDepthRange             = bgl_DepthRange;
    qglDrawBuffer             = bgl_DrawBuffer;
    qglPolygonMode            = bgl_PolygonMode;

    qglArrayElement           = bgl_ArrayElement;
    qglBegin                  = bgl_Begin;
    qglClipPlane              = bgl_ClipPlane;
    qglColor3f                = bgl_Color3f;
    qglColor4ubv              = bgl_Color4ubv;
    qglEnd                    = bgl_End;
    qglFrustum                = bgl_Frustum;
    qglOrtho                  = bgl_Ortho;
    qglTexCoord2f             = bgl_TexCoord2f;
    qglTexCoord2fv            = bgl_TexCoord2fv;
    qglVertex2f               = bgl_Vertex2f;
    qglVertex3f               = bgl_Vertex3f;
    qglVertex3fv              = bgl_Vertex3fv;

    int w = g_binned_width > 0 ? g_binned_width : 1120;
    int h = g_binned_height > 0 ? g_binned_height : 680;
    glConfig.vidWidth = w;
    glConfig.vidHeight = h;
    glConfig.windowAspect = (float)w / (float)h;
    glConfig.colorBits = 32;
    glConfig.depthBits = 24;
    glConfig.stencilBits = 0;
    glConfig.isFullscreen = qfalse;
    glConfig.stereoEnabled = qfalse;
    glConfig.smpActive = qfalse;
    glConfig.deviceSupportsGamma = qfalse;
    glConfig.textureCompression = TC_NONE;
    glConfig.textureEnvAddAvailable = qtrue;
    glConfig.maxTextureSize = 2048;
    glConfig.numTextureUnits = 2;
    glConfig.driverType = GLDRV_ICD;
    glConfig.hardwareType = GLHW_GENERIC;

    Q_strncpyz(glConfig.vendor_string, (const char*)qglGetString(GL_VENDOR), sizeof(glConfig.vendor_string));
    Q_strncpyz(glConfig.renderer_string, (const char*)qglGetString(GL_RENDERER), sizeof(glConfig.renderer_string));
    Q_strncpyz(glConfig.version_string, (const char*)qglGetString(GL_VERSION), sizeof(glConfig.version_string));
    Q_strncpyz(glConfig.extensions_string, (const char*)qglGetString(GL_EXTENSIONS), sizeof(glConfig.extensions_string));

    g_vp[0] = 0; g_vp[1] = 0; g_vp[2] = w; g_vp[3] = h;
    g_sc[0] = 0; g_sc[1] = 0; g_sc[2] = w; g_sc[3] = h;

    ri.Cvar_Get("r_availableModes", "", CVAR_ROM);
    ri.Cvar_Get("r_sdlDriver", "binned-glstream", CVAR_ROM);
    ri.IN_Init(NULL);
    Binned_Log("ioquake3 GLimp_Init ready (OpenGL 1.1 -> Host OpenGL 3.3 Core stream)");
}

void GLimp_EndFrame(void) {
    gl_submit_slot(1);
    // Ensure next frame is self-contained even if host skips an intermediate frame.
    g_state_dirty = 1;
    g_vp_dirty = 1;
    g_sc_dirty = 1;
}

void GLimp_Shutdown(void) {
    if (g_imm_verts) {
        free(g_imm_verts);
        g_imm_verts = NULL;
        g_imm_cap = 0;
        g_imm_count = 0;
    }
}

void GLimp_Minimize(void) {}
void GLimp_LogComment(char* comment) { (void)comment; }
void GLimp_SetGamma(unsigned char red[256], unsigned char green[256], unsigned char blue[256]) {
    (void)red; (void)green; (void)blue;
}
