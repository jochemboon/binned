#ifndef BINNED_PROTO_H
#define BINNED_PROTO_H

#include <stdint.h>
#include <stddef.h>

// Shared-memory geometry matching pkg/proto/proto.go
#define BINNED_SHM_TOTAL_SIZE        (64u * 1024u * 1024u)
#define BINNED_SHM_GL_CONSUMED_OFF   40u
#define BINNED_SHM_GL_SLOT_COUNT     2u
#define BINNED_SHM_GL_SLOT_SIZE      (8u * 1024u * 1024u)
#define BINNED_SHM_GL_SLOT0_OFF      (48u * 1024u * 1024u)
#define BINNED_SHM_GL_SLOT1_OFF      (56u * 1024u * 1024u)

// Control protocol message types matching pkg/proto/proto.go
enum {
    BINNED_MSG_HELLO        = 1,
    BINNED_MSG_MOUSE_MOVE   = 2,
    BINNED_MSG_MOUSE_BUTTON = 3,
    BINNED_MSG_KEY          = 4,
    BINNED_MSG_RESIZE       = 5,
    BINNED_MSG_FETCH_RESP   = 6,
    BINNED_MSG_SHUTDOWN     = 7,

    BINNED_MSG_READY        = 101,
    BINNED_MSG_PRESENT      = 102,
    BINNED_MSG_SET_TITLE    = 103,
    BINNED_MSG_NAVIGATE     = 104,
    BINNED_MSG_FETCH_REQ    = 105,
    BINNED_MSG_LOG          = 106,
    BINNED_MSG_MOUSE_LOCK   = 109,
    BINNED_MSG_GL_SUBMIT    = 110,
};

#define BINNED_GL_SUBMIT_RESOURCE (1u << 0)
#define BINNED_GL_SUBMIT_FRAME    (1u << 1)

// GL stream opcodes matching cmd/binbrowse/gl_compositor.c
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
    uint8_t  type;
    int32_t  x;
    int32_t  y;
    uint32_t keycode;
    uint32_t rune;
    uint8_t  button;
    uint8_t  down;
    uint8_t  mods;
} BinnedInputEvent;

// Transport functions implemented in binned_main.c
extern uint8_t* g_binned_shm;
extern int      g_binned_width;
extern int      g_binned_height;
extern volatile int g_binned_shutdown;

int  Binned_SendFrame(uint8_t msgType, const void* payload, uint32_t len);
void Binned_SetTitle(const char* title);
void Binned_Log(const char* msg);
void Binned_SetMouseLock(int locked);
void Binned_Navigate(const char* url);

// Input ring buffer (producer in binned_main.c reader thread, consumer in binned_input.c)
void Binned_PushInput(const BinnedInputEvent* ev);
int  Binned_PopInput(BinnedInputEvent* out);

#endif
