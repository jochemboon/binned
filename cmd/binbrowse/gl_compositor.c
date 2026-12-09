#include "gl_compositor.h"
#if defined(__APPLE__)
#  define GL_SILENCE_DEPRECATION 1
#  include <OpenGL/gl3.h>
#elif defined(_WIN32)
#  ifndef WIN32_LEAN_AND_MEAN
#    define WIN32_LEAN_AND_MEAN
#  endif
#  include <windows.h>
#  include <GL/gl.h>
#  include <stddef.h>
#  ifndef APIENTRY
#    define APIENTRY __stdcall
#  endif
typedef ptrdiff_t GLsizeiptr;
typedef ptrdiff_t GLintptr;
typedef char      GLchar;
#  ifndef GL_ARRAY_BUFFER
#    define GL_ARRAY_BUFFER            0x8892
#  endif
#  ifndef GL_ELEMENT_ARRAY_BUFFER
#    define GL_ELEMENT_ARRAY_BUFFER    0x8893
#  endif
#  ifndef GL_STATIC_DRAW
#    define GL_STATIC_DRAW             0x88E4
#  endif
#  ifndef GL_STREAM_DRAW
#    define GL_STREAM_DRAW             0x88E0
#  endif
#  ifndef GL_VERTEX_SHADER
#    define GL_VERTEX_SHADER           0x8B31
#  endif
#  ifndef GL_FRAGMENT_SHADER
#    define GL_FRAGMENT_SHADER         0x8B30
#  endif
#  ifndef GL_COMPILE_STATUS
#    define GL_COMPILE_STATUS          0x8B81
#  endif
#  ifndef GL_LINK_STATUS
#    define GL_LINK_STATUS             0x8B82
#  endif
#  ifndef GL_TEXTURE0
#    define GL_TEXTURE0                0x84C0
#  endif
#  ifndef GL_TEXTURE1
#    define GL_TEXTURE1                0x84C1
#  endif
#  ifndef GL_CLAMP_TO_EDGE
#    define GL_CLAMP_TO_EDGE           0x812F
#  endif
#  ifndef GL_MIRRORED_REPEAT
#    define GL_MIRRORED_REPEAT         0x8370
#  endif
#  ifndef GL_MULTISAMPLE
#    define GL_MULTISAMPLE             0x809D
#  endif
#  ifndef GL_CLIP_DISTANCE0
#    define GL_CLIP_DISTANCE0          0x3000
#  endif
typedef void   (APIENTRY *PFN_glActiveTexture)(GLenum);
typedef void   (APIENTRY *PFN_glAttachShader)(GLuint, GLuint);
typedef void   (APIENTRY *PFN_glBindBuffer)(GLenum, GLuint);
typedef void   (APIENTRY *PFN_glBindVertexArray)(GLuint);
typedef void   (APIENTRY *PFN_glBufferData)(GLenum, GLsizeiptr, const void*, GLenum);
typedef void   (APIENTRY *PFN_glCompileShader)(GLuint);
typedef GLuint (APIENTRY *PFN_glCreateProgram)(void);
typedef GLuint (APIENTRY *PFN_glCreateShader)(GLenum);
typedef void   (APIENTRY *PFN_glDeleteBuffers)(GLsizei, const GLuint*);
typedef void   (APIENTRY *PFN_glDeleteProgram)(GLuint);
typedef void   (APIENTRY *PFN_glDeleteShader)(GLuint);
typedef void   (APIENTRY *PFN_glDeleteVertexArrays)(GLsizei, const GLuint*);
typedef void   (APIENTRY *PFN_glDrawElementsBaseVertex)(GLenum, GLsizei, GLenum, const void*, GLint);
typedef void   (APIENTRY *PFN_glEnableVertexAttribArray)(GLuint);
typedef void   (APIENTRY *PFN_glGenBuffers)(GLsizei, GLuint*);
typedef void   (APIENTRY *PFN_glGenVertexArrays)(GLsizei, GLuint*);
typedef void   (APIENTRY *PFN_glGetProgramInfoLog)(GLuint, GLsizei, GLsizei*, GLchar*);
typedef void   (APIENTRY *PFN_glGetProgramiv)(GLuint, GLenum, GLint*);
typedef void   (APIENTRY *PFN_glGetShaderInfoLog)(GLuint, GLsizei, GLsizei*, GLchar*);
typedef void   (APIENTRY *PFN_glGetShaderiv)(GLuint, GLenum, GLint*);
typedef GLint  (APIENTRY *PFN_glGetUniformLocation)(GLuint, const GLchar*);
typedef void   (APIENTRY *PFN_glLinkProgram)(GLuint);
typedef void   (APIENTRY *PFN_glShaderSource)(GLuint, GLsizei, const GLchar* const*, const GLint*);
typedef void   (APIENTRY *PFN_glUniform1f)(GLint, GLfloat);
typedef void   (APIENTRY *PFN_glUniform1i)(GLint, GLint);
typedef void   (APIENTRY *PFN_glUniform2f)(GLint, GLfloat, GLfloat);
typedef void   (APIENTRY *PFN_glUniform3f)(GLint, GLfloat, GLfloat, GLfloat);
typedef void   (APIENTRY *PFN_glUniform4f)(GLint, GLfloat, GLfloat, GLfloat, GLfloat);
typedef void   (APIENTRY *PFN_glUniform4fv)(GLint, GLsizei, const GLfloat*);
typedef void   (APIENTRY *PFN_glUniformMatrix4fv)(GLint, GLsizei, GLboolean, const GLfloat*);
typedef void   (APIENTRY *PFN_glUseProgram)(GLuint);
typedef void   (APIENTRY *PFN_glVertexAttribPointer)(GLuint, GLint, GLenum, GLboolean, GLsizei, const void*);

static PFN_glActiveTexture          p_glActiveTexture;
static PFN_glAttachShader           p_glAttachShader;
static PFN_glBindBuffer             p_glBindBuffer;
static PFN_glBindVertexArray        p_glBindVertexArray;
static PFN_glBufferData             p_glBufferData;
static PFN_glCompileShader          p_glCompileShader;
static PFN_glCreateProgram          p_glCreateProgram;
static PFN_glCreateShader           p_glCreateShader;
static PFN_glDeleteBuffers          p_glDeleteBuffers;
static PFN_glDeleteProgram          p_glDeleteProgram;
static PFN_glDeleteShader           p_glDeleteShader;
static PFN_glDeleteVertexArrays     p_glDeleteVertexArrays;
static PFN_glDrawElementsBaseVertex p_glDrawElementsBaseVertex;
static PFN_glEnableVertexAttribArray p_glEnableVertexAttribArray;
static PFN_glGenBuffers             p_glGenBuffers;
static PFN_glGenVertexArrays        p_glGenVertexArrays;
static PFN_glGetProgramInfoLog      p_glGetProgramInfoLog;
static PFN_glGetProgramiv           p_glGetProgramiv;
static PFN_glGetShaderInfoLog       p_glGetShaderInfoLog;
static PFN_glGetShaderiv            p_glGetShaderiv;
static PFN_glGetUniformLocation     p_glGetUniformLocation;
static PFN_glLinkProgram            p_glLinkProgram;
static PFN_glShaderSource           p_glShaderSource;
static PFN_glUniform1f              p_glUniform1f;
static PFN_glUniform1i              p_glUniform1i;
static PFN_glUniform2f              p_glUniform2f;
static PFN_glUniform3f              p_glUniform3f;
static PFN_glUniform4f              p_glUniform4f;
static PFN_glUniform4fv             p_glUniform4fv;
static PFN_glUniformMatrix4fv       p_glUniformMatrix4fv;
static PFN_glUseProgram             p_glUseProgram;
static PFN_glVertexAttribPointer    p_glVertexAttribPointer;

#  define glActiveTexture          p_glActiveTexture
#  define glAttachShader           p_glAttachShader
#  define glBindBuffer             p_glBindBuffer
#  define glBindVertexArray        p_glBindVertexArray
#  define glBufferData             p_glBufferData
#  define glCompileShader          p_glCompileShader
#  define glCreateProgram          p_glCreateProgram
#  define glCreateShader           p_glCreateShader
#  define glDeleteBuffers          p_glDeleteBuffers
#  define glDeleteProgram          p_glDeleteProgram
#  define glDeleteShader           p_glDeleteShader
#  define glDeleteVertexArrays     p_glDeleteVertexArrays
#  define glDrawElementsBaseVertex p_glDrawElementsBaseVertex
#  define glEnableVertexAttribArray p_glEnableVertexAttribArray
#  define glGenBuffers             p_glGenBuffers
#  define glGenVertexArrays        p_glGenVertexArrays
#  define glGetProgramInfoLog      p_glGetProgramInfoLog
#  define glGetProgramiv           p_glGetProgramiv
#  define glGetShaderInfoLog       p_glGetShaderInfoLog
#  define glGetShaderiv            p_glGetShaderiv
#  define glGetUniformLocation     p_glGetUniformLocation
#  define glLinkProgram            p_glLinkProgram
#  define glShaderSource           p_glShaderSource
#  define glUniform1f              p_glUniform1f
#  define glUniform1i              p_glUniform1i
#  define glUniform2f              p_glUniform2f
#  define glUniform3f              p_glUniform3f
#  define glUniform4f              p_glUniform4f
#  define glUniform4fv             p_glUniform4fv
#  define glUniformMatrix4fv       p_glUniformMatrix4fv
#  define glUseProgram             p_glUseProgram
#  define glVertexAttribPointer    p_glVertexAttribPointer

static int glcomp_load_procs(void) {
#  define LOAD_GL(fn) do { p_##fn = (PFN_##fn)SDL_GL_GetProcAddress(#fn); if (!p_##fn) return -1; } while (0)
    LOAD_GL(glActiveTexture);
    LOAD_GL(glAttachShader);
    LOAD_GL(glBindBuffer);
    LOAD_GL(glBindVertexArray);
    LOAD_GL(glBufferData);
    LOAD_GL(glCompileShader);
    LOAD_GL(glCreateProgram);
    LOAD_GL(glCreateShader);
    LOAD_GL(glDeleteBuffers);
    LOAD_GL(glDeleteProgram);
    LOAD_GL(glDeleteShader);
    LOAD_GL(glDeleteVertexArrays);
    LOAD_GL(glDrawElementsBaseVertex);
    LOAD_GL(glEnableVertexAttribArray);
    LOAD_GL(glGenBuffers);
    LOAD_GL(glGenVertexArrays);
    LOAD_GL(glGetProgramInfoLog);
    LOAD_GL(glGetProgramiv);
    LOAD_GL(glGetShaderInfoLog);
    LOAD_GL(glGetShaderiv);
    LOAD_GL(glGetUniformLocation);
    LOAD_GL(glLinkProgram);
    LOAD_GL(glShaderSource);
    LOAD_GL(glUniform1f);
    LOAD_GL(glUniform1i);
    LOAD_GL(glUniform2f);
    LOAD_GL(glUniform3f);
    LOAD_GL(glUniform4f);
    LOAD_GL(glUniform4fv);
    LOAD_GL(glUniformMatrix4fv);
    LOAD_GL(glUseProgram);
    LOAD_GL(glVertexAttribPointer);
#  undef LOAD_GL
    return 0;
}
#else
#  define GL_GLEXT_PROTOTYPES 1
#  include <GL/gl.h>
#  include <GL/glext.h>
static int glcomp_load_procs(void) { return 0; }
#endif
#if defined(__APPLE__)
static int glcomp_load_procs(void) { return 0; }
#endif
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define MAX_GPU_MESHES 32
#define MAX_GLSTREAM_TEX 4096
#define MAX_GLSTREAM_VRAM (256u * 1024u * 1024u)
#define MAX_GLSTREAM_STAGE_BYTES (16u * 1024u * 1024u)

enum {
    GLS_TEX_EMPTY     = 0,
    GLS_TEX_USED      = 1,
    GLS_TEX_TOMBSTONE = 2,
};

// GL-stream opcodes (shared with guest gl_binned.c)
enum {
    GLOP_TEX_IMAGE    = 1,
    GLOP_TEX_SUBIMAGE = 2,
    GLOP_TEX_PARAM    = 3,
    GLOP_DELETE_TEX   = 4,
    GLOP_VIEWPORT     = 5,
    GLOP_SCISSOR      = 6,
    GLOP_CLEAR        = 7,
    GLOP_STATE        = 8,
    GLOP_DRAW         = 9,
};

typedef struct {
    int state;
    uint32_t guestID;
    GLuint hostTex;
    size_t vramBytes;
} GLStreamTexSlot;

typedef struct {
    int used;
    uint32_t id;
    GLuint vao;
    GLuint vbo;
    GLsizei vertCount;
} GPUMeshSlot;

typedef struct {
    GLuint prog;
    GLint  locProj;
    GLint  locMV;
    GLint  locClipOn;
    GLint  locClipPlane;
    GLint  locTex0;
    GLint  locTex1;
    GLint  locTex0On;
    GLint  locTex1On;
    GLint  locTexEnv0;
    GLint  locTexEnv1;
    GLint  locAlphaFunc;
    GLint  locAlphaRef;
} GLSProg;

struct GLCompositor {
    SDL_GLContext ctx;
    char rendererName[128];

    // 2D quad pipeline
    GLuint prog2D;
    GLuint vao2D;
    GLuint vbo2D;
    GLint loc2DRect;
    GLint loc2DWin;

    // 3D studio / voxel mesh pipeline
    GLuint prog3D;
    GLint loc3DModel;
    GLint loc3DViewProj;
    GLint loc3DCamPos;
    GLint loc3DWire;
    GLint loc3DClassic;
    GLint loc3DFogCol;

    // 3D procedural floor grid pipeline
    GLuint progGrid;
    GLuint vaoGrid;
    GLuint vboGrid;
    GLint locGridVP;
    GLint locGridRotY;

    GPUMeshSlot meshes[MAX_GPU_MESHES];

    // Hardware GL-stream replay pipeline (OpenGL 3.3 Core fixed-function emulation)
    // Two programs: opaque (NO discard => full Intel HD 4000 Early-Z/HiZ!) & alpha-test.
    GLSProg glsOpaque;
    GLSProg glsAlpha;
    GLuint vaoGLS;
    GLuint vboGLS;
    GLuint eboGLS;
    size_t vboGLSCap;
    size_t eboGLSCap;
    uint8_t* glsStageV;
    size_t   glsStageVCap;
    uint8_t* glsStageI;
    size_t   glsStageICap;
    GLuint glsWhiteTex;
    size_t glsVRAMBytes;
    GLStreamTexSlot glsTex[MAX_GLSTREAM_TEX];
};

static GLuint compile_shader(GLenum type, const char* src) {
    GLuint sh = glCreateShader(type);
    glShaderSource(sh, 1, &src, NULL);
    glCompileShader(sh);
    GLint ok = 0;
    glGetShaderiv(sh, GL_COMPILE_STATUS, &ok);
    if (!ok) {
        char log[1024];
        glGetShaderInfoLog(sh, sizeof(log), NULL, log);
        fprintf(stderr, "[glcomp] shader compile error: %s\n", log);
        glDeleteShader(sh);
        return 0;
    }
    return sh;
}

static GLuint link_program(const char* vsSrc, const char* fsSrc) {
    GLuint vs = compile_shader(GL_VERTEX_SHADER, vsSrc);
    GLuint fs = compile_shader(GL_FRAGMENT_SHADER, fsSrc);
    if (!vs || !fs) {
        if (vs) glDeleteShader(vs);
        if (fs) glDeleteShader(fs);
        return 0;
    }
    GLuint prog = glCreateProgram();
    glAttachShader(prog, vs);
    glAttachShader(prog, fs);
    glLinkProgram(prog);
    glDeleteShader(vs);
    glDeleteShader(fs);
    GLint ok = 0;
    glGetProgramiv(prog, GL_LINK_STATUS, &ok);
    if (!ok) {
        char log[1024];
        glGetProgramInfoLog(prog, sizeof(log), NULL, log);
        fprintf(stderr, "[glcomp] program link error: %s\n", log);
        glDeleteProgram(prog);
        return 0;
    }
    return prog;
}

// --- GLSL 330 Core Shaders ---

static const char* kVS2D =
    "#version 330 core\n"
    "layout(location=0) in vec2 aPos;\n"
    "layout(location=1) in vec2 aUV;\n"
    "uniform vec4 uRect;\n" // x, y, w, h in top-left pixel coords
    "uniform vec2 uWin;\n"
    "out vec2 vUV;\n"
    "void main() {\n"
    "    vec2 px = uRect.xy + aPos * uRect.zw;\n"
    "    vec2 ndc = vec2((px.x / uWin.x) * 2.0 - 1.0, 1.0 - (px.y / uWin.y) * 2.0);\n"
    "    gl_Position = vec4(ndc, 0.0, 1.0);\n"
    "    vUV = aUV;\n"
    "}\n";

static const char* kFS2D =
    "#version 330 core\n"
    "in vec2 vUV;\n"
    "uniform sampler2D uTex;\n"
    "out vec4 FragColor;\n"
    "void main() {\n"
    "    FragColor = texture(uTex, vUV);\n"
    "}\n";

static const char* kVS3D =
    "#version 330 core\n"
    "layout(location=0) in vec3 aPos;\n"
    "layout(location=1) in vec3 aNorm;\n"
    "layout(location=2) in vec3 aCol;\n"
    "uniform mat4 uModel;\n"
    "uniform mat4 uViewProj;\n"
    "out vec3 vWorldPos;\n"
    "out vec3 vNorm;\n"
    "out vec3 vCol;\n"
    "void main() {\n"
    "    vec4 wp = uModel * vec4(aPos, 1.0);\n"
    "    vWorldPos = wp.xyz;\n"
    "    vNorm = normalize(mat3(uModel) * aNorm);\n"
    "    vCol = aCol;\n"
    "    gl_Position = uViewProj * wp;\n"
    "}\n";

static const char* kFS3D =
    "#version 330 core\n"
    "in vec3 vWorldPos;\n"
    "in vec3 vNorm;\n"
    "in vec3 vCol;\n"
    "uniform vec3 uCamPos;\n"
    "uniform int uWire;\n"
    "uniform int uClassic;\n"
    "uniform vec3 uFogCol;\n"
    "out vec4 FragColor;\n"
    "void main() {\n"
    "    if (uWire != 0) {\n"
    "        FragColor = (uClassic != 0) ? vec4(0.08, 0.08, 0.08, 0.92) : vec4(0.45, 0.92, 1.0, 0.85);\n"
    "        return;\n"
    "    }\n"
    "    vec3 N = normalize(vNorm);\n"
    "    if (uClassic != 0) {\n"
    "        // Classic Minecraft 0.30 directional face shading + sky distance fog\n"
    "        float shade = 0.72;\n"
    "        if (N.y > 0.5) shade = 1.0;\n"
    "        else if (N.y < -0.5) shade = 0.52;\n"
    "        else if (abs(N.x) > 0.5) shade = 0.74;\n"
    "        else shade = 0.86;\n"
    "        vec3 col = vCol * shade;\n"
    "        float dist = length(uCamPos - vWorldPos);\n"
    "        float fog = clamp((dist - 24.0) / 36.0, 0.0, 1.0);\n"
    "        col = mix(col, uFogCol, fog * fog);\n"
    "        FragColor = vec4(clamp(col, 0.0, 1.0), 1.0);\n"
    "        return;\n"
    "    }\n"
    "    vec3 V = normalize(uCamPos - vWorldPos);\n"
    "    vec3 L1 = normalize(vec3(2.4, 3.2, 2.8));\n"
    "    vec3 L2 = normalize(vec3(-3.0, 1.2, -1.5));\n"
    "    vec3 L3 = normalize(vec3(0.0, -2.5, 1.5));\n"
    "    float diff1 = max(dot(N, L1), 0.0);\n"
    "    float diff2 = max(dot(N, L2), 0.0);\n"
    "    float diff3 = max(dot(N, L3), 0.0);\n"
    "    vec3 H1 = normalize(L1 + V);\n"
    "    vec3 H2 = normalize(L2 + V);\n"
    "    float spec1 = pow(max(dot(N, H1), 0.0), 48.0);\n"
    "    float spec2 = pow(max(dot(N, H2), 0.0), 24.0);\n"
    "    float fresnel = pow(1.0 - max(dot(N, V), 0.0), 3.0);\n"
    "    vec3 lit = vCol * (0.14 + diff1 * 0.88)\n"
    "             + vCol * vec3(0.35, 0.85, 1.0) * diff2 * 0.42\n"
    "             + vCol * vec3(0.55, 0.35, 0.95) * diff3 * 0.25\n"
    "             + vec3(1.0, 0.97, 0.94) * spec1 * 0.62\n"
    "             + vec3(0.25, 0.85, 1.0) * (spec2 * 0.32 + fresnel * 0.35);\n"
    "    lit = lit / (lit + vec3(0.85)) * 1.15;\n"
    "    FragColor = vec4(clamp(lit, 0.0, 1.0), 1.0);\n"
    "}\n";

static const char* kVSGrid =
    "#version 330 core\n"
    "layout(location=0) in vec2 aXZ;\n"
    "uniform mat4 uViewProj;\n"
    "uniform float uRotY;\n"
    "out vec2 vGridCoord;\n"
    "void main() {\n"
    "    float c = cos(uRotY), s = sin(uRotY);\n"
    "    vec2 r = vec2(aXZ.x * c + aXZ.y * s, -aXZ.x * s + aXZ.y * c);\n"
    "    vGridCoord = aXZ;\n"
    "    gl_Position = uViewProj * vec4(r.x, -2.05, r.y, 1.0);\n"
    "}\n";

static const char* kFSGrid =
    "#version 330 core\n"
    "in vec2 vGridCoord;\n"
    "out vec4 FragColor;\n"
    "void main() {\n"
    "    vec2 coord = vGridCoord * 1.15;\n"
    "    vec2 grid = abs(fract(coord - 0.5) - 0.5) / max(fwidth(coord), vec2(0.0001));\n"
    "    float line = 1.0 - min(min(grid.x, grid.y), 1.0);\n"
    "    float dist = length(vGridCoord);\n"
    "    float fade = smoothstep(14.0, 2.5, dist);\n"
    "    float alpha = line * fade * 0.42;\n"
    "    if (alpha < 0.01) discard;\n"
    "    vec3 col = mix(vec3(0.18, 0.32, 0.55), vec3(0.0, 0.86, 1.0), smoothstep(6.0, 0.5, dist) * 0.55);\n"
    "    FragColor = vec4(col, alpha);\n"
    "}\n";

static const char* kVSGLS =
    "#version 330 core\n"
    "layout(location=0) in vec3 aPos;\n"
    "layout(location=1) in vec2 aTex0;\n"
    "layout(location=2) in vec2 aTex1;\n"
    "layout(location=3) in vec4 aCol;\n"
    "uniform mat4 uProj;\n"
    "uniform mat4 uModelView;\n"
    "uniform int uClipOn;\n"
    "uniform vec4 uClipPlane;\n"
    "out vec2 vTex0;\n"
    "out vec2 vTex1;\n"
    "out vec4 vCol;\n"
    "void main() {\n"
    "    vec4 eyePos = uModelView * vec4(aPos, 1.0);\n"
    "    gl_Position = uProj * eyePos;\n"
    "    if (uClipOn != 0) {\n"
    "        gl_ClipDistance[0] = dot(eyePos, uClipPlane);\n"
    "    } else {\n"
    "        gl_ClipDistance[0] = 1.0;\n"
    "    }\n"
    "    vTex0 = aTex0;\n"
    "    vTex1 = aTex1;\n"
    "    vCol = aCol;\n"
    "}\n";

// Opaque shader: NO discard anywhere so Intel HD 4000 / Mesa enables full Early-Z (HiZ) rejection!
static const char* kFSGLSOpaque =
    "#version 330 core\n"
    "in vec2 vTex0;\n"
    "in vec2 vTex1;\n"
    "in vec4 vCol;\n"
    "uniform sampler2D uTex0;\n"
    "uniform sampler2D uTex1;\n"
    "uniform int uTex0On;\n"
    "uniform int uTex1On;\n"
    "uniform int uTexEnv0;\n"
    "uniform int uTexEnv1;\n"
    "out vec4 FragColor;\n"
    "vec4 applyEnv(vec4 c, vec4 t, int env) {\n"
    "    if (env == 1) return t;\n"
    "    if (env == 2) return vec4(mix(c.rgb, t.rgb, t.a), c.a);\n"
    "    if (env == 3) return vec4(c.rgb + t.rgb, c.a * t.a);\n"
    "    return c * t;\n"
    "}\n"
    "void main() {\n"
    "    vec4 col = vCol;\n"
    "    if (uTex0On != 0) {\n"
    "        col = applyEnv(col, texture(uTex0, vTex0), uTexEnv0);\n"
    "    }\n"
    "    if (uTex1On != 0) {\n"
    "        col = applyEnv(col, texture(uTex1, vTex1), uTexEnv1);\n"
    "    }\n"
    "    FragColor = col;\n"
    "}\n";

static const char* kFSGLSAlpha =
    "#version 330 core\n"
    "in vec2 vTex0;\n"
    "in vec2 vTex1;\n"
    "in vec4 vCol;\n"
    "uniform sampler2D uTex0;\n"
    "uniform sampler2D uTex1;\n"
    "uniform int uTex0On;\n"
    "uniform int uTex1On;\n"
    "uniform int uTexEnv0;\n"
    "uniform int uTexEnv1;\n"
    "uniform int uAlphaFunc;\n"
    "uniform float uAlphaRef;\n"
    "out vec4 FragColor;\n"
    "vec4 applyEnv(vec4 c, vec4 t, int env) {\n"
    "    if (env == 1) return t;\n"
    "    if (env == 2) return vec4(mix(c.rgb, t.rgb, t.a), c.a);\n"
    "    if (env == 3) return vec4(c.rgb + t.rgb, c.a * t.a);\n"
    "    return c * t;\n"
    "}\n"
    "void main() {\n"
    "    vec4 col = vCol;\n"
    "    if (uTex0On != 0) {\n"
    "        col = applyEnv(col, texture(uTex0, vTex0), uTexEnv0);\n"
    "    }\n"
    "    if (uTex1On != 0) {\n"
    "        col = applyEnv(col, texture(uTex1, vTex1), uTexEnv1);\n"
    "    }\n"
    "    if (uAlphaFunc == 1) { if (!(col.a >  uAlphaRef)) discard; }\n"
    "    else if (uAlphaFunc == 2) { if (!(col.a <  uAlphaRef)) discard; }\n"
    "    else if (uAlphaFunc == 3) { if (!(col.a >= uAlphaRef)) discard; }\n"
    "    FragColor = col;\n"
    "}\n";

// --- Matrix helpers (column-major OpenGL) ---

static void mat4_identity(float m[16]) {
    memset(m, 0, 16 * sizeof(float));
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
    memcpy(out, r, sizeof(r));
}

static void mat4_perspective(float m[16], float fovDeg, float aspect, float zNear, float zFar) {
    memset(m, 0, 16 * sizeof(float));
    if (!isfinite(fovDeg) || fovDeg < 1.0f || fovDeg > 179.0f) fovDeg = 46.0f;
    if (!isfinite(aspect) || aspect <= 1e-4f) aspect = 1.0f;
    if (!isfinite(zNear) || zNear <= 1e-4f) zNear = 0.1f;
    if (!isfinite(zFar) || zFar <= zNear + 1e-3f) zFar = zNear + 120.0f;
    float t = tanf(fovDeg * 0.5f * 3.14159265f / 180.0f);
    if (!isfinite(t) || fabsf(t) < 1e-6f) t = 0.42f;
    float f = 1.0f / t;
    m[0] = f / aspect;
    m[5] = f;
    m[10] = (zFar + zNear) / (zNear - zFar);
    m[11] = -1.0f;
    m[14] = (2.0f * zFar * zNear) / (zNear - zFar);
}

static void mat4_lookat(float m[16], float ex, float ey, float ez, float cx, float cy, float cz) {
    float fx = cx - ex, fy = cy - ey, fz = cz - ez;
    float fl = sqrtf(fx*fx + fy*fy + fz*fz);
    if (!isfinite(fl) || fl < 1e-6f) {
        fx = 0.0f; fy = 0.0f; fz = -1.0f;
    } else {
        fx /= fl; fy /= fl; fz /= fl;
    }

    float ux = 0.0f, uy = 1.0f, uz = 0.0f;
    float sx = fy*uz - fz*uy, sy = fz*ux - fx*uz, sz = fx*uy - fy*ux;
    float sl = sqrtf(sx*sx + sy*sy + sz*sz);
    if (!isfinite(sl) || sl < 1e-6f) {
        // Looking straight up or down: pick alternate up axis
        ux = 0.0f; uy = 0.0f; uz = 1.0f;
        sx = fy*uz - fz*uy; sy = fz*ux - fx*uz; sz = fx*uy - fy*ux;
        sl = sqrtf(sx*sx + sy*sy + sz*sz);
        if (!isfinite(sl) || sl < 1e-6f) {
            mat4_identity(m);
            return;
        }
    }
    sx /= sl; sy /= sl; sz /= sl;

    ux = sy*fz - sz*fy;
    uy = sz*fx - sx*fz;
    uz = sx*fy - sy*fx;

    mat4_identity(m);
    m[0] = sx;  m[4] = sy;  m[8]  = sz;
    m[1] = ux;  m[5] = uy;  m[9]  = uz;
    m[2] = -fx; m[6] = -fy; m[10] = -fz;
    m[12] = -(sx*ex + sy*ey + sz*ez);
    m[13] = -(ux*ex + uy*ey + uz*ez);
    m[14] =  (fx*ex + fy*ey + fz*ez);
}

static void mat4_rot_xyz(float m[16], float rx, float ry, float rz) {
    float cx = cosf(rx), sx = sinf(rx);
    float cy = cosf(ry), sy = sinf(ry);
    float cz = cosf(rz), sz = sinf(rz);

    float mx[16], my[16], mz[16], tmp[16];
    mat4_identity(mx);
    mx[5] = cx; mx[6] = sx; mx[9] = -sx; mx[10] = cx;

    mat4_identity(my);
    my[0] = cy; my[2] = -sy; my[8] = sy; my[10] = cy;

    mat4_identity(mz);
    mz[0] = cz; mz[1] = sz; mz[4] = -sz; mz[5] = cz;

    mat4_mul(tmp, my, mx);
    mat4_mul(m, tmp, mz);
}

GLCompositor* glcomp_create(SDL_Window* win) {
    SDL_GLContext ctx = SDL_GL_CreateContext(win);
    if (!ctx) {
        // Fallback if driver does not support requested context flags (e.g. robust access).
        SDL_GL_SetAttribute(SDL_GL_CONTEXT_FLAGS, 0);
        ctx = SDL_GL_CreateContext(win);
    }
    if (!ctx) {
        fprintf(stderr, "[glcomp] SDL_GL_CreateContext failed: %s\n", SDL_GetError());
        return NULL;
    }
    SDL_GL_MakeCurrent(win, ctx);
    if (glcomp_load_procs() != 0) {
        fprintf(stderr, "[glcomp] failed to load OpenGL 3.3 Core entry points\n");
        SDL_GL_DeleteContext(ctx);
        return NULL;
    }
    // Native display VSync (120Hz on a 120Hz monitor, 60Hz on 60Hz, etc.)
    if (SDL_GL_SetSwapInterval(1) != 0) {
        SDL_GL_SetSwapInterval(0);
    }

    GLCompositor* g = (GLCompositor*)calloc(1, sizeof(GLCompositor));
    g->ctx = ctx;
    const char* ren = (const char*)glGetString(GL_RENDERER);
    if (ren) {
        snprintf(g->rendererName, sizeof(g->rendererName), "%s", ren);
    } else {
        snprintf(g->rendererName, sizeof(g->rendererName), "OpenGL 3.3 Hardware");
    }

    g->prog2D = link_program(kVS2D, kFS2D);
    g->prog3D = link_program(kVS3D, kFS3D);
    g->progGrid = link_program(kVSGrid, kFSGrid);
    g->glsOpaque.prog = link_program(kVSGLS, kFSGLSOpaque);
    g->glsAlpha.prog  = link_program(kVSGLS, kFSGLSAlpha);
    if (!g->prog2D || !g->prog3D || !g->progGrid || !g->glsOpaque.prog || !g->glsAlpha.prog) {
        glcomp_destroy(g);
        return NULL;
    }

    g->loc2DRect = glGetUniformLocation(g->prog2D, "uRect");
    g->loc2DWin = glGetUniformLocation(g->prog2D, "uWin");

    g->loc3DModel = glGetUniformLocation(g->prog3D, "uModel");
    g->loc3DViewProj = glGetUniformLocation(g->prog3D, "uViewProj");
    g->loc3DCamPos = glGetUniformLocation(g->prog3D, "uCamPos");
    g->loc3DWire = glGetUniformLocation(g->prog3D, "uWire");
    g->loc3DClassic = glGetUniformLocation(g->prog3D, "uClassic");
    g->loc3DFogCol = glGetUniformLocation(g->prog3D, "uFogCol");

    g->locGridVP = glGetUniformLocation(g->progGrid, "uViewProj");
    g->locGridRotY = glGetUniformLocation(g->progGrid, "uRotY");

    GLSProg* glsProgs[2] = { &g->glsOpaque, &g->glsAlpha };
    for (int pi = 0; pi < 2; pi++) {
        GLSProg* sp = glsProgs[pi];
        sp->locProj      = glGetUniformLocation(sp->prog, "uProj");
        sp->locMV        = glGetUniformLocation(sp->prog, "uModelView");
        sp->locClipOn    = glGetUniformLocation(sp->prog, "uClipOn");
        sp->locClipPlane = glGetUniformLocation(sp->prog, "uClipPlane");
        sp->locTex0      = glGetUniformLocation(sp->prog, "uTex0");
        sp->locTex1      = glGetUniformLocation(sp->prog, "uTex1");
        sp->locTex0On    = glGetUniformLocation(sp->prog, "uTex0On");
        sp->locTex1On    = glGetUniformLocation(sp->prog, "uTex1On");
        sp->locTexEnv0   = glGetUniformLocation(sp->prog, "uTexEnv0");
        sp->locTexEnv1   = glGetUniformLocation(sp->prog, "uTexEnv1");
        sp->locAlphaFunc = glGetUniformLocation(sp->prog, "uAlphaFunc");
        sp->locAlphaRef  = glGetUniformLocation(sp->prog, "uAlphaRef");
        glUseProgram(sp->prog);
        glUniform1i(sp->locTex0, 0);
        glUniform1i(sp->locTex1, 1);
    }
    glUseProgram(0);

    // GL-stream streaming VAO/VBO/EBO (32-byte vertices: pos3, uv0_2, uv1_2, rgba4ub)
    glGenVertexArrays(1, &g->vaoGLS);
    glGenBuffers(1, &g->vboGLS);
    glGenBuffers(1, &g->eboGLS);
    glBindVertexArray(g->vaoGLS);
    glBindBuffer(GL_ARRAY_BUFFER, g->vboGLS);
    glBindBuffer(GL_ELEMENT_ARRAY_BUFFER, g->eboGLS);
    glEnableVertexAttribArray(0);
    glVertexAttribPointer(0, 3, GL_FLOAT, GL_FALSE, 32, (void*)0);
    glEnableVertexAttribArray(1);
    glVertexAttribPointer(1, 2, GL_FLOAT, GL_FALSE, 32, (void*)12);
    glEnableVertexAttribArray(2);
    glVertexAttribPointer(2, 2, GL_FLOAT, GL_FALSE, 32, (void*)20);
    glEnableVertexAttribArray(3);
    glVertexAttribPointer(3, 4, GL_UNSIGNED_BYTE, GL_TRUE, 32, (void*)28);

    // 1x1 white fallback texture
    static const uint8_t whitePx[4] = {255, 255, 255, 255};
    glGenTextures(1, &g->glsWhiteTex);
    glBindTexture(GL_TEXTURE_2D, g->glsWhiteTex);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_NEAREST);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_NEAREST);
    glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA8, 1, 1, 0, GL_RGBA, GL_UNSIGNED_BYTE, whitePx);

    // 2D quad VAO/VBO
    static const float quadVerts[] = {
        0.0f, 0.0f,  0.0f, 0.0f,
        1.0f, 0.0f,  1.0f, 0.0f,
        1.0f, 1.0f,  1.0f, 1.0f,
        0.0f, 0.0f,  0.0f, 0.0f,
        1.0f, 1.0f,  1.0f, 1.0f,
        0.0f, 1.0f,  0.0f, 1.0f,
    };
    glGenVertexArrays(1, &g->vao2D);
    glGenBuffers(1, &g->vbo2D);
    glBindVertexArray(g->vao2D);
    glBindBuffer(GL_ARRAY_BUFFER, g->vbo2D);
    glBufferData(GL_ARRAY_BUFFER, sizeof(quadVerts), quadVerts, GL_STATIC_DRAW);
    glEnableVertexAttribArray(0);
    glVertexAttribPointer(0, 2, GL_FLOAT, GL_FALSE, 4 * sizeof(float), (void*)0);
    glEnableVertexAttribArray(1);
    glVertexAttribPointer(1, 2, GL_FLOAT, GL_FALSE, 4 * sizeof(float), (void*)(2 * sizeof(float)));

    // Infinite floor grid quad (-16..16)
    static const float gridVerts[] = {
        -16.0f, -16.0f,  16.0f, -16.0f,  16.0f,  16.0f,
        -16.0f, -16.0f,  16.0f,  16.0f, -16.0f,  16.0f,
    };
    glGenVertexArrays(1, &g->vaoGrid);
    glGenBuffers(1, &g->vboGrid);
    glBindVertexArray(g->vaoGrid);
    glBindBuffer(GL_ARRAY_BUFFER, g->vboGrid);
    glBufferData(GL_ARRAY_BUFFER, sizeof(gridVerts), gridVerts, GL_STATIC_DRAW);
    glEnableVertexAttribArray(0);
    glVertexAttribPointer(0, 2, GL_FLOAT, GL_FALSE, 2 * sizeof(float), (void*)0);

    glBindVertexArray(0);
    glEnable(GL_MULTISAMPLE);
    return g;
}

void glcomp_destroy(GLCompositor* g) {
    if (!g) return;
    glcomp_clear_meshes(g);
    glcomp_clear_glstream(g);
    if (g->vbo2D) glDeleteBuffers(1, &g->vbo2D);
    if (g->vao2D) glDeleteVertexArrays(1, &g->vao2D);
    if (g->vboGrid) glDeleteBuffers(1, &g->vboGrid);
    if (g->vaoGrid) glDeleteVertexArrays(1, &g->vaoGrid);
    if (g->eboGLS) glDeleteBuffers(1, &g->eboGLS);
    if (g->vboGLS) glDeleteBuffers(1, &g->vboGLS);
    if (g->vaoGLS) glDeleteVertexArrays(1, &g->vaoGLS);
    if (g->glsStageV) free(g->glsStageV);
    if (g->glsStageI) free(g->glsStageI);
    if (g->glsWhiteTex) glDeleteTextures(1, &g->glsWhiteTex);
    if (g->prog2D) glDeleteProgram(g->prog2D);
    if (g->prog3D) glDeleteProgram(g->prog3D);
    if (g->progGrid) glDeleteProgram(g->progGrid);
    if (g->glsOpaque.prog) glDeleteProgram(g->glsOpaque.prog);
    if (g->glsAlpha.prog) glDeleteProgram(g->glsAlpha.prog);
    if (g->ctx) SDL_GL_DeleteContext(g->ctx);
    free(g);
}

void glcomp_make_current(GLCompositor* g, SDL_Window* win) {
    if (g && win && g->ctx) {
        SDL_GL_MakeCurrent(win, g->ctx);
    }
}

void glcomp_set_vsync(GLCompositor* g, SDL_Window* win, int on) {
    if (g && win && g->ctx) {
        SDL_GL_MakeCurrent(win, g->ctx);
        SDL_GL_SetSwapInterval(on ? 1 : 0);
    }
}

const char* glcomp_renderer_name(GLCompositor* g) {
    if (!g) return "Software";
    return g->rendererName;
}

void glcomp_begin_frame(GLCompositor* g, int winW, int winH) {
    (void)g;
    glDisable(GL_SCISSOR_TEST);
    glViewport(0, 0, winW, winH);
    glClearColor(0.08f, 0.08f, 0.11f, 1.0f);
    glClear(GL_COLOR_BUFFER_BIT | GL_DEPTH_BUFFER_BIT);
}

void glcomp_end_frame(GLCompositor* g, SDL_Window* win) {
    (void)g;
    SDL_GL_SwapWindow(win);
}

unsigned int glcomp_create_tex(void) {
    GLuint tex = 0;
    glGenTextures(1, &tex);
    glBindTexture(GL_TEXTURE_2D, tex);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_LINEAR);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
    return (unsigned int)tex;
}

void glcomp_destroy_tex(unsigned int tex) {
    if (tex) {
        GLuint t = (GLuint)tex;
        glDeleteTextures(1, &t);
    }
}

void glcomp_upload_tex(unsigned int tex, int w, int h, const void* rgba, int fullRealloc) {
    if (!tex || !rgba || w <= 0 || h <= 0) return;
    glBindTexture(GL_TEXTURE_2D, (GLuint)tex);
    glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
    if (fullRealloc) {
        glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA8, w, h, 0, GL_RGBA, GL_UNSIGNED_BYTE, rgba);
    } else {
        glTexSubImage2D(GL_TEXTURE_2D, 0, 0, 0, w, h, GL_RGBA, GL_UNSIGNED_BYTE, rgba);
    }
}

void glcomp_draw_quad(GLCompositor* g, unsigned int tex, int winW, int winH, int dx, int dy, int dw, int dh, int blendAlpha) {
    if (!g || !tex || dw <= 0 || dh <= 0) return;
    glDisable(GL_SCISSOR_TEST);
    glDisable(GL_DEPTH_TEST);
    glViewport(0, 0, winW, winH);
    if (blendAlpha) {
        glEnable(GL_BLEND);
        glBlendFunc(GL_SRC_ALPHA, GL_ONE_MINUS_SRC_ALPHA);
    } else {
        glDisable(GL_BLEND);
    }

    glUseProgram(g->prog2D);
    glUniform4f(g->loc2DRect, (float)dx, (float)dy, (float)dw, (float)dh);
    glUniform2f(g->loc2DWin, (float)winW, (float)winH);
    glActiveTexture(GL_TEXTURE0);
    glBindTexture(GL_TEXTURE_2D, (GLuint)tex);
    glBindVertexArray(g->vao2D);
    glDrawArrays(GL_TRIANGLES, 0, 6);
    glBindVertexArray(0);
}

void glcomp_clear_meshes(GLCompositor* g) {
    if (!g) return;
    for (int i = 0; i < MAX_GPU_MESHES; i++) {
        if (g->meshes[i].used) {
            if (g->meshes[i].vbo) glDeleteBuffers(1, &g->meshes[i].vbo);
            if (g->meshes[i].vao) glDeleteVertexArrays(1, &g->meshes[i].vao);
            g->meshes[i].used = 0;
        }
    }
}

void glcomp_upload_mesh(GLCompositor* g, uint32_t meshID, uint32_t vertCount, const void* floats9) {
    if (!g) return;
    int slot = -1;
    for (int i = 0; i < MAX_GPU_MESHES; i++) {
        if (g->meshes[i].used && g->meshes[i].id == meshID) {
            slot = i;
            break;
        }
        if (!g->meshes[i].used && slot < 0) {
            slot = i;
        }
    }
    if (slot < 0) return;

    GPUMeshSlot* m = &g->meshes[slot];
    if (vertCount == 0 || !floats9) {
        if (m->used) {
            m->vertCount = 0;
        }
        return;
    }
    if (!m->used) {
        glGenVertexArrays(1, &m->vao);
        glGenBuffers(1, &m->vbo);
        m->used = 1;
        m->id = meshID;
    }
    m->vertCount = (GLsizei)vertCount;

    glBindVertexArray(m->vao);
    glBindBuffer(GL_ARRAY_BUFFER, m->vbo);
    glBufferData(GL_ARRAY_BUFFER, (GLsizeiptr)vertCount * 9 * sizeof(float), floats9, GL_STATIC_DRAW);
    glEnableVertexAttribArray(0);
    glVertexAttribPointer(0, 3, GL_FLOAT, GL_FALSE, 9 * sizeof(float), (void*)0);
    glEnableVertexAttribArray(1);
    glVertexAttribPointer(1, 3, GL_FLOAT, GL_FALSE, 9 * sizeof(float), (void*)(3 * sizeof(float)));
    glEnableVertexAttribArray(2);
    glVertexAttribPointer(2, 3, GL_FLOAT, GL_FALSE, 9 * sizeof(float), (void*)(6 * sizeof(float)));
    glBindVertexArray(0);
}

void glcomp_render_3d(
    GLCompositor* g,
    int winW, int winH,
    int vx, int vy, int vw, int vh,
    uint32_t meshID, uint32_t flags,
    float rotX, float rotY, float rotZ,
    float camX, float camY, float camZ,
    float camDist, float fovDeg, float timeSec,
    float clearR, float clearG, float clearB
) {
    (void)timeSec;
    if (!g || vw <= 0 || vh <= 0) return;

    int glY = winH - (vy + vh);
    glEnable(GL_SCISSOR_TEST);
    glScissor(vx, glY, vw, vh);
    glViewport(vx, glY, vw, vh);

    glClearColor(clearR, clearG, clearB, 1.0f);
    glClear(GL_COLOR_BUFFER_BIT | GL_DEPTH_BUFFER_BIT);

    if (fovDeg < 15.0f) fovDeg = 46.0f;

    int fpsMode = (flags & 8) != 0;
    int drawAll = (flags & 16) != 0;
    int classicMode = (flags & 32) != 0;

    float proj[16], view[16], vp[16], model[16];
    mat4_perspective(proj, fovDeg, (float)vw / (float)vh, 0.1f, 120.0f);

    float eyeX, eyeY, eyeZ;
    if (fpsMode) {
        eyeX = camX;
        eyeY = camY;
        eyeZ = camZ;
        float cp = cosf(rotX), sp = sinf(rotX);
        float cy = cosf(rotY), sy = sinf(rotY);
        float dirX = sy * cp;
        float dirY = sp;
        float dirZ = -cy * cp;
        mat4_lookat(view, eyeX, eyeY, eyeZ, eyeX + dirX, eyeY + dirY, eyeZ + dirZ);
        mat4_identity(model);
    } else {
        if (camDist < 1.2f) camDist = 4.6f;
        eyeX = 0.0f;
        eyeY = 1.05f;
        eyeZ = camDist;
        mat4_lookat(view, eyeX, eyeY, eyeZ, 0.0f, -0.1f, 0.0f);
        mat4_rot_xyz(model, rotX, rotY, rotZ);
    }
    mat4_mul(vp, proj, view);

    glEnable(GL_DEPTH_TEST);
    glDepthFunc(GL_LESS);

    // 1. Procedural infinite anti-aliased floor grid (orbit demos)
    if (flags & 2) {
        glEnable(GL_BLEND);
        glBlendFunc(GL_SRC_ALPHA, GL_ONE_MINUS_SRC_ALPHA);
        glDepthMask(GL_FALSE);
        glUseProgram(g->progGrid);
        glUniformMatrix4fv(g->locGridVP, 1, GL_FALSE, vp);
        glUniform1f(g->locGridRotY, rotY * 0.25f);
        glBindVertexArray(g->vaoGrid);
        glDrawArrays(GL_TRIANGLES, 0, 6);
        glDepthMask(GL_TRUE);
        glDisable(GL_BLEND);
    }

    // 2. Render active 3D mesh (or all uploaded chunk meshes when GPUFlagDrawAllMeshes is set!)
    glUseProgram(g->prog3D);
    glUniformMatrix4fv(g->loc3DModel, 1, GL_FALSE, model);
    glUniformMatrix4fv(g->loc3DViewProj, 1, GL_FALSE, vp);
    glUniform3f(g->loc3DCamPos, eyeX, eyeY, eyeZ);
    glUniform1i(g->loc3DClassic, classicMode ? 1 : 0);
    glUniform3f(g->loc3DFogCol, clearR, clearG, clearB);

    for (int i = 0; i < MAX_GPU_MESHES; i++) {
        GPUMeshSlot* mesh = &g->meshes[i];
        if (!mesh->used || mesh->vertCount <= 0) continue;
        if (!drawAll && mesh->id != meshID) continue;

        glBindVertexArray(mesh->vao);

        // Mesh ID 30 is reserved for wireframe selection box highlight in voxel mode.
        if (classicMode && mesh->id == 30) {
            glEnable(GL_BLEND);
            glBlendFunc(GL_SRC_ALPHA, GL_ONE_MINUS_SRC_ALPHA);
            glPolygonMode(GL_FRONT_AND_BACK, GL_LINE);
            glLineWidth(2.0f);
            glUniform1i(g->loc3DWire, 1);
            glDrawArrays(GL_TRIANGLES, 0, mesh->vertCount);
            glLineWidth(1.0f);
            glPolygonMode(GL_FRONT_AND_BACK, GL_FILL);
            glDisable(GL_BLEND);
            continue;
        }

        // Solid lit pass
        glPolygonMode(GL_FRONT_AND_BACK, GL_FILL);
        glEnable(GL_POLYGON_OFFSET_FILL);
        glPolygonOffset(1.0f, 1.0f);
        glUniform1i(g->loc3DWire, 0);
        glDrawArrays(GL_TRIANGLES, 0, mesh->vertCount);
        glDisable(GL_POLYGON_OFFSET_FILL);

        // Optional wireframe overlay pass
        if (flags & 1) {
            glEnable(GL_BLEND);
            glBlendFunc(GL_SRC_ALPHA, GL_ONE_MINUS_SRC_ALPHA);
            glPolygonMode(GL_FRONT_AND_BACK, GL_LINE);
            glUniform1i(g->loc3DWire, 1);
            glDrawArrays(GL_TRIANGLES, 0, mesh->vertCount);
            glPolygonMode(GL_FRONT_AND_BACK, GL_FILL);
            glDisable(GL_BLEND);
        }
    }
    glBindVertexArray(0);

    glDisable(GL_DEPTH_TEST);
    glDisable(GL_SCISSOR_TEST);
    glViewport(0, 0, winW, winH);
}

// --- Hardware OpenGL 3.3 Core GL-stream Replay ---

static uint32_t gls_hash(uint32_t id) {
    id ^= id >> 16;
    id *= 0x7feb352du;
    id ^= id >> 15;
    id *= 0x846ca68bu;
    id ^= id >> 16;
    return id & (MAX_GLSTREAM_TEX - 1);
}

static GLStreamTexSlot* gls_find_or_create_slot(GLCompositor* g, uint32_t guestID, int create) {
    if (guestID == 0) return NULL;
    uint32_t idx = gls_hash(guestID);
    int firstFree = -1;
    for (int step = 0; step < MAX_GLSTREAM_TEX; step++) {
        int slotIdx = (int)((idx + (uint32_t)step) & (MAX_GLSTREAM_TEX - 1));
        GLStreamTexSlot* s = &g->glsTex[slotIdx];
        if (s->state == GLS_TEX_USED) {
            if (s->guestID == guestID) return s;
        } else if (s->state == GLS_TEX_TOMBSTONE) {
            if (firstFree < 0) firstFree = slotIdx;
        } else {
            if (firstFree < 0) firstFree = slotIdx;
            break;
        }
    }
    if (!create || firstFree < 0) return NULL;
    GLuint tex = 0;
    glGenTextures(1, &tex);
    if (!tex) return NULL;
    glBindTexture(GL_TEXTURE_2D, tex);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_LINEAR);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_REPEAT);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_REPEAT);
    GLStreamTexSlot* slot = &g->glsTex[firstFree];
    slot->state = GLS_TEX_USED;
    slot->guestID = guestID;
    slot->hostTex = tex;
    slot->vramBytes = 0;
    return slot;
}

static GLuint gls_lookup_tex_for_draw(GLCompositor* g, uint32_t guestID) {
    GLStreamTexSlot* s = gls_find_or_create_slot(g, guestID, 0);
    return s ? s->hostTex : g->glsWhiteTex;
}

static void gls_delete_tex(GLCompositor* g, uint32_t guestID) {
    if (guestID == 0) return;
    uint32_t idx = gls_hash(guestID);
    for (int step = 0; step < MAX_GLSTREAM_TEX; step++) {
        GLStreamTexSlot* s = &g->glsTex[(idx + (uint32_t)step) & (MAX_GLSTREAM_TEX - 1)];
        if (s->state == GLS_TEX_EMPTY) {
            return;
        }
        if (s->state == GLS_TEX_USED && s->guestID == guestID) {
            if (s->hostTex) glDeleteTextures(1, &s->hostTex);
            if (g->glsVRAMBytes >= s->vramBytes) {
                g->glsVRAMBytes -= s->vramBytes;
            } else {
                g->glsVRAMBytes = 0;
            }
            s->state = GLS_TEX_TOMBSTONE;
            s->guestID = 0;
            s->hostTex = 0;
            s->vramBytes = 0;
            return;
        }
    }
}

void glcomp_clear_glstream(GLCompositor* g) {
    if (!g) return;
    for (int i = 0; i < MAX_GLSTREAM_TEX; i++) {
        if (g->glsTex[i].state == GLS_TEX_USED && g->glsTex[i].hostTex) {
            glDeleteTextures(1, &g->glsTex[i].hostTex);
        }
        g->glsTex[i].state = GLS_TEX_EMPTY;
        g->glsTex[i].guestID = 0;
        g->glsTex[i].hostTex = 0;
        g->glsTex[i].vramBytes = 0;
    }
    g->glsVRAMBytes = 0;
}

static int clamp_scaled_i32(int32_t v, float scale) {
    double dv = (double)v * (double)scale;
    if (!isfinite(dv)) return 0;
    if (dv > 32768.0) return 32768;
    if (dv < -32768.0) return -32768;
    return (int)llround(dv);
}

static GLenum sanitize_wrap(uint32_t w) {
    if (w == 0x2900 /* GL_CLAMP */ || w == GL_CLAMP_TO_EDGE) return GL_CLAMP_TO_EDGE;
    if (w == GL_MIRRORED_REPEAT) return GL_MIRRORED_REPEAT;
    return GL_REPEAT;
}

static GLenum sanitize_filter(uint32_t f, int isMin) {
    switch (f) {
        case GL_NEAREST:
        case GL_LINEAR:
            return (GLenum)f;
        case GL_NEAREST_MIPMAP_NEAREST:
        case GL_LINEAR_MIPMAP_NEAREST:
        case GL_NEAREST_MIPMAP_LINEAR:
        case GL_LINEAR_MIPMAP_LINEAR:
            return isMin ? (GLenum)f : GL_LINEAR;
        default:
            return GL_LINEAR;
    }
}

static GLenum sanitize_blend(uint32_t f) {
    switch (f) {
        case GL_ZERO: case GL_ONE:
        case GL_SRC_COLOR: case GL_ONE_MINUS_SRC_COLOR:
        case GL_DST_COLOR: case GL_ONE_MINUS_DST_COLOR:
        case GL_SRC_ALPHA: case GL_ONE_MINUS_SRC_ALPHA:
        case GL_DST_ALPHA: case GL_ONE_MINUS_DST_ALPHA:
        case GL_SRC_ALPHA_SATURATE:
            return (GLenum)f;
        default:
            return GL_ONE;
    }
}

static GLenum sanitize_depth_func(uint32_t f) {
    switch (f) {
        case GL_NEVER: case GL_LESS: case GL_EQUAL: case GL_LEQUAL:
        case GL_GREATER: case GL_NOTEQUAL: case GL_GEQUAL: case GL_ALWAYS:
            return (GLenum)f;
        default:
            return GL_LEQUAL;
    }
}

static inline uint32_t rd_u32(const uint8_t* p) {
    uint32_t v;
    memcpy(&v, p, 4);
    return v;
}
static inline int32_t rd_i32(const uint8_t* p) {
    int32_t v;
    memcpy(&v, p, 4);
    return v;
}
static inline float rd_f32(const uint8_t* p) {
    float v;
    memcpy(&v, p, 4);
    return v;
}

void glcomp_exec_glstream(
    GLCompositor* g,
    int winW, int winH,
    int vx, int vy, int vw, int vh,
    int guestW, int guestH,
    const void* data, size_t byteLen,
    int mode
) {
    if (!g || !data || byteLen < 8) return;
    int doRes  = (mode != 2);
    int doDraw = (mode != 1);
    if (doDraw && (vw <= 0 || vh <= 0)) doDraw = 0;

    int glY = winH - (vy + vh);
    float scaleX = (guestW > 0) ? ((float)vw / (float)guestW) : 1.0f;
    float scaleY = (guestH > 0) ? ((float)vh / (float)guestH) : 1.0f;

    const uint8_t* base = (const uint8_t*)data;

    // Pass 1 (draw mode): pack ALL frame vertices & indices into ONE VBO + ONE EBO upload!
    // Validates allocation bounds and every GL_UNSIGNED_INT element index before GPU upload.
    if (doDraw) {
        size_t totalVBytes = 0, totalIBytes = 0;
        int stagingOK = 1;
        size_t scan = 0;
        while (scan + 8 <= byteLen) {
            uint8_t op = base[scan];
            uint32_t plen = rd_u32(base + scan + 4);
            scan += 8;
            if (plen > byteLen - scan) break;
            if (op == GLOP_DRAW && plen >= 12) {
                const uint8_t* p = base + scan;
                uint32_t vCnt = rd_u32(p + 4);
                uint32_t iCnt = rd_u32(p + 8);
                if (vCnt > 0 && vCnt <= 262144 && iCnt <= 524288) {
                    size_t vb = (size_t)vCnt * 32u;
                    size_t ib = (size_t)iCnt * 4u;
                    if (plen >= 12u + vb + ib) {
                        if (vb > MAX_GLSTREAM_STAGE_BYTES - totalVBytes ||
                            ib > MAX_GLSTREAM_STAGE_BYTES - totalIBytes) {
                            stagingOK = 0;
                            break;
                        }
                        totalVBytes += vb;
                        totalIBytes += ib;
                    }
                }
            }
            size_t padded = (size_t)((plen + 3u) & ~3u);
            if (padded > byteLen - scan) padded = byteLen - scan;
            scan += padded;
        }

        if (!stagingOK) {
            doDraw = 0;
        }

        if (doDraw && totalVBytes > 0) {
            if (totalVBytes > g->glsStageVCap) {
                size_t ncap = totalVBytes + (totalVBytes >> 1);
                if (ncap > MAX_GLSTREAM_STAGE_BYTES) ncap = MAX_GLSTREAM_STAGE_BYTES;
                uint8_t* nb = (uint8_t*)realloc(g->glsStageV, ncap);
                if (!nb) {
                    doDraw = 0;
                } else {
                    g->glsStageV = nb;
                    g->glsStageVCap = ncap;
                }
            }
            if (doDraw && totalIBytes > g->glsStageICap) {
                size_t ncap = totalIBytes + (totalIBytes >> 1);
                if (ncap > MAX_GLSTREAM_STAGE_BYTES) ncap = MAX_GLSTREAM_STAGE_BYTES;
                uint8_t* nb = (uint8_t*)realloc(g->glsStageI, ncap);
                if (!nb) {
                    doDraw = 0;
                } else {
                    g->glsStageI = nb;
                    g->glsStageICap = ncap;
                }
            }
            if (doDraw) {
                size_t vOff = 0, iOff = 0;
                scan = 0;
                while (scan + 8 <= byteLen) {
                    uint8_t op = base[scan];
                    uint32_t plen = rd_u32(base + scan + 4);
                    scan += 8;
                    if (plen > byteLen - scan) break;
                    if (op == GLOP_DRAW && plen >= 12) {
                        const uint8_t* p = base + scan;
                        uint32_t vCnt = rd_u32(p + 4);
                        uint32_t iCnt = rd_u32(p + 8);
                        if (vCnt > 0 && vCnt <= 262144 && iCnt <= 524288) {
                            size_t vb = (size_t)vCnt * 32u;
                            size_t ib = (size_t)iCnt * 4u;
                            if (plen >= 12u + vb + ib) {
                                memcpy(g->glsStageV + vOff, p + 12, vb);
                                vOff += vb;
                                if (iCnt > 0) {
                                    // Copy and validate every element index in one auto-vectorizable pass.
                                    const uint8_t* srcI = p + 12 + vb;
                                    uint32_t* dstI = (uint32_t*)(g->glsStageI + iOff);
                                    uint32_t maxIdx = 0;
                                    for (uint32_t k = 0; k < iCnt; k++) {
                                        uint32_t idx;
                                        memcpy(&idx, srcI + (size_t)k * 4u, 4);
                                        dstI[k] = idx;
                                        if (idx > maxIdx) maxIdx = idx;
                                    }
                                    if (maxIdx >= vCnt) {
                                        // Out-of-bounds element index: abort draw pass cleanly before GPU upload.
                                        doDraw = 0;
                                        break;
                                    }
                                    iOff += ib;
                                }
                            }
                        }
                    }
                    size_t padded = (size_t)((plen + 3u) & ~3u);
                    if (padded > byteLen - scan) padded = byteLen - scan;
                    scan += padded;
                }
            }

            if (doDraw) {
                glBindVertexArray(g->vaoGLS);
                glBindBuffer(GL_ARRAY_BUFFER, g->vboGLS);
                // Orphan + upload entire frame's vertices in a single non-stalling transfer.
                glBufferData(GL_ARRAY_BUFFER, (GLsizeiptr)totalVBytes, g->glsStageV, GL_STREAM_DRAW);
                if (totalIBytes > 0) {
                    glBindBuffer(GL_ELEMENT_ARRAY_BUFFER, g->eboGLS);
                    glBufferData(GL_ELEMENT_ARRAY_BUFFER, (GLsizeiptr)totalIBytes, g->glsStageI, GL_STREAM_DRAW);
                }
            }
        }

        if (doDraw) {
            // Disable 4x MSAA during Q3 replay (huge fillrate & memory-bandwidth win on Intel HD 4000!).
            glDisable(GL_MULTISAMPLE);
            glEnable(GL_SCISSOR_TEST);
            glScissor(vx, glY, vw, vh);
            glViewport(vx, glY, vw, vh);
            glBindVertexArray(g->vaoGLS);
            glFrontFace(GL_CCW);
        }
    }

    // Shadow state to skip redundant GL state & uniform changes (~90% reduction in Mesa state churn!)
    int      curScissorOn = 0;
    int      curScX = vx, curScY = glY, curScW = vw, curScH = vh;
    int      haveState = 0;
    GLSProg* curProg = NULL;
    float    sProj[16], sMV[16], sClipP[4];
    uint32_t sFlags = 0, sTexEnv0 = 0xFFFFFFFFu, sTexEnv1 = 0xFFFFFFFFu;
    uint32_t sBSrc = 0xFFFFFFFFu, sBDst = 0xFFFFFFFFu, sDFunc = 0xFFFFFFFFu, sAFunc = 0xFFFFFFFFu;
    float    sARef = -1.0f, sDNear = -1.0f, sDFar = -1.0f, sPFactor = 0.0f, sPUnits = 0.0f;
    GLuint   sHostTex0 = 0xFFFFFFFFu, sHostTex1 = 0xFFFFFFFFu;
    int      sTex0On = -1, sTex1On = -1, sClipOn = -1;

    uint32_t curBaseVert = 0;
    size_t   curIdxByteOff = 0;

    size_t pos = 0;
    while (pos + 8 <= byteLen) {
        uint8_t op = base[pos];
        uint32_t plen = rd_u32(base + pos + 4);
        pos += 8;
        if (plen > byteLen - pos) break;
        const uint8_t* p = base + pos;
        size_t padded = (size_t)((plen + 3u) & ~3u);
        if (padded > byteLen - pos) padded = byteLen - pos;
        pos += padded;

        switch (op) {
        case GLOP_TEX_IMAGE: {
            if (!doRes || plen < 16) break;
            uint32_t texID = rd_u32(p + 0);
            int32_t level  = rd_i32(p + 4);
            int32_t w      = rd_i32(p + 8);
            int32_t h      = rd_i32(p + 12);
            if (texID == 0 || w <= 0 || h <= 0 || w > 4096 || h > 4096 || level < 0 || level > 12) break;
            size_t need = (size_t)w * (size_t)h * 4u;
            if (plen < 16u + need) break;
            GLStreamTexSlot* slot = gls_find_or_create_slot(g, texID, 1);
            if (!slot) break;
            // Account for full mipchain upper bound (~4/3 of level 0) and enforce per-compositor VRAM cap.
            size_t newTexBytes = slot->vramBytes;
            if (level == 0) {
                newTexBytes = need + (need / 3u);
            } else if (newTexBytes < need) {
                newTexBytes = need;
            }
            size_t baseVRAM = (g->glsVRAMBytes >= slot->vramBytes) ? (g->glsVRAMBytes - slot->vramBytes) : 0;
            if (newTexBytes > MAX_GLSTREAM_VRAM || baseVRAM > MAX_GLSTREAM_VRAM - newTexBytes) {
                break;
            }
            slot->vramBytes = newTexBytes;
            g->glsVRAMBytes = baseVRAM + newTexBytes;
            GLuint ht = slot->hostTex;
            glActiveTexture(GL_TEXTURE0);
            glBindTexture(GL_TEXTURE_2D, ht);
            sHostTex0 = ht;
            glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
            glTexImage2D(GL_TEXTURE_2D, level, GL_RGBA8, w, h, 0, GL_RGBA, GL_UNSIGNED_BYTE, p + 16);
            break;
        }
        case GLOP_TEX_SUBIMAGE: {
            if (!doRes || plen < 24) break;
            uint32_t texID = rd_u32(p + 0);
            int32_t level  = rd_i32(p + 4);
            int32_t x      = rd_i32(p + 8);
            int32_t y      = rd_i32(p + 12);
            int32_t w      = rd_i32(p + 16);
            int32_t h      = rd_i32(p + 20);
            if (texID == 0 || w <= 0 || h <= 0 || w > 4096 || h > 4096 || x < 0 || y < 0 || level < 0 || level > 12) break;
            size_t need = (size_t)w * (size_t)h * 4u;
            if (plen < 24u + need) break;
            GLStreamTexSlot* slot = gls_find_or_create_slot(g, texID, 0);
            if (!slot) break;
            GLuint ht = slot->hostTex;
            glActiveTexture(GL_TEXTURE0);
            glBindTexture(GL_TEXTURE_2D, ht);
            sHostTex0 = ht;
            glPixelStorei(GL_UNPACK_ALIGNMENT, 4);
            glTexSubImage2D(GL_TEXTURE_2D, level, x, y, w, h, GL_RGBA, GL_UNSIGNED_BYTE, p + 24);
            break;
        }
        case GLOP_TEX_PARAM: {
            if (!doRes || plen < 20) break;
            uint32_t texID  = rd_u32(p + 0);
            uint32_t minF   = rd_u32(p + 4);
            uint32_t magF   = rd_u32(p + 8);
            uint32_t wrapS  = rd_u32(p + 12);
            uint32_t wrapT  = rd_u32(p + 16);
            if (texID == 0) break;
            GLStreamTexSlot* slot = gls_find_or_create_slot(g, texID, 1);
            if (!slot) break;
            GLuint ht = slot->hostTex;
            glActiveTexture(GL_TEXTURE0);
            glBindTexture(GL_TEXTURE_2D, ht);
            sHostTex0 = ht;
            glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, (GLint)sanitize_filter(minF, 1));
            glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, (GLint)sanitize_filter(magF, 0));
            glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, (GLint)sanitize_wrap(wrapS));
            glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, (GLint)sanitize_wrap(wrapT));
            break;
        }
        case GLOP_DELETE_TEX: {
            if (!doRes || plen < 4) break;
            uint32_t cnt = rd_u32(p + 0);
            if (cnt > (plen - 4u) / 4u) cnt = (plen - 4u) / 4u;
            for (uint32_t i = 0; i < cnt; i++) {
                gls_delete_tex(g, rd_u32(p + 4 + i * 4));
            }
            sHostTex0 = 0xFFFFFFFFu;
            sHostTex1 = 0xFFFFFFFFu;
            break;
        }
        case GLOP_VIEWPORT: {
            if (!doDraw || plen < 16) break;
            int32_t gx = rd_i32(p + 0), gy = rd_i32(p + 4), gw = rd_i32(p + 8), gh = rd_i32(p + 12);
            int rx = vx + clamp_scaled_i32(gx, scaleX);
            int ry = glY + clamp_scaled_i32(gy, scaleY);
            int rw = clamp_scaled_i32(gw, scaleX);
            int rh = clamp_scaled_i32(gh, scaleY);
            if (rw < 1) rw = 1;
            if (rh < 1) rh = 1;
            glViewport(rx, ry, rw, rh);
            break;
        }
        case GLOP_SCISSOR: {
            if (!doDraw || plen < 16) break;
            int32_t gx = rd_i32(p + 0), gy = rd_i32(p + 4), gw = rd_i32(p + 8), gh = rd_i32(p + 12);
            int rx0 = vx + clamp_scaled_i32(gx, scaleX);
            int ry0 = glY + clamp_scaled_i32(gy, scaleY);
            int rx1 = rx0 + clamp_scaled_i32(gw, scaleX);
            int ry1 = ry0 + clamp_scaled_i32(gh, scaleY);
            if (rx0 < vx) rx0 = vx;
            if (ry0 < glY) ry0 = glY;
            if (rx1 > vx + vw) rx1 = vx + vw;
            if (ry1 > glY + vh) ry1 = glY + vh;
            curScX = rx0;
            curScY = ry0;
            curScW = (rx1 > rx0) ? (rx1 - rx0) : 0;
            curScH = (ry1 > ry0) ? (ry1 - ry0) : 0;
            if (curScissorOn) {
                glScissor(curScX, curScY, curScW, curScH);
            }
            break;
        }
        case GLOP_CLEAR: {
            if (!doDraw || plen < 28) break;
            uint32_t mask = rd_u32(p + 0);
            float r = rd_f32(p + 4), gc = rd_f32(p + 8), b = rd_f32(p + 12), a = rd_f32(p + 16);
            float d = rd_f32(p + 20);
            int32_t st = rd_i32(p + 24);
            GLbitfield glMask = 0;
            if (mask & 1) glMask |= GL_COLOR_BUFFER_BIT;
            if (mask & 2) glMask |= GL_DEPTH_BUFFER_BIT;
            if (mask & 4) glMask |= GL_STENCIL_BUFFER_BIT;
            if (glMask) {
                glColorMask(GL_TRUE, GL_TRUE, GL_TRUE, GL_TRUE);
                glDepthMask(GL_TRUE);
                sFlags |= (1u << 9) | (0xFu << 12);
                glClearColor(r, gc, b, a);
                glClearDepth((GLclampd)d);
                glClearStencil(st);
                glClear(glMask);
            }
            break;
        }
        case GLOP_STATE: {
            if (!doDraw || plen < 200) break;
            float proj[16], mv[16], clipP[4];
            memcpy(proj, p + 0, 64);
            memcpy(mv, p + 64, 64);
            memcpy(clipP, p + 128, 16);
            uint32_t fl      = rd_u32(p + 144);
            uint32_t tex0    = rd_u32(p + 148);
            uint32_t tex1    = rd_u32(p + 152);
            uint32_t texEnv0 = rd_u32(p + 156);
            uint32_t texEnv1 = rd_u32(p + 160);
            uint32_t bSrc    = rd_u32(p + 164);
            uint32_t bDst    = rd_u32(p + 168);
            uint32_t dFunc   = rd_u32(p + 172);
            uint32_t aFunc   = rd_u32(p + 176);
            float aRef       = rd_f32(p + 180);
            float dNear      = rd_f32(p + 184);
            float dFar       = rd_f32(p + 188);
            float pFactor    = rd_f32(p + 192);
            float pUnits     = rd_f32(p + 196);

            int alphaActive = ((fl & (1u << 5)) != 0) && (aFunc != 0);
            GLSProg* wantProg = alphaActive ? &g->glsAlpha : &g->glsOpaque;
            int progSwitched = (curProg != wantProg);
            if (progSwitched) {
                curProg = wantProg;
                glUseProgram(curProg->prog);
            }

            if (!haveState || progSwitched || memcmp(sProj, proj, 64) != 0) {
                memcpy(sProj, proj, 64);
                glUniformMatrix4fv(curProg->locProj, 1, GL_FALSE, proj);
            }
            if (!haveState || progSwitched || memcmp(sMV, mv, 64) != 0) {
                memcpy(sMV, mv, 64);
                glUniformMatrix4fv(curProg->locMV, 1, GL_FALSE, mv);
            }

            int clipOn = (fl & (1u << 6)) != 0;
            if (!haveState || progSwitched || sClipOn != clipOn) {
                glUniform1i(curProg->locClipOn, clipOn);
            }
            if (!haveState || sClipOn != clipOn) {
                sClipOn = clipOn;
                if (clipOn) glEnable(GL_CLIP_DISTANCE0); else glDisable(GL_CLIP_DISTANCE0);
            }
            if (clipOn && (!haveState || progSwitched || memcmp(sClipP, clipP, 16) != 0)) {
                memcpy(sClipP, clipP, 16);
                glUniform4fv(curProg->locClipPlane, 1, clipP);
            }

            int t0On = (fl & (1u << 7)) != 0;
            int t1On = (fl & (1u << 8)) != 0;
            if (!haveState || progSwitched || sTex0On != t0On) {
                sTex0On = t0On;
                glUniform1i(curProg->locTex0On, t0On);
            }
            if (!haveState || progSwitched || sTex1On != t1On) {
                sTex1On = t1On;
                glUniform1i(curProg->locTex1On, t1On);
            }
            if (t0On && (!haveState || progSwitched || sTexEnv0 != texEnv0)) {
                sTexEnv0 = texEnv0;
                glUniform1i(curProg->locTexEnv0, (GLint)texEnv0);
            }
            if (t1On && (!haveState || progSwitched || sTexEnv1 != texEnv1)) {
                sTexEnv1 = texEnv1;
                glUniform1i(curProg->locTexEnv1, (GLint)texEnv1);
            }
            if (alphaActive) {
                if (!haveState || progSwitched || sAFunc != aFunc) {
                    sAFunc = aFunc;
                    glUniform1i(curProg->locAlphaFunc, (GLint)aFunc);
                }
                if (!haveState || progSwitched || sARef != aRef) {
                    sARef = aRef;
                    glUniform1f(curProg->locAlphaRef, aRef);
                }
            }

            if (t0On) {
                GLuint ht0 = gls_lookup_tex_for_draw(g, tex0);
                if (ht0 != sHostTex0) {
                    sHostTex0 = ht0;
                    glActiveTexture(GL_TEXTURE0);
                    glBindTexture(GL_TEXTURE_2D, ht0);
                }
            }
            if (t1On) {
                GLuint ht1 = gls_lookup_tex_for_draw(g, tex1);
                if (ht1 != sHostTex1) {
                    sHostTex1 = ht1;
                    glActiveTexture(GL_TEXTURE1);
                    glBindTexture(GL_TEXTURE_2D, ht1);
                    glActiveTexture(GL_TEXTURE0);
                }
            }

            uint32_t diff = haveState ? (fl ^ sFlags) : 0xFFFFFFFFu;
            if (diff & (1u << 0)) {
                if (fl & (1u << 0)) glEnable(GL_BLEND); else glDisable(GL_BLEND);
            }
            if ((fl & (1u << 0)) && (!haveState || sBSrc != bSrc || sBDst != bDst)) {
                sBSrc = bSrc; sBDst = bDst;
                glBlendFunc(sanitize_blend(bSrc), sanitize_blend(bDst));
            }
            if (diff & (1u << 1)) {
                if (fl & (1u << 1)) glEnable(GL_DEPTH_TEST); else glDisable(GL_DEPTH_TEST);
            }
            if (!haveState || sDFunc != dFunc) {
                sDFunc = dFunc;
                glDepthFunc(sanitize_depth_func(dFunc));
            }
            if (diff & (1u << 9)) {
                glDepthMask((fl & (1u << 9)) ? GL_TRUE : GL_FALSE);
            }
            if (!haveState || sDNear != dNear || sDFar != dFar) {
                sDNear = dNear; sDFar = dFar;
                glDepthRange((GLclampd)dNear, (GLclampd)dFar);
            }
            if (diff & ((1u << 2) | (1u << 10))) {
                if (fl & (1u << 2)) {
                    glEnable(GL_CULL_FACE);
                    glCullFace((fl & (1u << 10)) ? GL_FRONT : GL_BACK);
                } else {
                    glDisable(GL_CULL_FACE);
                }
            }
            if (diff & (1u << 3)) {
                curScissorOn = (fl & (1u << 3)) != 0;
                if (curScissorOn) {
                    glScissor(curScX, curScY, curScW, curScH);
                } else {
                    glScissor(vx, glY, vw, vh);
                }
            }
            if (diff & (1u << 4)) {
                if (fl & (1u << 4)) glEnable(GL_POLYGON_OFFSET_FILL); else glDisable(GL_POLYGON_OFFSET_FILL);
            }
            if ((fl & (1u << 4)) && (!haveState || sPFactor != pFactor || sPUnits != pUnits)) {
                sPFactor = pFactor; sPUnits = pUnits;
                glPolygonOffset(pFactor, pUnits);
            }
            if (diff & (1u << 11)) {
                glPolygonMode(GL_FRONT_AND_BACK, (fl & (1u << 11)) ? GL_LINE : GL_FILL);
            }
            if (diff & (0xFu << 12)) {
                glColorMask(
                    (fl & (1u << 12)) ? GL_TRUE : GL_FALSE,
                    (fl & (1u << 13)) ? GL_TRUE : GL_FALSE,
                    (fl & (1u << 14)) ? GL_TRUE : GL_FALSE,
                    (fl & (1u << 15)) ? GL_TRUE : GL_FALSE
                );
            }
            sFlags = fl;
            haveState = 1;
            break;
        }
        case GLOP_DRAW: {
            if (!doDraw || plen < 12) break;
            uint32_t prim  = rd_u32(p + 0);
            uint32_t vCnt  = rd_u32(p + 4);
            uint32_t iCnt  = rd_u32(p + 8);
            if (vCnt == 0 || vCnt > 262144 || iCnt > 524288) break;
            size_t vBytes = (size_t)vCnt * 32u;
            size_t iBytes = (size_t)iCnt * 4u;
            if (plen < 12u + vBytes + iBytes) break;

            if (haveState && curProg != NULL) {
                GLenum glPrim = GL_TRIANGLES;
                switch (prim) {
                    case 0: glPrim = GL_TRIANGLES; break;
                    case 1: glPrim = GL_TRIANGLE_STRIP; break;
                    case 2: glPrim = GL_TRIANGLE_FAN; break;
                    case 3: glPrim = GL_LINES; break;
                    case 4: glPrim = GL_LINE_STRIP; break;
                    case 5: glPrim = GL_POINTS; break;
                    default: glPrim = GL_TRIANGLES; break;
                }

                if (iCnt > 0) {
                    glDrawElementsBaseVertex(glPrim, (GLsizei)iCnt, GL_UNSIGNED_INT, (const void*)(uintptr_t)curIdxByteOff, (GLint)curBaseVert);
                } else {
                    glDrawArrays(glPrim, (GLint)curBaseVert, (GLsizei)vCnt);
                }
            }
            if (iCnt > 0) {
                curIdxByteOff += iBytes;
            }
            curBaseVert += vCnt;
            break;
        }
        default:
            break;
        }
    }

    if (doDraw) {
        // Restore clean OpenGL state for Binned chrome & DevTools overlays.
        glBindVertexArray(0);
        glUseProgram(0);
        glActiveTexture(GL_TEXTURE1);
        glBindTexture(GL_TEXTURE_2D, 0);
        glActiveTexture(GL_TEXTURE0);
        glBindTexture(GL_TEXTURE_2D, 0);
        glColorMask(GL_TRUE, GL_TRUE, GL_TRUE, GL_TRUE);
        glDepthMask(GL_TRUE);
        glDepthRange(0.0, 1.0);
        glPolygonMode(GL_FRONT_AND_BACK, GL_FILL);
        glDisable(GL_POLYGON_OFFSET_FILL);
        glDisable(GL_CLIP_DISTANCE0);
        glDisable(GL_CULL_FACE);
        glDisable(GL_DEPTH_TEST);
        glDisable(GL_BLEND);
        glDisable(GL_SCISSOR_TEST);
        glEnable(GL_MULTISAMPLE);
        glViewport(0, 0, winW, winH);
    }
}

int glcomp_read_pixels(int w, int h, void* outRGBA) {
    if (!outRGBA || w <= 0 || h <= 0) return -1;
    unsigned char* tmp = (unsigned char*)malloc((size_t)w * (size_t)h * 4);
    if (!tmp) return -1;
    glPixelStorei(GL_PACK_ALIGNMENT, 4);
    glReadPixels(0, 0, w, h, GL_RGBA, GL_UNSIGNED_BYTE, tmp);
    // Flip vertically from OpenGL bottom-left to PNG top-left.
    size_t rowBytes = (size_t)w * 4;
    unsigned char* dst = (unsigned char*)outRGBA;
    for (int y = 0; y < h; y++) {
        memcpy(dst + (size_t)y * rowBytes, tmp + (size_t)(h - 1 - y) * rowBytes, rowBytes);
    }
    free(tmp);
    return 0;
}
