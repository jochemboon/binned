/*
 * Binned MicroVM PID 1 bootstrap + virtio-serial/ivshmem transport for genuine ioquake3.
 * Boots straight as /init inside QEMU KVM, extracts embedded official Q3A Demo pak0.pk3
 * and compiled ioquake3 QVMs (pak1_binq3.pk3), and launches ioquake3's main().
 */

#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <glob.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/mount.h>
#include <sys/reboot.h>
#include <sys/stat.h>
#include <sys/utsname.h>
#include <unistd.h>

#include "binned_proto.h"

// Embedded official 1999 Quake III Arena Demo pak0.pk3 & compiled ioquake3 QVM pak1_binq3.pk3
extern const uint8_t _binary_pak0_pk3_start[];
extern const uint8_t _binary_pak0_pk3_end[];
extern const uint8_t _binary_pak1_pk3_start[];
extern const uint8_t _binary_pak1_pk3_end[];

// ioquake3 entry point (sys_main.c compiled with -Dmain=ioq3_main)
extern int ioq3_main(int argc, char** argv);

uint8_t*     g_binned_shm = NULL;
int          g_binned_width = 1120;
int          g_binned_height = 680;
volatile int g_binned_shutdown = 0;

static int             g_ctl_fd = -1;
static pthread_mutex_t g_ctl_wmu = PTHREAD_MUTEX_INITIALIZER;

#define INPUT_RING_CAP 512
static BinnedInputEvent g_ring[INPUT_RING_CAP];
static uint32_t         g_ring_head = 0;
static uint32_t         g_ring_tail = 0;
static pthread_mutex_t  g_ring_mu = PTHREAD_MUTEX_INITIALIZER;

static int write_all(int fd, const void* buf, size_t n) {
    const uint8_t* p = (const uint8_t*)buf;
    while (n > 0) {
        ssize_t w = write(fd, p, n);
        if (w < 0) {
            if (errno == EINTR) continue;
            return -1;
        }
        if (w == 0) return -1;
        p += (size_t)w;
        n -= (size_t)w;
    }
    return 0;
}

static int read_all(int fd, void* buf, size_t n) {
    uint8_t* p = (uint8_t*)buf;
    while (n > 0) {
        ssize_t r = read(fd, p, n);
        if (r < 0) {
            if (errno == EINTR) continue;
            return -1;
        }
        if (r == 0) return -1;
        p += (size_t)r;
        n -= (size_t)r;
    }
    return 0;
}

int Binned_SendFrame(uint8_t msgType, const void* payload, uint32_t len) {
    if (g_ctl_fd < 0) return -1;
    pthread_mutex_lock(&g_ctl_wmu);
    int rc = 0;
    if (len <= 512) {
        uint8_t buf[5 + 512];
        buf[0] = msgType;
        memcpy(buf + 1, &len, 4);
        if (len > 0 && payload) memcpy(buf + 5, payload, len);
        rc = write_all(g_ctl_fd, buf, 5u + len);
    } else {
        uint8_t hdr[5];
        hdr[0] = msgType;
        memcpy(hdr + 1, &len, 4);
        rc = write_all(g_ctl_fd, hdr, 5);
        if (rc == 0 && len > 0 && payload) {
            rc = write_all(g_ctl_fd, payload, len);
        }
    }
    pthread_mutex_unlock(&g_ctl_wmu);
    return rc;
}

void Binned_SetTitle(const char* title) {
    if (!title) return;
    Binned_SendFrame(BINNED_MSG_SET_TITLE, title, (uint32_t)strlen(title));
}

void Binned_Log(const char* msg) {
    if (!msg) return;
    size_t n = strlen(msg);
    while (n > 0 && (msg[n - 1] == '\n' || msg[n - 1] == '\r')) n--;
    if (n == 0) return;
    if (n > 480) n = 480;
    Binned_SendFrame(BINNED_MSG_LOG, msg, (uint32_t)n);
}

void Binned_SetMouseLock(int locked) {
    uint8_t b = locked ? 1 : 0;
    Binned_SendFrame(BINNED_MSG_MOUSE_LOCK, &b, 1);
}

void Binned_Navigate(const char* url) {
    if (!url) return;
    Binned_SendFrame(BINNED_MSG_NAVIGATE, url, (uint32_t)strlen(url));
}

void Binned_PushInput(const BinnedInputEvent* ev) {
    pthread_mutex_lock(&g_ring_mu);
    uint32_t next = (g_ring_head + 1u) % INPUT_RING_CAP;
    if (next == g_ring_tail) {
        // Evict oldest if full
        g_ring_tail = (g_ring_tail + 1u) % INPUT_RING_CAP;
    }
    g_ring[g_ring_head] = *ev;
    g_ring_head = next;
    pthread_mutex_unlock(&g_ring_mu);
}

int Binned_PopInput(BinnedInputEvent* out) {
    pthread_mutex_lock(&g_ring_mu);
    if (g_ring_tail == g_ring_head) {
        pthread_mutex_unlock(&g_ring_mu);
        return 0;
    }
    *out = g_ring[g_ring_tail];
    g_ring_tail = (g_ring_tail + 1u) % INPUT_RING_CAP;
    pthread_mutex_unlock(&g_ring_mu);
    return 1;
}

static void* ctl_reader_thread(void* arg) {
    (void)arg;
    uint8_t hdr[5];
    uint8_t smallBuf[4096];
    while (!g_binned_shutdown) {
        if (read_all(g_ctl_fd, hdr, 5) != 0) {
            g_binned_shutdown = 1;
            break;
        }
        uint8_t type = hdr[0];
        uint32_t n = 0;
        memcpy(&n, hdr + 1, 4);
        uint8_t* payload = smallBuf;
        uint8_t* heapBuf = NULL;
        if (n > sizeof(smallBuf)) {
            if (n > 8u * 1024u * 1024u) {
                g_binned_shutdown = 1;
                break;
            }
            heapBuf = (uint8_t*)malloc(n);
            if (!heapBuf) {
                g_binned_shutdown = 1;
                break;
            }
            payload = heapBuf;
        }
        if (n > 0 && read_all(g_ctl_fd, payload, n) != 0) {
            free(heapBuf);
            g_binned_shutdown = 1;
            break;
        }

        BinnedInputEvent ev;
        memset(&ev, 0, sizeof(ev));
        ev.type = type;
        if (type == BINNED_MSG_MOUSE_MOVE && n >= 9) {
            memcpy(&ev.x, payload + 0, 4);
            memcpy(&ev.y, payload + 4, 4);
            ev.button = payload[8];
            Binned_PushInput(&ev);
        } else if (type == BINNED_MSG_MOUSE_BUTTON && n >= 10) {
            memcpy(&ev.x, payload + 0, 4);
            memcpy(&ev.y, payload + 4, 4);
            ev.button = payload[8];
            ev.down = payload[9];
            Binned_PushInput(&ev);
        } else if (type == BINNED_MSG_KEY && n >= 10) {
            memcpy(&ev.keycode, payload + 0, 4);
            memcpy(&ev.rune, payload + 4, 4);
            ev.down = payload[8];
            ev.mods = payload[9];
            Binned_PushInput(&ev);
        } else if (type == BINNED_MSG_RESIZE && n >= 8) {
            uint32_t w = 0, h = 0;
            memcpy(&w, payload + 0, 4);
            memcpy(&h, payload + 4, 4);
            ev.x = (int32_t)w;
            ev.y = (int32_t)h;
            Binned_PushInput(&ev);
        } else if (type == BINNED_MSG_SHUTDOWN) {
            g_binned_shutdown = 1;
        }
        free(heapBuf);
    }
    return NULL;
}

static uint8_t* map_ivshmem(void) {
    glob_t g;
    memset(&g, 0, sizeof(g));
    if (glob("/sys/bus/pci/devices/*", 0, NULL, &g) != 0) return NULL;
    uint8_t* mapped = NULL;
    for (size_t i = 0; i < g.gl_pathc; i++) {
        char path[512], vendor[32] = {0}, device[32] = {0};
        snprintf(path, sizeof(path), "%s/vendor", g.gl_pathv[i]);
        int fd = open(path, O_RDONLY);
        if (fd < 0) continue;
        ssize_t r = read(fd, vendor, sizeof(vendor) - 1);
        close(fd);
        if (r <= 0 || strncmp(vendor, "0x1af4", 6) != 0) continue;

        snprintf(path, sizeof(path), "%s/device", g.gl_pathv[i]);
        fd = open(path, O_RDONLY);
        if (fd < 0) continue;
        r = read(fd, device, sizeof(device) - 1);
        close(fd);
        if (r <= 0 || strncmp(device, "0x1110", 6) != 0) continue;

        snprintf(path, sizeof(path), "%s/enable", g.gl_pathv[i]);
        fd = open(path, O_WRONLY);
        if (fd >= 0) { (void)write(fd, "1", 1); close(fd); }

        snprintf(path, sizeof(path), "%s/resource2", g.gl_pathv[i]);
        fd = open(path, O_RDWR);
        if (fd < 0) continue;
        void* p = mmap(NULL, BINNED_SHM_TOTAL_SIZE, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
        close(fd);
        if (p != MAP_FAILED) {
            mapped = (uint8_t*)p;
            break;
        }
    }
    globfree(&g);
    return mapped;
}

static int open_virtio_serial(void) {
    for (int i = 0; i < 100; i++) {
        int fd = open("/dev/vport0p1", O_RDWR);
        if (fd >= 0) return fd;
        usleep(10000);
    }
    return -1;
}

static int write_file_bytes(const char* path, const uint8_t* data, size_t len) {
    int fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, 0644);
    if (fd < 0) return -1;
    int rc = write_all(fd, data, len);
    close(fd);
    return rc;
}

static void binned_poweroff(void) {
    if (getpid() == 1) {
        sync();
        reboot(RB_POWER_OFF);
    }
}

// Console hooks for ioquake3 (replaces con_passive.c so engine logs go to Binned DevTools!)
void CON_Shutdown(void) {}
void CON_Init(void) {}
char* CON_Input(void) { return NULL; }
void CON_Print(const char* msg) {
    static int logCount = 0;
    if (!msg || !msg[0]) return;
    // Keep DevTools console informative without flooding every frame
    if (logCount < 200 || strstr(msg, "ERROR") || strstr(msg, "WARNING") || strstr(msg, "Error") || strstr(msg, "map") || strstr(msg, "pak")) {
        Binned_Log(msg);
        logCount++;
    }
}

// Null DMA / OpenAL stubs (audio handled cleanly as silent in NIC-less MicroVM)
int SNDDMA_Init(void) { return 0; }
int SNDDMA_GetDMAPos(void) { return 0; }
void SNDDMA_Shutdown(void) {}
void SNDDMA_Submit(void) {}
void SNDDMA_BeginPainting(void) {}
int S_AL_Init(void* si) { (void)si; return 0; }

int main(int argc, char** argv) {
    (void)argc; (void)argv;
    atexit(binned_poweroff);

    if (getpid() == 1) {
        mkdir("/proc", 0755);
        mkdir("/sys", 0755);
        mkdir("/dev", 0755);
        mkdir("/tmp", 01777);
        mount("proc", "/proc", "proc", 0, "");
        mount("sysfs", "/sys", "sysfs", 0, "");
        mount("devtmpfs", "/dev", "devtmpfs", 0, "");
        setenv("HOME", "/tmp/q3", 1);
        setenv("PATH", "/bin:/usr/bin", 1);
    }

    g_binned_shm = map_ivshmem();
    g_ctl_fd = open_virtio_serial();
    if (!g_binned_shm || g_ctl_fd < 0) {
        return 1;
    }

    // 1. Send MsgReady
    struct utsname un;
    memset(&un, 0, sizeof(un));
    uname(&un);
    const char* rel = un.release[0] ? un.release : "linux";
    uint8_t readyBuf[4 + 128];
    uint32_t pid = (uint32_t)getpid();
    size_t relLen = strlen(rel);
    if (relLen > 120) relLen = 120;
    memcpy(readyBuf, &pid, 4);
    memcpy(readyBuf + 4, rel, relLen);
    Binned_SendFrame(BINNED_MSG_READY, readyBuf, (uint32_t)(4 + relLen));

    // 2. Wait for MsgHello (viewport Width x Height + URL)
    uint8_t hdr[5];
    if (read_all(g_ctl_fd, hdr, 5) != 0 || hdr[0] != BINNED_MSG_HELLO) {
        return 1;
    }
    uint32_t hlen = 0;
    memcpy(&hlen, hdr + 1, 4);
    uint8_t helloBuf[1024];
    if (hlen < 8 || hlen > sizeof(helloBuf)) return 1;
    if (read_all(g_ctl_fd, helloBuf, hlen) != 0) return 1;
    uint32_t hw = 0, hh = 0;
    memcpy(&hw, helloBuf + 0, 4);
    memcpy(&hh, helloBuf + 4, 4);
    if (hw >= 480 && hw <= 2560) g_binned_width = (int)hw;
    if (hh >= 300 && hh <= 1440) g_binned_height = (int)hh;

    // 3. Start async virtio-serial input reader thread
    pthread_t rtid;
    pthread_create(&rtid, NULL, ctl_reader_thread, NULL);
    pthread_detach(rtid);

    Binned_SetTitle("Quake III Arena (ioquake3) — MicroVM Hardware OpenGL");
    Binned_Log("Extracting official 1999 Q3A Demo pak0.pk3 + ioquake3 QVMs to /tmp/q3/baseq3...");

    // 4. Materialize embedded pak0.pk3 & pak1_binq3.pk3 into tmpfs
    mkdir("/tmp/q3", 0755);
    mkdir("/tmp/q3/baseq3", 0755);
    size_t pak0Len = (size_t)(_binary_pak0_pk3_end - _binary_pak0_pk3_start);
    size_t pak1Len = (size_t)(_binary_pak1_pk3_end - _binary_pak1_pk3_start);
    if (write_file_bytes("/tmp/q3/baseq3/pak0.pk3", _binary_pak0_pk3_start, pak0Len) != 0) {
        Binned_Log("ERROR: failed writing pak0.pk3");
        return 1;
    }
    if (write_file_bytes("/tmp/q3/baseq3/pak1_binq3.pk3", _binary_pak1_pk3_start, pak1Len) != 0) {
        Binned_Log("ERROR: failed writing pak1_binq3.pk3");
        return 1;
    }
    static const char kAutoexec[] =
        "set sv_pure 0\n"
        "set vm_cgame 2\n"
        "set vm_game 2\n"
        "set vm_ui 2\n"
        "set r_fullscreen 0\n"
        "set r_picmip 0\n"
        "set r_texturebits 32\n"
        "set r_colorbits 32\n"
        "set r_depthbits 24\n"
        "set r_stencilbits 0\n"
        "set r_overBrightBits 0\n"
        "set r_mapOverBrightBits 2\n"
        "set r_ignorehwgamma 1\n"
        "set r_ext_compressed_textures 0\n"
        "set com_maxfps 125\n"
        "set cg_autoswitch 0\n"
        "set cg_drawFPS 1\n"
        "set sensitivity 3.0\n"
        "set name \"Binned\"\n"
        "set model \"sarge\"\n"
        "set headmodel \"sarge\"\n"
        "set bot_enable 1\n";
    (void)write_file_bytes("/tmp/q3/baseq3/autoexec.cfg", (const uint8_t*)kAutoexec, sizeof(kAutoexec) - 1);
    chdir("/tmp/q3");

    char wStr[16], hStr[16];
    snprintf(wStr, sizeof(wStr), "%d", g_binned_width);
    snprintf(hStr, sizeof(hStr), "%d", g_binned_height);

    char* q3argv[] = {
        "ioquake3",
        "+set", "com_basegame", "baseq3",
        "+set", "fs_basepath", "/tmp/q3",
        "+set", "fs_homepath", "/tmp/q3",
        "+set", "com_hunkmegs", "128",
        "+set", "com_zonemegs", "24",
        "+set", "r_mode", "-1",
        "+set", "r_customwidth", wStr,
        "+set", "r_customheight", hStr,
        "+set", "r_overBrightBits", "0",
        "+set", "r_ignorehwgamma", "1",
        "+set", "s_initsound", "0",
        "+set", "net_enabled", "0",
        "+map", "q3dm17",
        "+addbot", "sarge", "2",
        "+addbot", "visor", "2",
        "+addbot", "grunt", "2",
        NULL
    };
    int q3argc = (int)(sizeof(q3argv) / sizeof(q3argv[0])) - 1;
    return ioq3_main(q3argc, q3argv);
}
