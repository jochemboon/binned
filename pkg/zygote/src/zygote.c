/*
 * Binned Zygote MicroVM PID 1 loader (~66 KB static musl ELF).
 *
 * Snapshot-friendly lifecycle:
 *  1. Boots once in a template MicroVM (no ivshmem attached yet), mounts /proc /sys /dev /tmp,
 *     opens /dev/vport0p1, sends MsgZygoteReady, and blocks on read(ctl_fd).
 *  2. Host saves a QEMU x-ignore-shared snapshot (ram + 350 KB vmstate) and kills template VM.
 *  3. For every webpage load, host restores a brand-new CoW MicroVM (share=off MAP_PRIVATE RAM!)
 *     in ~55ms, hotplugs a fresh ivshmem-plain device, copies the ELF into ivshmem, and sends
 *     MsgExecChunk.
 *  4. Zygote triggers PCI rescan if needed, maps ivshmem, writes the ELF to an anonymous memfd,
 *     closes shm_fd & ctl_fd, and calls execve("/proc/self/fd/<mfd>") as PID 1 in-place!
 */

#define _GNU_SOURCE
#include <arpa/inet.h>
#include <errno.h>
#include <fcntl.h>
#include <glob.h>
#include <net/if.h>
#include <netinet/in.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <sys/mount.h>
#include <sys/prctl.h>
#include <sys/reboot.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/utsname.h>
#include <unistd.h>

#define SHM_TOTAL_SIZE   (64u * 1024u * 1024u)
#define SHM_EXEC_OFFSET  4096u

#define MSG_SHUTDOWN     7
#define MSG_EXEC_CHUNK   8
#define MSG_ZYGOTE_READY 111
#define MSG_EXEC_ACK     112

#define GUEST_UID        65534u
#define GUEST_GID        65534u
#define CAP_SYS_RAWIO_BIT 17u

#ifndef MFD_CLOEXEC
#define MFD_CLOEXEC 0x0001u
#endif
#ifndef PR_SET_KEEPCAPS
#define PR_SET_KEEPCAPS 8
#endif
#ifndef PR_CAPBSET_DROP
#define PR_CAPBSET_DROP 24
#endif
#ifndef PR_SET_NO_NEW_PRIVS
#define PR_SET_NO_NEW_PRIVS 38
#endif
#ifndef PR_CAP_AMBIENT
#define PR_CAP_AMBIENT 47
#define PR_CAP_AMBIENT_RAISE 2
#endif
#ifndef AT_EMPTY_PATH
#define AT_EMPTY_PATH 0x1000
#endif

struct cap_user_header_v3 {
    uint32_t version;
    int32_t  pid;
};
struct cap_user_data_v3 {
    uint32_t effective;
    uint32_t permitted;
    uint32_t inheritable;
};
#define LINUX_CAPABILITY_VERSION_3 0x20080522u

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

static int send_frame(int fd, uint8_t type, const void* payload, uint32_t len) {
    uint8_t buf[5 + 256];
    if (len <= 256) {
        buf[0] = type;
        memcpy(buf + 1, &len, 4);
        if (len > 0 && payload) memcpy(buf + 5, payload, len);
        return write_all(fd, buf, 5u + len);
    }
    uint8_t hdr[5];
    hdr[0] = type;
    memcpy(hdr + 1, &len, 4);
    if (write_all(fd, hdr, 5) != 0) return -1;
    return write_all(fd, payload, len);
}

static void pci_rescan(void) {
    int fd = open("/sys/bus/pci/rescan", O_WRONLY);
    if (fd >= 0) {
        (void)write(fd, "1\n", 2);
        close(fd);
    }
}

static uint8_t* try_map_ivshmem(int* out_fd, char* res2_path, size_t res2_cap) {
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
        fd = open(path, O_RDWR | O_CLOEXEC);
        if (fd < 0) continue;
        void* p = mmap(NULL, SHM_TOTAL_SIZE, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
        if (p != MAP_FAILED) {
            *out_fd = fd;
            if (res2_path && res2_cap > 0) {
                snprintf(res2_path, res2_cap, "%s", path);
            }
            mapped = (uint8_t*)p;
            break;
        }
        close(fd);
    }
    globfree(&g);
    return mapped;
}

static uint8_t* ensure_ivshmem(int* out_fd, char* res2_path, size_t res2_cap) {
    uint8_t* p = try_map_ivshmem(out_fd, res2_path, res2_cap);
    if (p) return p;
    for (int i = 0; i < 200; i++) {
        if (i == 0 || i == 5 || i == 20 || i == 50) {
            pci_rescan();
        }
        usleep(2000);
        p = try_map_ivshmem(out_fd, res2_path, res2_cap);
        if (p) return p;
    }
    return NULL;
}

// Drop from uid=0 to unprivileged nobody (65534:65534) while granting access solely to
// the virtio-serial control device and ivshmem PCI BAR2 resource2, dropping all administrative
// Linux capabilities and enforcing NO_NEW_PRIVS before execve of untrusted guest ELFs.
static int drop_guest_privileges(int mfd, const char* res2_path) {
    (void)chmod("/tmp", 01777);
    (void)chown("/dev/vport0p1", GUEST_UID, GUEST_GID);
    (void)chmod("/dev/vport0p1", 0600);
    if (res2_path && res2_path[0] != '\0') {
        (void)chown(res2_path, GUEST_UID, GUEST_GID);
        (void)chmod(res2_path, 0600);
    }
    (void)fchown(mfd, GUEST_UID, GUEST_GID);
    (void)fchmod(mfd, 0500);

    // Keep permitted caps across setresuid so we can explicitly retain ONLY CAP_SYS_RAWIO
    // (required by Linux pci_mmap_resource for ivshmem resource2 mmap) and drop all other 40+ caps.
    (void)prctl(PR_SET_KEEPCAPS, 1, 0, 0, 0);
    for (unsigned long cap = 0; cap < 64; cap++) {
        if (cap == CAP_SYS_RAWIO_BIT) continue;
        (void)prctl(PR_CAPBSET_DROP, cap, 0, 0, 0);
    }

    if (setresgid(GUEST_GID, GUEST_GID, GUEST_GID) != 0) return -1;
    if (setresuid(GUEST_UID, GUEST_UID, GUEST_UID) != 0) return -1;

    struct cap_user_header_v3 hdr = { LINUX_CAPABILITY_VERSION_3, 0 };
    struct cap_user_data_v3 data[2];
    memset(data, 0, sizeof(data));
    data[0].effective   = (1u << CAP_SYS_RAWIO_BIT);
    data[0].permitted   = (1u << CAP_SYS_RAWIO_BIT);
    data[0].inheritable = (1u << CAP_SYS_RAWIO_BIT);
    (void)syscall(SYS_capset, &hdr, data);
    (void)prctl(PR_CAP_AMBIENT, PR_CAP_AMBIENT_RAISE, (unsigned long)CAP_SYS_RAWIO_BIT, 0, 0);
    (void)prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0);
    return 0;
}

static int open_virtio_serial(void) {
    for (int i = 0; i < 400; i++) {
        int fd = open("/dev/vport0p1", O_RDWR | O_CLOEXEC);
        if (fd >= 0) return fd;
        usleep(2000);
    }
    return -1;
}

static void poweroff_if_init(void) {
    if (getpid() == 1) {
        reboot(RB_POWER_OFF);
    }
}

static void bring_up_loopback(void) {
    int fd = socket(AF_INET, SOCK_DGRAM, 0);
    if (fd < 0) return;

    struct ifreq ifr;
    memset(&ifr, 0, sizeof(ifr));
    strncpy(ifr.ifr_name, "lo", IFNAMSIZ - 1);

    struct sockaddr_in* addr = (struct sockaddr_in*)&ifr.ifr_addr;
    addr->sin_family = AF_INET;
    addr->sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    (void)ioctl(fd, SIOCSIFADDR, &ifr);

    addr->sin_addr.s_addr = htonl(0xff000000u);
    (void)ioctl(fd, SIOCSIFNETMASK, &ifr);

    memset(&ifr, 0, sizeof(ifr));
    strncpy(ifr.ifr_name, "lo", IFNAMSIZ - 1);
    if (ioctl(fd, SIOCGIFFLAGS, &ifr) == 0) {
        ifr.ifr_flags |= (short)(IFF_UP | IFF_RUNNING);
        (void)ioctl(fd, SIOCSIFFLAGS, &ifr);
    } else {
        ifr.ifr_flags = (short)(IFF_UP | IFF_LOOPBACK | IFF_RUNNING);
        (void)ioctl(fd, SIOCSIFFLAGS, &ifr);
    }
    close(fd);
}

int main(void) {
    if (getpid() == 1) {
        mkdir("/proc", 0755);
        mkdir("/sys", 0755);
        mkdir("/dev", 0755);
        mkdir("/tmp", 01777);
        mount("proc", "/proc", "proc", 0, "");
        mount("sysfs", "/sys", "sysfs", 0, "");
        mount("devtmpfs", "/dev", "devtmpfs", 0, "");
        bring_up_loopback();
    }

    int ctl_fd = open_virtio_serial();
    if (ctl_fd < 0) {
        poweroff_if_init();
        return 1;
    }

    // Signal readiness BEFORE mapping ivshmem so template VMs can be snapshotted cleanly!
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
    if (send_frame(ctl_fd, MSG_ZYGOTE_READY, readyBuf, (uint32_t)(4 + relLen)) != 0) {
        poweroff_if_init();
        return 1;
    }

    int mfd = -1;
    int shm_fd = -1;
    uint8_t* shm = NULL;
    char res2_path[512] = {0};

    for (;;) {
        uint8_t hdr[5];
        if (read_all(ctl_fd, hdr, 5) != 0) {
            poweroff_if_init();
            return 1;
        }
        uint8_t type = hdr[0];
        uint32_t plen = 0;
        memcpy(&plen, hdr + 1, 4);

        if (type == MSG_SHUTDOWN) {
            poweroff_if_init();
            return 0;
        }
        if (type != MSG_EXEC_CHUNK || plen != 13) {
            uint8_t sink[256];
            while (plen > 0) {
                uint32_t chunk = plen > sizeof(sink) ? sizeof(sink) : plen;
                if (read_all(ctl_fd, sink, chunk) != 0) { poweroff_if_init(); return 1; }
                plen -= chunk;
            }
            continue;
        }

        uint8_t payload[16];
        if (read_all(ctl_fd, payload, 13) != 0) { poweroff_if_init(); return 1; }
        uint32_t shmOff = 0, chunkLen = 0, totalLen = 0;
        memcpy(&shmOff, payload + 0, 4);
        memcpy(&chunkLen, payload + 4, 4);
        memcpy(&totalLen, payload + 8, 4);
        uint8_t done = payload[12];
        (void)totalLen;

        if (!shm) {
            shm = ensure_ivshmem(&shm_fd, res2_path, sizeof(res2_path));
            if (!shm) { poweroff_if_init(); return 1; }
        }
        if (mfd < 0) {
            mfd = (int)syscall(SYS_memfd_create, "binned-app", MFD_CLOEXEC);
            if (mfd < 0) { poweroff_if_init(); return 1; }
        }

        if (shmOff < SHM_EXEC_OFFSET || shmOff > SHM_TOTAL_SIZE || chunkLen > SHM_TOTAL_SIZE - shmOff) {
            poweroff_if_init();
            return 1;
        }
        __atomic_thread_fence(__ATOMIC_ACQUIRE);
        if (chunkLen > 0 && write_all(mfd, shm + shmOff, chunkLen) != 0) {
            poweroff_if_init();
            return 1;
        }

        if (!done) {
            uint8_t ack = 1;
            if (send_frame(ctl_fd, MSG_EXEC_ACK, &ack, 1) != 0) {
                poweroff_if_init();
                return 1;
            }
            continue;
        }

        munmap(shm, SHM_TOTAL_SIZE);
        close(shm_fd);
        close(ctl_fd);

        if (drop_guest_privileges(mfd, res2_path) != 0) {
            poweroff_if_init();
            return 1;
        }

        char* const appArgv[] = { "/init", NULL };
        char* const appEnvp[] = { "HOME=/tmp", "PATH=/bin:/usr/bin", NULL };
        (void)syscall(SYS_execveat, mfd, "", appArgv, appEnvp, AT_EMPTY_PATH);
        char execPath[64];
        snprintf(execPath, sizeof(execPath), "/proc/self/fd/%d", mfd);
        execve(execPath, appArgv, appEnvp);

        poweroff_if_init();
        return 1;
    }
}
