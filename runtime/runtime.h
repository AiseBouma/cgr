/* ===== cgr runtime ===== */
/* ucontext (coroutines) and MAP_ANONYMOUS: before all includes */
#ifndef _GNU_SOURCE
#define _GNU_SOURCE
#endif
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <setjmp.h>
#include <errno.h>
#ifdef _WIN32
/* ---- Windows: the parts of POSIX that the runtime uses, on top of the Windows API (MinGW-w64) ----
   Sockets are Winsock sockets; the internal pipes (wake-up channel, name lookup, running programs) are pairs of
   connected loopback sockets, so WSAPoll can wait on them like on a connection. Paths are UTF-8 in cgr and UTF-16
   for Windows. A panic jumps with __builtin_longjmp (no unwinding through the coroutine stacks); with clang with
   cgr_w_setjmp and cgr_w_longjmp (see CGR_WJMP). */
#if !defined(__x86_64__)
#error "cgr programs for Windows need a 64-bit x86 compiler (MinGW-w64 x86_64; Windows on ARM runs those too)"
#endif
#ifndef _WIN32_WINNT
#define _WIN32_WINNT 0x0601
#endif
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <shellapi.h>
#include <mmsystem.h>
#include <io.h>
#include <fcntl.h>
#include <sys/types.h>
#include <sys/stat.h>
#include <wchar.h>
#include <stdarg.h>
#include <pthread.h>
#include <unistd.h>
#ifdef __clang__
#define CGR_WJMP 1
#else
#define CGR_SETJMP(b) __builtin_setjmp(b)
#define CGR_LONGJMP(b, v) __builtin_longjmp(b, 1)
typedef void *cgr_jmpbuf[5];
#endif
#define CGR_WIN 1
#define flockfile _lock_file
#define funlockfile _unlock_file

/* memory: mmap/munmap/mprotect for anonymous memory only */
#define PROT_NONE 0
#define PROT_READ 1
#define PROT_WRITE 2
#define MAP_PRIVATE 2
#define MAP_ANONYMOUS 0x20
#define MAP_NORESERVE 0x4000
#define MAP_FAILED ((void *)-1)
static void *cgr_w_mmap(void *a, size_t n, int prot, int flags, int fd, long off) {
    (void)a; (void)prot; (void)flags; (void)fd; (void)off;
    void *m = VirtualAlloc(NULL, n, MEM_RESERVE | MEM_COMMIT, PAGE_READWRITE);
    return m ? m : MAP_FAILED;
}
static int cgr_w_munmap(void *m, size_t n) { (void)n; return VirtualFree(m, 0, MEM_RELEASE) ? 0 : -1; }
static int cgr_w_mprotect(void *m, size_t n, int prot) {
    DWORD old;
    return VirtualProtect(m, n, prot == PROT_NONE ? PAGE_NOACCESS : PAGE_READWRITE, &old) ? 0 : -1;
}
#define mmap(...) cgr_w_mmap(__VA_ARGS__)
#define munmap(...) cgr_w_munmap(__VA_ARGS__)
#define mprotect(...) cgr_w_mprotect(__VA_ARGS__)

/* text */
static char *cgr_w_strerror_r(int e, char *buf, size_t n) {
    switch (e) {   /* the C library of Windows has no text for most network errors */
    case EWOULDBLOCK: snprintf(buf, n, "operation would block"); return buf;
    case EINPROGRESS: snprintf(buf, n, "operation in progress"); return buf;
    case EALREADY: snprintf(buf, n, "operation already in progress"); return buf;
    case ECONNREFUSED: snprintf(buf, n, "connection refused"); return buf;
    case ECONNRESET: snprintf(buf, n, "connection reset by peer"); return buf;
    case ECONNABORTED: snprintf(buf, n, "connection aborted"); return buf;
    case ETIMEDOUT: snprintf(buf, n, "connection timed out"); return buf;
    case EADDRINUSE: snprintf(buf, n, "address already in use"); return buf;
    case EADDRNOTAVAIL: snprintf(buf, n, "cannot assign requested address"); return buf;
    case ENETUNREACH: snprintf(buf, n, "network is unreachable"); return buf;
    case EHOSTUNREACH: snprintf(buf, n, "no route to host"); return buf;
    case ENOTCONN: snprintf(buf, n, "socket is not connected"); return buf;
    case EMSGSIZE: snprintf(buf, n, "message too long"); return buf;
    case EAFNOSUPPORT: snprintf(buf, n, "address family not supported"); return buf;
    case ENOTSOCK: snprintf(buf, n, "not a socket"); return buf;
    case EOPNOTSUPP: snprintf(buf, n, "operation not supported"); return buf;
    }
    if (strerror_s(buf, n, e)) snprintf(buf, n, "error %d", e);
    return buf;
}
#define strerror_r(...) cgr_w_strerror_r(__VA_ARGS__)
static struct tm *cgr_w_localtime_r(const time_t *t, struct tm *tm) { return localtime_s(tm, t) ? NULL : tm; }
#define localtime_r(...) cgr_w_localtime_r(__VA_ARGS__)

/* UTF-8 <-> UTF-16 (malloc'd; NULL if s is not valid) */
static wchar_t *cgr_w_wide(const char *s) {
    int n = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, s, -1, NULL, 0);
    if (n <= 0) return NULL;
    wchar_t *w = (wchar_t *)malloc(sizeof(wchar_t) * (size_t)n);
    if (!w) return NULL;
    MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, s, -1, w, n);
    return w;
}
static char *cgr_w_utf8(const wchar_t *w) {
    int n = WideCharToMultiByte(CP_UTF8, 0, w, -1, NULL, 0, NULL, NULL);
    if (n <= 0) return NULL;
    char *s = (char *)malloc((size_t)n);
    if (!s) return NULL;
    WideCharToMultiByte(CP_UTF8, 0, w, -1, s, n, NULL, NULL);
    return s;
}

/* files: fopen with a UTF-8 path, getline */
static FILE *cgr_w_fopen(const char *p, const char *m) {
    char mode[16];
    snprintf(mode, sizeof mode, "%sN", m);   /* N: not inherited by programs started meanwhile */
    wchar_t *wp = cgr_w_wide(p), *wm = cgr_w_wide(mode);
    FILE *f = NULL;
    if (wp && wm) f = _wfopen(wp, wm);
    else errno = EINVAL;
    free(wp);
    free(wm);
    return f;
}
#define fopen(...) cgr_w_fopen(__VA_ARGS__)
static ssize_t cgr_w_getline(char **line, size_t *cap, FILE *f) {
    size_t n = 0;
    int c;
    _lock_file(f);
    while ((c = _getc_nolock(f)) != EOF) {
        if (n + 2 > *cap) {
            size_t nc = *cap ? *cap * 2 : 128;
            char *b = (char *)realloc(*line, nc);
            if (!b) { _unlock_file(f); errno = ENOMEM; return -1; }
            *line = b;
            *cap = nc;
        }
        (*line)[n++] = (char)c;
        if (c == '\n') break;
    }
    _unlock_file(f);
    if (n == 0) return -1;
    (*line)[n] = 0;
    return (ssize_t)n;
}
#define getline(...) cgr_w_getline(__VA_ARGS__)

/* errno from a Windows error code */
static int cgr_w_errno(DWORD e) {
    switch (e) {
    case ERROR_FILE_NOT_FOUND: case ERROR_PATH_NOT_FOUND: case ERROR_INVALID_NAME: case ERROR_BAD_PATHNAME: case ERROR_INVALID_DRIVE: return ENOENT;
    case ERROR_ACCESS_DENIED: case ERROR_SHARING_VIOLATION: case ERROR_LOCK_VIOLATION: return EACCES;
    case ERROR_ALREADY_EXISTS: case ERROR_FILE_EXISTS: return EEXIST;
    case ERROR_DIR_NOT_EMPTY: return ENOTEMPTY;
    case ERROR_DIRECTORY: return ENOTDIR;
    case ERROR_NOT_ENOUGH_MEMORY: case ERROR_OUTOFMEMORY: return ENOMEM;
    case ERROR_BAD_EXE_FORMAT: return ENOEXEC;
    case ERROR_BROKEN_PIPE: case ERROR_NO_DATA: return EPIPE;
    case ERROR_DISK_FULL: return ENOSPC;
    case WSAEWOULDBLOCK: return EWOULDBLOCK;
    case WSAEINPROGRESS: return EINPROGRESS;
    case WSAEALREADY: return EALREADY;
    case WSAECONNREFUSED: return ECONNREFUSED;
    case WSAECONNRESET: return ECONNRESET;
    case WSAECONNABORTED: return ECONNABORTED;
    case WSAETIMEDOUT: return ETIMEDOUT;
    case WSAEADDRINUSE: return EADDRINUSE;
    case WSAEADDRNOTAVAIL: return EADDRNOTAVAIL;
    case WSAENETUNREACH: case WSAENETDOWN: return ENETUNREACH;
    case WSAEHOSTUNREACH: return EHOSTUNREACH;
    case WSAENOTCONN: return ENOTCONN;
    case WSAESHUTDOWN: return EPIPE;
    case WSAEMSGSIZE: return EMSGSIZE;
    case WSAEAFNOSUPPORT: return EAFNOSUPPORT;
    case WSAENOTSOCK: return ENOTSOCK;
    case WSAEOPNOTSUPP: return EOPNOTSUPP;
    case WSAEACCES: return EACCES;
    case WSAEINTR: return EINTR;
    case WSAEBADF: return EBADF;
    case WSAEINVAL: return EINVAL;
    case WSAEMFILE: return EMFILE;
    case WSAENOBUFS: return ENOMEM;
    }
    return EIO;
}

/* sockets: the POSIX calls on Winsock, with errno set from WSAGetLastError */
#ifndef WSA_FLAG_NO_HANDLE_INHERIT
#define WSA_FLAG_NO_HANDLE_INHERIT 0x80
#endif
#define CGR_WS(fd) ((SOCKET)(intptr_t)(fd))
static int cgr_w_sockerr(void) { errno = cgr_w_errno((DWORD)WSAGetLastError()); return -1; }
static int cgr_w_socket(int af, int type, int proto) {
    SOCKET s = WSASocketW(af, type, proto, NULL, 0, WSA_FLAG_NO_HANDLE_INHERIT | WSA_FLAG_OVERLAPPED);
    if (s == INVALID_SOCKET) return cgr_w_sockerr();
    return (int)s;
}
static int cgr_w_connect(int fd, const struct sockaddr *a, int l) {
    if (connect(CGR_WS(fd), a, l) == 0) return 0;
    cgr_w_sockerr();
    if (errno == EWOULDBLOCK) errno = EINPROGRESS;   /* a non-blocking connect */
    return -1;
}
static int cgr_w_accept(int fd, struct sockaddr *a, int *l) {
    SOCKET s = accept(CGR_WS(fd), a, l);
    if (s == INVALID_SOCKET) return cgr_w_sockerr();
    SetHandleInformation((HANDLE)s, HANDLE_FLAG_INHERIT, 0);
    return (int)s;
}
static ssize_t cgr_w_recv(int fd, void *b, size_t n, int fl) {
    int k = recv(CGR_WS(fd), (char *)b, n > 0x40000000 ? 0x40000000 : (int)n, fl);
    return k == SOCKET_ERROR ? cgr_w_sockerr() : k;
}
static ssize_t cgr_w_send(int fd, const void *b, size_t n, int fl) {
    int k = send(CGR_WS(fd), (const char *)b, n > 0x40000000 ? 0x40000000 : (int)n, fl);
    return k == SOCKET_ERROR ? cgr_w_sockerr() : k;
}
static ssize_t cgr_w_sendto(int fd, const void *b, size_t n, int fl, const struct sockaddr *a, int l) {
    int k = sendto(CGR_WS(fd), (const char *)b, (int)n, fl, a, l);
    return k == SOCKET_ERROR ? cgr_w_sockerr() : k;
}
static ssize_t cgr_w_recvfrom(int fd, void *b, size_t n, int fl, struct sockaddr *a, int *l) {
    int k = recvfrom(CGR_WS(fd), (char *)b, (int)n, fl, a, l);
    if (k == SOCKET_ERROR && WSAGetLastError() == WSAEMSGSIZE) return (ssize_t)n;   /* the rest of the packet is lost */
    return k == SOCKET_ERROR ? cgr_w_sockerr() : k;
}
static int cgr_w_bind(int fd, const struct sockaddr *a, int l) { return bind(CGR_WS(fd), a, l) ? cgr_w_sockerr() : 0; }
static int cgr_w_listen(int fd, int n) { return listen(CGR_WS(fd), n) ? cgr_w_sockerr() : 0; }
static int cgr_w_shutdown(int fd, int how) { return shutdown(CGR_WS(fd), how) ? cgr_w_sockerr() : 0; }
static int cgr_w_getsockname(int fd, struct sockaddr *a, int *l) { return getsockname(CGR_WS(fd), a, l) ? cgr_w_sockerr() : 0; }
static int cgr_w_getpeername(int fd, struct sockaddr *a, int *l) { return getpeername(CGR_WS(fd), a, l) ? cgr_w_sockerr() : 0; }
static int cgr_w_setsockopt(int fd, int lv, int opt, const void *v, int l) {
    return setsockopt(CGR_WS(fd), lv, opt, (const char *)v, l) ? cgr_w_sockerr() : 0;
}
static int cgr_w_getsockopt(int fd, int lv, int opt, void *v, int *l) {
    if (getsockopt(CGR_WS(fd), lv, opt, (char *)v, l)) return cgr_w_sockerr();
    if (lv == SOL_SOCKET && opt == SO_ERROR && *(int *)v) *(int *)v = cgr_w_errno((DWORD)*(int *)v);
    return 0;
}
static int cgr_w_close(int fd) { return closesocket(CGR_WS(fd)) ? cgr_w_sockerr() : 0; }
#define F_GETFD 1
#define F_SETFD 2
#define F_GETFL 3
#define F_SETFL 4
#define FD_CLOEXEC 1
#ifndef O_NONBLOCK
#define O_NONBLOCK 0x100000
#endif
static int cgr_w_fcntl(int fd, int cmd, ...) {
    va_list ap;
    va_start(ap, cmd);
    long arg = cmd == F_SETFL || cmd == F_SETFD ? (long)va_arg(ap, int) : 0;
    va_end(ap);
    if (cmd == F_SETFL) {
        u_long on = (arg & O_NONBLOCK) ? 1 : 0;
        return ioctlsocket(CGR_WS(fd), FIONBIO, &on) ? cgr_w_sockerr() : 0;
    }
    return 0;
}
/* a pipe: two connected loopback sockets (fds[0] reads, fds[1] writes) */
static int cgr_w_pipe(int fds[2]) {
    SOCKET l = WSASocketW(AF_INET, SOCK_STREAM, IPPROTO_TCP, NULL, 0, WSA_FLAG_NO_HANDLE_INHERIT | WSA_FLAG_OVERLAPPED);
    SOCKET c = INVALID_SOCKET, a = INVALID_SOCKET;
    struct sockaddr_in sa;
    int sl = sizeof sa;
    if (l == INVALID_SOCKET) return cgr_w_sockerr();
    memset(&sa, 0, sizeof sa);
    sa.sin_family = AF_INET;
    sa.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (bind(l, (struct sockaddr *)&sa, sizeof sa) || listen(l, 1) || getsockname(l, (struct sockaddr *)&sa, &sl)) goto fail;
    c = WSASocketW(AF_INET, SOCK_STREAM, IPPROTO_TCP, NULL, 0, WSA_FLAG_NO_HANDLE_INHERIT | WSA_FLAG_OVERLAPPED);
    if (c == INVALID_SOCKET || connect(c, (struct sockaddr *)&sa, sizeof sa)) goto fail;
    a = accept(l, NULL, NULL);
    if (a == INVALID_SOCKET) goto fail;
    SetHandleInformation((HANDLE)a, HANDLE_FLAG_INHERIT, 0);
    closesocket(l);
    int one = 1;
    setsockopt(c, IPPROTO_TCP, TCP_NODELAY, (const char *)&one, sizeof one);
    fds[0] = (int)a;
    fds[1] = (int)c;
    return 0;
fail:
    cgr_w_sockerr();
    closesocket(l);
    if (c != INVALID_SOCKET) closesocket(c);
    return -1;
}
#define socket(...) cgr_w_socket(__VA_ARGS__)
#define connect(...) cgr_w_connect(__VA_ARGS__)
#define accept(...) cgr_w_accept(__VA_ARGS__)
#define recv(...) cgr_w_recv(__VA_ARGS__)
#define send(...) cgr_w_send(__VA_ARGS__)
#define sendto(...) cgr_w_sendto(__VA_ARGS__)
#define recvfrom(...) cgr_w_recvfrom(__VA_ARGS__)
#define bind(...) cgr_w_bind(__VA_ARGS__)
#define listen(...) cgr_w_listen(__VA_ARGS__)
#define shutdown(...) cgr_w_shutdown(__VA_ARGS__)
#define getsockname(...) cgr_w_getsockname(__VA_ARGS__)
#define getpeername(...) cgr_w_getpeername(__VA_ARGS__)
#define setsockopt(...) cgr_w_setsockopt(__VA_ARGS__)
#define getsockopt(...) cgr_w_getsockopt(__VA_ARGS__)
#define close(...) cgr_w_close(__VA_ARGS__)
#define read(fd, b, n) cgr_w_recv(fd, b, n, 0)
#define write(fd, b, n) cgr_w_send(fd, b, n, 0)
#define fcntl(...) cgr_w_fcntl(__VA_ARGS__)
#define pipe(...) cgr_w_pipe(__VA_ARGS__)
#define poll(...) WSAPoll(__VA_ARGS__)
typedef ULONG nfds_t;
#ifndef SHUT_WR
#define SHUT_WR SD_SEND
#endif
#ifndef EAI_SYSTEM
#define EAI_SYSTEM 0x7FFF0001
#endif

/* startup: Winsock, UTF-8 on the console, no \n -> \r\n translation (the output is the same as on Linux) */
static UINT cgr_w_cp_out, cgr_w_cp_in;
static void cgr_w_restore_cp(void) {   /* the console gets its code pages back */
    if (cgr_w_cp_out) SetConsoleOutputCP(cgr_w_cp_out);
    if (cgr_w_cp_in) SetConsoleCP(cgr_w_cp_in);
}
__attribute__((constructor)) static void cgr_w_init(void) {
    WSADATA wd;
    WSAStartup(MAKEWORD(2, 2), &wd);
    /* sleeping and waiting with a resolution of 1 ms instead of 15.6. Windows 11 ignores timeBeginPeriod for a process
       whose windows cannot be seen (a console program in the background, a minimized window) unless the process
       asks it not to: ProcessPowerThrottling (4) with PROCESS_POWER_THROTTLING_IGNORE_TIMER_RESOLUTION (4) in the
       control mask and not in the state mask. (Through GetProcAddress: older headers and Windows 7 lack it.) */
    {
        typedef BOOL (WINAPI *setinfo_fn)(HANDLE, int, LPVOID, DWORD);
        struct { ULONG version, control, state; } thr = { 1, 4, 0 };
        setinfo_fn setinfo = (setinfo_fn)(void (*)(void))GetProcAddress(GetModuleHandleW(L"kernel32.dll"), "SetProcessInformation");
        if (setinfo) setinfo(GetCurrentProcess(), 4, &thr, sizeof thr);
    }
    timeBeginPeriod(1);
    cgr_w_cp_out = GetConsoleOutputCP();
    cgr_w_cp_in = GetConsoleCP();
    SetConsoleOutputCP(CP_UTF8);
    SetConsoleCP(CP_UTF8);
    atexit(cgr_w_restore_cp);
    _setmode(_fileno(stdout), _O_BINARY);
    _setmode(_fileno(stderr), _O_BINARY);
}
#else
#include <ucontext.h>
#include <sys/mman.h>
#include <pthread.h>
#include <unistd.h>
#ifndef CGR_WJMP
#define CGR_SETJMP setjmp
#define CGR_LONGJMP longjmp
typedef jmp_buf cgr_jmpbuf;
#endif
#endif
#ifdef CGR_WJMP
/* The jump of a panic for clang on Windows. clang's __builtin_setjmp is wrong on Win64: when a function's frame
   pointer is not at the base of its frame (.seh_setframe %rbp, 128), it saves the base and __builtin_longjmp puts that
   in %rbp, so the code after the jump reads its spilled values from the wrong place (and crashes). The longjmp of
   the C library unwinds with SEH, which does not work across the stacks of the coroutines. These two save and restore
   what the Win64 calling convention preserves (rbx, rbp, rdi, rsi, r12-r15, xmm6-xmm15, rsp, MXCSR, the x87 control
   word) and jump without unwinding, as __builtin_longjmp does with GCC. ms_abi: the Windows calling convention, also
   when a test builds this on Linux x86-64 with -DCGR_WJMP. */
typedef unsigned long long cgr_jmpbuf[31];
__attribute__((naked, returns_twice, noinline, ms_abi)) static int cgr_w_setjmp(cgr_jmpbuf b) {
    __asm__ volatile(
        "movq %rbx, 0(%rcx)\n\t"
        "movq %rbp, 8(%rcx)\n\t"
        "movq %rdi, 16(%rcx)\n\t"
        "movq %rsi, 24(%rcx)\n\t"
        "movq %r12, 32(%rcx)\n\t"
        "movq %r13, 40(%rcx)\n\t"
        "movq %r14, 48(%rcx)\n\t"
        "movq %r15, 56(%rcx)\n\t"
        "leaq 8(%rsp), %rdx\n\t"       /* rsp after the return */
        "movq %rdx, 64(%rcx)\n\t"
        "movq (%rsp), %rdx\n\t"        /* the return address */
        "movq %rdx, 72(%rcx)\n\t"
        "movdqu %xmm6, 80(%rcx)\n\t"
        "movdqu %xmm7, 96(%rcx)\n\t"
        "movdqu %xmm8, 112(%rcx)\n\t"
        "movdqu %xmm9, 128(%rcx)\n\t"
        "movdqu %xmm10, 144(%rcx)\n\t"
        "movdqu %xmm11, 160(%rcx)\n\t"
        "movdqu %xmm12, 176(%rcx)\n\t"
        "movdqu %xmm13, 192(%rcx)\n\t"
        "movdqu %xmm14, 208(%rcx)\n\t"
        "movdqu %xmm15, 224(%rcx)\n\t"
        "stmxcsr 240(%rcx)\n\t"
        "fnstcw 244(%rcx)\n\t"
        "xorl %eax, %eax\n\t"
        "ret");
}
__attribute__((naked, noreturn, noinline, ms_abi)) static void cgr_w_longjmp(cgr_jmpbuf b, int v) {
    __asm__ volatile(
        "movl %edx, %eax\n\t"          /* setjmp returns v, 1 for 0 */
        "testl %eax, %eax\n\t"
        "jnz 1f\n\t"
        "incl %eax\n"
        "1:\n\t"
        "movq 0(%rcx), %rbx\n\t"
        "movq 8(%rcx), %rbp\n\t"
        "movq 16(%rcx), %rdi\n\t"
        "movq 24(%rcx), %rsi\n\t"
        "movq 32(%rcx), %r12\n\t"
        "movq 40(%rcx), %r13\n\t"
        "movq 48(%rcx), %r14\n\t"
        "movq 56(%rcx), %r15\n\t"
        "movdqu 80(%rcx), %xmm6\n\t"
        "movdqu 96(%rcx), %xmm7\n\t"
        "movdqu 112(%rcx), %xmm8\n\t"
        "movdqu 128(%rcx), %xmm9\n\t"
        "movdqu 144(%rcx), %xmm10\n\t"
        "movdqu 160(%rcx), %xmm11\n\t"
        "movdqu 176(%rcx), %xmm12\n\t"
        "movdqu 192(%rcx), %xmm13\n\t"
        "movdqu 208(%rcx), %xmm14\n\t"
        "movdqu 224(%rcx), %xmm15\n\t"
        "ldmxcsr 240(%rcx)\n\t"
        "fldcw 244(%rcx)\n\t"
        "movq 64(%rcx), %rsp\n\t"
        "jmpq *72(%rcx)");
}
#define CGR_SETJMP(b) cgr_w_setjmp(b)
#define CGR_LONGJMP(b, v) cgr_w_longjmp(b, v)
#endif
#include <stdatomic.h>
#if defined(__linux__)
#include <stdio_ext.h>   /* __fsetlocking: see cgr_readers_atexit */
#endif
static atomic_int cgr_exit_code;   /* the exit code of os.exit and of a panic, for cgr_readers_atexit */
#include <time.h>

/* Every worker (an OS thread) has its own heap: all state of the memory manager and the scheduler is
   thread-local. Shared are only the type table, the settings (read once at startup) and the links between
   workers (see further on, protected by one mutex). */
#define CGR_TLS _Thread_local
#if defined(__SANITIZE_ADDRESS__)
#define CGR_ASAN 1
#elif defined(__has_feature)
#if __has_feature(address_sanitizer)
#define CGR_ASAN 1
#endif
#endif
#ifdef CGR_ASAN
#include <sanitizer/common_interface_defs.h>
#include <sanitizer/asan_interface.h>
#endif

/* 
 * Memory model (hybrid: shadow stack + deferred processing)
 *
 * Roots. Every heap variable, non-borrowed parameter and temporary registers the ADDRESS of its
 * C variable on one global shadow stack (together with a static description: name, kind, scope depth).
 * An assignment to a variable is therefore just a store; the end of a scope cuts the stack back.
 * Only what is on the shadow stack (plus the current return value) is a root.
 *
 * Objects. Every heap object has a header of 32 bytes with:
 *   parents - the FIELDS of other heap objects that point to it (owner + index of the heap field, in one word)
 *   sup     - the "support": one of the parents through which the object is provably reachable from a root
 * The support references form a forest; every object has a level and its support always has a strictly lower
 * level (so support is never cyclic). An object with support is proven reachable as long as the chain holds.
 *
 * Deferral. If an object loses a root (variable overwritten or out of scope) and has no support, it is
 * only put in a candidate buffer. Only at cgr_flush() (when the buffer is large enough, and always at the
 * end of the program) is the work done at once:
 *   1. one scan of the shadow stack marks all root objects (epoch stamp in the header);
 *   2. every candidate without support and without a root is freed at once if it has no parents either; otherwise it
 *      tries to find new support (a parent with a lower level), and if that fails, its support subtree is detached
 *      ("pending");
 *   3. pending objects are attached again from anchors (rooted, or with a parent outside the pending set);
 *      what remains is unreachable and is freed (cycles too).
 * Invariant: every object without support that is not rooted is in the candidate buffer.
 * Because of that an object is sometimes freed only at the next flush, never too early. Objects without
 * support and without parents are freed right away when the last variable lets go of them (see cgr_drop).
 *
 * Compact header: a parent entry is one word (owner address in the lower 56 bits, field index in the upper 8;
 * that assumes 56-bit addresses, as on x86-64 and aarch64 Linux), the type is a 16-bit index into a table and the
 * level is 32 bits (new objects start lower; see cgr_alloc).
 *
 * Aliasing: the runtime reads variables as cgr_header* while they are declared as struct pointers;
 * therefore compile with -fno-strict-aliasing (cgrc does that). */
typedef uint64_t cgr_pref;
#define CGR_PREF(owner, idx) ((cgr_pref)(uintptr_t)(owner) | ((cgr_pref)(idx) << 56))
#define CGR_PREF_OWNER(e) ((cgr_header *)(uintptr_t)((e) & 0x00FFFFFFFFFFFFFFULL))

/* Static description per type: name (for CGR_TRACE) and the offsets of the heap fields. The runtime
   loops over those offsets in a short loop; that is cheaper than a call per object. */
struct cgr_header;
typedef struct cgr_type {
    const char *name;
    uint32_t nfields;
    const uint32_t *offs;
    uint32_t esize;   /* arrays: size of one element in bytes */
    uint8_t arr;      /* 0 = not an array, CGR_ARR_VALS = array of values, CGR_ARR_REFS = array of references */
    uint32_t size;    /* structs and Results: the size of the object (for copying to another worker) */
    void (*fin)(struct cgr_header *);   /* a handle of a C library: releases the C pointer (NULL: nothing to do) */
    const uint32_t *vheap;   /* an enum (or NULL): its heap fields of variant t are offs[vheap[t]] up to offs[vheap[t+1]];
                                the variants share their memory, so only the fields of the value's tag are visited */
} cgr_type;
/* arr: arrays, channels and links */
enum { CGR_ARR_VALS = 1, CGR_ARR_REFS = 2, CGR_CHAN_VALS = 3, CGR_CHAN_REFS = 4, CGR_LINK_VALS = 5, CGR_LINK_REFS = 6 };

/* Header of 32 bytes. An object has a 16-bit type number; the table is supplied by the program
   (index 0 is always []byte). There is one parent entry inline; beyond that a heap array with capacity 2^cparents
   (preceded by a pointer to the hash table, see below). */
typedef struct cgr_header {
    struct cgr_header *sup;                         /* support (parent in the support forest), or NULL */
    union { cgr_pref inl; cgr_pref *ptr; } parents; /* fields of other objects that point to it */
    uint32_t level;
    uint32_t rmark;             /* == cgr_epoch: this object is a root in the current flush */
    uint32_t nparents;
    uint16_t tid;               /* type number */
    uint8_t cparents : 5;       /* 0 = inline, otherwise log2 of the capacity of the heap array; CGR_PCOUNT: counted */
    uint8_t dead : 1, pend : 1, queued : 1;   /* queued: is in the candidate buffer */
    uint8_t cls : 6;            /* size class in the object pool (0 = allocated separately with malloc) */
    uint8_t sups : 1;           /* may be the support of another object: 0 means it surely is not (see cgr_adopt) */
    uint8_t frozen : 1;         /* part of the value of a constant: a change is a panic (see cgr_w) */
} cgr_header;

_Static_assert(sizeof(cgr_header) == 32, "the object header must be 32 bytes");

/* A string literal or a shared enum value (see cgr_kkeep) is kept alive by cgr_kanchor until the end of the thread,
   whatever points to it: its parents are only counted (nparents), without entries, so that the empty string in a
   field of every node of a tree does not collect a parent array of millions of entries with a hash index. cparents
   is then CGR_PCOUNT (a real heap array never gets near 2^31 entries), and the count starts at CGR_PBASE, so that
   cgr_pbind finds no room and goes to cgr_pbind_grow, which counts (no extra test on the usual path). Only an object
   without support has its parent entries read; such an object is an ordinary one again, without parents (see
   cgr_klits_release). */
#define CGR_PCOUNT 31
#define CGR_PBASE 0x80000000u

/* An array ([]T, also []byte). The header stays in place when the array grows (parent entries of the
   elements refer to this address); only the elements move. On creation they come directly after the
   header (data == a + 1, one allocation); if the array grows past cap, they move into a buffer of their own (malloc). */
typedef struct cgr_arr {
    cgr_header h;
    int64_t len, cap;
    void *data;
} cgr_arr;
typedef cgr_arr cgr_bytes;

/* A channel (chan T): a ring buffer of cap elements (0 = unbuffered) and queues of coroutines that want to
   receive or send. Buffered values are children of the channel (field index CGR_AIDX), as with an array. */
struct cgr_g;
struct cgr_sel;
/* A waiter: one coroutine waiting on one channel to receive or send. An ordinary channel operation has
   one; a select has one per case, on several channels at once. Waiters are in doubly linked queues, so
   a select can remove the waiters of the other cases right away as soon as one case proceeds. They live on the C stack of
   the waiting coroutine (which exists as long as it waits). */
typedef struct cgr_waiter {
    struct cgr_g *g;
    void *val;                        /* source (send) or rooted destination (receive) */
    struct cgr_waiter *prev, *next;
    struct cgr_sel *sel;              /* NULL for an ordinary operation */
    struct cgr_chan *ch;              /* a channel, or */
    struct cgr_linkcore *lc;          /* a link (between workers) */
    void *msg;                        /* link: the message (a copy) being passed on */
    int idx;                          /* the case in the select */
    bool send, ok, queued;            /* ok: set by whoever wakes it; false = the channel is closed */
} cgr_waiter;
/* fired: the case that proceeded. A select over channels and links together (mixed) can be fired by this worker
   (a channel) and by another one (a link) at the same moment: there whoever takes a waiter out of a queue first claims
   the select (afired, atomic); the other waiters of the select stay in their queues until the selecting coroutine
   runs again and takes them out, and whoever meets one of them meanwhile skips it (see cgr_wq_pop). */
typedef struct cgr_sel { cgr_waiter *w; int n, fired; bool mixed; atomic_int afired; } cgr_sel;
typedef struct cgr_chan {
    cgr_header h;
    int64_t cap, count, head;
    bool closed;
    cgr_waiter *rq_h, *rq_t, *sq_h, *sq_t;    /* waiting receivers and senders */
    unsigned char buf[];
} cgr_chan;

/* A link (link T) connects workers. The core lives outside every heap and is shared by all workers (with a
   reference count); a heap only holds a small handle object that points to it. */
typedef struct cgr_linkcore {
    atomic_long refs;                         /* number of handles (in all heaps) and messages that refer to it */
    int64_t cap, count, head;
    bool closed;
    size_t esize;                             /* size of a T */
    bool isref;                               /* T is a reference (then a message is a copied object graph) */
    void **buf;                               /* ring of messages */
    cgr_waiter *rq_h, *rq_t, *sq_h, *sq_t;    /* waiting receivers and senders (of all workers) */
} cgr_linkcore;
typedef struct cgr_link {
    cgr_header h;
    cgr_linkcore *core;
} cgr_link;
static void cgr_link_release(struct cgr_linkcore *lc);
#define CGR_AINLINE(a) ((a)->data == (void *)((a) + 1))

static const cgr_type cgr_bytes_type = { "[]byte", 0, NULL, 1, CGR_ARR_VALS };
static const cgr_type *const cgr_default_types[] = { &cgr_bytes_type };
static const cgr_type *const *cgr_types = cgr_default_types;   /* the program puts its own table here */

#define CGR_TYPE(h) (cgr_types[(h)->tid])
#define CGR_FIELD(h, i) ((void **)((char *)(h) + CGR_TYPE(h)->offs[i]))

/* An element of an array is in the parents of the child with field index CGR_AIDX (a struct has at most
   255 reference fields, 0..254). The same child can occur several times in an array: then it has that entry
   several times, one per element. */
#define CGR_AIDX 255

/* The heap fields of the variant an enum value x has (its tag is the first field, right after the header): lo up to hi.
   The fields of the variants share their memory (a C union), so the others must not be read. */
static inline void cgr_variant_fields(cgr_header *x, const cgr_type *t, uint32_t *lo, uint32_t *hi) {
    int64_t tag = *(int64_t *)((char *)x + sizeof(cgr_header));
    *lo = t->vheap[tag];
    *hi = t->vheap[tag + 1];
}

/* The heap fields of a struct or Result x that hold its references: all of them, or for an enum those of its variant. */
static inline void cgr_ref_fields(cgr_header *x, const cgr_type *t, uint32_t *lo, uint32_t *hi) {
    *lo = 0;
    *hi = t->nfields;
    if (t->vheap) cgr_variant_fields(x, t, lo, hi);
}

/* Loops over the children of object x: the heap fields of a struct or Result (field index = position among the
   heap fields), or the elements of an array of references (field index CGR_AIDX). */
#define CGR_EACH_CHILD(x, cvar, fvar, ...) do {                                             \
        const cgr_type *t_ = CGR_TYPE(x);                                                   \
        if (t_->arr == CGR_ARR_REFS) {                                                      \
            cgr_arr *a_ = (cgr_arr *)(x);                                                   \
            for (int64_t i_ = 0; i_ < a_->len; i_++) {                                      \
                cgr_header *cvar = ((cgr_header **)a_->data)[i_];                           \
                uint32_t fvar = CGR_AIDX; (void)fvar;                                       \
                __VA_ARGS__                                                                 \
            }                                                                               \
        } else if (t_->arr == CGR_CHAN_REFS) {                                              \
            cgr_chan *c_ = (cgr_chan *)(x);                                                 \
            for (int64_t i_ = 0; i_ < c_->count; i_++) {                                    \
                cgr_header *cvar = ((cgr_header **)c_->buf)[(c_->head + i_) % c_->cap];     \
                uint32_t fvar = CGR_AIDX; (void)fvar;                                       \
                __VA_ARGS__                                                                 \
            }                                                                               \
        } else if (!t_->arr) {                                                              \
            uint32_t lo_, hi_;                                                              \
            cgr_ref_fields((cgr_header *)(x), t_, &lo_, &hi_);                              \
            for (uint32_t f_ = lo_; f_ < hi_; f_++) {                                       \
                cgr_header *cvar = *(cgr_header **)((char *)(x) + t_->offs[f_]);            \
                uint32_t fvar = f_; (void)fvar;                                             \
                __VA_ARGS__                                                                 \
            }                                                                               \
        }                                                                                   \
    } while (0)

/* The element buffer of a grown array belongs to the object and is freed with it. */
static void cgr_str_release(cgr_header *h);
static const cgr_type cgr_string_type;
static inline void cgr_free_data(cgr_header *h) {
    if (CGR_TYPE(h) == &cgr_string_type) { cgr_str_release(h); return; }   /* a string may share a buffer */
    if (CGR_TYPE(h)->fin) { CGR_TYPE(h)->fin(h); return; }
    uint8_t k = CGR_TYPE(h)->arr;
    if (k == CGR_LINK_VALS || k == CGR_LINK_REFS) {   /* a handle: the shared core has one holder less */
        cgr_link_release(((cgr_link *)h)->core);
        return;
    }
    if (k == CGR_ARR_VALS || k == CGR_ARR_REFS) {
        cgr_arr *a = (cgr_arr *)h;
        if (!CGR_AINLINE(a)) free(a->data);
    }
}

/* Description of a stack variable, static per declaration. */
enum { CGR_V_LOCAL, CGR_V_PARAM, CGR_V_TEMP };
typedef struct cgr_vardesc { const char *name; uint8_t kind; uint16_t depth; } cgr_vardesc;
typedef struct cgr_rootent { void **slot; const cgr_vardesc *desc; } cgr_rootent;
static const cgr_vardesc cgr_vd_temp = { "(temporary)", CGR_V_TEMP, 0 };

static CGR_TLS void *cgr_retreg = NULL;    /* the current return value: counts as a root until the caller takes it over */
static CGR_TLS int64_t cgr_allocs = 0, cgr_frees = 0;
static CGR_TLS int64_t cgr_flushes = 0, cgr_fastfrees = 0;
static CGR_TLS int cgr_tracelevel = -1;
static CGR_TLS uint32_t cgr_epoch = 0;
static CGR_TLS size_t cgr_abytes = 0;      /* bytes allocated since the last flush */

static int cgr_tl(void) {
    if (cgr_tracelevel < 0) {
        const char *e = getenv("CGR_TRACE");
        cgr_tracelevel = e ? (atoi(e) ? atoi(e) : 1) : 0;
    }
    return cgr_tracelevel;
}

/* Source files for messages: a location is line + 1000000 x file number; file 0 is the main program. */
static const char *const *cgr_files = NULL;

/* cgr_ucall: the location of the last call from the program into the standard library (set at every such call, and
   given back when a function of the program returns, so a callback does not leave its own calls behind; per
   coroutine: saved on a switch). A panic inside the standard library says where it was called from. */
static CGR_TLS int64_t cgr_ucall = 0;

/* cgr_where writes the location of line: " (file line n)" or " (line n)", and for a panic inside the standard
   library also where the program called it: " (std/strings.cgr line 433, called at main.cgr line 5)". */
static bool cgr_std_line(int64_t line) {
    return line >= 1000000 && cgr_files && strncmp(cgr_files[line / 1000000], "std/", 4) == 0;
}
static void cgr_loc(char *buf, size_t n, int64_t line) {
    if (line >= 1000000 && cgr_files) snprintf(buf, n, "%.200s line %d", cgr_files[line / 1000000], (int)(line % 1000000));
    else snprintf(buf, n, "line %d", (int)line);
}
static void cgr_where(char *buf, size_t n, int line) {
    char a[256], b[256];
    buf[0] = 0;
    if (line <= 0) return;
    cgr_loc(a, sizeof a, line);
    if (cgr_std_line(line) && cgr_ucall > 0 && !cgr_std_line(cgr_ucall)) {
        cgr_loc(b, sizeof b, cgr_ucall);
        snprintf(buf, n, " (%s, called at %s)", a, b);
    } else {
        snprintf(buf, n, " (%s)", a);
    }
}

/* A panic in a coroutine started with run (or in the function of a worker) stops only that coroutine (or worker):
   its deferred calls run, its variables are released, and the others go on. A panic in main, a panic of the runtime
   itself (line 0, such as out of memory) and every panic with CGR_PANIC=exit stop the program, as in Go. */
/* print/println lock stdout for one statement; a panic in an argument releases it (cgr_outlocked counts). */
static CGR_TLS int cgr_outlocked = 0;
#define CGR_OUT_LOCK() (flockfile(stdout), cgr_outlocked++)
#define CGR_OUT_UNLOCK() (cgr_outlocked--, funlockfile(stdout))
static bool cgr_catching(void);
static int cgr_panic_local(void);                                  /* > 0: the coroutine that stops; < 0: the worker */
static void cgr_panic_stop(void) __attribute__((noreturn));
static void cgr_panic(const char *msg, int line) __attribute__((noreturn));
static CGR_TLS char *cgr_catch_msg = NULL;   /* the panic of the catching coroutine (malloc'd) */
static CGR_TLS char *cgr_report_msg = NULL;  /* the panic of a reporting coroutine or worker, for its done channel */
static bool cgr_reporting(void);
static void cgr_catch_store(const char *msg, int line) {
    char where[600];
    cgr_where(where, sizeof where, line);
    char *m = (char *)malloc(strlen(msg) + sizeof where);
    if (!m) return;
    sprintf(m, "%s%s", msg, where);
    free(cgr_catch_msg);
    cgr_catch_msg = m;
}
static void cgr_panic(const char *msg, int line) {
    fflush(stdout);
    int who = line != 0 ? cgr_panic_local() : 0;   /* (line < 0: a panic without a line that stops only its coroutine) */
    char where[64] = "";
    if (who > 0) snprintf(where, sizeof where, " [coroutine %d stops]", who);
    else if (who < 0) snprintf(where, sizeof where, " [worker %d stops]", -who);
    if (who > 0 && cgr_catching()) { cgr_catch_store(msg, line); cgr_panic_stop(); }
    if (who && cgr_reporting()) {   /* done := run/worker f(...): the message goes to the channel, as Err */
        char *keep = cgr_catch_msg;
        cgr_catch_msg = NULL;
        cgr_catch_store(msg, line);
        free(cgr_report_msg);
        cgr_report_msg = cgr_catch_msg;
        cgr_catch_msg = keep;
        cgr_panic_stop();
    }
    char loc[600];
    cgr_where(loc, sizeof loc, line);
    flockfile(stderr);
    fprintf(stderr, "panic: %s%s%s\n", msg, loc, where);
    funlockfile(stderr);
    if (who) cgr_panic_stop();
    atomic_store(&cgr_exit_code, 2);
    exit(2);
}

/* A panic of a library function written in C (strings.substr, json, bigint, ...): at the call in the program
   (cgr_ucall), and like a panic in cgr code it stops only its coroutine. */
static void cgr_panic_lib(const char *msg) __attribute__((noreturn));
static void cgr_panic_lib(const char *msg) {
    char loc[300], buf[1400];
    if (cgr_ucall <= 0) cgr_panic(msg, -1);
    cgr_loc(loc, sizeof loc, cgr_ucall);
    snprintf(buf, sizeof buf, "%.1000s (called at %s)", msg, loc);
    cgr_panic(buf, -1);
}

/* == on a struct type that can contain itself: the pairs of objects being compared right now (per thread, an open
   addressing table with tombstones). A pair that is met again further down counts as equal, so comparing cyclic
   values ends. */
typedef struct { const void *a, *b; } cgr_eqpair;
static CGR_TLS cgr_eqpair *cgr_eqtab = NULL;
static CGR_TLS size_t cgr_eqcap = 0, cgr_eqused = 0;   /* used: live pairs and tombstones */
#define CGR_EQ_DEAD ((const void *)1)
static size_t cgr_eq_hash(const void *a, const void *b) {
    uint64_t h = (uint64_t)(uintptr_t)a * 0x9E3779B97F4A7C15ull ^ (uint64_t)(uintptr_t)b * 0xC2B2AE3D27D4EB4Full;
    return (size_t)(h ^ (h >> 29));
}
static void cgr_eq_grow(void) {   /* (also only rebuilds, without the tombstones, when few pairs are live) */
    size_t live = 0;
    for (size_t i = 0; i < cgr_eqcap; i++) live += cgr_eqtab[i].a && cgr_eqtab[i].a != CGR_EQ_DEAD;
    size_t ncap = cgr_eqcap ? (live * 4 < cgr_eqcap ? cgr_eqcap : cgr_eqcap * 2) : 64;
    cgr_eqpair *old = cgr_eqtab;
    size_t ocap = cgr_eqcap;
    cgr_eqtab = (cgr_eqpair *)calloc(ncap, sizeof(cgr_eqpair));
    if (!cgr_eqtab) cgr_panic("out of memory", 0);
    cgr_eqcap = ncap;
    cgr_eqused = 0;
    for (size_t i = 0; i < ocap; i++) {
        if (old[i].a && old[i].a != CGR_EQ_DEAD) {
            size_t j = cgr_eq_hash(old[i].a, old[i].b) & (ncap - 1);
            while (cgr_eqtab[j].a) j = (j + 1) & (ncap - 1);
            cgr_eqtab[j] = old[i];
            cgr_eqused++;
        }
    }
    free(old);
}
/* false: the pair is being compared already */
static bool cgr_eq_enter(const void *a, const void *b) {
    if ((cgr_eqused + 1) * 2 > cgr_eqcap) cgr_eq_grow();
    size_t i = cgr_eq_hash(a, b) & (cgr_eqcap - 1);
    while (cgr_eqtab[i].a) {
        if (cgr_eqtab[i].a == a && cgr_eqtab[i].b == b) return false;
        i = (i + 1) & (cgr_eqcap - 1);
    }
    cgr_eqtab[i].a = a;
    cgr_eqtab[i].b = b;
    cgr_eqused++;
    return true;
}
static void cgr_eq_leave(const void *a, const void *b) {
    if (!cgr_eqcap) return;
    size_t i = cgr_eq_hash(a, b) & (cgr_eqcap - 1);
    while (cgr_eqtab[i].a) {
        if (cgr_eqtab[i].a == a && cgr_eqtab[i].b == b) {
            cgr_eqtab[i].a = CGR_EQ_DEAD;   /* a tombstone: the probe sequences through it stay intact */
            cgr_eqtab[i].b = NULL;
            return;
        }
        i = (i + 1) & (cgr_eqcap - 1);
    }
}

static void cgr_report(void) {
    if (cgr_tl())
        fprintf(stderr, "[cgr] objects created: %lld, freed: %lld, still alive: %lld (%lld direct, %lld flushes)\n",
                (long long)cgr_allocs, (long long)cgr_frees, (long long)(cgr_allocs - cgr_frees),
                (long long)cgr_fastfrees, (long long)cgr_flushes);
}

#define CGR_HOT static inline __attribute__((always_inline))
#define CGR_COLD static __attribute__((noinline))

static inline cgr_pref *cgr_parr(cgr_header *h) { return h->cparents ? h->parents.ptr : &h->parents.inl; }

/* 
 * Object pool: objects up to 1 KB come from size classes of 16 bytes with a free list per class;
 * new objects are cut from chunks of 1 MB. Every class has its own chunks, and a chunk
 * starts on a page boundary (mmap): an object of 64 bytes then lies exactly on one cache line instead of
 * usually spanning two. That is much cheaper than malloc/free and reuses memory immediately. Under AddressSanitizer
 * the pool is disabled (unless CGR_FORCE_POOL), so the sanitizer keeps seeing use-after-free of objects. */
#if !defined(CGR_FORCE_POOL) && (defined(__SANITIZE_ADDRESS__) || defined(CGR_NOPOOL))
#define CGR_POOL 0
#else
#define CGR_POOL 1
#endif
#define CGR_NCLS 63   /* (cls has 6 bits) */
#define CGR_CHUNK ((size_t)1 << 20)



static CGR_TLS void *cgr_freelist[CGR_NCLS + 1];
static CGR_TLS char *cgr_chunk_cur[CGR_NCLS + 1], *cgr_chunk_end[CGR_NCLS + 1];   /* one current chunk per size class */

#if CGR_POOL
static CGR_TLS char **cgr_chunks = NULL;     /* all chunks of this heap (for cleaning up a worker) */
static CGR_TLS size_t cgr_nchunks = 0, cgr_capchunks = 0;
static char *cgr_new_chunk_raw(void);
static char *cgr_new_chunk(void) {
    char *c = cgr_new_chunk_raw();
    if (cgr_nchunks == cgr_capchunks) {
        cgr_capchunks = cgr_capchunks ? cgr_capchunks * 2 : 16;
        cgr_chunks = (char **)realloc(cgr_chunks, cgr_capchunks * sizeof(char *));
        if (!cgr_chunks) cgr_panic("out of memory", 0);
    }
    cgr_chunks[cgr_nchunks++] = c;
    return c;
}
static char *cgr_new_chunk_raw(void) {
    /* mmap (VirtualAlloc on Windows) returns a page-aligned, already zeroed chunk; pages are only touched when used.
       (Always mmap: cgr_heap_release gives the chunks back with munmap.) */
    void *m = mmap(NULL, CGR_CHUNK, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    if (m == MAP_FAILED) cgr_panic("out of memory", 0);
    return (char *)m;
}
#endif

static void *cgr_raw_alloc(size_t size, size_t *cls) {
#if CGR_POOL
    size_t c = (size + 15) >> 4;
    if (c <= CGR_NCLS) {
        *cls = c;
        void *p = cgr_freelist[c];
        if (p) {
            cgr_freelist[c] = *(void **)p;
            memset(p, 0, c << 4);
            return p;
        }
        size_t bytes = c << 4;
        if ((size_t)(cgr_chunk_end[c] - cgr_chunk_cur[c]) < bytes) {
            cgr_chunk_cur[c] = cgr_new_chunk();
            cgr_chunk_end[c] = cgr_chunk_cur[c] + CGR_CHUNK;
        }
        p = cgr_chunk_cur[c];
        cgr_chunk_cur[c] += bytes;
        return p;
    }
#endif
    *cls = 0;
    void *p = calloc(1, size);
    if (!p) cgr_panic("out of memory", 0);
    return p;
}

static void cgr_raw_free(cgr_header *h) {
#if CGR_POOL
    if (h->cls) {
        *(void **)h = cgr_freelist[h->cls];
        cgr_freelist[h->cls] = h;
        return;
    }
#endif
    free(h);
}

static void *cgr_alloc(size_t size, uint16_t tid) {
    size_t cls;
    cgr_header *h = (cgr_header *)cgr_raw_alloc(size, &cls);
    h->cls = (uint8_t)cls;
    h->tid = tid;
    /* Newer objects get a lower level: a new object that points to an older object
       (e.g. a list you extend at the front) then satisfies "support has a lower level" right away. After 2^30
       allocations the counter wraps; that only makes this heuristic hit less often, the invariant (support has
       a lower level) is enforced again at every link. */
    h->level = 0x80000000u - (uint32_t)((uint64_t)cgr_allocs & 0x3fffffffu);
    cgr_allocs++;
    cgr_abytes += size;
    return h;
}

/* ---- shadow stack ---- */
static CGR_TLS cgr_rootent *cgr_stack = NULL;
static CGR_TLS size_t cgr_sp = 0, cgr_capstack = 0;

CGR_COLD void cgr_stack_grow(void) {
    cgr_capstack = cgr_capstack ? cgr_capstack * 2 : 1024;
    cgr_stack = (cgr_rootent *)realloc(cgr_stack, cgr_capstack * sizeof(*cgr_stack));
    if (!cgr_stack) cgr_panic("out of memory", 0);
}

CGR_HOT void cgr_push(void **slot, const cgr_vardesc *d) {
    if (__builtin_expect(cgr_sp == cgr_capstack, 0)) cgr_stack_grow();
    cgr_stack[cgr_sp].slot = slot;
    cgr_stack[cgr_sp].desc = d;
    cgr_sp++;
}

/* ---- coroutines: each with its own shadow stack ----
   The globals cgr_stack/cgr_sp/cgr_capstack/cgr_retreg always belong to the running coroutine; on a switch
   they are saved in the coroutine and those of the next one are loaded (see cgr_switch). The roots of the other
   coroutines are in their saved shadow stacks: a flush scans them all. */
/* ---- defer: deferred calls ----
   defer f(x) creates a record with the (already evaluated) arguments. The records of a coroutine form one stack
   (functions nest, so do their defers); a function remembers the top on entry (_dbase) and on every
   return runs the records above that top, the last one first. Heap arguments in a record are roots (offs/noffs):
   they must live until the call, even if the block containing the defer has already been closed. */
typedef struct cgr_defer {
    struct cgr_defer *next;
    void (*run)(struct cgr_defer *);
    const uint32_t *offs;                   /* places of the heap arguments in the record */
    uint32_t noffs;
} cgr_defer;
static CGR_TLS cgr_defer *cgr_defers = NULL;   /* the stack of the running coroutine */
static CGR_TLS size_t cgr_ndeferroots = 0;     /* heap arguments in all records of this thread */
#define CGR_DEFER_ARG(d, k) (*(cgr_header **)((char *)(d) + (d)->offs[k]))

enum { CGR_G_RUN, CGR_G_WAIT, CGR_G_DEAD };
/* ---- switching between coroutines ----
   On x86-64 and aarch64 with a routine of our own: it saves only what a C function must keep for its caller (the
   callee-saved registers, the floating-point control registers and the stack pointer) on the stack of the coroutine
   it leaves, and takes them from the stack of the one it goes to. swapcontext also saves and restores the signal mask,
   with a system call each time; cgr does not use that, and it made a switch about 20 times slower. On other
   platforms, or with -DCGR_UCONTEXT, swapcontext is used. */
#if (defined(__x86_64__) || defined(__aarch64__)) && !defined(CGR_UCONTEXT)
#define CGR_OWN_SWITCH 1
/* Saves the registers on the current stack, stores the stack pointer in *from and continues on the stack to. */
void cgr_ctx_switch(void **from, void *to);
#if defined(__x86_64__) && defined(_WIN32)
/* Windows x64: arguments in rcx and rdx; rdi, rsi and xmm6-xmm15 are callee-saved too, and the stack bounds in
   the TEB (gs:8 and gs:16) belong to the stack, so they are switched with it. A naked function rather than asm at
   the top level: the compiler then puts it in its section itself. (Top-level asm with .text leaves the assembler in
   the code section without the compiler knowing; GCC 16 with native TLS put the thread-local variables after it
   there, outside the TLS block of each thread. The assembler of PE/COFF has no .pushsection.) */
__attribute__((naked)) void cgr_ctx_switch(void **from, void *to) {   /* (only asm in a naked function) */
    __asm__(
    "    pushq %rbp\n"
    "    pushq %rbx\n"
    "    pushq %rdi\n"
    "    pushq %rsi\n"
    "    pushq %r12\n"
    "    pushq %r13\n"
    "    pushq %r14\n"
    "    pushq %r15\n"
    "    subq $184, %rsp\n"
    "    movups %xmm6, 0(%rsp)\n"
    "    movups %xmm7, 16(%rsp)\n"
    "    movups %xmm8, 32(%rsp)\n"
    "    movups %xmm9, 48(%rsp)\n"
    "    movups %xmm10, 64(%rsp)\n"
    "    movups %xmm11, 80(%rsp)\n"
    "    movups %xmm12, 96(%rsp)\n"
    "    movups %xmm13, 112(%rsp)\n"
    "    movups %xmm14, 128(%rsp)\n"
    "    movups %xmm15, 144(%rsp)\n"
    "    stmxcsr 160(%rsp)\n"
    "    fnstcw 164(%rsp)\n"
    "    movq %gs:8, %rax\n"
    "    movq %rax, 168(%rsp)\n"
    "    movq %gs:16, %rax\n"
    "    movq %rax, 176(%rsp)\n"
    "    movq %rsp, (%rcx)\n"
    "    movq %rdx, %rsp\n"
    "    movups 0(%rsp), %xmm6\n"
    "    movups 16(%rsp), %xmm7\n"
    "    movups 32(%rsp), %xmm8\n"
    "    movups 48(%rsp), %xmm9\n"
    "    movups 64(%rsp), %xmm10\n"
    "    movups 80(%rsp), %xmm11\n"
    "    movups 96(%rsp), %xmm12\n"
    "    movups 112(%rsp), %xmm13\n"
    "    movups 128(%rsp), %xmm14\n"
    "    movups 144(%rsp), %xmm15\n"
    "    ldmxcsr 160(%rsp)\n"
    "    fldcw 164(%rsp)\n"
    "    movq 168(%rsp), %rax\n"
    "    movq %rax, %gs:8\n"
    "    movq 176(%rsp), %rax\n"
    "    movq %rax, %gs:16\n"
    "    addq $184, %rsp\n"
    "    popq %r15\n"
    "    popq %r14\n"
    "    popq %r13\n"
    "    popq %r12\n"
    "    popq %rsi\n"
    "    popq %rdi\n"
    "    popq %rbx\n"
    "    popq %rbp\n"
    "    ret\n");
}
#define CGR_SWITCH_FRAME 248         /* xmm6-15 (160), control registers (8), stack bounds (16), 8 registers */
#elif defined(__x86_64__)
__asm__(
    ".pushsection .text\n"
    ".p2align 4\n"
    ".hidden cgr_ctx_switch\n"
    ".globl cgr_ctx_switch\n"
    ".type cgr_ctx_switch, @function\n"
    "cgr_ctx_switch:\n"
    "    pushq %rbp\n"
    "    pushq %rbx\n"
    "    pushq %r12\n"
    "    pushq %r13\n"
    "    pushq %r14\n"
    "    pushq %r15\n"
    "    subq $8, %rsp\n"
    "    stmxcsr (%rsp)\n"             /* SSE control and status (rounding mode) */
    "    fnstcw 4(%rsp)\n"             /* x87 control word */
    "    movq %rsp, (%rdi)\n"
    "    movq %rsi, %rsp\n"
    "    ldmxcsr (%rsp)\n"
    "    fldcw 4(%rsp)\n"
    "    addq $8, %rsp\n"
    "    popq %r15\n"
    "    popq %r14\n"
    "    popq %r13\n"
    "    popq %r12\n"
    "    popq %rbx\n"
    "    popq %rbp\n"
    "    ret\n"
    ".size cgr_ctx_switch, .-cgr_ctx_switch\n"
    ".popsection\n");
#define CGR_SWITCH_FRAME 56          /* control registers (8) + 6 registers */
#else
__asm__(
    ".pushsection .text\n"
    ".p2align 4\n"
    ".hidden cgr_ctx_switch\n"
    ".globl cgr_ctx_switch\n"
    ".type cgr_ctx_switch, %function\n"
    "cgr_ctx_switch:\n"
    "    sub sp, sp, #176\n"
    "    stp x19, x20, [sp, #0]\n"
    "    stp x21, x22, [sp, #16]\n"
    "    stp x23, x24, [sp, #32]\n"
    "    stp x25, x26, [sp, #48]\n"
    "    stp x27, x28, [sp, #64]\n"
    "    stp x29, x30, [sp, #80]\n"    /* frame pointer and return address */
    "    stp d8, d9, [sp, #96]\n"
    "    stp d10, d11, [sp, #112]\n"
    "    stp d12, d13, [sp, #128]\n"
    "    stp d14, d15, [sp, #144]\n"
    "    mrs x9, fpcr\n"
    "    str x9, [sp, #160]\n"
    "    mov x9, sp\n"
    "    str x9, [x0]\n"
    "    mov sp, x1\n"
    "    ldp x19, x20, [sp, #0]\n"
    "    ldp x21, x22, [sp, #16]\n"
    "    ldp x23, x24, [sp, #32]\n"
    "    ldp x25, x26, [sp, #48]\n"
    "    ldp x27, x28, [sp, #64]\n"
    "    ldp x29, x30, [sp, #80]\n"
    "    ldp d8, d9, [sp, #96]\n"
    "    ldp d10, d11, [sp, #112]\n"
    "    ldp d12, d13, [sp, #128]\n"
    "    ldp d14, d15, [sp, #144]\n"
    "    ldr x9, [sp, #160]\n"
    "    msr fpcr, x9\n"
    "    add sp, sp, #176\n"
    "    ret\n"
    ".size cgr_ctx_switch, .-cgr_ctx_switch\n"
    ".popsection\n");
#endif
#endif

typedef struct cgr_g {
#ifdef CGR_OWN_SWITCH
    void *ctx;                        /* the saved stack pointer (when the coroutine is not running) */
#else
    ucontext_t ctx;
#endif
    cgr_rootent *stack;               /* saved shadow stack (when the coroutine is not running) */
    size_t sp, cap;
    void *retreg;
    int64_t ucall;                    /* cgr_ucall of the coroutine (when it is not running) */
    int state, id;
    struct cgr_g *next;               /* run queue */
    struct cgr_g *all_prev, *all_next;
    void (*fn)(void *);
    void *arg;                        /* argument block of run f(...), freed afterwards */
    char *cstack;
    size_t cstack_size;
    void *asan_fake;
    const void *asan_bottom;
    size_t asan_size;
    struct cgr_worker *w;             /* the worker (thread) this coroutine belongs to */
    cgr_defer *defers;                /* saved defer stack (when the coroutine is not running) */
    cgr_waiter *waiting;              /* the waiters while it waits (one, or one per case of a select) */
    int nwaiting;
    int64_t wake;                     /* time.sleep: wake up at this moment (monotonic clock, ns); in cgr_sleepq */
    cgr_jmpbuf *panic_jmp;              /* where a panic of this coroutine goes (NULL: the panic stops the program) */
    bool panicking;                   /* its deferred calls are running because of a panic */
    bool rescuing;                    /* that panic is of a stack overflow: it runs on a rescue stack */
    bool catching;                    /* testing.catch without fork: its panic is stored, not printed */
    bool deadlocked;                  /* such a coroutine was woken because all coroutines wait (see cgr_deadlock_catch) */
    struct cgr_g *catch_next;         /* the list cgr_catchers */
    bool reporting;                   /* started by done := run/worker f(...): its panic goes to done, not to stderr */
} cgr_g;
static CGR_TLS cgr_g cgr_g0;              /* the first coroutine of this thread (main, or the function of a worker) */
static CGR_TLS cgr_g *cgr_cur = NULL;     /* set by cgr_thread_init */
static CGR_TLS cgr_g *cgr_all = NULL;     /* all living coroutines of this thread */
static CGR_TLS size_t cgr_other_sp = 0;           /* total number of entries on the shadow stacks of the coroutines that are not running */
static CGR_TLS size_t cgr_ngs = 1;                /* number of living coroutines */

/* Is o on the shadow stack or in the return register of a coroutine that is not running? */
static int cgr_rooted_elsewhere(cgr_header *o) {
    for (cgr_g *g = cgr_all; g; g = g->all_next) {
        if (g == cgr_cur) continue;
        if ((cgr_header *)g->retreg == o) return 1;
        for (size_t i = 0; i < g->sp; i++)
            if (*(cgr_header **)g->stack[i].slot == o) return 1;
        for (cgr_defer *d = g->defers; d; d = d->next)
            for (uint32_t k = 0; k < d->noffs; k++)
                if (CGR_DEFER_ARG(d, k) == o) return 1;
    }
    return 0;
}

/* Is o an argument of a deferred call (of the running coroutine)? */
static int cgr_rooted_by_defer(cgr_header *o) {
    for (cgr_defer *d = cgr_defers; d; d = d->next)
        for (uint32_t k = 0; k < d->noffs; k++)
            if (CGR_DEFER_ARG(d, k) == o) return 1;
    return 0;
}

/* ---- candidates: objects that may have lost a root or their support ---- */
static CGR_TLS cgr_header **cgr_cand = NULL;
static CGR_TLS size_t cgr_ncand = 0, cgr_capcand = 0;
static size_t cgr_batch_min = 512;   /* collect this many candidates before a flush */

CGR_COLD void cgr_cand_grow(void) {
    cgr_capcand = cgr_capcand ? cgr_capcand * 2 : 1024;
    cgr_cand = (cgr_header **)realloc(cgr_cand, cgr_capcand * sizeof(*cgr_cand));
    if (!cgr_cand) cgr_panic("out of memory", 0);
}

CGR_HOT void cgr_cand_push(cgr_header *o) {
    if (o->queued) return;
    o->queued = 1;
    if (__builtin_expect(cgr_ncand == cgr_capcand, 0)) cgr_cand_grow();
    cgr_cand[cgr_ncand++] = o;
}

/* ---- objects that must be examined again ("pending") ---- */
static CGR_TLS cgr_header **cgr_pend = NULL;
static CGR_TLS size_t cgr_npend = 0, cgr_cappend = 0;

static void cgr_pend_push(cgr_header *o) {
    o->pend = 1;
    if (cgr_npend == cgr_cappend) {
        cgr_cappend = cgr_cappend ? cgr_cappend * 2 : 64;
        cgr_pend = (cgr_header **)realloc(cgr_pend, cgr_cappend * sizeof(*cgr_pend));
        if (!cgr_pend) cgr_panic("out of memory", 0);
    }
    cgr_pend[cgr_npend++] = o;
}

/* Fast path: a parent that is not pending and has a lower level becomes the new support.
   Such a parent can never be a descendant of o (descendants have a higher level). */
static int cgr_try_link(cgr_header *o) {
    cgr_pref *pa = cgr_parr(o);
    for (uint32_t k = 0; k < o->nparents; k++) {
        cgr_header *p = CGR_PREF_OWNER(pa[k]);
        if (p != o && !p->pend && p->level < o->level) {
            o->sup = p;
            p->sups = 1;
            return 1;
        }
    }
    return 0;
}

/* Slow path, before o and everything it supports are examined again (pending): a parent with a higher level can
   support o too if it is not a descendant of o, that is, if its chain of supports, followed upward, ends without
   meeting o or a pending or dead object. Then the levels along that chain are lowered where needed, so that every
   support stays below what it supports (lowering a support keeps that true for its other children), and o is linked.
   This is the usual case when what still holds o is older than o (levels count down with the allocations): a list
   of modules, a table of functions. Without it, the whole subtree of o is detached and attached again. The work is
   bounded: CGR_RELINK_TRIES parents, each with a chain of at most CGR_RELINK_MAX supports. */
#define CGR_RELINK_MAX 64
#define CGR_RELINK_TRIES 4
static int cgr_try_relink(cgr_header *o) {
    cgr_pref *pa = cgr_parr(o);
    int tries = 0;
    for (uint32_t k = 0; k < o->nparents && tries < CGR_RELINK_TRIES; k++) {
        cgr_header *p = CGR_PREF_OWNER(pa[k]);
        if (p == o || p->pend || p->dead) continue;
        tries++;
        cgr_header *q = p;
        uint32_t n = 0;
        while (q && q != o && !q->pend && !q->dead && n < CGR_RELINK_MAX) {
            q = q->sup;
            n++;
        }
        if (q || o->level <= n + 1) continue;   /* a descendant of o (or not proven otherwise), or no room below o */
        uint32_t want = o->level - 1;
        for (q = p; q && q->level > want; q = q->sup) q->level = want--;
        o->sup = p;
        p->sups = 1;
        return 1;
    }
    return 0;
}

/* The children of an object in the support forest are the heap children with sup == this object;
   so no separate child lists are needed. Rooted children need no support. */
static void cgr_dissolve_children(cgr_header *x) {
    CGR_EACH_CHILD(x, c, f,
        if (c && c->sup == x) {
            c->sup = NULL;
            if (cgr_try_link(c) || cgr_try_relink(c)) continue;   /* another parent supports c (and its subtree) */
            if (c->rmark != cgr_epoch) cgr_pend_push(c);
        }
    );
}

/* o has no support and no root. Detach o and its unrooted support descendants; cgr_collect()
   then rebuilds or frees them. */
static void cgr_mark_pending(cgr_header *o) {
    size_t i = cgr_npend;
    cgr_pend_push(o);
    while (i < cgr_npend) cgr_dissolve_children(cgr_pend[i++]);
}

static void cgr_lost_support(cgr_header *o) {
    if (o->pend || o->dead) return;
    if (cgr_try_link(o) || cgr_try_relink(o)) return;
    cgr_mark_pending(o);
}

/* ---- parent bookkeeping with a hash index for objects with many parents ----
   If an object has a heap array (cparents > 0), a pointer to the index lies before the array, which exists from
   capacity 32 on; that way the array is one allocation. The index is one block: a hash table with 2 * capacity slots
   (a value of the array -> its first position + 1), and per position of the array the next and the previous position
   (+ 1) with the same value; they are 0 for the positions after the last, so that a value that is not there yet
   needs no write to them. The same value occurs many times when one array holds the same object in many elements
   (they all have the same field number): the table has one slot per value and the positions of a value are a chain,
   so that adding and removing one stay constant time (a slot per position made them linear in the number of equal
   values, and filling an array with one string literal quadratic). */
#define CGR_IDX_MIN 5

static inline uint32_t **cgr_idxp(cgr_header *h) { return (uint32_t **)((char *)h->parents.ptr - sizeof(void *)); }
/* the chains: next and previous position + 1 (0: none) */
static inline uint32_t *cgr_idx_next(cgr_header *h) { return *cgr_idxp(h) + ((size_t)2 << h->cparents); }
static inline uint32_t *cgr_idx_prev(cgr_header *h) { return *cgr_idxp(h) + ((size_t)3 << h->cparents); }

static inline uint32_t cgr_hash(cgr_pref e, unsigned bits) {
    return (uint32_t)((e * 0x9E3779B97F4A7C15ULL) >> (64 - bits));
}

static void cgr_idx_insert(cgr_header *h, uint32_t pos) {
    unsigned bits = h->cparents + 1;
    uint32_t mask = (1u << bits) - 1, *idx = *cgr_idxp(h), *nx = cgr_idx_next(h), *pv = cgr_idx_prev(h);
    cgr_pref e = h->parents.ptr[pos];
    uint32_t i = cgr_hash(e, bits);
    while (idx[i]) {
        uint32_t hd = idx[i] - 1;
        if (h->parents.ptr[hd] == e) {   /* the value is there: pos goes into its chain, after the first */
            uint32_t n = nx[hd];
            nx[pos] = n;
            pv[pos] = hd + 1;
            if (n) pv[n - 1] = pos + 1;
            nx[hd] = pos + 1;
            return;
        }
        i = (i + 1) & mask;
    }
    idx[i] = pos + 1;   /* (nx[pos] and pv[pos] are 0: see cgr_parent_remove_idx) */
}

static void cgr_idx_rebuild(cgr_header *h) {
    uint32_t **ip = cgr_idxp(h);
    free(*ip);
    *ip = (uint32_t *)calloc((size_t)4 << h->cparents, sizeof(uint32_t));
    if (!*ip) cgr_panic("out of memory", 0);
    for (uint32_t pos = 0; pos < h->nparents; pos++) cgr_idx_insert(h, pos);
}

/* table index of the entry for e, or UINT32_MAX */
static uint32_t cgr_idx_find(cgr_header *h, cgr_pref e) {
    unsigned bits = h->cparents + 1;
    uint32_t mask = (1u << bits) - 1, *idx = *cgr_idxp(h), i = cgr_hash(e, bits);
    while (idx[i]) {
        if (h->parents.ptr[idx[i] - 1] == e) return i;
        i = (i + 1) & mask;
    }
    return UINT32_MAX;
}

/* remove table entry i with a backward shift (no tombstones needed) */
static void cgr_idx_erase(cgr_header *h, uint32_t i) {
    unsigned bits = h->cparents + 1;
    uint32_t mask = (1u << bits) - 1, j = i, *idx = *cgr_idxp(h);
    for (;;) {
        j = (j + 1) & mask;
        if (!idx[j]) break;
        uint32_t k = cgr_hash(h->parents.ptr[idx[j] - 1], bits);   /* ideal place of the entry at j */
        if ((j > i && (k <= i || k > j)) || (j < i && (k <= i && k > j))) {
            idx[i] = idx[j];
            i = j;
        }
    }
    idx[i] = 0;
}

/* The first parent array (4 entries, after the pointer to the index) comes from the object pool: hundreds of thousands
   of objects get a second parent, and malloc and free cost several times what the pool does. A larger one is malloc'd
   (it can grow with realloc). */
#define CGR_PBLK_SIZE (sizeof(void *) + 4 * sizeof(cgr_pref))
static char *cgr_pblk_alloc(void) {
    size_t cls;
    return (char *)cgr_raw_alloc(CGR_PBLK_SIZE, &cls);   /* (always the same class, or 0: calloc) */
}
static void cgr_pblk_free(char *blk) {
#if CGR_POOL
    size_t cls = (CGR_PBLK_SIZE + 15) >> 4;
    *(void **)blk = cgr_freelist[cls];
    cgr_freelist[cls] = blk;
#else
    free(blk);
#endif
}

CGR_COLD void cgr_pbind_grow(cgr_header *h, cgr_pref e) {
    uint32_t n = h->nparents;
    if (h->cparents == CGR_PCOUNT) {   /* a kept object: only counted */
        h->nparents = n + 1;
        return;
    }
    if (h->cparents == 0) {
        char *blk = cgr_pblk_alloc();
        *(uint32_t **)blk = NULL;
        cgr_pref *a = (cgr_pref *)(blk + sizeof(void *));
        a[0] = h->parents.inl;
        a[1] = e;
        h->parents.ptr = a;
        h->cparents = 2;
        h->nparents = 2;
        return;
    }
    char *blk = (char *)h->parents.ptr - sizeof(void *);
    if (h->cparents == 2) {            /* from the pool: move to malloc */
        char *nb = (char *)malloc(sizeof(void *) + (size_t)n * 2 * sizeof(cgr_pref));
        if (!nb) cgr_panic("out of memory", 0);
        memcpy(nb, blk, CGR_PBLK_SIZE);
        cgr_pblk_free(blk);
        blk = nb;
    } else {
        blk = (char *)realloc(blk, sizeof(void *) + (size_t)n * 2 * sizeof(cgr_pref));
        if (!blk) cgr_panic("out of memory", 0);
    }
    h->parents.ptr = (cgr_pref *)(blk + sizeof(void *));
    h->cparents++;
    if (h->cparents >= CGR_IDX_MIN) cgr_idx_rebuild(h);
    h->parents.ptr[n] = e;
    h->nparents = n + 1;
    if (h->cparents >= CGR_IDX_MIN) cgr_idx_insert(h, n);
}

/* Child h, without support, gets its first parent `owner`: link it to owner right away, as cgr_adopt would do when the
   variable or temporary that still holds h lets go (h then needs no examination at all). That is the usual way a
   structure is built: a new object goes into a field of an older one. Only the simple case, where adopt raises nothing
   but h: h supports nothing and is not a large array, and owner is neither pending nor dead; otherwise adopt does it
   later, as before. */
#define CGR_ADOPT_MAX 2
CGR_COLD void cgr_link_first(cgr_header *h, cgr_header *owner) {
    if (h->pend || h->dead || h->sups || owner == h || owner->pend || owner->dead ||
        owner->level >= UINT32_MAX - 2 * CGR_ADOPT_MAX) return;
    const cgr_type *t = CGR_TYPE(h);
    if (t->arr == CGR_ARR_REFS ? ((cgr_arr *)h)->len > CGR_ADOPT_MAX : t->arr != 0 && t->arr != CGR_ARR_VALS) return;
    if (h->level <= owner->level) h->level = owner->level + 1;
    h->sup = owner;
    owner->sups = 1;
}

/* The heap field with index fidx of object `owner` is going to point to `child`. */
CGR_HOT void cgr_pbind(void *child, void *owner, uint32_t fidx) {
    if (!child) return;
    cgr_header *h = (cgr_header *)child;
    cgr_pref e = CGR_PREF(owner, fidx);
    uint32_t n = h->nparents;
    if (h->cparents == 0) {
        if (n < 1) {
            h->parents.inl = e;
            h->nparents = 1;
            if (!h->sup) cgr_link_first(h, (cgr_header *)owner);
            return;
        }
    } else if (n < (1u << h->cparents)) {   /* (never for a kept object: CGR_PBASE) */
        h->parents.ptr[n] = e;
        h->nparents = n + 1;
        if (h->cparents >= CGR_IDX_MIN) cgr_idx_insert(h, n);
        return;
    } else if (h->cparents == CGR_PCOUNT) {   /* a kept object: only counted (here, without the call) */
        h->nparents = n + 1;
        return;
    }
    cgr_pbind_grow(h, e);
}

static CGR_TLS bool cgr_klits_gone = false;   /* cgr_klits_release has run: the kept objects may go */
/* After cgr_klits_release: a kept object without parents becomes an ordinary object (without parents and support)
   and a candidate, so that the next flush frees it unless a variable still holds it. */
static void cgr_kept_release(cgr_header *h) {
    h->cparents = 0;
    h->nparents = 0;
    h->sup = NULL;
    cgr_cand_push(h);
}
/* A kept object (parents counted) loses a parent; after cgr_klits_release the last one lets it go. */
CGR_COLD int cgr_parent_uncount(cgr_header *h) {
    if (h->nparents == CGR_PBASE) return 0;
    if (--h->nparents == CGR_PBASE && cgr_klits_gone) cgr_kept_release(h);
    return 1;
}

CGR_COLD int cgr_parent_remove_idx(cgr_header *h, cgr_pref e) {
    if (h->cparents == CGR_PCOUNT) return cgr_parent_uncount(h);
    uint32_t t = cgr_idx_find(h, e);
    if (t == UINT32_MAX) return 0;
    cgr_pref *pa = h->parents.ptr;
    uint32_t *idx = *cgr_idxp(h), *nx = cgr_idx_next(h), *pv = cgr_idx_prev(h);
    uint32_t hd = idx[t] - 1, pos, last = h->nparents - 1;
    if (nx[hd]) {   /* e occurs more than once: one of the others goes (any one will do) */
        pos = nx[hd] - 1;
        nx[hd] = nx[pos];
        if (nx[pos]) pv[nx[pos] - 1] = hd + 1;
    } else {
        pos = hd;
        cgr_idx_erase(h, t);
    }
    if (pos != last) {   /* the last position moves to pos: its chain (or its slot) follows */
        cgr_pref m = pa[last];
        pa[pos] = m;
        if (pv[last]) nx[pv[last] - 1] = pos + 1;
        else idx[cgr_idx_find(h, m)] = pos + 1;
        nx[pos] = nx[last];
        pv[pos] = pv[last];
        if (nx[pos]) pv[nx[pos] - 1] = pos + 1;
    }
    nx[last] = pv[last] = 0;
    h->nparents = last;
    return 1;
}

/* Removes the reference of heap field fidx of `owner` from the parents of h; 0 if it was not there. */
CGR_HOT int cgr_parent_remove(cgr_header *h, void *owner, uint32_t fidx) {
    cgr_pref e = CGR_PREF(owner, fidx);
    if (h->cparents >= CGR_IDX_MIN) {
        if (h->cparents == CGR_PCOUNT && h->nparents > CGR_PBASE + 1) {   /* a kept object that keeps a parent */
            h->nparents--;
            return 1;
        }
        return cgr_parent_remove_idx(h, e);   /* (also a kept object that loses its last parent) */
    }
    cgr_pref *pa = cgr_parr(h);
    for (int64_t i = (int64_t)h->nparents - 1; i >= 0; i--) {
        if (pa[i] == e) {
            pa[i] = pa[--h->nparents];
            return 1;
        }
    }
    return 0;
}

/* The heap field fidx of `owner` pointed to `child` and no longer does. */
CGR_HOT void cgr_punbind(void *child, void *owner, uint32_t fidx) {
    if (!child) return;
    cgr_header *h = (cgr_header *)child;
    if (!cgr_parent_remove(h, owner, fidx)) cgr_panic("internal error: field reference not registered", 0);
    if (h->sup == (cgr_header *)owner) {
        cgr_pref *pa = cgr_parr(h);
        for (uint32_t k = 0; k < h->nparents; k++)
            if (CGR_PREF_OWNER(pa[k]) == (cgr_header *)owner) return;   /* the same owner still points to h through another field */
        h->sup = NULL;
        cgr_cand_push(h);                       /* h may have lost its reachability */
    }
}

static void cgr_free_parents(cgr_header *h) {   /* (a kept object is freed only after cgr_kept_release) */
    if (h->cparents) {
        free(*cgr_idxp(h));   /* NULL as long as there is no index */
        char *blk = (char *)h->parents.ptr - sizeof(void *);
        if (h->cparents == 2) cgr_pblk_free(blk);
        else free(blk);
    }
}

/* Fast path for objects that die right after creation. An object without support and without parents
   can only be reachable through the shadow stack. When the last variable lets go of it, it is dead now:
   free it right away (the memory is then hot and available for the next allocation) instead of
   letting it go through the candidate buffer and a flush. */
static int cgr_fastfree = 1;
/* Only scan the stack if it is not deeper than this. Measured on the compiler written in cgr, whose stack is mostly 32 to
   128 deep: a scan of 16 to 32 entries cost twice what the flush it saved costs (32: 10.2 billion instructions for
   cgrc -S of itself, 16: 9.9); the benchmarks in bench/vsgo were the same or slightly faster. */
#define CGR_FAST_MAXSTACK 16

CGR_COLD void cgr_free_now(cgr_header *o) {
    /* o has no parents, no roots and is in no buffer. Its children lose their parent. */
    CGR_EACH_CHILD(o, c, f,
        if (!c) continue;
        cgr_parent_remove(c, o, f);
        if (c->sup == o) {            /* c was supported by o: must be examined again */
            c->sup = NULL;
            cgr_cand_push(c);
        }
    );
    if (__builtin_expect(cgr_tracelevel != 0, 0) && cgr_tl() >= 2)   /* (-1: not read yet in this thread) */
        fprintf(stderr, "[cgr] freed (direct): %s\n", CGR_TYPE(o)->name);
    cgr_free_parents(o);
    cgr_free_data(o);
    cgr_raw_free(o);
    cgr_frees++;
    cgr_fastfrees++;
}

/* The stack scan and the freeing are kept separate (not inline): that keeps the code at every assignment small, and
   that keeps hot loops (e.g. walking a list) easy to optimize. */
/* o has parents but no support. A parent with a lower level can be its support right away (cgr_try_link). Otherwise
   o can take a new level just above a parent and get that parent as support, if the objects that have o as their
   support (and so on) can be raised as well, so that every support keeps a lower level than what it supports. This is
   the usual case when a structure is built from the top down (a new element under an older array or object): without
   it, every such element would wait in the candidate buffer for a flush. Levels are only raised, so nothing else is
   affected. The work is bounded (CGR_ADOPT_MAX objects, and only small arrays); beyond that o goes to the candidates. */
CGR_COLD int cgr_adopt(cgr_header *o) {
    if (o->pend || o->dead) return 0;
    if (cgr_try_link(o)) return 1;
    cgr_header *p = NULL;
    cgr_pref *pa = cgr_parr(o);
    for (uint32_t k = 0; k < o->nparents && !p; k++) {
        cgr_header *q = CGR_PREF_OWNER(pa[k]);
        if (q != o && !q->pend && !q->dead && q->level < UINT32_MAX - 2 * CGR_ADOPT_MAX) p = q;
    }
    if (!p) return 0;
    /* pass 1: which objects must be raised to which level (a support has one parent, so each object comes once) */
    cgr_header *node[CGR_ADOPT_MAX];
    uint32_t lev[CGR_ADOPT_MAX];
    int n = 0;
    node[n] = o; lev[n] = p->level + 1; n++;
    for (int i = 0; i < n; i++) {
        cgr_header *x = node[i];
        const cgr_type *t = CGR_TYPE(x);
        if (t->arr == CGR_ARR_REFS ? ((cgr_arr *)x)->len > CGR_ADOPT_MAX : t->arr != 0 && t->arr != CGR_ARR_VALS) return 0;
        if (!x->sups) continue;   /* (most objects support nothing: no need to look at their children) */
        int any = 0;
        CGR_EACH_CHILD(x, c, f,
            if (c && c->sup == x) {
                any = 1;
                if (c->level <= lev[i]) {
                    if (n == CGR_ADOPT_MAX || c == p) return 0;
                    node[n] = c; lev[n] = lev[i] + 1; n++;
                }
            }
        );
        if (!any) x->sups = 0;   /* it supports nothing now: the next adoption need not look either */
    }
    /* pass 2: raise them, and link o */
    for (int i = 0; i < n; i++)
        if (node[i]->level < lev[i]) node[i]->level = lev[i];
    o->level = lev[0];
    o->sup = p;
    p->sups = 1;
    return 1;
}

/* o has no parents and no support: free it if no other root holds it. */
CGR_COLD void cgr_drop_unrooted(cgr_header *o) {
    for (size_t i = cgr_sp; i-- > 0;)   /* from the top: another root is usually that of a caller close by */
        if (*(cgr_header **)cgr_stack[i].slot == o) return;   /* still rooted by another variable */
    if ((cgr_header *)cgr_retreg == o) return;                /* the current return value */
    if (cgr_ndeferroots && cgr_rooted_by_defer(o)) return;    /* an argument of a deferred call */
    if (cgr_ngs > 1 && cgr_rooted_elsewhere(o)) return;       /* rooted in another coroutine */
    cgr_free_now(o);
}

/* Called millions of times, mostly to put o in the candidate buffer: kept small (the scan and the adoption are functions
   of their own), so that it saves and restores few registers. */
CGR_COLD void cgr_drop_slow(cgr_header *o) {
    if (o->nparents == 0) {
        /* with other coroutines: also scan their shadow stacks (as long as they are small together) */
        if (!o->queued && cgr_sp + cgr_other_sp + cgr_ndeferroots <= CGR_FAST_MAXSTACK && cgr_ngs <= 8 && cgr_fastfree) {
            cgr_drop_unrooted(o);
            return;
        }
    } else if (cgr_fastfree && cgr_adopt(o)) {
        return;
    }
    cgr_cand_push(o);
}

/* A variable no longer points to o. If o has support, it stays proven reachable. */
CGR_HOT void cgr_drop(cgr_header *o) {
    if (o->sup) return;
    cgr_drop_slow(o);
}

/* End of scope: cut the shadow stack back to `target`; the values become candidates. */
CGR_HOT void cgr_popto(size_t target) {
    while (cgr_sp > target) {
        cgr_sp--;
        cgr_header *o = *(cgr_header **)cgr_stack[cgr_sp].slot;
        if (o) cgr_drop(o);
    }
}

/* ---- rebuilding and cleaning up ---- */
static CGR_TLS cgr_header **cgr_fwd = NULL;        /* work list for attaching forward again */
static CGR_TLS size_t cgr_nfwd = 0, cgr_capfwd = 0;
static CGR_TLS cgr_header **cgr_grave = NULL;      /* objects declared dead, freed at the end */
static CGR_TLS size_t cgr_ngrave = 0, cgr_capgrave = 0;

static void cgr_fwd_push(cgr_header *o) {
    if (cgr_nfwd == cgr_capfwd) {
        cgr_capfwd = cgr_capfwd ? cgr_capfwd * 2 : 64;
        cgr_fwd = (cgr_header **)realloc(cgr_fwd, cgr_capfwd * sizeof(*cgr_fwd));
        if (!cgr_fwd) cgr_panic("out of memory", 0);
    }
    cgr_fwd[cgr_nfwd++] = o;
}

/* x is proven reachable: its pending children can be attached under it. */
static void cgr_certify_children(cgr_header *x) {
    CGR_EACH_CHILD(x, c, f,
        if (c && c->pend) {
            c->level = x->level + 1;   /* c has no support children any more, so it is free to choose */
            c->sup = x;
            x->sups = 1;
            c->pend = 0;
            cgr_fwd_push(c);
        }
    );
}

/* A dead object no longer points to its children; remove its fields from their parents. */
static void cgr_unlink_dead_children(cgr_header *x) {
    CGR_EACH_CHILD(x, c, f,
        if (!c || c->dead) continue;
        cgr_parent_remove(c, x, f);
        if (c->sup == x) c->sup = NULL;   /* cannot happen; for safety */
    );
}

static void cgr_collect(void) {
    /* 1. Anchors: pending objects that are rooted, or have a parent outside the pending set. */
    for (size_t i = 0; i < cgr_npend; i++) {
        cgr_header *o = cgr_pend[i];
        if (o->rmark == cgr_epoch) { o->pend = 0; cgr_fwd_push(o); continue; }
        cgr_pref *pa = cgr_parr(o);
        for (uint32_t k = 0; k < o->nparents; k++) {
            cgr_header *p = CGR_PREF_OWNER(pa[k]);
            if (p != o && !p->pend) {
                o->level = p->level + 1;
                o->sup = p;
                p->sups = 1;
                o->pend = 0;
                cgr_fwd_push(o);
                break;
            }
        }
    }
    /* 2. Forward: everything reachable from an anchor gets support again. */
    while (cgr_nfwd > 0) cgr_certify_children(cgr_fwd[--cgr_nfwd]);
    /* 3. What is still pending is unreachable. */
    size_t g0 = cgr_ngrave;
    for (size_t i = 0; i < cgr_npend; i++) {
        cgr_header *o = cgr_pend[i];
        if (!o->pend) continue;
        o->dead = 1;
        if (cgr_ngrave == cgr_capgrave) {
            cgr_capgrave = cgr_capgrave ? cgr_capgrave * 2 : 64;
            cgr_grave = (cgr_header **)realloc(cgr_grave, cgr_capgrave * sizeof(*cgr_grave));
            if (!cgr_grave) cgr_panic("out of memory", 0);
        }
        cgr_grave[cgr_ngrave++] = o;
    }
    cgr_npend = 0;
    for (size_t i = g0; i < cgr_ngrave; i++) cgr_unlink_dead_children(cgr_grave[i]);
    int trace_free = cgr_tl() >= 2;
    for (size_t i = g0; i < cgr_ngrave; i++) {
        cgr_header *h = cgr_grave[i];
        if (trace_free) fprintf(stderr, "[cgr] freed: %s\n", CGR_TYPE(h)->name);
        cgr_free_parents(h);
        cgr_free_data(h);
        cgr_raw_free(h);
        cgr_frees++;
    }
    cgr_ngrave = g0;
}

/* Diagnostics (CGR_TRACE=3): who holds what? */
static void cgr_dump_roots(void) {
    static const char *kinds[] = { "local", "parameter", "temporary" };
    /* (%lu, not %zu: the C library msvcrt of Windows does not know %zu, and MinGW warns about it) */
    fprintf(stderr, "[cgr] shadow stack (%lu entries):\n", (unsigned long)cgr_sp);
    for (size_t i = 0; i < cgr_sp; i++) {
        cgr_header *o = *(cgr_header **)cgr_stack[i].slot;
        const cgr_vardesc *d = cgr_stack[i].desc;
        fprintf(stderr, "[cgr]   %-9s %-12s depth %u -> %s\n", kinds[d->kind], d->name, (unsigned)d->depth,
                o ? CGR_TYPE(o)->name : "nil");
    }
}

/* The actual work, deferred and done at once. */
static void cgr_flush(void) {
    cgr_flushes++;
    cgr_epoch++;
    if (cgr_tl() >= 3) cgr_dump_roots();
    /* 1. mark roots: one scan of the shadow stack (plus the current return value) */
    for (size_t i = 0; i < cgr_sp; i++) {
        cgr_header *o = *(cgr_header **)cgr_stack[i].slot;
        if (o) o->rmark = cgr_epoch;
    }
    if (cgr_retreg) ((cgr_header *)cgr_retreg)->rmark = cgr_epoch;
    for (cgr_defer *d = cgr_defers; d; d = d->next)      /* arguments of deferred calls */
        for (uint32_t k = 0; k < d->noffs; k++)
            if (CGR_DEFER_ARG(d, k)) CGR_DEFER_ARG(d, k)->rmark = cgr_epoch;
    for (cgr_g *g = cgr_all; g; g = g->all_next) {   /* the other coroutines */
        if (g == cgr_cur) continue;
        for (size_t i = 0; i < g->sp; i++) {
            cgr_header *o = *(cgr_header **)g->stack[i].slot;
            if (o) o->rmark = cgr_epoch;
        }
        if (g->retreg) ((cgr_header *)g->retreg)->rmark = cgr_epoch;
        for (cgr_defer *d = g->defers; d; d = d->next)
            for (uint32_t k = 0; k < d->noffs; k++)
                if (CGR_DEFER_ARG(d, k)) CGR_DEFER_ARG(d, k)->rmark = cgr_epoch;
    }
    /* 2. candidates: without support and without a root they look for new support or become pending */
    for (size_t i = 0; i < cgr_ncand; i++) {
        cgr_header *o = cgr_cand[i];
        o->queued = 0;
        if (o->dead || o->pend || o->sup || o->rmark == cgr_epoch) continue;
        /* no root (the marks above cover them all) and no parent: dead, without the detour through pending. What it
           supported becomes a candidate and comes later in this loop. */
        if (o->nparents == 0 && cgr_fastfree) { cgr_free_now(o); continue; }
        cgr_lost_support(o);
    }
    cgr_ncand = 0;
    cgr_abytes = 0;
    /* 3. attach again and clean up */
    if (cgr_npend) cgr_collect();
    /* at the end, what was freed can let go of kept objects (cgr_parent_uncount): clean up those as well */
    if (cgr_klits_gone && cgr_ncand) cgr_flush();
}

/* Flush when there are enough candidates (at least as many as the stack is deep, so the scan pays
   for itself), or when a lot of memory has been allocated. CGR_BATCH=0 flushes at every cleanup point (for tests). */
CGR_HOT int cgr_gc_due(void) {
    size_t roots = cgr_sp + cgr_other_sp;
    size_t need = roots > cgr_batch_min ? roots : cgr_batch_min;   /* the scan must pay for itself */
    return cgr_batch_min == 0 || cgr_ncand >= need || cgr_abytes > ((size_t)64 << 20);
}
#define cgr_gc() do { if (cgr_ncand >= (cgr_batch_min ? cgr_batch_min : 1) && cgr_gc_due()) cgr_flush(); } while (0)

static void cgr_thread_init(void) {
    cgr_klits_gone = false;
    cgr_cur = &cgr_g0;
    cgr_all = &cgr_g0;
    cgr_ngs = 1;
}

/* CGR_TIME (set, and not 0): the program reports on stderr when it reaches the steps of starting up (main; with a
   window: the window, WebView2 and the first page), measured from the start of main, and on Windows also how long
   the start of the process took before main. (cgrc reports the steps of the build with the same variable.) */
static int cgr_timing = -1;
static double cgr_time0 = 0, cgr_timelast = 0;
static double cgr_time_now(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (double)ts.tv_sec + (double)ts.tv_nsec / 1e9;
}
static void cgr_ptime(const char *step) {
    if (cgr_timing < 0) {
        const char *e = getenv("CGR_TIME");
        cgr_timing = e && *e && strcmp(e, "0") != 0;
        cgr_time0 = cgr_timelast = cgr_time_now();
    }
    if (!cgr_timing) return;
    double now = cgr_time_now();
    fprintf(stderr, "[cgr time] %-36s %7.3fs   (at %.3fs)\n", step, now - cgr_timelast, now - cgr_time0);
    cgr_timelast = now;
}

/* ---- reads that wait, and the end of the program ----
   A thread that waits in a read of a stream (stdin, a pipe) holds the lock of that stream all the while. exit() flushes
   every stream before the program ends, and takes the lock of each for that: the program hung at the end of main, and
   in os.exit, while a worker waited for input (as the reader of the language server does). The reads note their
   stream in cgr_readers while they wait. cgr_readers_atexit, registered first and so run last of the functions of
   atexit, lets the flush pass those streams by: on Linux by turning off the locking of the stream (the program ends,
   so the reader no longer counts); elsewhere, where that is not possible, by ending the program at once after
   flushing stdout and stderr (with the exit code that the program ends with). */
#define CGR_NREADERS 64
static FILE *_Atomic cgr_readers[CGR_NREADERS];
static int cgr_read_begin(FILE *f) {
    for (int i = 0; i < CGR_NREADERS; i++) {
        FILE *none = NULL;
        if (atomic_compare_exchange_strong(&cgr_readers[i], &none, f)) return i;
    }
    return -1;
}
static void cgr_read_end(int i) {
    if (i >= 0) atomic_store(&cgr_readers[i], NULL);
}
#ifdef _WIN32
static void cgr_w_restore_cp(void);
#endif
static void cgr_readers_atexit(void) {
    for (int i = 0; i < CGR_NREADERS; i++) {
        FILE *f = atomic_load(&cgr_readers[i]);
        if (!f) continue;
#if defined(__linux__)
        __fsetlocking(f, FSETLOCKING_BYCALLER);
#else
        if (f != stdout) fflush(stdout);
        if (f != stderr) fflush(stderr);
#ifdef _WIN32
        cgr_w_restore_cp();
#endif
        _exit(atomic_load(&cgr_exit_code));
#endif
    }
}

static void cgr_init(void) {
    atexit(cgr_readers_atexit);
    cgr_ptime("main starts");
#ifdef _WIN32
    if (cgr_timing) {   /* the process itself: from its creation (DLLs loaded, constructors) to main */
        FILETIME c, e, k, u, now;
        if (GetProcessTimes(GetCurrentProcess(), &c, &e, &k, &u)) {
            GetSystemTimeAsFileTime(&now);
            ULONGLONG a = ((ULONGLONG)c.dwHighDateTime << 32) | c.dwLowDateTime;
            ULONGLONG b = ((ULONGLONG)now.dwHighDateTime << 32) | now.dwLowDateTime;
            fprintf(stderr, "[cgr time]   (the process started %.3fs before main)\n", (double)(b - a) / 1e7);
        }
    }
#endif
    cgr_thread_init();
    cgr_tl();
    const char *b = getenv("CGR_BATCH");
    if (b) cgr_batch_min = (size_t)atol(b);
    const char *f = getenv("CGR_FASTFREE");   /* 0 = fast path disabled (for tests and measurements) */
    if (f) cgr_fastfree = atoi(f);
}

/* var = src for a stack variable: just a store; the old value may become a candidate. */
#define CGR_SET(var, src) do {                          \
        cgr_header *ko_ = (cgr_header *)(var);          \
        (var) = (src);                                  \
        if (ko_ && ko_ != (cgr_header *)(var)) cgr_drop(ko_); \
    } while (0)

/* owner->field = src for a heap field (fidx = index of this field among the heap fields of the type):
   not a root, but a parent registration at the child. */
#define CGR_FSTORE(owner, field, fidx, src) do {        \
        __typeof__(owner) kw_ = (owner);                \
        void *ko_ = (void *)(kw_->field);               \
        void *kn_ = (void *)(src);                      \
        if (ko_ != kn_) {                               \
            cgr_pbind(kn_, kw_, (fidx));                \
            kw_->field = (__typeof__(kw_->field))kn_;   \
            cgr_punbind(ko_, kw_, (fidx));              \
        }                                               \
    } while (0)

#define CGR_PUSH(var, desc) cgr_push((void **)&(var), (desc))

/* ---- constants computed at start-up ----
   Their values are frozen: every object in them gets the flag frozen, and every change of an object (a field, an
   element, append, sort, m.set, ...) first passes it through cgr_w, which panics on a frozen one. The root of each
   constant is kept alive by giving it a fixed support, cgr_kanchor (level 0, never pending): the support forest then
   treats it as reachable for good, without a root on any shadow stack, and the rest of the value hangs under it as
   usual. A worker gets a copy of the constants of the worker that starts it (cgr_kexport/cgr_kimport, generated). */
CGR_COLD __attribute__((noreturn)) void cgr_frozen_panic(int line) {
    cgr_panic("cannot change the value of a constant", line);
}
static inline void *cgr_w(void *o, int line) {
    if (__builtin_expect(((cgr_header *)o)->frozen, 0)) cgr_frozen_panic(line);
    return o;
}
static CGR_TLS cgr_header cgr_kanchor;
static void **(*cgr_kexport)(void) = NULL;
static void (*cgr_kimport)(void **) = NULL;
static void (*cgr_krelease)(void) = NULL;

/* Freeze o and everything it refers to. */
static void cgr_freeze(cgr_header *o) {
    if (!o || o->frozen) return;
    size_t n = 0, cap = 64;
    cgr_header **st = (cgr_header **)malloc(cap * sizeof *st);
    if (!st) cgr_panic("out of memory", 0);
    o->frozen = 1;
    st[n++] = o;
    while (n) {
        cgr_header *x = st[--n];
        CGR_EACH_CHILD(x, c, f,
            if (c && !c->frozen) {
                c->frozen = 1;
                if (n == cap) {
                    cap *= 2;
                    st = (cgr_header **)realloc(st, cap * sizeof *st);
                    if (!st) cgr_panic("out of memory", 0);
                }
                st[n++] = c;
            }
        );
    }
    free(st);
}

/* The values of constants whose parents are counted, as those of a literal (see cgr_kpin); cgr_klits_release lets go
   of them. */
static CGR_TLS cgr_header **cgr_kconsts = NULL;
static CGR_TLS size_t cgr_nkconsts = 0, cgr_capkconsts = 0;
/* o becomes the value of a constant: frozen, and alive until cgr_kunpin. A value without parents (as it is when it
   has just been computed) from now on has its parents counted, as a literal (CGR_PCOUNT): a constant such as an
   empty array that every node of a tree points to would otherwise collect a parent array with a hash index. It then
   lets go with the literals (cgr_klits_release), and cgr_kunpin passes it by, as it does a literal that is the value
   of a constant. */
static void cgr_kpin(void *o) {
    if (!o) return;
    cgr_header *h = (cgr_header *)o;
    cgr_freeze(h);
    h->sup = &cgr_kanchor;
    if (h->cparents == 0 && h->nparents == 0) {
        if (cgr_nkconsts == cgr_capkconsts) {
            cgr_capkconsts = cgr_capkconsts ? cgr_capkconsts * 2 : 64;
            cgr_kconsts = (cgr_header **)realloc(cgr_kconsts, cgr_capkconsts * sizeof(*cgr_kconsts));
            if (!cgr_kconsts) cgr_panic("out of memory", 0);
        }
        h->cparents = CGR_PCOUNT;
        h->nparents = CGR_PBASE;
        cgr_kconsts[cgr_nkconsts++] = h;
    }
}
/* At the end: the constants let go of their values; the next flush frees them. (First all, then the candidates: two
   constants can have the same value.) */
static void cgr_kunpin(void *o) {
    if (o && ((cgr_header *)o)->sup == &cgr_kanchor && ((cgr_header *)o)->cparents != CGR_PCOUNT)
        ((cgr_header *)o)->sup = NULL;
}
static void cgr_kunpinned(void *o) {   /* (a kept object, as a literal, goes with cgr_klits_release) */
    if (o && ((cgr_header *)o)->cparents != CGR_PCOUNT) cgr_cand_push((cgr_header *)o);
}
#define CGR_POPTO(target) cgr_popto(target)

/* A return value stays a root (cgr_retreg) until the caller has put it in a slot of its own. */
static void cgr_ret_set(void *obj) { cgr_retreg = obj; }
static void cgr_ret_clear(void) { cgr_retreg = NULL; }

static void cgr_defer_push(cgr_defer *d) {
    d->next = cgr_defers;
    cgr_defers = d;
    cgr_ndeferroots += d->noffs;
}

/* Run the deferred calls above base, the last one first. A record stays on the stack (and its arguments
   rooted) while its call runs; defers made by that call itself are above it and are done by the time it returns. */
static void cgr_run_defers(cgr_defer *base) {
    while (cgr_defers != base) {
        cgr_defer *d = cgr_defers;
        d->run(d);
        cgr_defers = d->next;
        cgr_ndeferroots -= d->noffs;
        for (uint32_t k = 0; k < d->noffs; k++)
            if (CGR_DEFER_ARG(d, k)) cgr_drop(CGR_DEFER_ARG(d, k));
        free(d);
    }
}

/* ---- workers: the shared state ----
   Every worker has a condition variable to wait on when it has nothing to do, and a list of its coroutines
   that were woken by another worker (through a link). cgr_wlock protects those lists, the counts and all links. */
typedef struct cgr_worker {
    pthread_t th;
    pthread_cond_t cond;
    cgr_g *remote_h, *remote_t;
    atomic_bool has_remote;
    bool idle;                        /* waits without anything to do (under cgr_wlock; counts in cgr_nidle) */
    void (*main)(void **args);
    void **args;
    void **consts;                    /* copies of the constants of the worker that started it */
    int id;
    bool polling;                     /* waits for the network (under cgr_wlock): wake it through wakefd */
    int wakefd;                       /* the write end of its wake-up channel for the network poller */
} cgr_worker;
static pthread_mutex_t cgr_wlock = PTHREAD_MUTEX_INITIALIZER;
static int cgr_nworkers = 1;              /* living workers, including main (under cgr_wlock) */
static int cgr_nidle = 0;                 /* workers waiting without anything to do (under cgr_wlock) */
static atomic_int cgr_workerids = 0;
static cgr_worker cgr_mainworker = { .cond = PTHREAD_COND_INITIALIZER };
static CGR_TLS cgr_worker *cgr_self = NULL;

/* ---- scheduler: cooperative coroutines on one OS thread ----
   Exactly one of them runs at any time. Switching only happens at a channel operation that must wait, at yield() and
   when a coroutine is done. Therefore the rest of the runtime stays single-threaded. A new coroutine
   (run f(...)) goes to the back of the run queue and only runs when the current one waits or calls yield(). */
static CGR_TLS cgr_g *cgr_runq = NULL, *cgr_runq_tail = NULL;
static CGR_TLS cgr_g *cgr_dead = NULL;            /* done; its C stack is freed by whoever runs next */
static CGR_TLS cgr_g *cgr_prev = NULL;            /* the coroutine that was switched out last (for ASan) */
static size_t cgr_gstack_size = 256 * 1024;
static CGR_TLS int cgr_gids = 0;
#define CGR_NSTACKCACHE 1024   /* saved C stacks for reuse (only touched pages cost memory) */
static CGR_TLS char *cgr_stackcache[CGR_NSTACKCACHE];
static CGR_TLS int cgr_nstackcache = 0;

static void cgr_q_push(cgr_g **h, cgr_g **t, cgr_g *g) {
    g->next = NULL;
    if (*t) (*t)->next = g; else *h = g;
    *t = g;
}
static cgr_g *cgr_q_pop(cgr_g **h, cgr_g **t) {
    cgr_g *g = *h;
    if (g) { *h = g->next; if (!*h) *t = NULL; g->next = NULL; }
    return g;
}
static void cgr_ready(cgr_g *g) { g->state = CGR_G_RUN; cgr_q_push(&cgr_runq, &cgr_runq_tail, g); }

/* Wake coroutine g (cgr_wlock must be held if g belongs to another worker). */
static void cgr_wake_g(cgr_g *g) {
    if (!g->w || g->w == cgr_self) { cgr_ready(g); return; }
    cgr_q_push(&g->w->remote_h, &g->w->remote_t, g);
    atomic_store(&g->w->has_remote, true);
    if (g->w->idle) {                 /* stop counting it as waiting right away: otherwise a worker that stops now could */
        g->w->idle = false;           /* see a deadlock that is not there */
        cgr_nidle--;
    }
    pthread_cond_signal(&g->w->cond);
    if (g->w->polling) {              /* it waits in epoll/poll, not on cond */
        uint64_t one = 1;
        ssize_t r = write(g->w->wakefd, &one, sizeof one);
        (void)r;
        g->w->polling = false;
    }
}

static void cgr_drain_remote(void) {   /* cgr_wlock held */
    cgr_g *g;
    while ((g = cgr_q_pop(&cgr_self->remote_h, &cgr_self->remote_t))) cgr_ready(g);
    atomic_store(&cgr_self->has_remote, false);
}

/* ---- sleeping (time.sleep) ----
   A sleeping coroutine is in cgr_sleepq (per worker, sorted by wake time, through next). cgr_pick puts the ones whose
   turn it is back in the run queue; if there is nothing to do but someone sleeps, the worker waits until the first
   wake time (or until another worker wakes it). A worker with sleepers does not count as waiting: sleeping is no deadlock. */
static CGR_TLS cgr_g *cgr_sleepq = NULL;

static int64_t cgr_mono(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (int64_t)ts.tv_sec * 1000000000 + ts.tv_nsec;
}

static void cgr_wake_sleepers(void) {
    if (!cgr_sleepq) return;
    int64_t now = cgr_mono();
    while (cgr_sleepq && cgr_sleepq->wake <= now) {
        cgr_g *g = cgr_sleepq;
        cgr_sleepq = g->next;
        cgr_ready(g);
    }
}

/* cgr_nap sleeps d nanoseconds. On Windows with a high-resolution waitable timer (Windows 10 1803 and later), which
   keeps to the millisecond whatever the timer resolution of the system is; otherwise nanosleep. */
static void cgr_nap(int64_t d) {
#ifdef _WIN32
    static CGR_TLS HANDLE timer = NULL;
    static CGR_TLS bool tried = false;
    if (!tried) {
        tried = true;
        timer = CreateWaitableTimerExW(NULL, NULL, 0x2 /* CREATE_WAITABLE_TIMER_HIGH_RESOLUTION */, TIMER_ALL_ACCESS);
    }
    if (timer) {
        LARGE_INTEGER due;
        due.QuadPart = -(d / 100 > 0 ? d / 100 : 1);   /* relative, in units of 100 ns */
        if (SetWaitableTimer(timer, &due, 0, NULL, NULL, FALSE)) {
            WaitForSingleObject(timer, INFINITE);
            return;
        }
    }
#endif
    struct timespec ts = { (time_t)(d / 1000000000), (long)(d % 1000000000) };
    nanosleep(&ts, NULL);
}

/* Wait (without anything to do) until the first sleeper must wake up; cgr_wlock held if w is not NULL. */
static void cgr_wait_sleeper(cgr_worker *w) {
    int64_t d = cgr_sleepq->wake - cgr_mono();
    if (d <= 0) return;
    if (!w) {
        cgr_nap(d);
        return;
    }
    struct timespec abs;
    clock_gettime(CLOCK_REALTIME, &abs);   /* the condition variable uses the ordinary clock */
    int64_t ns = abs.tv_nsec + d % 1000000000;
    abs.tv_sec += (time_t)(d / 1000000000 + ns / 1000000000);
    abs.tv_nsec = (long)(ns % 1000000000);
    pthread_cond_timedwait(&w->cond, &cgr_wlock, &abs);
}


/* ---- waiting for the network ----
   A socket is non-blocking. An operation that would block (EAGAIN) registers the coroutine as the reader or writer of
   its cgr_netfd and parks; the worker's poller wakes it when the socket is ready (epoll with edge triggering on Linux,
   poll() elsewhere or with -DCGR_NET_POLL). The poller runs when the worker has nothing else to do (then it waits in
   epoll/poll, until the first sleeper or deadline, or until another worker wakes it through its wake-up channel), and
   now and then in between (every CGR_NET_TICKS switches), so ready connections are not starved by busy coroutines.
   A worker that waits for the network does not count as idle: that is no deadlock. Every operation is tried first:
   an edge that was reported while nobody waited is not needed, the data is just read. */
#ifndef _WIN32
#include <poll.h>
#include <fcntl.h>
#include <unistd.h>
#endif
#if defined(__linux__) && !defined(CGR_NET_POLL)
#define CGR_EPOLL 1
#include <sys/epoll.h>
#include <sys/eventfd.h>
#endif
typedef struct cgr_netfd {
    int fd;
    int kind;                         /* 0 TCP connection, 1 listener, 2 UDP, 3 internal (the DNS pipe) */
    int epfd;                         /* the epoll it is registered with, or -1 */
    struct cgr_g *rg, *wg;            /* the coroutine waiting to read / to write */
    int64_t rdl, wdl;                 /* their deadlines (monotonic ns), 0: none */
    bool rto, wto;                    /* that wait ended by its deadline */
    bool queued, closed;
    int users;                        /* coroutines inside a wait (a close while they wait frees it after them) */
    int64_t timeout;                  /* per operation, ns; 0: none */
    struct cgr_netfd *qprev, *qnext;  /* in cgr_netq while someone waits */
    uint8_t *rbuf;                    /* read buffer of a TCP connection: rbuf[rpos..rlen) is unread */
    size_t rpos, rlen, rcap;
    void *ssl;                        /* a TLS connection: its SSL (OpenSSL), or NULL */
    void *sslctx;                     /* a TLS listener: the SSL_CTX with its certificate */
#ifdef CGR_ASAN
    struct cgr_netfd *aprev, *anext;  /* in cgr_netall (see cgr_netfd_new) */
#endif
} cgr_netfd;
static CGR_TLS cgr_netfd *cgr_netq = NULL;  /* the netfds with a waiting coroutine */
static CGR_TLS int cgr_nnet = 0;           /* coroutines waiting for the network */
static CGR_TLS int cgr_netticks = 0;
static CGR_TLS int cgr_pollfd = -1;        /* the epoll of this worker (or -2 with poll()) */
static CGR_TLS int cgr_wakerd = -1;        /* the read end of the wake-up channel */
#define CGR_NET_TICKS 61

static void cgr_net_init(void) {
    if (cgr_pollfd != -1) return;
    int fds[2];
#ifdef CGR_EPOLL
    cgr_pollfd = epoll_create1(EPOLL_CLOEXEC);
    if (cgr_pollfd < 0) cgr_panic("cannot create the network poller", 0);
    fds[0] = fds[1] = eventfd(0, EFD_NONBLOCK | EFD_CLOEXEC);
    if (fds[0] < 0) cgr_panic("cannot create the network poller", 0);
    struct epoll_event ev = { .events = EPOLLIN, .data = { .ptr = NULL } };
    epoll_ctl(cgr_pollfd, EPOLL_CTL_ADD, fds[0], &ev);
#else
    cgr_pollfd = -2;
    if (pipe(fds)) cgr_panic("cannot create the network poller", 0);
    for (int i = 0; i < 2; i++) {
        fcntl(fds[i], F_SETFL, fcntl(fds[i], F_GETFL) | O_NONBLOCK);
        fcntl(fds[i], F_SETFD, FD_CLOEXEC);
    }
#endif
    cgr_wakerd = fds[0];
    if (cgr_self) {
        pthread_mutex_lock(&cgr_wlock);
        cgr_self->wakefd = fds[1];
        pthread_mutex_unlock(&cgr_wlock);
    }
}

static void cgr_net_drainwake(void) {
    uint64_t buf[8];
    while (read(cgr_wakerd, buf, sizeof buf) > 0) {}
}

static void cgr_net_unqueue(cgr_netfd *n) {
    if (!n->queued || n->rg || n->wg) return;
    if (n->qprev) n->qprev->qnext = n->qnext; else cgr_netq = n->qnext;
    if (n->qnext) n->qnext->qprev = n->qprev;
    n->qprev = n->qnext = NULL;
    n->queued = false;
}

/* Wake the reader (w = 0) or the writer (w = 1) of n, if there is one. */
static void cgr_net_wake(cgr_netfd *n, int w, bool timedout) {
    cgr_g *g = w ? n->wg : n->rg;
    if (!g) return;
    if (w) { n->wg = NULL; n->wto = timedout; } else { n->rg = NULL; n->rto = timedout; }
    cgr_nnet--;
    cgr_ready(g);
    cgr_net_unqueue(n);
}

/* The first deadline of a waiting coroutine, or 0. */
static int64_t cgr_net_deadline(void) {
    int64_t d = 0;
    for (cgr_netfd *n = cgr_netq; n; n = n->qnext) {
        if (n->rg && n->rdl && (!d || n->rdl < d)) d = n->rdl;
        if (n->wg && n->wdl && (!d || n->wdl < d)) d = n->wdl;
    }
    return d;
}

/* Look for ready sockets: wait at most wait ns (-1: until something happens), wake their coroutines, and wake the
   ones whose deadline has passed. */
static void cgr_net_poll(int64_t wait) {
    int ms = wait < 0 ? -1 : (int)((wait + 999999) / 1000000);
    if (wait > (int64_t)1 << 40) ms = 1 << 20;
#ifdef CGR_EPOLL
    struct epoll_event evs[128];
    int k = epoll_wait(cgr_pollfd, evs, 128, ms);
    for (int i = 0; i < k; i++) {
        cgr_netfd *n = (cgr_netfd *)evs[i].data.ptr;
        uint32_t e = evs[i].events;
        if (!n) { cgr_net_drainwake(); continue; }
        if (e & (EPOLLIN | EPOLLERR | EPOLLHUP | EPOLLRDHUP)) cgr_net_wake(n, 0, false);
        if (e & (EPOLLOUT | EPOLLERR | EPOLLHUP)) cgr_net_wake(n, 1, false);
    }
#else
    int cnt = 1;
    for (cgr_netfd *n = cgr_netq; n; n = n->qnext) cnt++;
    struct pollfd stackfds[64], *fds = cnt <= 64 ? stackfds : (struct pollfd *)malloc(sizeof(struct pollfd) * (size_t)cnt);
    cgr_netfd *small[64], **who = cnt <= 64 ? small : (cgr_netfd **)malloc(sizeof(cgr_netfd *) * (size_t)cnt);
    if (!fds || !who) cgr_panic("out of memory", 0);
    fds[0].fd = cgr_wakerd; fds[0].events = POLLIN; fds[0].revents = 0;
    int m = 1;
    for (cgr_netfd *n = cgr_netq; n; n = n->qnext) {
        fds[m].fd = n->fd;
        fds[m].events = (short)((n->rg ? POLLIN : 0) | (n->wg ? POLLOUT : 0));
        fds[m].revents = 0;
        who[m++] = n;
    }
    int k = poll(fds, (nfds_t)m, ms);
    if (k > 0) {
        if (fds[0].revents) cgr_net_drainwake();
        for (int i = 1; i < m; i++) {
            short e = fds[i].revents;
            if (e & (POLLIN | POLLERR | POLLHUP | POLLNVAL)) cgr_net_wake(who[i], 0, false);
            if (e & (POLLOUT | POLLERR | POLLHUP | POLLNVAL)) cgr_net_wake(who[i], 1, false);
        }
    }
    if (fds != stackfds) free(fds);
    if (who != small) free(who);
#endif
    if (cgr_nnet) {
        int64_t now = 0;
        for (cgr_netfd *n = cgr_netq, *next; n; n = next) {
            next = n->qnext;
            if ((n->rg && n->rdl) || (n->wg && n->wdl)) {
                if (!now) now = cgr_mono();
                if (n->rg && n->rdl && n->rdl <= now) cgr_net_wake(n, 0, true);
                if (n->wg && n->wdl && n->wdl <= now) cgr_net_wake(n, 1, true);
            }
        }
    }
}

/* How long a worker without work may wait: until the first sleeper or deadline (-1: no limit). */
static int64_t cgr_net_waittime(void) {
    int64_t d = cgr_net_deadline();
    if (cgr_sleepq && (!d || cgr_sleepq->wake < d)) d = cgr_sleepq->wake;
    if (!d) return -1;
    d -= cgr_mono();
    return d < 0 ? 0 : d;
}

/* The worker stops: the coroutines that still wait are lost, so nothing may wake them anymore. */
static void cgr_net_shutdown(void) {
    for (cgr_netfd *n = cgr_netq, *next; n; n = next) {
        next = n->qnext;
        n->rg = n->wg = NULL;
        n->queued = false;
        n->qprev = n->qnext = NULL;
        if (n->epfd == cgr_pollfd) n->epfd = -1;
    }
    cgr_netq = NULL;
    cgr_nnet = 0;
    if (cgr_pollfd == -1) return;
    if (cgr_self) {
        pthread_mutex_lock(&cgr_wlock);
        cgr_self->polling = false;
        pthread_mutex_unlock(&cgr_wlock);
#ifndef CGR_EPOLL
        close(cgr_self->wakefd);
#endif
    }
    if (cgr_pollfd >= 0) close(cgr_pollfd);
    close(cgr_wakerd);
    cgr_pollfd = cgr_wakerd = -1;
}

/* testing.catch without fork (Windows): the coroutines that run a function for catch, the last one first (under
   cgr_wlock). With fork a deadlock in that function stops the copy of the process, and catch gives its message; without
   fork it would stop the whole program, whichever worker sees it. So a deadlock first wakes the last of these
   coroutines that waits: it leaves its queues and panics (cgr_deadlock_stop), which stops only it, and the program goes
   on. Its message is that of the deadlock. */
static void cgr_waiter_unqueue(cgr_waiter *w);
struct cgr_msg;
static void cgr_msg_discard(struct cgr_msg *m);
static cgr_g *cgr_catchers = NULL;
static void cgr_catcher_add(cgr_g *g) {
    pthread_mutex_lock(&cgr_wlock);
    g->catch_next = cgr_catchers;
    cgr_catchers = g;
    pthread_mutex_unlock(&cgr_wlock);
}
static void cgr_catcher_del(cgr_g *g) {
    pthread_mutex_lock(&cgr_wlock);
    for (cgr_g **p = &cgr_catchers; *p; p = &(*p)->catch_next)
        if (*p == g) { *p = g->catch_next; break; }
    g->catch_next = NULL;
    pthread_mutex_unlock(&cgr_wlock);
}
static bool cgr_deadlock_catch(void) {   /* cgr_wlock held */
    for (cgr_g *g = cgr_catchers; g; g = g->catch_next)
        if (g->state == CGR_G_WAIT && !g->deadlocked) {
            g->deadlocked = true;
            cgr_wake_g(g);
            return true;
        }
    return false;
}
static void cgr_deadlock_stop(void) __attribute__((noreturn));
static void cgr_deadlock_stop(void) {
    cgr_g *g = cgr_cur;
    g->deadlocked = false;
    for (int i = 0; i < g->nwaiting; i++)
        if (!g->waiting[i].lc) cgr_waiter_unqueue(&g->waiting[i]);
    pthread_mutex_lock(&cgr_wlock);
    for (int i = 0; i < g->nwaiting; i++) {
        cgr_waiter *w = &g->waiting[i];
        if (!w->lc) continue;
        cgr_waiter_unqueue(w);
        if (w->send && w->msg) { cgr_msg_discard((struct cgr_msg *)w->msg); w->msg = NULL; }
    }
    pthread_mutex_unlock(&cgr_wlock);
    g->waiting = NULL;
    g->nwaiting = 0;
    cgr_panic("all coroutines are waiting: deadlock", -1);
}

static void cgr_deadlock(void) __attribute__((noreturn));
static void cgr_deadlock(void) {
    fflush(stdout);
    fprintf(stderr, "panic: all coroutines are waiting: deadlock\n");
    atomic_store(&cgr_exit_code, 2);
    exit(2);
}

/* The next coroutine that may run (possibly the current one itself, if it has been woken meanwhile). If there is
   none, this worker waits until another one wakes something; if all workers wait like that, it is a deadlock. */
static cgr_g *cgr_pick(void) {
    if (cgr_nnet && ++cgr_netticks >= CGR_NET_TICKS) { cgr_netticks = 0; cgr_net_poll(0); }
    if (cgr_self && atomic_load(&cgr_self->has_remote)) {
        pthread_mutex_lock(&cgr_wlock);
        cgr_drain_remote();
        pthread_mutex_unlock(&cgr_wlock);
    }
    cgr_wake_sleepers();
    cgr_g *n = cgr_q_pop(&cgr_runq, &cgr_runq_tail);
    if (n) return n;
    if (!cgr_self) {
        while (cgr_sleepq || cgr_nnet) {
            if (cgr_nnet) cgr_net_poll(cgr_net_waittime());
            else cgr_wait_sleeper(NULL);
            cgr_wake_sleepers();
            if ((n = cgr_q_pop(&cgr_runq, &cgr_runq_tail))) return n;
        }
        cgr_deadlock();
    }
    pthread_mutex_lock(&cgr_wlock);
    for (;;) {
        cgr_drain_remote();
        cgr_wake_sleepers();
        n = cgr_q_pop(&cgr_runq, &cgr_runq_tail);
        if (n) break;
        if (cgr_nnet) {               /* someone waits for the network: wait in the poller (sleepers included) */
            if (cgr_self->idle) { cgr_self->idle = false; cgr_nidle--; }
            cgr_self->polling = true;
            pthread_mutex_unlock(&cgr_wlock);
            cgr_net_poll(cgr_net_waittime());
            pthread_mutex_lock(&cgr_wlock);
            cgr_self->polling = false;
            continue;
        }
        if (cgr_sleepq) {             /* someone sleeps: wait until it wakes up (or someone wakes us) */
            if (cgr_self->idle) { cgr_self->idle = false; cgr_nidle--; }
            cgr_wait_sleeper(cgr_self);
            continue;
        }
        if (!cgr_self->idle) { cgr_self->idle = true; cgr_nidle++; }
        if (cgr_nidle == cgr_nworkers) {
            if (cgr_deadlock_catch()) continue;   /* (it may be one of this worker's) */
            cgr_deadlock();
        }
        pthread_cond_wait(&cgr_self->cond, &cgr_wlock);
    }
    if (cgr_self->idle) { cgr_self->idle = false; cgr_nidle--; }
    pthread_mutex_unlock(&cgr_wlock);
    return n;
}

static char *cgr_cstack_alloc(void) {
    char *m;
    if (cgr_nstackcache > 0) m = cgr_stackcache[--cgr_nstackcache];
    else {
        m = (char *)mmap(NULL, cgr_gstack_size, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
        if (m == MAP_FAILED) cgr_panic("out of memory for a coroutine", 0);
        mprotect(m, 4096, PROT_NONE);   /* guard page: too deep a recursion gives a segfault instead of silent damage */
    }
#ifdef CGR_ASAN
    __asan_unpoison_memory_region(m + 4096, cgr_gstack_size - 4096);
#endif
    return m;
}

static void cgr_cstack_free(char *m) {
    if (cgr_nstackcache < CGR_NSTACKCACHE) cgr_stackcache[cgr_nstackcache++] = m;
    else munmap(m, cgr_gstack_size);
}

/* Clean up a coroutine that is done (only possible once we are no longer on its C stack). */
static void cgr_reap(void) {
    cgr_g *g = cgr_dead;
    if (!g) return;
    cgr_dead = NULL;
    cgr_cstack_free(g->cstack);
    free(g->stack);
    free(g);
}

static void cgr_switch(cgr_g *to) {
    cgr_g *from = cgr_cur;
    from->stack = cgr_stack; from->sp = cgr_sp; from->cap = cgr_capstack; from->retreg = cgr_retreg;
    from->defers = cgr_defers; from->ucall = cgr_ucall;
    if (from->state != CGR_G_DEAD) cgr_other_sp += from->sp;
    cgr_other_sp -= to->sp;
    cgr_stack = to->stack; cgr_sp = to->sp; cgr_capstack = to->cap; cgr_retreg = to->retreg;
    cgr_defers = to->defers; cgr_ucall = to->ucall;
    cgr_cur = to;
    cgr_prev = from;
#ifdef CGR_ASAN
    __sanitizer_start_switch_fiber(from->state == CGR_G_DEAD ? NULL : &from->asan_fake, to->asan_bottom, to->asan_size);
#endif
#ifdef CGR_OWN_SWITCH
    cgr_ctx_switch(&from->ctx, to->ctx);
#else
    swapcontext(&from->ctx, &to->ctx);
#endif
    /* `from` continues here */
#ifdef CGR_ASAN
    const void *b; size_t sz;
    __sanitizer_finish_switch_fiber(from->asan_fake, &b, &sz);
    if (cgr_prev && !cgr_prev->asan_bottom) { cgr_prev->asan_bottom = b; cgr_prev->asan_size = sz; }
#endif
    cgr_reap();
}

/* The current coroutine waits (it is already in one or more channel queues); the next one runs. */
static void cgr_park(void) {
    cgr_cur->state = CGR_G_WAIT;
    cgr_g *n = cgr_pick();
    if (n != cgr_cur) cgr_switch(n);
    cgr_cur->state = CGR_G_RUN;
    if (cgr_cur->deadlocked) cgr_deadlock_stop();
    cgr_cur->waiting = NULL;
    cgr_cur->nwaiting = 0;
}

/* yield(): let the other coroutines that are ready go first. */
static void cgr_yield(void) {
    if (cgr_self && atomic_load(&cgr_self->has_remote)) {
        pthread_mutex_lock(&cgr_wlock);
        cgr_drain_remote();
        pthread_mutex_unlock(&cgr_wlock);
    }
    cgr_wake_sleepers();
    if (cgr_nnet && ++cgr_netticks >= CGR_NET_TICKS) { cgr_netticks = 0; cgr_net_poll(0); }
    if (!cgr_runq) return;
    cgr_ready(cgr_cur);
    cgr_switch(cgr_q_pop(&cgr_runq, &cgr_runq_tail));
}

/* time.sleep(ns): this coroutine sleeps at least ns nanoseconds; the others run meanwhile. */
static void cgr_sleep(int64_t ns) {
    if (ns <= 0) { cgr_yield(); return; }
    cgr_g *g = cgr_cur;
    g->wake = cgr_mono() + ns;
    cgr_g **p = &cgr_sleepq;               /* sorted insert, after sleepers with the same wake time */
    while (*p && (*p)->wake <= g->wake) p = &(*p)->next;
    g->next = *p;
    *p = g;
    cgr_park();
}

static void cgr_g_exit(void) __attribute__((noreturn));
static void cgr_g_exit(void) {
    cgr_g *g = cgr_cur;
    if (g->all_prev) g->all_prev->all_next = g->all_next; else cgr_all = g->all_next;
    if (g->all_next) g->all_next->all_prev = g->all_prev;
    cgr_ngs--;
    g->state = CGR_G_DEAD;
    cgr_dead = g;
    cgr_switch(cgr_pick());    /* the first coroutine of the thread is still waiting; who can wake it? */
    abort();                   /* not reachable */
}

static void cgr_g_entry(void) {
    cgr_g *g = cgr_cur;
#ifdef CGR_ASAN
    const void *b; size_t sz;
    __sanitizer_finish_switch_fiber(NULL, &b, &sz);
    if (cgr_prev && !cgr_prev->asan_bottom) { cgr_prev->asan_bottom = b; cgr_prev->asan_size = sz; }
#endif
    cgr_reap();
    cgr_jmpbuf jb;
    g->panic_jmp = &jb;
    if (CGR_SETJMP(jb) == 0) g->fn(g->arg);
    g = cgr_cur;               /* (after a panic: the same coroutine, but g was not volatile) */
    g->panic_jmp = NULL;
    if (g->catching) cgr_catcher_del(g);
    cgr_popto(0);              /* the arguments (and whatever else is there) are no longer roots */
    free(g->arg);
    g->arg = NULL;
    cgr_gc();
    cgr_g_exit();
}

static int cgr_panic_all = -1;     /* CGR_PANIC=exit: every panic stops the program */

static bool cgr_catching(void) { return cgr_cur && cgr_cur->catching; }
static bool cgr_reporting(void) { return cgr_cur && cgr_cur->reporting; }
static int cgr_panic_local(void) {
    if (cgr_cur && cgr_cur->catching && cgr_cur != &cgr_g0) return cgr_cur->id;
    if (cgr_panic_all > 0 || !cgr_cur || !cgr_cur->panic_jmp) return 0;
    if (cgr_cur == &cgr_g0) return cgr_self ? -cgr_self->id : 0;
    return cgr_cur->id;
}

/* ---- A stack overflow is a panic ----
   Every C stack has a guard page below it (a coroutine's: see cgr_cstack_alloc; threads have one from the system).
   Too deep a recursion touches it: SIGSEGV. The handler (on a stack of its own, sigaltstack) checks that the address
   is that of a stack and not some other fault, and then lets the thread continue in cgr_overflow_rescue on the rescue
   stack of the thread: that panics as anywhere else (the message, the deferred calls of the coroutine, releasing its
   variables), and jumps back to where the coroutine started (cgr_rescue_jump: first back on the coroutine's own
   stack, below the frame of that start, so that longjmp sees an ordinary jump up the same stack). A rescue stack is
   used once: the next overflow gets a new one (the deferred calls may wait, and with them that stack).
   Linux on x86-64 and ARM64; not under AddressSanitizer (which reports the overflow itself). */
#if defined(__linux__) && !defined(CGR_ASAN) && !defined(__SANITIZE_THREAD__) && (defined(__x86_64__) || defined(__aarch64__))
#define CGR_OVERFLOW 1
#include <signal.h>
#define CGR_ALTSTACK (64 * 1024)
#define CGR_RESCUE (256 * 1024)
static CGR_TLS char *cgr_altstack = NULL;     /* where the handler runs */
static CGR_TLS char *cgr_rescue = NULL;       /* where the panic of the next overflow runs */

static void cgr_rescue_jump(cgr_g *g) __attribute__((noreturn));
static void cgr_rescue_land(void) __attribute__((noreturn, noinline));
static void cgr_rescue_land(void) {
    CGR_LONGJMP(*cgr_cur->panic_jmp, 1);
}
static void cgr_rescue_jump(cgr_g *g) {
    g->rescuing = false;
    uintptr_t sp = ((uintptr_t)g->panic_jmp - 8192) & ~(uintptr_t)15;   /* below the frame with the jmp_buf */
#if defined(__x86_64__)
    __asm__ volatile("mov %0, %%rsp\n\tcall *%1" : : "r"(sp), "r"(cgr_rescue_land) : "memory");
#else
    __asm__ volatile("mov sp, %0\n\tblr %1" : : "r"(sp), "r"(cgr_rescue_land) : "memory", "x30");
#endif
    __builtin_unreachable();
}

static void cgr_overflow_rescue(void) __attribute__((noreturn));
static void cgr_overflow_rescue(void) {
    void *next = mmap(NULL, CGR_RESCUE, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
    cgr_rescue = next == MAP_FAILED ? NULL : (char *)next;     /* (this one stays as long as its panic needs it) */
    if (cgr_cur && cgr_cur->panic_jmp) cgr_cur->rescuing = true;
    char msg[160];
    if (cgr_cur && cgr_cur != &cgr_g0)
        snprintf(msg, sizeof msg, "stack overflow: too deep a recursion (a coroutine has a C stack of %zu KB; CGR_COSTACK=kb sets it)",
                 cgr_gstack_size / 1024);
    else snprintf(msg, sizeof msg, "stack overflow: too deep a recursion");
    cgr_panic(msg, -1);
}

static void cgr_segv(int sig, siginfo_t *si, void *ctx) {
    ucontext_t *uc = (ucontext_t *)ctx;
    char *a = (char *)si->si_addr;
#if defined(__x86_64__)
    char *sp = (char *)uc->uc_mcontext.gregs[REG_RSP];
#else
    char *sp = (char *)uc->uc_mcontext.sp;
#endif
    cgr_g *g = cgr_cur;
    bool overflow;
    if (g && g != &cgr_g0 && g->cstack) overflow = a >= g->cstack && a < g->cstack + 4096;
    else overflow = a < sp + 4096 && a > sp - 256 * 1024;      /* the thread's own stack: just below its end */
    if (!overflow || !cgr_rescue || (g && g->rescuing)) {   /* (an overflow during the rescue: no second one) */
        signal(sig, SIG_DFL);      /* an ordinary crash: it happens again on return, now with the default action */
        return;
    }
    uintptr_t top = ((uintptr_t)cgr_rescue + CGR_RESCUE) & ~(uintptr_t)15;
#if defined(__x86_64__)
    uc->uc_mcontext.gregs[REG_RSP] = (greg_t)(top - 8);         /* as after a call */
    uc->uc_mcontext.gregs[REG_RIP] = (greg_t)(uintptr_t)cgr_overflow_rescue;
#else
    uc->uc_mcontext.sp = top;
    uc->uc_mcontext.pc = (uintptr_t)cgr_overflow_rescue;
    uc->uc_mcontext.regs[30] = 0;
#endif
}

/* per thread: the stack of the handler and the first rescue stack */
static void cgr_overflow_thread(void) {
    if (!cgr_altstack) {
        void *m = mmap(NULL, CGR_ALTSTACK, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
        if (m == MAP_FAILED) return;
        cgr_altstack = (char *)m;
        stack_t st;
        st.ss_sp = cgr_altstack;
        st.ss_size = CGR_ALTSTACK;
        st.ss_flags = 0;
        sigaltstack(&st, NULL);
    }
    if (!cgr_rescue) {
        void *r = mmap(NULL, CGR_RESCUE, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
        cgr_rescue = r == MAP_FAILED ? NULL : (char *)r;
    }
}

static void cgr_overflow_thread_end(void) {
    stack_t st;
    memset(&st, 0, sizeof st);
    st.ss_flags = SS_DISABLE;
    sigaltstack(&st, NULL);
    if (cgr_altstack) munmap(cgr_altstack, CGR_ALTSTACK);
    if (cgr_rescue) munmap(cgr_rescue, CGR_RESCUE);
    cgr_altstack = cgr_rescue = NULL;
}

static void cgr_overflow_init(void) {
    struct sigaction sa;
    memset(&sa, 0, sizeof sa);
    sa.sa_sigaction = cgr_segv;
    sa.sa_flags = SA_SIGINFO | SA_ONSTACK | SA_NODEFER;
    sigemptyset(&sa.sa_mask);
    sigaction(SIGSEGV, &sa, NULL);
    cgr_overflow_thread();
}
#else
static void cgr_overflow_thread(void) {}
static void cgr_overflow_thread_end(void) {}
static void cgr_overflow_init(void) {}
#endif

/* The coroutine stops: its deferred calls run (a panic in one of them skips the rest), the return register is
   released, and it continues where it started (cgr_g_entry or cgr_worker_thread) as if its function returned. */
static void cgr_panic_stop(void) {
    cgr_g *g = cgr_cur;
    while (cgr_outlocked > 0) { cgr_outlocked--; funlockfile(stdout); }
    if (!g->panicking) {
        g->panicking = true;
        cgr_run_defers(NULL);
    } else {
        while (cgr_defers) {
            cgr_defer *d = cgr_defers;
            cgr_defers = d->next;
            cgr_ndeferroots -= d->noffs;
            for (uint32_t k = 0; k < d->noffs; k++)
                if (CGR_DEFER_ARG(d, k)) cgr_drop(CGR_DEFER_ARG(d, k));
            free(d);
        }
    }
    g->panicking = false;
    cgr_header *r = (cgr_header *)cgr_retreg;
    cgr_retreg = NULL;
    if (r) cgr_drop(r);
    /* Release the variables of the frames that are given up now, while those frames are still intact: after the jump
       the C code that runs (cgr_popto itself) would overwrite them before they were read. */
    cgr_popto(0);
#ifdef CGR_OVERFLOW
    if (g->rescuing) cgr_rescue_jump(g);   /* (back on the stack of the coroutine first) */
#endif
    CGR_LONGJMP(*g->panic_jmp, 1);
}

/* run f(...): a new coroutine that runs fn(arg). The heap arguments are then pushed with cgr_g_push as roots
   on its shadow stack, so they live from now on, even though the coroutine only runs later. */
static cgr_g *cgr_g_new(void (*fn)(void *), void *arg) {
    cgr_g *g = (cgr_g *)calloc(1, sizeof(cgr_g));
    if (!g) cgr_panic("out of memory", 0);
    g->cstack = cgr_cstack_alloc();
    g->cstack_size = cgr_gstack_size;
#ifdef CGR_OWN_SWITCH
    /* The first switch to g must arrive in cgr_g_entry as if it had been called: build the frame that
       cgr_ctx_switch takes from the stack, with cgr_g_entry as the return address. */
    uintptr_t top = ((uintptr_t)g->cstack + cgr_gstack_size) & ~(uintptr_t)15;
#if defined(__x86_64__) && defined(_WIN32)
    uint64_t *f = (uint64_t *)(top - 48 - CGR_SWITCH_FRAME);   /* above the return address: 8 + 32 shadow space */
    memset(f, 0, CGR_SWITCH_FRAME + 48);
    f[20] = 0x1F80 | ((uint64_t)0x037F << 32);
    f[21] = (uint64_t)top;                                       /* the stack bounds for the TEB */
    f[22] = (uint64_t)(uintptr_t)(g->cstack + 4096);
    f[CGR_SWITCH_FRAME / 8] = (uint64_t)(uintptr_t)cgr_g_entry;
    g->ctx = f;
#elif defined(__x86_64__)
    uint64_t *f = (uint64_t *)(top - 16 - CGR_SWITCH_FRAME);
    memset(f, 0, CGR_SWITCH_FRAME + 16);
    f[0] = 0x1F80 | ((uint64_t)0x037F << 32);         /* the default MXCSR and x87 control word */
    f[CGR_SWITCH_FRAME / 8] = (uint64_t)(uintptr_t)cgr_g_entry;   /* return address; above it a 0 as the */
    g->ctx = f;                                                      /* caller's: entry sees rsp % 16 == 8 */
#else
    uint64_t *f = (uint64_t *)(top - 176);
    memset(f, 0, 176);
    f[11] = (uint64_t)(uintptr_t)cgr_g_entry;          /* x30, the return address (x29 = 0: the end of the frame chain) */
    g->ctx = f;
#endif
#else
    getcontext(&g->ctx);
    g->ctx.uc_stack.ss_sp = g->cstack + 4096;
    g->ctx.uc_stack.ss_size = cgr_gstack_size - 4096;
    g->ctx.uc_link = NULL;
    makecontext(&g->ctx, cgr_g_entry, 0);
#endif
    g->asan_bottom = g->cstack + 4096;
    g->asan_size = cgr_gstack_size - 4096;
    g->fn = fn;
    g->arg = arg;
    g->id = ++cgr_gids;
    g->w = cgr_self;
    g->all_next = cgr_all;
    cgr_all->all_prev = g;
    cgr_all = g;
    cgr_ngs++;
    cgr_ready(g);
    return g;
}

static const cgr_vardesc cgr_vd_runarg = { "(run argument)", CGR_V_PARAM, 0 };

static void cgr_g_push(cgr_g *g, void **slot) {
    if (g->sp == g->cap) {
        g->cap = g->cap ? g->cap * 2 : 16;
        g->stack = (cgr_rootent *)realloc(g->stack, g->cap * sizeof(cgr_rootent));
        if (!g->stack) cgr_panic("out of memory", 0);
    }
    g->stack[g->sp].slot = slot;
    g->stack[g->sp].desc = &cgr_vd_runarg;
    g->sp++;
    cgr_other_sp++;
}

/* main is done: the program stops (as in Go). The roots of the other coroutines lapse, so the last
   flush frees everything only they still held. */
static void cgr_co_shutdown(void) {
    for (cgr_g *g = cgr_all; g; g = g->all_next) {
        if (g == cgr_cur) continue;
        while (g->defers) {           /* their deferred calls no longer happen (as in Go) */
            cgr_defer *d = g->defers;
            g->defers = d->next;
            cgr_ndeferroots -= d->noffs;
            for (uint32_t k = 0; k < d->noffs; k++)
                if (CGR_DEFER_ARG(d, k)) cgr_drop(CGR_DEFER_ARG(d, k));
            free(d);
        }
        while (g->sp > 0) {
            g->sp--;
            cgr_other_sp--;
            cgr_header *o = *(cgr_header **)g->stack[g->sp].slot;
            if (o) cgr_drop(o);
        }
        g->retreg = NULL;
    }
}

static void cgr_co_init(void) {
    const char *pe = getenv("CGR_PANIC");
    cgr_panic_all = pe && strcmp(pe, "exit") == 0;
    const char *e = getenv("CGR_COSTACK");   /* C stack per coroutine in KB (default 256) */
    if (e && atol(e) >= 16) cgr_gstack_size = (size_t)atol(e) * 1024;
    cgr_gstack_size = (cgr_gstack_size + 4095) & ~(size_t)4095;
    cgr_overflow_init();
}

/* ---- channels ---- */
#define CGR_CHAN_ES(c) ((size_t)CGR_TYPE(&(c)->h)->esize)
#define CGR_CHAN_ISREF(c) (CGR_TYPE(&(c)->h)->arr == CGR_CHAN_REFS)

static cgr_chan *cgr_chan_new(uint16_t tid, int64_t cap, int line) {
    if (cap < 0) cgr_panic("negative buffer size for a channel", line);
    size_t es = cgr_types[tid]->esize;
    if ((uint64_t)cap > (SIZE_MAX / 2 - sizeof(cgr_chan)) / (es ? es : 1)) cgr_panic("out of memory", line);
    cgr_chan *c = (cgr_chan *)cgr_alloc(sizeof(cgr_chan) + (size_t)cap * es, tid);
    c->cap = cap;
    return c;
}

/* ---- queues of waiters ---- */
static void cgr_wq_add(cgr_waiter **h, cgr_waiter **t, cgr_waiter *w) {
    w->next = NULL;
    w->prev = *t;
    if (*t) (*t)->next = w; else *h = w;
    *t = w;
    w->queued = true;
}
static void cgr_wq_del(cgr_waiter **h, cgr_waiter **t, cgr_waiter *w) {
    if (w->prev) w->prev->next = w->next; else *h = w->next;
    if (w->next) w->next->prev = w->prev; else *t = w->prev;
    w->prev = w->next = NULL;
    w->queued = false;
}
static cgr_waiter *cgr_wq_pop(cgr_waiter **h, cgr_waiter **t) {
    for (;;) {
        cgr_waiter *w = *h;
        if (!w) return NULL;
        cgr_wq_del(h, t, w);
        if (!w->sel || !w->sel->mixed) return w;
        int none = -1;            /* a mixed select: only if no other case got it first */
        if (atomic_compare_exchange_strong(&w->sel->afired, &none, w->idx)) return w;
    }
}
static void cgr_waiter_unqueue(cgr_waiter *w) {
    if (!w->queued) return;
    if (w->lc) {
        if (w->send) cgr_wq_del(&w->lc->sq_h, &w->lc->sq_t, w);
        else cgr_wq_del(&w->lc->rq_h, &w->lc->rq_t, w);
        return;
    }
    if (w->send) cgr_wq_del(&w->ch->sq_h, &w->ch->sq_t, w);
    else cgr_wq_del(&w->ch->rq_h, &w->ch->rq_t, w);
}

/* Wake a waiter (already removed from its queue). If it belongs to a select, the other cases of that select
   no longer proceed: their waiters are removed from their queues right away. */
static void cgr_wake(cgr_waiter *w, bool ok) {
    w->ok = ok;
    if (w->sel && !w->sel->mixed) {
        w->sel->fired = w->idx;
        for (int i = 0; i < w->sel->n; i++) cgr_waiter_unqueue(&w->sel->w[i]);
    }
    cgr_wake_g(w->g);
}

/* Send without waiting, if possible: to a waiting receiver, or into the buffer. src points to a rooted
   place of the sender. Sending on a closed channel is a panic. */
static bool cgr_chan_try_send(cgr_chan *c, void *src, int line) {
    size_t es = CGR_CHAN_ES(c);
    if (c->closed) cgr_panic("send on a closed channel", line);
    cgr_waiter *r = cgr_wq_pop(&c->rq_h, &c->rq_t);
    if (r) {                                   /* a receiver is waiting: directly into its (rooted) destination */
        memcpy(r->val, src, es);
        cgr_wake(r, true);
        return true;
    }
    if (c->count < c->cap) {                   /* room in the buffer: the value becomes a child of the channel */
        int64_t k = (c->head + c->count) % c->cap;
        memcpy(c->buf + (size_t)k * es, src, es);
        c->count++;
        if (CGR_CHAN_ISREF(c)) cgr_pbind(*(void **)src, c, CGR_AIDX);
        return true;
    }
    return false;
}

/* Receive without waiting, if possible. 1 = received into *dst (a rooted place), 0 = the channel is closed and
   empty (*dst unchanged), -1 = must wait. */
static int cgr_chan_try_recv(cgr_chan *c, void *dst) {
    size_t es = CGR_CHAN_ES(c);
    bool ref = CGR_CHAN_ISREF(c);
    if (c->count > 0) {
        memcpy(dst, c->buf + (size_t)c->head * es, es);
        c->head = (c->head + 1) % c->cap;
        c->count--;
        if (ref) cgr_punbind(*(void **)dst, c, CGR_AIDX);
        cgr_waiter *s = cgr_wq_pop(&c->sq_h, &c->sq_t);
        if (s) {                               /* a waiting sender may now put its value into the buffer */
            int64_t k = (c->head + c->count) % c->cap;
            memcpy(c->buf + (size_t)k * es, s->val, es);
            c->count++;
            if (ref) cgr_pbind(*(void **)s->val, c, CGR_AIDX);
            cgr_wake(s, true);
        }
        return 1;
    }
    cgr_waiter *s = cgr_wq_pop(&c->sq_h, &c->sq_t);
    if (s) {                                   /* unbuffered: directly from the sender */
        memcpy(dst, s->val, es);
        cgr_wake(s, true);
        return 1;
    }
    return c->closed ? 0 : -1;
}

/* c <- *src */
static void cgr_chan_send(cgr_chan *c, void *src, int line) {
    if (cgr_chan_try_send(c, src, line)) return;
    cgr_waiter w = { .g = cgr_cur, .val = src, .ch = c, .send = true };
    cgr_wq_add(&c->sq_h, &c->sq_t, &w);
    cgr_cur->waiting = &w; cgr_cur->nwaiting = 1;
    cgr_park();
    if (!w.ok) cgr_panic("send on a closed channel", line);
}

/* *dst = <-c. Returns false if the channel is closed and empty (then the generated code puts the default value in *dst). */
static bool cgr_chan_recv(cgr_chan *c, void *dst, int line) {
    (void)line;
    int r = cgr_chan_try_recv(c, dst);
    if (r >= 0) return r;
    cgr_waiter w = { .g = cgr_cur, .val = dst, .ch = c };
    cgr_wq_add(&c->rq_h, &c->rq_t, &w);
    cgr_cur->waiting = &w; cgr_cur->nwaiting = 1;
    cgr_park();
    return w.ok;
}

static void cgr_chan_close(cgr_chan *c, int line) {
    if (c->closed) cgr_panic("channel is already closed", line);
    c->closed = true;
    cgr_waiter *w;
    while ((w = cgr_wq_pop(&c->rq_h, &c->rq_t))) cgr_wake(w, false);
    while ((w = cgr_wq_pop(&c->sq_h, &c->sq_t))) cgr_wake(w, false);
}

/* ---- select ----
   Every case is a receive or a send. If several can proceed right away, select picks one in a
   pseudo-random order (fair, as in Go, but with a fixed seed: the same input gives the same
   order; CGR_SEED picks another). If none can proceed: with default -1 right away, otherwise wait on all channels at once.
   Returns the number of the chosen case; for a receive it sets ok to false if the channel was closed and empty. */
typedef struct cgr_selcase { cgr_chan *c; void *val; bool send, ok, link; } cgr_selcase;
static CGR_TLS uint64_t cgr_selrng = 0;

static uint64_t cgr_rand(void) {
    if (!cgr_selrng) {
        const char *e = getenv("CGR_SEED");
        cgr_selrng = e ? (uint64_t)strtoull(e, NULL, 10) * 2654435761u + 1 : 0x9E3779B97F4A7C15ULL;
    }
    cgr_selrng ^= cgr_selrng << 13;
    cgr_selrng ^= cgr_selrng >> 7;
    cgr_selrng ^= cgr_selrng << 17;
    return cgr_selrng;
}

static int cgr_select(cgr_selcase *cs, int n, bool dflt, int line) {
    if (n == 0) {                              /* select {} without default waits forever */
        if (dflt) return -1;
        cgr_park();
        abort();
    }
    int order[n];
    for (int i = 0; i < n; i++) order[i] = i;
    for (int i = n - 1; i > 0; i--) {          /* Fisher-Yates */
        int j = (int)(cgr_rand() % (uint64_t)(i + 1)), t = order[i];
        order[i] = order[j];
        order[j] = t;
    }
    for (int k = 0; k < n; k++) {
        int i = order[k];
        if (cs[i].send) {
            if (cgr_chan_try_send(cs[i].c, cs[i].val, line)) return i;
        } else {
            int r = cgr_chan_try_recv(cs[i].c, cs[i].val);
            if (r >= 0) { cs[i].ok = r; return i; }
        }
    }
    if (dflt) return -1;
    cgr_waiter w[n];
    cgr_sel sel = { w, n, -1 };
    for (int i = 0; i < n; i++) {
        w[i] = (cgr_waiter){ .g = cgr_cur, .val = cs[i].val, .sel = &sel, .ch = cs[i].c, .idx = i, .send = cs[i].send };
        if (cs[i].send) cgr_wq_add(&cs[i].c->sq_h, &cs[i].c->sq_t, &w[i]);
        else cgr_wq_add(&cs[i].c->rq_h, &cs[i].c->rq_t, &w[i]);
    }
    cgr_cur->waiting = w; cgr_cur->nwaiting = n;
    cgr_park();
    int i = sel.fired;
    if (cs[i].send && !w[i].ok) cgr_panic("send on a closed channel", line);
    cs[i].ok = w[i].ok;
    return i;
}


/* ---- arrays ([]T, also []byte) ---- */

/* New array with len elements (zeroed: 0, false, None or NULL) and room for at least cap elements. */
static cgr_arr *cgr_arr_new(uint16_t tid, int64_t len, int64_t cap, int line) {
    if (len < 0) cgr_panic("negative length", line);
    if (cap < 0) cgr_panic("negative expected size", line);
    if (cap < len) cap = len;
    size_t es = cgr_types[tid]->esize;
    if ((uint64_t)cap > (SIZE_MAX / 2 - sizeof(cgr_arr)) / es) cgr_panic("out of memory", line);
    cgr_arr *a = (cgr_arr *)cgr_alloc(sizeof(cgr_arr) + (size_t)cap * es, tid);
    a->len = len;
    a->cap = cap;
    a->data = a + 1;
    return a;
}

/* Make room for at least need elements (doubling, at least 4). Only the elements move. */
CGR_COLD void cgr_arr_grow(cgr_arr *a, int64_t need) {
    size_t es = CGR_TYPE(&a->h)->esize;
    int64_t nc = a->cap < 4 ? 4 : a->cap * 2;
    if (nc < need) nc = need;
    if ((uint64_t)nc > SIZE_MAX / 2 / es) cgr_panic("out of memory", 0);
    void *nd;
    if (CGR_AINLINE(a)) {
        nd = malloc((size_t)nc * es);
        if (nd) memcpy(nd, a->data, (size_t)a->len * es);
    } else {
        nd = realloc(a->data, (size_t)nc * es);
    }
    if (!nd) cgr_panic("out of memory", 0);
    cgr_abytes += (size_t)(nc - a->cap) * es;
    a->data = nd;
    a->cap = nc;
}

static inline int64_t cgr_len(void *a) { return a ? ((cgr_arr *)a)->len : 0; }

static inline int64_t cgr_chk(cgr_arr *a, int64_t i, int line) {
    if ((uint64_t)i >= (uint64_t)a->len) cgr_panic("index out of range", line);
    return i;
}

/* read a[i], with a range check (reading out of range is a panic) */
#define CGR_EL(T, arr, i, line) (((T *)((cgr_arr *)(arr))->data)[cgr_chk((cgr_arr *)(arr), (i), (line))])

/* Writing to a[i] with i >= len: the array is extended to i+1. The new elements are zeroed (0, false,
   None, NULL); for elements whose default value is an object, the generated function <type>_ext fills those
   in afterwards. A negative index stays a panic. Returns i. */
CGR_COLD int64_t cgr_ext_slow(cgr_arr *a, int64_t i, int line) {
    if (i < 0) cgr_panic("index out of range", line);
    /* Automatic growth has a limit: the new length i+1 is at most 256, or at most twice the current
       length, or at most the expected size (cap). That way a wrong index like a[1000000000] is a panic instead
       of a gigantic array. append and make are not subject to it. */
    int64_t lim = a->len <= INT64_MAX / 2 ? 2 * a->len : INT64_MAX;
    if (lim < 256) lim = 256;
    if (lim < a->cap) lim = a->cap;
    if (i >= lim) cgr_panic("index too far past the end of the array (automatic growth: up to 256 elements, beyond that at most doubling)", line);
    if (i >= a->cap) cgr_arr_grow(a, i + 1);
    size_t es = CGR_TYPE(&a->h)->esize;
    memset((char *)a->data + (size_t)a->len * es, 0, (size_t)(i + 1 - a->len) * es);
    a->len = i + 1;
    return i;
}
static inline int64_t cgr_ext(cgr_arr *a, int64_t i, int line) {
    if ((uint64_t)i < (uint64_t)a->len) return i;
    return cgr_ext_slow(a, i, line);
}

/* An array whose elements have no default value (interfaces, structs with an interface field): writing
   is possible up to and including the end (then the array grows by one element, which is filled in right away), not further. */
static inline int64_t cgr_ext_strict(cgr_arr *a, int64_t i, int line) {
    if ((uint64_t)i < (uint64_t)a->len) return i;
    if (i != a->len) cgr_panic("index out of range (the elements have no default value, so the array only grows at the end)", line);
    return cgr_ext_slow(a, i, line);
}
/* a[i] must exist already (for a[i].x = v with elements without a default value). */
static inline int64_t cgr_idx_strict(cgr_arr *a, int64_t i, int line) {
    if ((uint64_t)i >= (uint64_t)a->len) cgr_panic("index out of range", line);
    return i;
}
/* x.(T) on an interface: x if the object has type tid, otherwise NULL (None). */
static inline void *cgr_as(void *x, int tid) { return ((cgr_header *)x)->tid == tid ? x : NULL; }

/* a[i] = src for values. First src, only then extend: src can read an element of a itself, and extending can move
   the elements. */
#define CGR_ESET(T, arr, i, line, src) do {                                \
        T sv_ = (src);                                                      \
        cgr_arr *sa_ = (cgr_arr *)(arr);                                    \
        int64_t si_ = cgr_ext(sa_, (i), (line));                            \
        ((T *)sa_->data)[si_] = sv_;                                        \
    } while (0)

/* Like CGR_ESET, with EXT as the function that extends (cgr_ext_strict for elements without a default value, like functions). */
#define CGR_ESET_EXT(T, arr, i, line, src, EXT) do {                       \
        T sv_ = (src);                                                      \
        cgr_arr *sa_ = (cgr_arr *)(arr);                                    \
        int64_t si_ = EXT(sa_, (i), (line));                                \
        ((T *)sa_->data)[si_] = sv_;                                        \
    } while (0)

/* a[i] = src for an array of references: the array becomes a parent of the new child (like CGR_FSTORE).
   EXT extends the array if needed (cgr_ext, or the generated <type>_ext that gives new elements their default value). */
#define CGR_ESTORE(T, arr, i, line, src, EXT) do {                         \
        T kn_ = (src);                                                      \
        cgr_arr *ea_ = (cgr_arr *)(arr);                                    \
        int64_t ei_ = EXT(ea_, (i), (line));                                \
        T *es_ = &((T *)ea_->data)[ei_];                                    \
        T ko_ = *es_;                                                       \
        if (ko_ != kn_) {                                                   \
            cgr_pbind(kn_, ea_, CGR_AIDX);                                  \
            *es_ = kn_;                                                     \
            cgr_punbind(ko_, ea_, CGR_AIDX);                                \
        }                                                                   \
    } while (0)

/* append(a, v): the value is read first (it can be an element of a itself), then the array (which for
   append(b[i], v) can itself come into existence by extending), and then a grows if needed. */
#define CGR_APPEND(T, arr, v) do {                                          \
        T av_ = (v);                                                        \
        cgr_arr *aa_ = (cgr_arr *)(arr);                                    \
        if (aa_->len == aa_->cap) cgr_arr_grow(aa_, aa_->len + 1);          \
        ((T *)aa_->data)[aa_->len++] = av_;                                 \
    } while (0)
#define CGR_APPEND_REF(T, arr, v) do {                                      \
        T av_ = (v);                                                        \
        cgr_arr *aa_ = (cgr_arr *)(arr);                                    \
        if (aa_->len == aa_->cap) cgr_arr_grow(aa_, aa_->len + 1);          \
        ((T *)aa_->data)[aa_->len++] = av_;                                 \
        cgr_pbind(av_, aa_, CGR_AIDX);                                      \
    } while (0)

/* a.append(b) with b of the same type: all elements of b at the end of a. The length of b is read before
   growing, so a.append(a) doubles a exactly once. For references a becomes a parent of every added element. */
static void cgr_arr_append_all(cgr_arr *a, cgr_arr *b, bool refs) {
    int64_t n = b->len, old = a->len;
    if (n == 0) return;
    if (n > INT64_MAX / 2 - old) cgr_panic("out of memory", 0);
    if (old + n > a->cap) cgr_arr_grow(a, old + n);
    size_t es = CGR_TYPE(&a->h)->esize;
    memmove((char *)a->data + (size_t)old * es, b->data, (size_t)n * es);   /* read b->data after growing (b can be a) */
    a->len = old + n;
    if (refs)
        for (int64_t k = old; k < old + n; k++) cgr_pbind(((void **)a->data)[k], a, CGR_AIDX);
}
/* First the source, then the array (which for a[i].append(b) can itself come into existence by extending), as in CGR_APPEND. */
#define CGR_APPEND_ALL(arr, src, refs) do {                                 \
        cgr_arr *ab_ = (cgr_arr *)(src);                                    \
        cgr_arr_append_all((cgr_arr *)(arr), ab_, (refs));                  \
    } while (0)

/* a.truncate(n): keeps the first n elements; for references the array lets go of the others. */
static void cgr_arr_truncate(cgr_arr *a, int64_t n, int line) {
    if (n < 0 || n > a->len) {
        static CGR_TLS char msg[120];
        snprintf(msg, sizeof msg, "truncate(%lld) on an array of length %lld", (long long)n, (long long)a->len);
        cgr_panic(msg, line);
    }
    int64_t old = a->len;
    a->len = n;
    if (CGR_TYPE(&a->h)->arr == CGR_ARR_REFS)
        for (int64_t k = n; k < old; k++) {
            void *e = ((void **)a->data)[k];
            ((void **)a->data)[k] = NULL;
            cgr_punbind(e, a, CGR_AIDX);
        }
}
/* a.pop() for an array of references: the last element (NULL for an empty array), which the array lets go of. The
   caller puts it in a rooted temporary right away; it is only a candidate until the next flush. */
static void *cgr_arr_pop_ref(cgr_arr *a) {
    if (a->len == 0) return NULL;
    void *e = ((void **)a->data)[--a->len];
    ((void **)a->data)[a->len] = NULL;
    cgr_punbind(e, a, CGR_AIDX);
    return e;
}

static cgr_bytes *cgr_bytes_new(int64_t n, int line) { return cgr_arr_new(0, n, n, line); }

/* a[lo..hi] (hi INT64_MIN: up to the end): a new array with a copy of elements lo up to hi; for references the new
   array becomes a parent of every element. */
CGR_COLD __attribute__((noreturn)) void cgr_slice_panic(int64_t lo, int64_t hi, int64_t len, const char *what, int line) {
    static CGR_TLS char msg[160];
    snprintf(msg, sizeof msg, "slice [%lld..%lld] out of range for %s of length %lld", (long long)lo, (long long)hi, what, (long long)len);
    cgr_panic(msg, line);
}
static cgr_arr *cgr_arr_slice(cgr_arr *a, int64_t lo, int64_t hi, int line) {
    if (hi == INT64_MIN) hi = a->len;
    if (lo < 0 || hi > a->len || lo > hi) cgr_slice_panic(lo, hi, a->len, "an array", line);
    cgr_arr *b = cgr_arr_new(a->h.tid, hi - lo, hi - lo, line);
    size_t es = CGR_TYPE(&a->h)->esize;
    if (hi > lo) memcpy(b->data, (char *)a->data + (size_t)lo * es, (size_t)(hi - lo) * es);
    if (CGR_TYPE(&a->h)->arr == CGR_ARR_REFS)
        for (int64_t k = 0; k < b->len; k++) cgr_pbind(((void **)b->data)[k], b, CGR_AIDX);
    return b;
}

static cgr_bytes *cgr_bytes_lit(const char *s, int64_t n) {
    cgr_bytes *b = cgr_bytes_new(n, 0);
    memcpy(b->data, s, (size_t)n);
    return b;
}

/* ---- strings: immutable UTF-8 text ----
   A string is always valid UTF-8: the compiler checks literals, and string(b) replaces invalid bytes with
   U+FFFD. len(s) is the number of characters (counted in advance), size(s) the number of bytes. s[i] is the i-th character: for a string
   with only ASCII directly, otherwise from a cursor that remembers where the previously requested character was (consecutive
   indexes, as in a loop, then cost O(1)).

   Appending (s + t, s += t) is amortized O(len(t)): a string of CGR_STRBUF_MIN bytes or more made by appending has its bytes
   in a buffer with room to spare. s + t then copies only t, into the free room, and the new string shares the buffer, if s
   ends exactly where the used part of the buffer ends. s itself still sees only its own bytes, so it does not change: a
   string stays immutable. A buffer has a count of the strings that use it; strings never go to another thread (a link
   copies them), so the count needs no atomics. */
typedef struct cgr_strbuf {
    int64_t refs, used, cap;
    uint8_t bytes[];
} cgr_strbuf;
typedef struct cgr_str {
    cgr_header h;
    int64_t size, nchars;
    int64_t ci, cb;          /* cursor: character ci starts at byte cb */
    uint8_t *data;           /* the bytes: directly behind the struct, or in buf */
    cgr_strbuf *buf;         /* the shared buffer, or NULL */
} cgr_str;
#define CGR_STR_TID 1        /* fixed type number; 0 is []byte */
#define CGR_STRBUF_MIN 64
static const cgr_type cgr_string_type = { "string", 0, NULL, 0, 0 };

static cgr_str *cgr_str_alloc(int64_t size, int64_t nchars) {
    if ((uint64_t)size > SIZE_MAX / 2) cgr_panic("out of memory", 0);
    cgr_str *s = (cgr_str *)cgr_alloc(sizeof(cgr_str) + (size_t)size, CGR_STR_TID);
    s->size = size;
    s->nchars = nchars;
    s->ci = s->cb = 0;
    s->data = (uint8_t *)(s + 1);
    s->buf = NULL;
    return s;
}

static void cgr_str_release(cgr_header *h) {
    cgr_strbuf *b = ((cgr_str *)h)->buf;
    if (b && --b->refs == 0) free(b);
}

/* a followed by the n bytes at p (nch characters): in the buffer of a if there is room behind it, otherwise in a new
   buffer with room for as much again (or inline for a short result). */
static cgr_str *cgr_str_append(cgr_str *a, const uint8_t *p, int64_t n, int64_t nch) {
    int64_t size = a->size + n;
    cgr_strbuf *b = a->buf;
    if (b && a->data + a->size == b->bytes + b->used && b->cap - b->used >= n) {
        b->refs++;                   /* first: the allocation below may free other strings of b */
        cgr_str *s = (cgr_str *)cgr_alloc(sizeof(cgr_str), CGR_STR_TID);
        memcpy(b->bytes + b->used, p, (size_t)n);
        b->used += n;
        s->size = size;
        s->nchars = a->nchars + nch;
        s->ci = s->cb = 0;
        s->data = a->data;
        s->buf = b;
        return s;
    }
    if (size < CGR_STRBUF_MIN) {
        cgr_str *s = cgr_str_alloc(size, a->nchars + nch);
        memcpy(s->data, a->data, (size_t)a->size);
        memcpy(s->data + a->size, p, (size_t)n);
        return s;
    }
    if ((uint64_t)size > SIZE_MAX / 4) cgr_panic("out of memory", 0);
    int64_t cap = size < (1 << 24) ? 2 * size : size + size / 4;
    cgr_strbuf *nb = (cgr_strbuf *)malloc(sizeof(cgr_strbuf) + (size_t)cap);
    if (!nb) cgr_panic("out of memory", 0);
    nb->refs = 1;
    nb->cap = cap;
    nb->used = size;
    memcpy(nb->bytes, a->data, (size_t)a->size);
    memcpy(nb->bytes + a->size, p, (size_t)n);
    cgr_str *s = (cgr_str *)cgr_alloc(sizeof(cgr_str), CGR_STR_TID);   /* a and the bytes of p are rooted by the caller */
    s->size = size;
    s->nchars = a->nchars + nch;
    s->ci = s->cb = 0;
    s->data = nb->bytes;
    s->buf = nb;
    return s;
}

/* a + q[0] + ... + q[k-1], a chain of + on strings, as one string: as cgr_str_append (in the buffer of a if there is
   room behind it, so that s = s + x + y in a loop does not copy s each time), without a string for every +. */
static cgr_str *cgr_str_catv(cgr_str *a, int k, cgr_str *const *q) {
    int64_t n = 0, nch = 0;
    for (int i = 0; i < k; i++) {
        n += q[i]->size;
        nch += q[i]->nchars;
    }
    int64_t size = a->size + n;
    cgr_strbuf *b = a->buf;
    cgr_str *s;
    uint8_t *to;
    if (b && a->data + a->size == b->bytes + b->used && b->cap - b->used >= n) {
        b->refs++;                   /* first: the allocation below may free other strings of b */
        s = (cgr_str *)cgr_alloc(sizeof(cgr_str), CGR_STR_TID);
        to = b->bytes + b->used;
        b->used += n;
        s->data = a->data;
        s->buf = b;
    } else if (size < CGR_STRBUF_MIN) {
        s = cgr_str_alloc(size, 0);
        memcpy(s->data, a->data, (size_t)a->size);
        to = s->data + a->size;
    } else {
        if ((uint64_t)size > SIZE_MAX / 4) cgr_panic("out of memory", 0);
        int64_t cap = size < (1 << 24) ? 2 * size : size + size / 4;
        cgr_strbuf *nb = (cgr_strbuf *)malloc(sizeof(cgr_strbuf) + (size_t)cap);
        if (!nb) cgr_panic("out of memory", 0);
        nb->refs = 1;
        nb->cap = cap;
        nb->used = size;
        memcpy(nb->bytes, a->data, (size_t)a->size);
        s = (cgr_str *)cgr_alloc(sizeof(cgr_str), CGR_STR_TID);   /* a and the parts are rooted by the caller */
        s->data = nb->bytes;
        s->buf = nb;
        to = nb->bytes + a->size;
    }
    for (int i = 0; i < k; i++) {
        memcpy(to, q[i]->data, (size_t)q[i]->size);
        to += q[i]->size;
    }
    s->size = size;
    s->nchars = a->nchars + nch;
    s->ci = s->cb = 0;
    return s;
}

/* panic("message") */
static void cgr_panic_str(cgr_str *s, int line) __attribute__((noreturn));
static void cgr_panic_str(cgr_str *s, int line) {
    static CGR_TLS char buf[1024];
    size_t n = s ? (size_t)s->size : 0;
    if (n >= sizeof buf) n = sizeof buf - 1;
    if (n) memcpy(buf, s->data, n);
    buf[n] = 0;
    cgr_panic(buf, line);
}

static cgr_str *cgr_str_lit(const char *p, int64_t size, int64_t nchars) {
    cgr_str *s = cgr_str_alloc(size, nchars);
    memcpy(s->data, p, (size_t)size);
    return s;
}

/* A string literal of the program: made once per thread at its first use, and kept, so that evaluating a literal does
   not allocate (strings are immutable; the cursor is a hint per thread). Like the value of a constant it is kept alive
   by the support cgr_kanchor; cgr_klits_release lets go of them all at the end of the program or worker. The slot is a
   static thread-local variable of its own per literal in the generated code. The variants without fields of an enum
   are kept the same way (cgr_kkeep): one object per variant and thread, shared by every value that is that variant. */
static CGR_TLS cgr_header ***cgr_klits = NULL;
static CGR_TLS size_t cgr_nklits = 0, cgr_capklits = 0;
/* o, just made, is kept in slot until cgr_klits_release: frozen, with the support cgr_kanchor. */
CGR_COLD void cgr_kkeep(cgr_header **slot, cgr_header *o) {
    if (cgr_nklits == cgr_capklits) {
        cgr_capklits = cgr_capklits ? cgr_capklits * 2 : 256;
        cgr_klits = (cgr_header ***)realloc(cgr_klits, cgr_capklits * sizeof(*cgr_klits));
        if (!cgr_klits) cgr_panic("out of memory", 0);
    }
    cgr_freeze(o);
    o->sup = &cgr_kanchor;
    if (o->cparents == 0 && o->nparents == 0) {   /* from now on its parents are counted */
        o->cparents = CGR_PCOUNT;
        o->nparents = CGR_PBASE;
    }
    cgr_klits[cgr_nklits++] = slot;
    *slot = o;
}
CGR_COLD cgr_str *cgr_str_kmake(cgr_str **slot, const char *p, int64_t size, int64_t nchars) {
    cgr_str *s = cgr_str_lit(p, size, nchars);
    cgr_kkeep((cgr_header **)slot, &s->h);
    return s;
}
static inline cgr_str *cgr_str_k(cgr_str **slot, const char *p, int64_t size, int64_t nchars) {
    cgr_str *s = *slot;
    return __builtin_expect(s != NULL, 1) ? s : cgr_str_kmake(slot, p, size, nchars);
}
/* the empty string (the zero value of string) */
static CGR_TLS cgr_str *cgr_kempty = NULL;
#define CGR_STR_EMPTY() cgr_str_k(&cgr_kempty, "", 0, 0)
/* At the end of the program or worker the kept objects let go: one that nothing points to any more becomes a
   candidate; one with parents (counted) keeps its support until the last of them lets go (cgr_parent_uncount), and
   cgr_flush repeats until the candidates are gone. */
static void cgr_klits_release(void) {
    cgr_klits_gone = true;
    for (size_t i = 0; i < cgr_nklits; i++) {
        cgr_header *s = *cgr_klits[i];
        *cgr_klits[i] = NULL;
        if (s->cparents == CGR_PCOUNT) {
            if (s->nparents == CGR_PBASE) cgr_kept_release(s);   /* (otherwise its last parent does that) */
            continue;
        }
        if (s->sup == &cgr_kanchor) s->sup = NULL;
        cgr_cand_push(s);
    }
    cgr_nklits = 0;
    free(cgr_klits);
    cgr_klits = NULL;
    cgr_capklits = 0;
    for (size_t i = 0; i < cgr_nkconsts; i++)   /* the values of constants that are counted (see cgr_kpin) */
        if (cgr_kconsts[i]->nparents == CGR_PBASE) cgr_kept_release(cgr_kconsts[i]);
    cgr_nkconsts = 0;
    free(cgr_kconsts);
    cgr_kconsts = NULL;
    cgr_capkconsts = 0;
}

/* Decode one character (as Go does): invalid UTF-8 (also overlong, surrogates, > U+10FFFF) gives U+FFFD and 1 byte. */
static int32_t cgr_utf8_dec(const uint8_t *p, int64_t n, int *len) {
    uint8_t c = p[0];
    *len = 1;
    if (c < 0x80) return c;
    int k; int32_t v, min;
    if (c >= 0xC2 && c <= 0xDF) { k = 1; v = c & 0x1F; min = 0x80; }
    else if (c >= 0xE0 && c <= 0xEF) { k = 2; v = c & 0x0F; min = 0x800; }
    else if (c >= 0xF0 && c <= 0xF4) { k = 3; v = c & 0x07; min = 0x10000; }
    else return 0xFFFD;
    if (n < k + 1) return 0xFFFD;
    for (int j = 1; j <= k; j++) {
        if ((p[j] & 0xC0) != 0x80) return 0xFFFD;
        v = (v << 6) | (p[j] & 0x3F);
    }
    if (v < min || v > 0x10FFFF || (v >= 0xD800 && v <= 0xDFFF)) return 0xFFFD;
    *len = k + 1;
    return v;
}

static int cgr_utf8_len(int32_t c) { return c < 0x80 ? 1 : c < 0x800 ? 2 : c < 0x10000 ? 3 : 4; }

static int cgr_utf8_enc(int32_t c, uint8_t *o) {
    if (c < 0x80) { o[0] = (uint8_t)c; return 1; }
    if (c < 0x800) { o[0] = (uint8_t)(0xC0 | (c >> 6)); o[1] = (uint8_t)(0x80 | (c & 0x3F)); return 2; }
    if (c < 0x10000) { o[0] = (uint8_t)(0xE0 | (c >> 12)); o[1] = (uint8_t)(0x80 | ((c >> 6) & 0x3F)); o[2] = (uint8_t)(0x80 | (c & 0x3F)); return 3; }
    o[0] = (uint8_t)(0xF0 | (c >> 18)); o[1] = (uint8_t)(0x80 | ((c >> 12) & 0x3F));
    o[2] = (uint8_t)(0x80 | ((c >> 6) & 0x3F)); o[3] = (uint8_t)(0x80 | (c & 0x3F));
    return 4;
}

/* char(i): a valid code point, otherwise U+FFFD (negative, surrogate or above U+10FFFF). */
static inline int32_t cgr_char_from_int(int64_t v) {
    if (v < 0 || v > 0x10FFFF || (v >= 0xD800 && v <= 0xDFFF)) return 0xFFFD;
    return (int32_t)v;
}

/* c.digit(): the value of a digit ('0'..'9' -> 0..9; 'a'..'z' and 'A'..'Z' -> 10..35, as in base 36), otherwise -1. */
static inline int64_t cgr_char_digit(int32_t c) {
    if (c >= '0' && c <= '9') return c - '0';
    if (c >= 'a' && c <= 'z') return c - 'a' + 10;
    if (c >= 'A' && c <= 'Z') return c - 'A' + 10;
    return -1;
}

/* Letters and case beyond ASCII: Latin-1, Latin Extended-A and B, Greek and Cyrillic have upper and lower case;
   other scripts (Hebrew, Arabic, CJK, kana, Hangul, ...) count as letters without case. */
/* The rest of Latin Extended-B, Greek and Cyrillic: pairs of an upper and a lower case letter next to each other (in
   these ranges the upper case one is at an even code point, or an odd one in the second list), and the digraphs
   U+01C4-U+01CC and U+01F1-U+01F3 (DZ with caron, LJ, NJ, DZ: upper, title, lower). (The comments of the runtime are
   ASCII: then the C that cgrc writes is ASCII, which cgrc can index directly.) */
static int cgr_case_pair(int32_t c) {   /* 1: upper case at even code points, 2: at odd ones, 0: none */
    if ((c >= 0x1DE && c <= 0x1EF) || (c >= 0x1F8 && c <= 0x21F) || (c >= 0x222 && c <= 0x233) || (c >= 0x246 && c <= 0x24F) ||
        (c >= 0x3D8 && c <= 0x3EF) || (c >= 0x4D0 && c <= 0x52F)) return 1;
    if ((c >= 0x1CD && c <= 0x1DC) || (c >= 0x4C1 && c <= 0x4CE)) return 2;
    return 0;
}
static int32_t cgr_char_lower(int32_t c) {
    if (c >= 'A' && c <= 'Z') return c + 32;
    if (c < 0xC0) return c;
    if (c == 0x130) return 'i';             /* capital I with a dot (Turkish) */
    if (c == 0x1C4 || c == 0x1C5 || c == 0x1C7 || c == 0x1C8 || c == 0x1CA || c == 0x1CB) return c - (c - 0x1C4) % 3 + 2;
    if (c == 0x1F1 || c == 0x1F2) return 0x1F3;
    if (c == 0x1E9E) return 0xDF;           /* capital sharp s */
    switch (cgr_case_pair(c)) {
    case 1: return c % 2 == 0 ? c + 1 : c;
    case 2: return c % 2 == 1 ? c + 1 : c;
    }
    if ((c >= 0xC0 && c <= 0xDE && c != 0xD7) || (c >= 0x391 && c <= 0x3AB && c != 0x3A2) || (c >= 0x410 && c <= 0x42F)) return c + 32;
    if (c >= 0x400 && c <= 0x40F) return c + 80;
    if (c == 0x386) return 0x3AC;           /* Greek with tonos */
    if (c >= 0x388 && c <= 0x38A) return c + 37;
    if (c == 0x38C) return 0x3CC;
    if (c == 0x38E || c == 0x38F) return c + 63;
    if (((c >= 0x100 && c <= 0x137) || (c >= 0x14A && c <= 0x177) || (c >= 0x460 && c <= 0x481) || (c >= 0x48A && c <= 0x4BF) ||
         (c >= 0x1E00 && c <= 0x1E95) || (c >= 0x1EA0 && c <= 0x1EFF)) && c % 2 == 0) return c + 1;
    if (((c >= 0x139 && c <= 0x148) || (c >= 0x179 && c <= 0x17E)) && c % 2 == 1) return c + 1;
    if (c == 0x178) return 0xFF;
    return c;
}
static int32_t cgr_char_upper(int32_t c) {
    if (c >= 'a' && c <= 'z') return c - 32;
    if (c < 0xC0) return c;
    if (c == 0x131) return 'I';             /* dotless i */
    if (c == 0x130) return c;
    if (c >= 0x1C4 && c <= 0x1CC) return c - (c - 0x1C4) % 3;
    if (c >= 0x1F1 && c <= 0x1F3) return 0x1F1;
    switch (cgr_case_pair(c)) {
    case 1: return c % 2 == 1 ? c - 1 : c;
    case 2: return c % 2 == 0 ? c - 1 : c;
    }
    if ((c >= 0xE0 && c <= 0xFE && c != 0xF7) || (c >= 0x3B1 && c <= 0x3CB && c != 0x3C2) || (c >= 0x430 && c <= 0x44F)) return c - 32;
    if (c == 0x3C2) return 0x3A3;          /* final sigma */
    if (c >= 0x450 && c <= 0x45F) return c - 80;
    if (c == 0x3AC) return 0x386;
    if (c >= 0x3AD && c <= 0x3AF) return c - 37;
    if (c == 0x3CC) return 0x38C;
    if (c == 0x3CD || c == 0x3CE) return c - 63;
    if (c == 0xFF) return 0x178;
    if (((c >= 0x100 && c <= 0x137) || (c >= 0x14A && c <= 0x177) || (c >= 0x460 && c <= 0x481) || (c >= 0x48A && c <= 0x4BF) ||
         (c >= 0x1E00 && c <= 0x1E95) || (c >= 0x1EA0 && c <= 0x1EFF)) && c % 2 == 1) return c - 1;
    if (((c >= 0x139 && c <= 0x148) || (c >= 0x179 && c <= 0x17E)) && c % 2 == 0) return c - 1;
    return c;
}
static bool cgr_char_isLetter(int32_t c) {
    if ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) return true;
    if (c < 0xC0) return c == 0xAA || c == 0xB5 || c == 0xBA;
    if (c <= 0x24F) return c != 0xD7 && c != 0xF7;                     /* Latin-1 letters, Latin Extended-A/B */
    return (c >= 0x370 && c <= 0x3FF && c != 0x37E && c != 0x387) ||   /* Greek */
           (c >= 0x400 && c <= 0x52F && !(c >= 0x482 && c <= 0x489)) ||  /* Cyrillic */
           (c >= 0x5D0 && c <= 0x5EA) || (c >= 0x620 && c <= 0x64A) ||   /* Hebrew, Arabic */
           (c >= 0x1E00 && c <= 0x1EFF) ||                               /* Latin Extended Additional */
           (c >= 0x3041 && c <= 0x30FF) || (c >= 0x3400 && c <= 0x9FFF) || (c >= 0xAC00 && c <= 0xD7A3) ||
           (c >= 0xF900 && c <= 0xFAFF) || (c >= 0x20000 && c <= 0x2FFFF);
}
static inline bool cgr_char_isUpper(int32_t c) { return cgr_char_lower(c) != c || (c >= 0x3D2 && c <= 0x3D4); }
static inline bool cgr_char_isLower(int32_t c) { return cgr_char_upper(c) != c || c == 0xDF; }
static inline bool cgr_char_isDigit(int32_t c) { return c >= '0' && c <= '9'; }
static inline bool cgr_char_isSpace(int32_t c) {
    return c == ' ' || (c >= '\t' && c <= '\r') || c == 0x85 || c == 0xA0 || c == 0x1680 || (c >= 0x2000 && c <= 0x200A) ||
           c == 0x2028 || c == 0x2029 || c == 0x202F || c == 0x205F || c == 0x3000;
}
static inline bool cgr_char_isPunct(int32_t c) {
    if (c < 128) return (c >= 33 && c <= 47) || (c >= 58 && c <= 64) || (c >= 91 && c <= 96) || (c >= 123 && c <= 126);
    return (c >= 0xA1 && c <= 0xBF && c != 0xAA && c != 0xB5 && c != 0xBA) || c == 0xD7 || c == 0xF7 ||
           (c >= 0x2010 && c <= 0x2027) || (c >= 0x2030 && c <= 0x205E) || (c >= 0x3001 && c <= 0x3003);
}

static inline int64_t cgr_str_len(cgr_str *s) { return s->nchars; }

static int32_t cgr_str_at_slow(cgr_str *s, int64_t i, int line);
/* s[i]: inline for a string with only ASCII (the common case), otherwise through the cursor. */
static inline int32_t cgr_str_at(cgr_str *s, int64_t i, int line) {
    if ((uint64_t)i < (uint64_t)s->nchars && s->nchars == s->size) return s->data[i];
    return cgr_str_at_slow(s, i, line);
}
static int32_t cgr_str_at_slow(cgr_str *s, int64_t i, int line) {
    if ((uint64_t)i >= (uint64_t)s->nchars) cgr_panic("index out of range", line);
    if (s->nchars == s->size) return s->data[i];   /* only ASCII */
    int64_t ci = s->ci, cb = s->cb;
    if (i < ci && i < ci - i) { ci = 0; cb = 0; }   /* closer to the start: from there */
    while (ci < i) {                                 /* forward: the first byte decides the length */
        uint8_t c = s->data[cb];
        cb += c < 0x80 ? 1 : c < 0xE0 ? 2 : c < 0xF0 ? 3 : 4;
        ci++;
    }
    while (ci > i) {                                 /* backward: skipping continuation bytes */
        do cb--; while ((s->data[cb] & 0xC0) == 0x80);
        ci--;
    }
    s->ci = ci;
    s->cb = cb;
    int l;
    return cgr_utf8_dec(s->data + cb, s->size - cb, &l);
}

/* a.join(sep) for a []string: one allocation of the right size (sep NULL: without separator). */
static cgr_str *cgr_str_join(cgr_arr *a, cgr_str *sep) {
    cgr_str **e = (cgr_str **)a->data;
    int64_t n = a->len, size = 0, nch = 0;
    for (int64_t i = 0; i < n; i++) { size += e[i]->size; nch += e[i]->nchars; }
    if (sep && n > 1) { size += sep->size * (n - 1); nch += sep->nchars * (n - 1); }
    cgr_str *s = cgr_str_alloc(size, nch);
    uint8_t *o = s->data;
    for (int64_t i = 0; i < n; i++) {
        if (sep && i > 0) { memcpy(o, sep->data, (size_t)sep->size); o += sep->size; }
        memcpy(o, e[i]->data, (size_t)e[i]->size);
        o += e[i]->size;
    }
    return s;
}

static cgr_str *cgr_str_cat(cgr_str *a, cgr_str *b) { return cgr_str_append(a, b->data, b->size, b->nchars); }

static cgr_str *cgr_str_catc(cgr_str *a, int32_t c) {
    uint8_t e[4];
    return cgr_str_append(a, e, cgr_utf8_enc(cgr_char_from_int(c), e), 1);
}

static cgr_str *cgr_str_ccat(int32_t c, cgr_str *b) {
    int n = cgr_utf8_len(c);
    cgr_str *s = cgr_str_alloc(n + b->size, 1 + b->nchars);
    cgr_utf8_enc(c, s->data);
    memcpy(s->data + n, b->data, (size_t)b->size);
    return s;
}

static cgr_str *cgr_str_from_char(int32_t c) {
    cgr_str *s = cgr_str_alloc(cgr_utf8_len(c), 1);
    cgr_utf8_enc(c, s->data);
    return s;
}

static inline bool cgr_str_eq(cgr_str *a, cgr_str *b) {
    return a == b || (a->size == b->size && memcmp(a->data, b->data, (size_t)a->size) == 0);
}

/* s == a constant (switch on a string): compare with the bytes of the literal, without creating a string. */
static inline bool cgr_str_eqc(cgr_str *a, const char *b, int64_t n) {
    return a->size == n && memcmp(a->data, b, (size_t)n) == 0;
}

/* The order of UTF-8 bytes is the order of the code points. */
static int cgr_str_cmp(cgr_str *a, cgr_str *b) {
    int64_t n = a->size < b->size ? a->size : b->size;
    int r = n ? memcmp(a->data, b->data, (size_t)n) : 0;
    if (r) return r;
    return a->size < b->size ? -1 : a->size > b->size;
}

/* string(b): invalid UTF-8 becomes U+FFFD (3 bytes) per byte. */
static cgr_str *cgr_str_from_buf(const uint8_t *p, int64_t n);
static cgr_str *cgr_str_from_bytes(cgr_arr *b) { return cgr_str_from_buf((const uint8_t *)b->data, b->len); }
/* string(b[lo..hi]) for bytes b: the string made from the bytes in place, without the array that b[lo..hi] makes (the same
   panic if the range is not within b). */
static cgr_str *cgr_str_from_slice(cgr_arr *b, int64_t lo, int64_t hi, int line) {
    if (hi == INT64_MIN) hi = b->len;
    if (lo < 0 || hi > b->len || lo > hi) cgr_slice_panic(lo, hi, b->len, "an array", line);
    return cgr_str_from_buf((const uint8_t *)b->data + lo, hi - lo);
}
/* A string from n bytes at p, as string(b). */
static cgr_str *cgr_str_from_buf(const uint8_t *p, int64_t n) {
    int64_t a = 0;   /* the ASCII start (usually all of it) needs no decoding: one byte, one character */
    while (a < n && p[a] < 0x80) a++;
    if (a == n) {
        cgr_str *s = cgr_str_alloc(n, n);
        if (n) memcpy(s->data, p, (size_t)n);
        return s;
    }
    int64_t size = a, nchars = a;
    for (int64_t i = a; i < n; ) {
        int l; int32_t c = cgr_utf8_dec(p + i, n - i, &l);
        size += (c == 0xFFFD && l == 1) ? 3 : l;
        nchars++;
        i += l;
    }
    cgr_str *s = cgr_str_alloc(size, nchars);
    uint8_t *o = s->data;
    memcpy(o, p, (size_t)a);
    o += a;
    for (int64_t i = a; i < n; ) {
        int l; int32_t c = cgr_utf8_dec(p + i, n - i, &l);
        if (c == 0xFFFD && l == 1) o += cgr_utf8_enc(0xFFFD, o);
        else { memcpy(o, p + i, (size_t)l); o += l; }
        i += l;
    }
    return s;
}

/* ---- for debuggers ----
   The command cgr-set of the gdb script (cgrc gdb-script) changes a value of a program that is stopped under gdb. A
   string is an object, so storing a new one must do what the generated code does (the parents of the child, the
   support forest): these functions do that, called from gdb. Only in builds without optimisation (cgrc -g), which are
   the ones that run under a debugger; used, so that they stay although the program does not call them. */
#ifndef __OPTIMIZE__
/* a new string of the n bytes at p (UTF-8), for cgr_debug_store */
__attribute__((used, noinline)) static void *cgr_debug_string(const char *p, int64_t n) {
    return cgr_str_from_buf((const uint8_t *)p, n);
}
/* *slot = v, where slot is a variable (owner NULL: a root, as CGR_SET), a heap field of the object owner (as
   CGR_FSTORE) or an element of the array of references owner (as CGR_ESTORE); 0, 1 when owner is a constant (frozen),
   2 when slot is not one of its fields or elements */
__attribute__((used, noinline)) static int cgr_debug_store(void *owner, void **slot, void *v) {
    void *old = *slot;
    if (!owner) {
        *slot = v;
        if (old && old != v) cgr_drop((cgr_header *)old);
        return 0;
    }
    cgr_header *o = (cgr_header *)owner;
    if (o->frozen) return 1;
    const cgr_type *t = CGR_TYPE(o);
    uint32_t fidx = CGR_AIDX;
    if (t->arr == CGR_ARR_REFS) {
        cgr_arr *a = (cgr_arr *)o;
        if ((void **)slot < (void **)a->data || (void **)slot >= (void **)a->data + a->len) return 2;
    } else {
        if (t->arr) return 2;
        uint32_t lo, hi;
        cgr_ref_fields(o, t, &lo, &hi);
        fidx = lo;
        while (fidx < hi && CGR_FIELD(o, fidx) != slot) fidx++;
        if (fidx == hi) return 2;
    }
    if (old == v) return 0;
    cgr_pbind(v, o, fidx);
    *slot = v;
    cgr_punbind(old, o, fidx);
    return 0;
}
/* whether the object o is a constant, whose values must not change (for the values that cgr-set writes directly) */
__attribute__((used, noinline)) static int cgr_debug_frozen(void *o) {
    return o && ((cgr_header *)o)->frozen;
}
#endif

/* string(a) for a []char: every character as UTF-8 (an invalid code point as U+FFFD). */
static cgr_str *cgr_str_from_chars(cgr_arr *a) {
    const int32_t *c = (const int32_t *)a->data;
    int64_t size = 0;
    for (int64_t i = 0; i < a->len; i++) size += cgr_utf8_len(cgr_char_from_int(c[i]));
    cgr_str *s = cgr_str_alloc(size, a->len);
    uint8_t *o = s->data;
    for (int64_t i = 0; i < a->len; i++) o += cgr_utf8_enc(cgr_char_from_int(c[i]), o);
    return s;
}

static cgr_arr *cgr_bytes_from_str(cgr_str *s) {
    cgr_arr *b = cgr_arr_new(0, s->size, s->size, 0);
    memcpy(b->data, s->data, (size_t)s->size);
    return b;
}

static cgr_arr *cgr_chars_from_str(cgr_str *s, uint16_t tid) {
    cgr_arr *a = cgr_arr_new(tid, s->nchars, s->nchars, 0);
    int32_t *o = (int32_t *)a->data;
    for (int64_t i = 0, b = 0; i < s->nchars; i++) {
        int l;
        o[i] = cgr_utf8_dec(s->data + b, s->size - b, &l);
        b += l;
    }
    return a;
}

/* ===== messages: a copy of a value, outside every heap =====
   A value of a value type is just its bytes. A reference becomes a copied object graph: the objects
   in the order in which they are found (breadth first), with references as sequence numbers; shared objects and cycles
   are preserved that way. A link in the graph becomes a reference to the same shared core (which gets one more holder).
   A channel (chan) cannot be included: the compiler rejects that. */
typedef struct cgr_msg {
    unsigned char *data;
    size_t len, cap;
    cgr_linkcore **links;
    uint32_t nlinks, caplinks;
} cgr_msg;

static void cgr_msg_put(cgr_msg *m, const void *p, size_t n) {
    if (m->len + n > m->cap) {
        m->cap = m->cap ? m->cap * 2 : 256;
        while (m->cap < m->len + n) m->cap *= 2;
        m->data = (unsigned char *)realloc(m->data, m->cap);
        if (!m->data) cgr_panic("out of memory", 0);
    }
    memcpy(m->data + m->len, p, n);
    m->len += n;
}
static void cgr_msg_i64(cgr_msg *m, int64_t v) { cgr_msg_put(m, &v, sizeof v); }

/* table object -> sequence number (open addressing) */
typedef struct { cgr_header **keys; int64_t *vals; size_t cap, n; cgr_header **order; size_t norder, caporder; } cgr_omap;
static int64_t cgr_omap_get(cgr_omap *t, cgr_header *o) {
    if (!o) return -1;
    if (t->n * 2 >= t->cap) {
        size_t oc = t->cap;
        cgr_header **ok = t->keys; int64_t *ov = t->vals;
        t->cap = oc ? oc * 2 : 64;
        t->keys = (cgr_header **)calloc(t->cap, sizeof(cgr_header *));
        t->vals = (int64_t *)malloc(t->cap * sizeof(int64_t));
        if (!t->keys || !t->vals) cgr_panic("out of memory", 0);
        for (size_t i = 0; i < oc; i++)
            if (ok[i]) {
                size_t j = ((uintptr_t)ok[i] >> 4) * 0x9E3779B97F4A7C15ULL >> 7 & (t->cap - 1);
                while (t->keys[j]) j = (j + 1) & (t->cap - 1);
                t->keys[j] = ok[i]; t->vals[j] = ov[i];
            }
        free(ok); free(ov);
    }
    size_t j = ((uintptr_t)o >> 4) * 0x9E3779B97F4A7C15ULL >> 7 & (t->cap - 1);
    while (t->keys[j]) {
        if (t->keys[j] == o) return t->vals[j];
        j = (j + 1) & (t->cap - 1);
    }
    t->keys[j] = o;
    t->vals[j] = (int64_t)t->norder;
    t->n++;
    if (t->norder == t->caporder) {
        t->caporder = t->caporder ? t->caporder * 2 : 64;
        t->order = (cgr_header **)realloc(t->order, t->caporder * sizeof(cgr_header *));
        if (!t->order) cgr_panic("out of memory", 0);
    }
    t->order[t->norder++] = o;
    return t->vals[j];
}

static cgr_msg *cgr_serialize(const void *src, size_t esize, bool isref) {
    cgr_msg *m = (cgr_msg *)calloc(1, sizeof(cgr_msg));
    if (!m) cgr_panic("out of memory", 0);
    if (!isref) { cgr_msg_put(m, src, esize); return m; }
    cgr_omap t = {0};
    int64_t root = cgr_omap_get(&t, *(cgr_header *const *)src);
    cgr_msg_i64(m, 0);          /* number of objects, filled in below */
    cgr_msg_i64(m, root);
    for (size_t i = 0; i < t.norder; i++) {
        cgr_header *o = t.order[i];
        const cgr_type *ty = CGR_TYPE(o);
        uint16_t tid = o->tid;
        cgr_msg_put(m, &tid, sizeof tid);
        if (tid == CGR_STR_TID) {
            cgr_str *st = (cgr_str *)o;
            cgr_msg_i64(m, st->size);
            cgr_msg_i64(m, st->nchars);
            cgr_msg_put(m, st->data, (size_t)st->size);
        } else if (ty->arr == CGR_ARR_VALS) {
            cgr_arr *a = (cgr_arr *)o;
            cgr_msg_i64(m, a->len);
            cgr_msg_put(m, a->data, (size_t)a->len * ty->esize);
        } else if (ty->arr == CGR_ARR_REFS) {
            cgr_arr *a = (cgr_arr *)o;
            cgr_msg_i64(m, a->len);
            for (int64_t k = 0; k < a->len; k++) cgr_msg_i64(m, cgr_omap_get(&t, ((cgr_header **)a->data)[k]));
        } else if (ty->arr == CGR_LINK_VALS || ty->arr == CGR_LINK_REFS) {
            cgr_linkcore *lc = ((cgr_link *)o)->core;
            atomic_fetch_add(&lc->refs, 1);          /* the message is also a holder, until it is delivered */
            if (m->nlinks == m->caplinks) {
                m->caplinks = m->caplinks ? m->caplinks * 2 : 4;
                m->links = (cgr_linkcore **)realloc(m->links, m->caplinks * sizeof(cgr_linkcore *));
                if (!m->links) cgr_panic("out of memory", 0);
            }
            uint32_t k = m->nlinks;
            m->links[m->nlinks++] = lc;
            cgr_msg_put(m, &k, sizeof k);
        } else if (ty->arr == 0) {                    /* struct or Result: the bytes, then the references */
            cgr_msg_put(m, (char *)o + sizeof(cgr_header), ty->size - sizeof(cgr_header));
            uint32_t lo, hi;
            cgr_ref_fields(o, ty, &lo, &hi);
            for (uint32_t f = lo; f < hi; f++)
                cgr_msg_i64(m, cgr_omap_get(&t, *(cgr_header **)((char *)o + ty->offs[f])));
        } else {
            cgr_panic("a channel cannot go to another worker", 0);
        }
    }
    int64_t n = (int64_t)t.norder;
    memcpy(m->data, &n, sizeof n);
    free(t.keys); free(t.vals); free(t.order);
    return m;
}

static void cgr_msg_free(cgr_msg *m) { free(m->data); free(m->links); free(m); }

/* A message that is not delivered: the links in it are no longer holders. */
static void cgr_msg_discard(cgr_msg *m) {
    for (uint32_t k = 0; k < m->nlinks; k++) cgr_link_release(m->links[k]);
    cgr_msg_free(m);
}

typedef struct { const unsigned char *p; } cgr_rd;
static int64_t cgr_rd_i64(cgr_rd *r) { int64_t v; memcpy(&v, r->p, sizeof v); r->p += sizeof v; return v; }

/* Build a message in the heap of this worker, in *dst (a rooted place). The message is freed. */
static void cgr_deserialize(cgr_msg *m, void *dst, size_t esize, bool isref) {
    if (!isref) { memcpy(dst, m->data, esize); cgr_msg_free(m); return; }
    cgr_rd r = { m->data };
    int64_t n = cgr_rd_i64(&r), root = cgr_rd_i64(&r);
    cgr_header **objs = (cgr_header **)malloc((size_t)(n ? n : 1) * sizeof(cgr_header *));
    const unsigned char **refs = (const unsigned char **)malloc((size_t)(n ? n : 1) * sizeof(unsigned char *));
    if (!objs || !refs) cgr_panic("out of memory", 0);
    for (int64_t i = 0; i < n; i++) {               /* 1: create the objects */
        uint16_t tid; memcpy(&tid, r.p, sizeof tid); r.p += sizeof tid;
        const cgr_type *ty = cgr_types[tid];
        refs[i] = NULL;
        if (tid == CGR_STR_TID) {
            int64_t size = cgr_rd_i64(&r), nchars = cgr_rd_i64(&r);
            cgr_str *st = cgr_str_alloc(size, nchars);
            memcpy(st->data, r.p, (size_t)size); r.p += size;
            objs[i] = &st->h;
        } else if (ty->arr == CGR_ARR_VALS) {
            int64_t len = cgr_rd_i64(&r);
            cgr_arr *a = cgr_arr_new(tid, len, len, 0);
            memcpy(a->data, r.p, (size_t)len * ty->esize); r.p += (size_t)len * ty->esize;
            objs[i] = &a->h;
        } else if (ty->arr == CGR_ARR_REFS) {
            int64_t len = cgr_rd_i64(&r);
            objs[i] = &cgr_arr_new(tid, len, len, 0)->h;
            refs[i] = r.p; r.p += (size_t)len * sizeof(int64_t);
        } else if (ty->arr == CGR_LINK_VALS || ty->arr == CGR_LINK_REFS) {
            uint32_t k; memcpy(&k, r.p, sizeof k); r.p += sizeof k;
            cgr_link *l = (cgr_link *)cgr_alloc(sizeof(cgr_link), tid);
            l->core = m->links[k];                   /* the holder moves from the message to the handle */
            objs[i] = &l->h;
        } else {
            cgr_header *o = (cgr_header *)cgr_alloc(ty->size, tid);
            memcpy((char *)o + sizeof(cgr_header), r.p, ty->size - sizeof(cgr_header)); r.p += ty->size - sizeof(cgr_header);
            uint32_t lo, hi;
            cgr_ref_fields(o, ty, &lo, &hi);          /* (the tag of an enum is among the bytes) */
            for (uint32_t f = lo; f < hi; f++) *(void **)((char *)o + ty->offs[f]) = NULL;
            refs[i] = r.p; r.p += (size_t)(hi - lo) * sizeof(int64_t);
            objs[i] = o;
        }
    }
    for (int64_t i = 0; i < n; i++) {               /* 2: the references, with parent registration */
        if (!refs[i]) continue;
        cgr_header *o = objs[i];
        const cgr_type *ty = CGR_TYPE(o);
        cgr_rd q = { refs[i] };
        if (ty->arr == CGR_ARR_REFS) {
            cgr_arr *a = (cgr_arr *)o;
            for (int64_t k = 0; k < a->len; k++) {
                int64_t j = cgr_rd_i64(&q);
                cgr_header *c = j < 0 ? NULL : objs[j];
                ((cgr_header **)a->data)[k] = c;
                cgr_pbind(c, a, CGR_AIDX);
            }
        } else {
            uint32_t lo, hi;
            cgr_ref_fields(o, ty, &lo, &hi);
            for (uint32_t f = lo; f < hi; f++) {
                int64_t j = cgr_rd_i64(&q);
                cgr_header *c = j < 0 ? NULL : objs[j];
                *(cgr_header **)((char *)o + ty->offs[f]) = c;
                cgr_pbind(c, o, f);
            }
        }
    }
    *(cgr_header **)dst = root < 0 ? NULL : objs[root];
    for (int64_t i = 0; i < n; i++)                 /* 3: only the root is rooted; the rest hangs from it */
        if (i != root) cgr_drop(objs[i]);
    free(objs);
    free(refs);
    cgr_msg_free(m);
}

/* ---- x.copy() and x.clone() ---- */
/* copy: a new object of the same type with the same bytes; its references are shared (registered as parents) */
static void *cgr_obj_copy(cgr_header *o, int line) {
    const cgr_type *ty = CGR_TYPE(o);
    cgr_header *n = (cgr_header *)cgr_alloc(ty->size, o->tid);
    (void)line;
    memcpy((char *)n + sizeof(cgr_header), (char *)o + sizeof(cgr_header), ty->size - sizeof(cgr_header));
    uint32_t lo, hi;
    cgr_ref_fields(n, ty, &lo, &hi);
    for (uint32_t f = lo; f < hi; f++) cgr_pbind(*(cgr_header **)((char *)n + ty->offs[f]), n, f);
    return n;
}
/* a map: the struct, and a copy of each of its tables (arrays), so that changing one map leaves the other alone */
static void *cgr_map_copy(cgr_header *o, int line) {
    const cgr_type *ty = CGR_TYPE(o);
    cgr_header *n = (cgr_header *)cgr_alloc(ty->size, o->tid);
    memcpy((char *)n + sizeof(cgr_header), (char *)o + sizeof(cgr_header), ty->size - sizeof(cgr_header));
    for (uint32_t f = 0; f < ty->nfields; f++) *(void **)((char *)n + ty->offs[f]) = NULL;
    for (uint32_t f = 0; f < ty->nfields; f++) {
        cgr_arr *a = *(cgr_arr **)((char *)o + ty->offs[f]);
        cgr_arr *b = a ? cgr_arr_slice(a, 0, INT64_MIN, line) : NULL;
        *(cgr_arr **)((char *)n + ty->offs[f]) = b;
        cgr_pbind(b, n, f);
        if (b) cgr_drop(&b->h);   /* (a new object is held until it has a parent, as in cgr_deserialize) */
    }
    return n;
}
/* clone: everything reachable from o, copied as cgr_serialize and cgr_deserialize would (breadth first, shared objects
   and cycles preserved, a link becomes a handle of the same core), but in one pass without a message. A string other
   than o itself is shared, not copied: it cannot be changed, and sameObject does not take strings, so no program can
   tell. */
static void *cgr_clone(void *o) {
    if (!o) return NULL;
    cgr_header *root = (cgr_header *)o;
    if (root->tid == CGR_STR_TID) {
        cgr_str *st = (cgr_str *)root;
        cgr_str *c = cgr_str_alloc(st->size, st->nchars);
        memcpy(c->data, st->data, (size_t)st->size);
        return c;
    }
    cgr_omap t = {0};
    cgr_header **objs = NULL;
    size_t capobjs = 0;
    cgr_omap_get(&t, root);
    for (size_t i = 0; i < t.norder; i++) {         /* 1: the copies, in the order in which the objects are found */
        cgr_header *s = t.order[i];
        const cgr_type *ty = CGR_TYPE(s);
        cgr_header *n;
        if (ty->arr == CGR_ARR_VALS) {
            cgr_arr *a = (cgr_arr *)s;
            cgr_arr *b = cgr_arr_new(s->tid, a->len, a->len, 0);
            memcpy(b->data, a->data, (size_t)a->len * ty->esize);
            n = &b->h;
        } else if (ty->arr == CGR_ARR_REFS) {
            cgr_arr *a = (cgr_arr *)s;
            n = &cgr_arr_new(s->tid, a->len, a->len, 0)->h;
            for (int64_t k = 0; k < a->len; k++) {
                cgr_header *c = ((cgr_header **)a->data)[k];
                if (c && c->tid != CGR_STR_TID) cgr_omap_get(&t, c);
            }
        } else if (ty->arr == CGR_LINK_VALS || ty->arr == CGR_LINK_REFS) {
            cgr_linkcore *lc = ((cgr_link *)s)->core;
            atomic_fetch_add(&lc->refs, 1);          /* the new handle is one more holder */
            cgr_link *l = (cgr_link *)cgr_alloc(sizeof(cgr_link), s->tid);
            l->core = lc;
            n = &l->h;
        } else if (ty->arr == 0) {                    /* struct or Result */
            n = (cgr_header *)cgr_alloc(ty->size, s->tid);
            memcpy((char *)n + sizeof(cgr_header), (char *)s + sizeof(cgr_header), ty->size - sizeof(cgr_header));
            uint32_t lo, hi;
            cgr_ref_fields(s, ty, &lo, &hi);
            for (uint32_t f = lo; f < hi; f++) {
                cgr_header *c = *(cgr_header **)((char *)s + ty->offs[f]);
                *(void **)((char *)n + ty->offs[f]) = NULL;
                if (c && c->tid != CGR_STR_TID) cgr_omap_get(&t, c);
            }
        } else {
            cgr_panic("a channel cannot be cloned", 0);
        }
        if (i == capobjs) {
            capobjs = capobjs ? capobjs * 2 : 64;
            objs = (cgr_header **)realloc(objs, capobjs * sizeof(cgr_header *));
            if (!objs) cgr_panic("out of memory", 0);
        }
        objs[i] = n;
    }
    for (size_t i = 0; i < t.norder; i++) {         /* 2: the references, with parent registration */
        cgr_header *s = t.order[i], *n = objs[i];
        const cgr_type *ty = CGR_TYPE(s);
        if (ty->arr == CGR_ARR_REFS) {
            cgr_arr *a = (cgr_arr *)s, *b = (cgr_arr *)n;
            for (int64_t k = 0; k < a->len; k++) {
                cgr_header *c = ((cgr_header **)a->data)[k];
                if (c && c->tid != CGR_STR_TID) c = objs[cgr_omap_get(&t, c)];
                ((cgr_header **)b->data)[k] = c;
                cgr_pbind(c, b, CGR_AIDX);
            }
        } else if (ty->arr == 0) {
            uint32_t lo, hi;
            cgr_ref_fields(s, ty, &lo, &hi);
            for (uint32_t f = lo; f < hi; f++) {
                cgr_header *c = *(cgr_header **)((char *)s + ty->offs[f]);
                if (c && c->tid != CGR_STR_TID) c = objs[cgr_omap_get(&t, c)];
                *(cgr_header **)((char *)n + ty->offs[f]) = c;
                cgr_pbind(c, n, f);
            }
        }
    }
    for (size_t i = 1; i < t.norder; i++)           /* 3: only the root is rooted; the rest hangs from it */
        cgr_drop(objs[i]);
    cgr_header *out = objs[0];
    free(objs);
    free(t.keys); free(t.vals); free(t.order);
    return out;
}

/* ===== links ===== */
static void cgr_link_release(cgr_linkcore *lc) {
    if (atomic_fetch_sub(&lc->refs, 1) != 1) return;
    for (int64_t i = 0; i < lc->count; i++) cgr_msg_discard((cgr_msg *)lc->buf[(lc->head + i) % (lc->cap ? lc->cap : 1)]);
    free(lc->buf);
    free(lc);
}

static cgr_link *cgr_link_new(uint16_t tid, int64_t cap, int line) {
    if (cap < 0) cgr_panic("negative buffer size for a link", line);
    cgr_linkcore *lc = (cgr_linkcore *)calloc(1, sizeof(cgr_linkcore));
    if (!lc) cgr_panic("out of memory", line);
    lc->cap = cap;
    lc->esize = cgr_types[tid]->esize;
    lc->isref = cgr_types[tid]->arr == CGR_LINK_REFS;
    if (cap > 0) {
        lc->buf = (void **)malloc((size_t)cap * sizeof(void *));
        if (!lc->buf) cgr_panic("out of memory", line);
    }
    atomic_store(&lc->refs, 1);
    cgr_link *l = (cgr_link *)cgr_alloc(sizeof(cgr_link), tid);
    l->core = lc;
    return l;
}

/* Try without waiting; cgr_wlock held. For a send *mp is the message (0 if it has been handed over). */
static bool cgr_lc_try_send(cgr_linkcore *lc, cgr_msg **mp) {
    cgr_waiter *r = cgr_wq_pop(&lc->rq_h, &lc->rq_t);
    if (r) { r->msg = *mp; *mp = NULL; cgr_wake(r, true); return true; }
    if (lc->count < lc->cap) {
        lc->buf[(lc->head + lc->count) % lc->cap] = *mp;
        lc->count++;
        *mp = NULL;
        return true;
    }
    return false;
}
/* 1 = received (*mp), 0 = closed and empty, -1 = wait. */
static int cgr_lc_try_recv(cgr_linkcore *lc, cgr_msg **mp) {
    if (lc->count > 0) {
        *mp = (cgr_msg *)lc->buf[lc->head];
        lc->head = (lc->head + 1) % lc->cap;
        lc->count--;
        cgr_waiter *s = cgr_wq_pop(&lc->sq_h, &lc->sq_t);
        if (s) {
            lc->buf[(lc->head + lc->count) % lc->cap] = s->msg;
            lc->count++;
            s->msg = NULL;
            cgr_wake(s, true);
        }
        return 1;
    }
    cgr_waiter *s = cgr_wq_pop(&lc->sq_h, &lc->sq_t);
    if (s) { *mp = (cgr_msg *)s->msg; s->msg = NULL; cgr_wake(s, true); return 1; }
    return lc->closed ? 0 : -1;
}

/* l <- *src: the value is copied (outside the lock) into a message. */
static void cgr_link_send(cgr_link *l, const void *src, int line) {
    cgr_linkcore *lc = l->core;
    cgr_msg *m = cgr_serialize(src, lc->esize, lc->isref);
    pthread_mutex_lock(&cgr_wlock);
    if (lc->closed) { pthread_mutex_unlock(&cgr_wlock); cgr_msg_discard(m); cgr_panic("send on a closed link", line); }
    if (cgr_lc_try_send(lc, &m)) { pthread_mutex_unlock(&cgr_wlock); return; }
    cgr_waiter w = { .g = cgr_cur, .lc = lc, .msg = m, .send = true };
    cgr_wq_add(&lc->sq_h, &lc->sq_t, &w);
    cgr_cur->waiting = &w; cgr_cur->nwaiting = 1;
    pthread_mutex_unlock(&cgr_wlock);
    cgr_park();
    if (!w.ok) { cgr_msg_discard((cgr_msg *)w.msg); cgr_panic("send on a closed link", line); }
}

/* *dst = <-l: the message is rebuilt in the heap of this worker. false = closed and empty. */
static bool cgr_link_recv(cgr_link *l, void *dst, int line) {
    (void)line;
    cgr_linkcore *lc = l->core;
    cgr_msg *m = NULL;
    pthread_mutex_lock(&cgr_wlock);
    int r = cgr_lc_try_recv(lc, &m);
    if (r >= 0) {
        pthread_mutex_unlock(&cgr_wlock);
        if (r) cgr_deserialize(m, dst, lc->esize, lc->isref);
        return r;
    }
    cgr_waiter w = { .g = cgr_cur, .lc = lc, .val = dst };
    cgr_wq_add(&lc->rq_h, &lc->rq_t, &w);
    cgr_cur->waiting = &w; cgr_cur->nwaiting = 1;
    pthread_mutex_unlock(&cgr_wlock);
    cgr_park();
    if (!w.ok) return false;
    cgr_deserialize((cgr_msg *)w.msg, dst, lc->esize, lc->isref);
    return true;
}

static void cgr_link_close(cgr_link *l, int line) {
    cgr_linkcore *lc = l->core;
    pthread_mutex_lock(&cgr_wlock);
    if (lc->closed) { pthread_mutex_unlock(&cgr_wlock); cgr_panic("link is already closed", line); }
    lc->closed = true;
    cgr_waiter *w;
    while ((w = cgr_wq_pop(&lc->rq_h, &lc->rq_t))) cgr_wake(w, false);
    while ((w = cgr_wq_pop(&lc->sq_h, &lc->sq_t))) cgr_wake(w, false);
    pthread_mutex_unlock(&cgr_wlock);
}

static int64_t cgr_link_len(cgr_link *l) {
    pthread_mutex_lock(&cgr_wlock);
    int64_t n = l->core->count;
    pthread_mutex_unlock(&cgr_wlock);
    return n;
}

/* select over links (only links: the compiler does not let links and channels mix). Values to send are copied
   in advance; messages of cases that are not chosen are thrown away. */
static int cgr_lselect(cgr_selcase *cs, int n, bool dflt, int line) {
    if (n == 0) { if (dflt) return -1; cgr_park(); abort(); }
    cgr_msg *ms[n];
    int order[n];
    for (int i = 0; i < n; i++) {
        cgr_linkcore *lc = ((cgr_link *)cs[i].c)->core;
        ms[i] = cs[i].send ? cgr_serialize(cs[i].val, lc->esize, lc->isref) : NULL;
        order[i] = i;
    }
    for (int i = n - 1; i > 0; i--) {
        int j = (int)(cgr_rand() % (uint64_t)(i + 1)), t = order[i];
        order[i] = order[j]; order[j] = t;
    }
    int chosen = -1;
    cgr_msg *got = NULL;
    pthread_mutex_lock(&cgr_wlock);
    for (int k = 0; k < n && chosen < 0; k++) {
        int i = order[k];
        cgr_linkcore *lc = ((cgr_link *)cs[i].c)->core;
        if (cs[i].send) {
            if (lc->closed) { pthread_mutex_unlock(&cgr_wlock); cgr_panic("send on a closed link", line); }
            if (cgr_lc_try_send(lc, &ms[i])) chosen = i;
        } else {
            int r = cgr_lc_try_recv(lc, &got);
            if (r >= 0) { cs[i].ok = r; chosen = i; }
        }
    }
    cgr_waiter w[n];
    cgr_sel sel = { w, n, -1 };
    if (chosen < 0 && !dflt) {
        for (int i = 0; i < n; i++) {
            cgr_linkcore *lc = ((cgr_link *)cs[i].c)->core;
            w[i] = (cgr_waiter){ .g = cgr_cur, .val = cs[i].val, .sel = &sel, .lc = lc, .idx = i, .send = cs[i].send, .msg = ms[i] };
            if (cs[i].send) cgr_wq_add(&lc->sq_h, &lc->sq_t, &w[i]);
            else cgr_wq_add(&lc->rq_h, &lc->rq_t, &w[i]);
        }
        cgr_cur->waiting = w; cgr_cur->nwaiting = n;
        pthread_mutex_unlock(&cgr_wlock);
        cgr_park();
        chosen = sel.fired;
        for (int i = 0; i < n; i++) ms[i] = (cgr_msg *)w[i].msg;   /* whatever was not handed over */
        if (cs[chosen].send && !w[chosen].ok) {
            for (int i = 0; i < n; i++) if (ms[i]) cgr_msg_discard(ms[i]);
            cgr_panic("send on a closed link", line);
        }
        cs[chosen].ok = w[chosen].ok;
        if (!cs[chosen].send) { got = ms[chosen]; ms[chosen] = NULL; }
    } else {
        pthread_mutex_unlock(&cgr_wlock);
    }
    for (int i = 0; i < n; i++) if (cs[i].send && ms[i]) cgr_msg_discard(ms[i]);
    if (chosen >= 0 && !cs[chosen].send && cs[chosen].ok) {
        cgr_linkcore *lc = ((cgr_link *)cs[chosen].c)->core;
        cgr_deserialize(got, cs[chosen].val, lc->esize, lc->isref);
    }
    return chosen;
}

/* select over channels and links together. As cgr_lselect, but the channel cases are tried and waited for on this
   worker; the select is claimed atomically (cgr_wq_pop), and after waking up the coroutine takes its remaining
   waiters out of their queues itself: the channel ones directly (only this worker uses its channels), the link ones
   under cgr_wlock. */
static int cgr_mselect(cgr_selcase *cs, int n, bool dflt, int line) {
    cgr_msg *ms[n];
    int order[n];
    for (int i = 0; i < n; i++) {
        ms[i] = NULL;
        if (cs[i].link && cs[i].send) {
            cgr_linkcore *lc = ((cgr_link *)cs[i].c)->core;
            ms[i] = cgr_serialize(cs[i].val, lc->esize, lc->isref);
        }
        order[i] = i;
    }
    for (int i = n - 1; i > 0; i--) {
        int j = (int)(cgr_rand() % (uint64_t)(i + 1)), t = order[i];
        order[i] = order[j]; order[j] = t;
    }
    int chosen = -1;
    cgr_msg *got = NULL;
    const char *bad = NULL;
    pthread_mutex_lock(&cgr_wlock);
    for (int k = 0; k < n && chosen < 0 && !bad; k++) {
        int i = order[k];
        if (cs[i].link) {
            cgr_linkcore *lc = ((cgr_link *)cs[i].c)->core;
            if (cs[i].send) {
                if (lc->closed) bad = "send on a closed link";
                else if (cgr_lc_try_send(lc, &ms[i])) chosen = i;
            } else {
                int r = cgr_lc_try_recv(lc, &got);
                if (r >= 0) { cs[i].ok = r; chosen = i; }
            }
        } else if (cs[i].send) {
            if (cs[i].c->closed) bad = "send on a closed channel";
            else if (cgr_chan_try_send(cs[i].c, cs[i].val, line)) chosen = i;
        } else {
            int r = cgr_chan_try_recv(cs[i].c, cs[i].val);
            if (r >= 0) { cs[i].ok = r; chosen = i; }
        }
    }
    cgr_waiter w[n];
    cgr_sel sel = { w, n, -1, true, -1 };
    if (chosen < 0 && !dflt && !bad) {
        for (int i = 0; i < n; i++) {
            w[i] = (cgr_waiter){ .g = cgr_cur, .val = cs[i].val, .sel = &sel, .idx = i, .send = cs[i].send, .msg = ms[i] };
            if (cs[i].link) {
                cgr_linkcore *lc = ((cgr_link *)cs[i].c)->core;
                w[i].lc = lc;
                if (cs[i].send) cgr_wq_add(&lc->sq_h, &lc->sq_t, &w[i]);
                else cgr_wq_add(&lc->rq_h, &lc->rq_t, &w[i]);
            } else {
                w[i].ch = cs[i].c;
                if (cs[i].send) cgr_wq_add(&cs[i].c->sq_h, &cs[i].c->sq_t, &w[i]);
                else cgr_wq_add(&cs[i].c->rq_h, &cs[i].c->rq_t, &w[i]);
            }
        }
        cgr_cur->waiting = w; cgr_cur->nwaiting = n;
        pthread_mutex_unlock(&cgr_wlock);
        cgr_park();
        chosen = atomic_load(&sel.afired);
        for (int i = 0; i < n; i++)             /* the channel waiters that are still queued */
            if (!cs[i].link) cgr_waiter_unqueue(&w[i]);
        pthread_mutex_lock(&cgr_wlock);
        for (int i = 0; i < n; i++)
            if (cs[i].link) { cgr_waiter_unqueue(&w[i]); ms[i] = (cgr_msg *)w[i].msg; }
        pthread_mutex_unlock(&cgr_wlock);
        if (cs[chosen].send && !w[chosen].ok)
            bad = cs[chosen].link ? "send on a closed link" : "send on a closed channel";
        cs[chosen].ok = w[chosen].ok;
        if (cs[chosen].link && !cs[chosen].send) { got = ms[chosen]; ms[chosen] = NULL; }
    } else {
        pthread_mutex_unlock(&cgr_wlock);
    }
    for (int i = 0; i < n; i++) if (cs[i].link && cs[i].send && ms[i]) cgr_msg_discard(ms[i]);
    if (bad) cgr_panic(bad, line);
    if (chosen >= 0 && cs[chosen].link && !cs[chosen].send && cs[chosen].ok) {
        cgr_linkcore *lc = ((cgr_link *)cs[chosen].c)->core;
        cgr_deserialize(got, cs[chosen].val, lc->esize, lc->isref);
    }
    return chosen;
}

/* ===== starting and stopping workers ===== */
static void cgr_report(void);

/* Clean up the heap of a worker that is done: everything that still exists is unreachable. */
static void cgr_heap_release(void) {
    for (cgr_g *g = cgr_all, *nx; g; g = nx) {
        nx = g->all_next;
        if (g == &cgr_g0) continue;
        cgr_cstack_free(g->cstack);
        free(g->stack);
        free(g->arg);
        free(g);
    }
    cgr_reap();
    for (int i = 0; i < cgr_nstackcache; i++) munmap(cgr_stackcache[i], cgr_gstack_size);
    cgr_nstackcache = 0;
#if CGR_POOL
    for (size_t i = 0; i < cgr_nchunks; i++) munmap(cgr_chunks[i], CGR_CHUNK);
    free(cgr_chunks);
#endif
    free(cgr_stack); free(cgr_cand); free(cgr_pend); free(cgr_fwd); free(cgr_grave);
}

/* The coroutines of this worker that still wait on a link are lost: remove their waiters (otherwise another
   worker could still wake them later) and throw away what they wanted to send. */
static void cgr_unqueue_abandoned(void) {
    pthread_mutex_lock(&cgr_wlock);
    for (cgr_g *g = cgr_all; g; g = g->all_next) {
        if (g == cgr_cur) continue;
        for (int i = 0; i < g->nwaiting; i++) {
            cgr_waiter *w = &g->waiting[i];
            if (!w->lc) continue;
            cgr_waiter_unqueue(w);
            if (w->send && w->msg) { cgr_msg_discard((cgr_msg *)w->msg); w->msg = NULL; }
        }
        g->nwaiting = 0;
    }
    pthread_mutex_unlock(&cgr_wlock);
}

static void cgr_co_shutdown(void);
static void *cgr_worker_thread(void *p) {
    cgr_worker *w = (cgr_worker *)p;
    cgr_self = w;
    cgr_thread_init();
    cgr_overflow_thread();
    cgr_g0.w = w;
    if (w->consts) cgr_kimport(w->consts);
    cgr_jmpbuf jb;
    cgr_g0.panic_jmp = &jb;
    if (CGR_SETJMP(jb) == 0) w->main(w->args);   /* puts the arguments in this heap and calls the function */
    cgr_g0.panic_jmp = NULL;
    cgr_unqueue_abandoned();
    cgr_net_shutdown();
    cgr_co_shutdown();
    if (cgr_krelease) cgr_krelease();
    cgr_klits_release();
    cgr_popto(0);
    cgr_flush();
    if (cgr_tl()) {
        flockfile(stderr);
        fprintf(stderr, "[cgr] worker %d: ", w->id);
        cgr_report();
        funlockfile(stderr);
    }
    cgr_heap_release();
    pthread_mutex_lock(&cgr_wlock);
    cgr_nworkers--;
    if (cgr_nworkers > 0 && cgr_nidle == cgr_nworkers && !cgr_deadlock_catch()) cgr_deadlock();
    /* whoever still wanted to wake this worker did so through a waiter; those are gone */
    pthread_mutex_unlock(&cgr_wlock);
    pthread_cond_destroy(&w->cond);
    free(w);
    cgr_overflow_thread_end();
    return NULL;
}

/* worker f(...): the arguments have already been copied into messages (args); main puts them into the new heap. */
static void cgr_worker_new(void (*main)(void **), void **args) {
    cgr_worker *w = (cgr_worker *)calloc(1, sizeof(cgr_worker));
    if (!w) cgr_panic("out of memory", 0);
    pthread_cond_init(&w->cond, NULL);
    w->main = main;
    w->args = args;
    w->consts = cgr_kexport ? cgr_kexport() : NULL;
    w->id = atomic_fetch_add(&cgr_workerids, 1) + 1;
    pthread_mutex_lock(&cgr_wlock);
    cgr_nworkers++;
    pthread_mutex_unlock(&cgr_wlock);
    pthread_attr_t at;
    pthread_attr_init(&at);
    pthread_attr_setdetachstate(&at, PTHREAD_CREATE_DETACHED);
    if (pthread_create(&w->th, &at, cgr_worker_thread, w) != 0) cgr_panic("cannot start a worker", 0);
    pthread_attr_destroy(&at);
}

/* main (the first thread) is a worker too. */
static void cgr_main_init(void) {
    cgr_self = &cgr_mainworker;
    cgr_g0.w = &cgr_mainworker;
}

/* ---- integer arithmetic (wraps on overflow, no undefined behaviour) ---- */
static inline int64_t cgr_add(int64_t a, int64_t b) { return (int64_t)((uint64_t)a + (uint64_t)b); }
static inline int64_t cgr_sub(int64_t a, int64_t b) { return (int64_t)((uint64_t)a - (uint64_t)b); }
static inline int64_t cgr_mul(int64_t a, int64_t b) { return (int64_t)((uint64_t)a * (uint64_t)b); }
static inline int64_t cgr_neg(int64_t a) { return (int64_t)(0 - (uint64_t)a); }
static inline int64_t cgr_div(int64_t a, int64_t b, int line) {
    if (b == 0) cgr_panic("division by zero", line);
    if (b == -1) return cgr_neg(a);
    return a / b;
}
static inline int64_t cgr_mod(int64_t a, int64_t b, int line) {
    if (b == 0) cgr_panic("division by zero", line);
    if (b == -1) return 0;
    return a % b;
}

/* Shifts: a negative count is a panic; 64 or more to the left gives 0, to the right 0 or -1 (the sign stays).
 * (In C all of that is undefined behaviour, as is shifting a negative number to the left.) */
static inline int64_t cgr_shl(int64_t a, int64_t n, int line) {
    if (n < 0) cgr_panic("negative shift count", line);
    if (n >= 64) return 0;
    return (int64_t)((uint64_t)a << n);
}
static inline int64_t cgr_shr(int64_t a, int64_t n, int line) {
    if (n < 0) cgr_panic("negative shift count", line);
    if (n >= 64) return a < 0 ? -1 : 0;
    return a >> n; /* gcc and clang: arithmetic (the sign shifts along) */
}

/* uint: division and remainder by zero are a panic; shifts as for int (64 or more gives 0; >> fills with zeros). */
static inline uint64_t cgr_udiv(uint64_t a, uint64_t b, int line) {
    if (b == 0) cgr_panic("division by zero", line);
    return a / b;
}
static inline uint64_t cgr_umod(uint64_t a, uint64_t b, int line) {
    if (b == 0) cgr_panic("division by zero", line);
    return a % b;
}
static inline uint64_t cgr_ushl(uint64_t a, int64_t n, int line) {
    if (n < 0) cgr_panic("negative shift count", line);
    return n >= 64 ? 0 : a << n;
}
static inline uint64_t cgr_ushr(uint64_t a, int64_t n, int line) {
    if (n < 0) cgr_panic("negative shift count", line);
    return n >= 64 ? 0 : a >> n;
}
/* uint(f): rounded like int(f); negative becomes 0, too large the largest uint */
static inline uint64_t cgr_f2u(double v) {
    if (v != v || v <= -0.5) return 0;
    if (v >= 18446744073709551616.0) return UINT64_MAX;
    uint64_t t = v < 0 ? 0 : (uint64_t)v; /* truncated */
    if (v - (double)t >= 0.5 && t < UINT64_MAX) t++;
    return t;
}

/* ---- print / println ---- */
static void cgr_print_uint(uint64_t v) { printf("%llu", (unsigned long long)v); }
static void cgr_print_int(int64_t v) { printf("%lld", (long long)v); }
static void cgr_print_byte(uint8_t v) { printf("%u", (unsigned)v); }
/* float -> int: round to the nearest integer, half away from zero (2.5 -> 3, -2.5 -> -3);
 * saturated at the limit outside the range of int, NaN becomes 0. (A bare C cast is undefined behaviour there.)
 * Without libm: v - t is exact, so no error for e.g. 0.49999999999999994 (floor(v + 0.5) would give 1). */
static inline int64_t cgr_f2i(double v) {
    if (v != v) return 0;
    if (v >= 9223372036854775808.0) return INT64_MAX;
    if (v < -9223372036854775808.0) return INT64_MIN;
    int64_t t = (int64_t)v; /* truncated towards zero */
    double frac = v - (double)t;
    if (frac >= 0.5 && t < INT64_MAX) t++;
    else if (frac <= -0.5 && t > INT64_MIN) t--;
    return t;
}
/* A float as text like Go's fmt.Print: the shortest representation that reads back exactly; fixed notation
 * if the exponent is between -4 and 5 (1.5, 100000, 0.0001), otherwise scientific (1e+06, 1.5e-07). */
static void cgr_fmt_float(double v, char buf[64]) {
    if (v != v) { strcpy(buf, "NaN"); return; }
    if (v > 1.7976931348623157e308) { strcpy(buf, "+Inf"); return; }
    if (v < -1.7976931348623157e308) { strcpy(buf, "-Inf"); return; }
    int prec = 1;
    for (; prec < 17; prec++) {
        snprintf(buf, 64, "%.*e", prec - 1, v);
        if (strtod(buf, NULL) == v) break;
    }
    snprintf(buf, 64, "%.*e", prec - 1, v);
    int exp = atoi(strchr(buf, 'e') + 1);
    if (exp >= -4 && exp < 6) {
        int dec = prec - 1 - exp;
        snprintf(buf, 64, "%.*f", dec > 0 ? dec : 0, v);
    }
}
static void cgr_print_float(double v) { char buf[64]; cgr_fmt_float(v, buf); fputs(buf, stdout); }
static void cgr_print_bool(bool v) { fputs(v ? "true" : "false", stdout); }
static void cgr_print_str(cgr_str *s) { fwrite(s->data, 1, (size_t)s->size, stdout); }
static void cgr_print_char(int32_t c) { uint8_t b[4]; fwrite(b, 1, (size_t)cgr_utf8_enc(cgr_char_from_int(c), b), stdout); }
static void cgr_print_bytes(cgr_bytes *b) { if (b) fwrite(b->data, 1, (size_t)b->len, stdout); }
/* An array of numbers, bool, char or string: [1 2 3]. k: 'i' int, 'b' byte, 'f' float, 'B' bool, 'c' char, 's' string */
static void cgr_print_arr(cgr_arr *a, char k) {
    putchar('[');
    for (int64_t i = 0; i < a->len; i++) {
        if (i) putchar(' ');
        switch (k) {
        case 'i': cgr_print_int(((int64_t *)a->data)[i]); break;
        case 'b': cgr_print_byte(((uint8_t *)a->data)[i]); break;
        case 'u': cgr_print_uint(((uint64_t *)a->data)[i]); break;
        case 'f': cgr_print_float(((double *)a->data)[i]); break;
        case 'c': cgr_print_char(((int32_t *)a->data)[i]); break;
        case 's': cgr_print_str(((cgr_str **)a->data)[i]); break;
        default: cgr_print_bool(((bool *)a->data)[i]); break;
        }
    }
    putchar(']');
}

/* ---- fmt.printf and fmt.sprintf ----
   The compiler checks the format and splits it: the text in between becomes string literals, every verb a call of one
   of the functions below with the value and the verb's flags (CGR_F_*), width and precision (-1: not given). They
   follow Go's fmt. Each writes into a byte buffer (no objects on the way); only the result becomes a string. */
enum { CGR_F_MINUS = 1, CGR_F_PLUS = 2, CGR_F_SPACE = 4, CGR_F_ZERO = 8, CGR_F_SHARP = 16 };
typedef struct { char *p; size_t n, cap; } cgr_sb;
static void cgr_sb_put(cgr_sb *b, const void *s, size_t n) {
    if (b->n + n > b->cap) {
        size_t c = b->cap ? b->cap * 2 : 64;
        while (c < b->n + n) c *= 2;
        b->p = (char *)realloc(b->p, c);
        if (!b->p) cgr_panic("out of memory", 0);
        b->cap = c;
    }
    memcpy(b->p + b->n, s, n);
    b->n += n;
}
static void cgr_sb_ch(cgr_sb *b, char c) { cgr_sb_put(b, &c, 1); }
static void cgr_sb_rune(cgr_sb *b, int32_t r) { uint8_t u[4]; cgr_sb_put(b, u, (size_t)cgr_utf8_enc(cgr_char_from_int(r), u)); }
static void cgr_sb_rep(cgr_sb *b, char c, int64_t n) { while (n-- > 0) cgr_sb_ch(b, c); }
static int64_t cgr_nchars(const char *s, size_t n) {
    int64_t k = 0;
    for (size_t i = 0; i < n; i++) if (((uint8_t)s[i] & 0xC0) != 0x80) k++;
    return k;
}
/* Writes s (n bytes) padded to width characters: spaces on the left, or on the right with '-'; with '0' (and
   zero >= 0) zeros after the first zero bytes (the sign and prefix of a number). As in Go, '-' wins over '0'. */
static void cgr_fmt_pad(cgr_sb *b, const char *s, size_t n, int64_t flags, int64_t width, int64_t zero) {
    int64_t pad = width - cgr_nchars(s, n);
    if (pad <= 0) { cgr_sb_put(b, s, n); return; }
    if (flags & CGR_F_MINUS) { cgr_sb_put(b, s, n); cgr_sb_rep(b, ' ', pad); return; }
    if ((flags & CGR_F_ZERO) && zero >= 0) {
        cgr_sb_put(b, s, (size_t)zero);
        cgr_sb_rep(b, '0', pad);
        cgr_sb_put(b, s + zero, n - (size_t)zero);
        return;
    }
    cgr_sb_rep(b, ' ', pad);
    cgr_sb_put(b, s, n);
}
/* Go's strconv.IsPrint, closely: not the control characters (C0, DEL, C1), the separators other than the space, the
   invisible format characters, surrogates, private use and the non-characters. (Unassigned code points count as
   printable here.) */
static bool cgr_isprint(int32_t r) {
    if (r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0)) return false;
    switch (r) {
    case 0xa0: case 0xad: case 0x61c: case 0x1680: case 0x180e: case 0x2028: case 0x2029: case 0x202f: case 0x205f:
    case 0x3000: case 0xfeff: case 0xfff9: case 0xfffa: case 0xfffb:
        return false;
    }
    if ((r >= 0x2000 && r <= 0x200f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2060 && r <= 0x206f)) return false;
    if ((r >= 0xd800 && r <= 0xf8ff) || (r >= 0xfdd0 && r <= 0xfdef) || (r & 0xfffe) == 0xfffe) return false;
    if (r >= 0xe0000 && r <= 0xe007f) return false;         /* tags */
    if (r >= 0xf0000 || r > 0x10ffff) return false;          /* private use planes */
    return true;
}
static cgr_str *cgr_sb_str(cgr_sb *b) {
    cgr_str *s = cgr_str_from_buf((const uint8_t *)b->p, (int64_t)b->n);
    free(b->p);
    return s;
}
/* a quoted character or string as Go's %q writes it: \n, \t, ... and \xNN for other control characters; with '+'
   only ASCII (\u and \U for the rest) */
static void cgr_fmt_qrune(cgr_sb *b, int32_t r, char quote, int64_t flags) {
    char t[16];
    switch (r) {
    case '\a': cgr_sb_put(b, "\\a", 2); return;
    case '\b': cgr_sb_put(b, "\\b", 2); return;
    case '\f': cgr_sb_put(b, "\\f", 2); return;
    case '\n': cgr_sb_put(b, "\\n", 2); return;
    case '\r': cgr_sb_put(b, "\\r", 2); return;
    case '\t': cgr_sb_put(b, "\\t", 2); return;
    case '\v': cgr_sb_put(b, "\\v", 2); return;
    case '\\': cgr_sb_put(b, "\\\\", 2); return;
    }
    if (r == quote) { cgr_sb_ch(b, '\\'); cgr_sb_ch(b, quote); return; }
    if (r < 0x20 || r == 0x7f) { snprintf(t, sizeof t, "\\x%02x", (unsigned)r); cgr_sb_put(b, t, 4); return; }
    if (r >= 0x80 && ((flags & CGR_F_PLUS) || !cgr_isprint(r))) {
        int k = r < 0x10000 ? snprintf(t, sizeof t, "\\u%04x", (unsigned)r) : snprintf(t, sizeof t, "\\U%08x", (unsigned)r);
        cgr_sb_put(b, t, (size_t)k);
        return;
    }
    cgr_sb_rune(b, r);
}
static void cgr_fmtw_quote(cgr_sb *b, const uint8_t *p, int64_t n, int64_t flags) {
    if (flags & CGR_F_SHARP) {   /* `...` when that is possible: no backquote and no control characters but tab */
        int raw = 1;
        for (int64_t i = 0; i < n; i++) if (p[i] == '`' || p[i] == 0x7f || (p[i] < 0x20 && p[i] != '\t')) raw = 0;
        if (raw) { cgr_sb_ch(b, '`'); cgr_sb_put(b, p, (size_t)n); cgr_sb_ch(b, '`'); return; }
    }
    cgr_sb_ch(b, '"');
    for (int64_t i = 0; i < n;) {
        int l; int32_t r = cgr_utf8_dec(p + i, n - i, &l);
        cgr_fmt_qrune(b, r, '"', flags);
        i += l;
    }
    cgr_sb_ch(b, '"');
}
static void cgr_fmtw_hex(cgr_sb *b, const uint8_t *p, int64_t n, int32_t verb, int64_t flags) {
    const char *dig = verb == 'X' ? "0123456789ABCDEF" : "0123456789abcdef";
    for (int64_t i = 0; i < n; i++) {
        if (i > 0 && (flags & CGR_F_SPACE)) cgr_sb_ch(b, ' ');
        if ((flags & CGR_F_SHARP) && (i == 0 || (flags & CGR_F_SPACE))) cgr_sb_put(b, verb == 'X' ? "0X" : "0x", 2);
        cgr_sb_ch(b, dig[p[i] >> 4]);
        cgr_sb_ch(b, dig[p[i] & 15]);
    }
}
/* an integer: neg and the absolute value u. Exactly as Go's fmt (fmtInteger, fmtC, fmtQc, fmtUnicode): the zero
   flag pads the digits to the width (minus the sign; a prefix 0x or 0o comes on top of that), a precision gives the
   minimum number of digits and turns zero padding off, and precision 0 of the value 0 gives only padding. */
static void cgr_fmtw_integer(cgr_sb *b, int neg, uint64_t u, int32_t verb, int64_t flags, int64_t width, int64_t prec) {
    char t[160];
    int k = 0;
    if (verb == 'c' || verb == 'q') {                         /* fmtC, fmtQc: padded as text (zeros with '0') */
        int32_t r = neg || u > 0x10FFFF ? 0xFFFD : cgr_char_from_int((int64_t)u);
        cgr_sb s = {0};
        if (verb == 'c') cgr_sb_rune(&s, r);
        else { cgr_sb_ch(&s, '\''); cgr_fmt_qrune(&s, r, '\'', flags); cgr_sb_ch(&s, '\''); }
        cgr_fmt_pad(b, s.p, s.n, flags, width, 0);
        free(s.p);
        return;
    }
    if (verb == 'U') {                                        /* fmtUnicode: U+0041, at least prec hex digits */
        int p4 = prec > 4 ? (int)(prec > 64 ? 64 : prec) : 4;
        cgr_sb s = {0};
        k = snprintf(t, sizeof t, "U+%0*llX", p4, (unsigned long long)(neg ? (uint64_t)0 - u : u));
        cgr_sb_put(&s, t, (size_t)k);
        if ((flags & CGR_F_SHARP) && !neg && u <= 0x10FFFF && cgr_isprint((int32_t)u)) {
            cgr_sb_put(&s, " '", 2); cgr_sb_rune(&s, (int32_t)u); cgr_sb_ch(&s, '\'');
        }
        cgr_fmt_pad(b, s.p, s.n, flags & ~CGR_F_ZERO, width, -1);
        free(s.p);
        return;
    }
    int base = 10;
    const char *dig = "0123456789abcdef";
    switch (verb) {
    case 'b': base = 2; break;
    case 'o': case 'O': base = 8; break;
    case 'x': base = 16; break;
    case 'X': base = 16; dig = "0123456789ABCDEF"; break;
    }
    int zero = (flags & CGR_F_ZERO) && !(flags & CGR_F_MINUS);
    int64_t p = 0;
    if (prec >= 0) {
        p = prec;
        if (prec == 0 && u == 0) { cgr_fmt_pad(b, "", 0, flags & ~CGR_F_ZERO, width, -1); return; }
    } else if (zero && width > 0) {
        p = width;
        if (neg || (flags & (CGR_F_PLUS | CGR_F_SPACE))) p--;
    }
    char digits[72];
    int nd = 0;
    for (uint64_t x = u; x != 0; x /= (uint64_t)base) digits[nd++] = dig[x % (uint64_t)base];
    if (nd == 0) digits[nd++] = '0';
    /* written left to right: sign, prefix, the zeros of the precision, the digits */
    int64_t nz = p > nd ? p - nd : 0;
    int lead0 = nz > 0 ? 1 : (digits[nd - 1] == '0');   /* does the number start with a 0 already? */
    if (neg) t[k++] = '-';
    else if (flags & CGR_F_PLUS) t[k++] = '+';
    else if (flags & CGR_F_SPACE) t[k++] = ' ';
    if (verb == 'O') { t[k++] = '0'; t[k++] = 'o'; }
    if (flags & CGR_F_SHARP) {
        if (base == 2) { t[k++] = '0'; t[k++] = 'b'; }
        else if (base == 16) { t[k++] = '0'; t[k++] = verb == 'X' ? 'X' : 'x'; }
        else if (base == 8 && !lead0) t[k++] = '0';
    }
    char *m = NULL, *o = t;
    if (nz > 100) {                                                /* very large precision: on the heap */
        m = (char *)malloc((size_t)nz + 100);
        if (!m) cgr_panic("out of memory", 0);
        memcpy(m, t, (size_t)k);
        o = m;
    }
    for (int64_t z = 0; z < nz; z++) o[k++] = '0';
    while (nd > 0) o[k++] = digits[--nd];
    cgr_fmt_pad(b, o, (size_t)k, flags & ~CGR_F_ZERO, width, -1);
    free(m);
}
static void cgr_fmtw_int(cgr_sb *b, int64_t v, int32_t verb, int64_t flags, int64_t width, int64_t prec) {
    cgr_fmtw_integer(b, v < 0, v < 0 ? (uint64_t)0 - (uint64_t)v : (uint64_t)v, verb, flags, width, prec);
}
/* %#g as Go: a decimal point always, and zeros up to digits significant digits (f has room) */
static void cgr_fmt_sharpg(char *f, int digits) {
    char tail[16] = "";
    char *e = strpbrk(f, "eE");
    if (e) { strncpy(tail, e, sizeof tail - 1); *e = 0; }
    int point = 0, nonzero = 0;
    for (char *q = f; *q; q++) {
        if (*q == '.') point = 1;
        else if (*q >= '0' && *q <= '9') { if (*q != '0') nonzero = 1; if (nonzero) digits--; }
    }
    size_t n = strlen(f);
    if (!point) {
        if ((f[0] == '0' && n == 1) || (f[0] == '-' && f[1] == '0' && n == 2)) digits--;
        f[n++] = '.';
    }
    while (digits-- > 0) f[n++] = '0';
    f[n] = 0;
    strcat(f, tail);
}
static void cgr_fmtw_float(cgr_sb *b, double v, int32_t verb, int64_t flags, int64_t width, int64_t prec) {
    char t[400];
    int k;
    if (v != v || v > 1.7976931348623157e308 || v < -1.7976931348623157e308) {   /* NaN, +Inf, -Inf as in Go */
        const char *s = v != v ? "NaN" : v > 0 ? ((flags & CGR_F_PLUS) ? "+Inf" : (flags & CGR_F_SPACE) ? " Inf" : "+Inf") : "-Inf";
        if (v != v && (flags & CGR_F_PLUS)) s = "+NaN";
        cgr_fmt_pad(b, s, strlen(s), flags & ~CGR_F_ZERO, width, -1);
        return;
    }
    if (verb == 'v' && prec >= 0) verb = 'g';                     /* %.3v is %.3g, as in Go */
    if (verb == 'v' || ((verb == 'g' || verb == 'G') && prec < 0)) {   /* the shortest form, as println writes it */
        char f[64];
        cgr_fmt_float(v, f);
        if ((flags & CGR_F_SHARP) && verb != 'v') cgr_fmt_sharpg(f, 6);
        k = 0;
        if (f[0] != '-' && (flags & CGR_F_PLUS)) t[k++] = '+';
        else if (f[0] != '-' && (flags & CGR_F_SPACE)) t[k++] = ' ';
        strcpy(t + k, f);
        if (verb == 'G') for (char *q = t; *q; q++) if (*q == 'e') *q = 'E';
        k = (int)strlen(t);
        cgr_fmt_pad(b, t, (size_t)k, flags, width, t[0] == '-' || t[0] == '+' || t[0] == ' ' ? 1 : 0);
        return;
    }
    if (prec > 300) prec = 300;
    char spec[32];
    int n = 0;
    spec[n++] = '%';
    if (flags & CGR_F_PLUS) spec[n++] = '+';
    if (flags & CGR_F_SPACE) spec[n++] = ' ';
    int sharpg = (flags & CGR_F_SHARP) && (verb == 'g' || verb == 'G');   /* (glibc's %#.3g of 999.9999 is "1.e+03") */
    if ((flags & CGR_F_SHARP) && !sharpg) spec[n++] = '#';
    if (prec >= 0) n += snprintf(spec + n, sizeof spec - (size_t)n, ".%d", (int)prec);
    spec[n++] = (char)(verb == 'F' ? 'f' : verb);
    spec[n] = 0;
    k = snprintf(t, sizeof t, spec, v);
    if (sharpg && k > 0 && k < (int)sizeof t - 320) { cgr_fmt_sharpg(t, (int)prec); k = (int)strlen(t); }
    if (k < 0 || k >= (int)sizeof t) {                          /* %f of a huge number: on the heap */
        size_t need = (size_t)(k < 0 ? 4096 : k + 1);
        char *m = (char *)malloc(need);
        if (!m) cgr_panic("out of memory", 0);
        k = snprintf(m, need, spec, v);
        cgr_fmt_pad(b, m, (size_t)k, flags, width, m[0] == '-' || m[0] == '+' || m[0] == ' ' ? 1 : 0);
        free(m);
        return;
    }
    cgr_fmt_pad(b, t, (size_t)k, flags, width, t[0] == '-' || t[0] == '+' || t[0] == ' ' ? 1 : 0);
}
/* text (a string or []byte) with %s, %v, %q, %x or %X; the precision limits the number of characters (bytes for %x) */
static void cgr_fmtw_text(cgr_sb *b, const uint8_t *p, int64_t n, int32_t verb, int64_t flags, int64_t width, int64_t prec) {
    if (prec >= 0) {
        if (verb == 'x' || verb == 'X') { if (n > prec) n = prec; }
        else {
            int64_t i = 0, c = 0;
            while (i < n && c < prec) { int l; cgr_utf8_dec(p + i, n - i, &l); i += l; c++; }
            n = i;
        }
    }
    if (verb == 's' || verb == 'v') { cgr_fmt_pad(b, (const char *)p, (size_t)n, flags, width, 0); return; }
    cgr_sb s = {0};
    if (verb == 'q') cgr_fmtw_quote(&s, p, n, flags);
    else cgr_fmtw_hex(&s, p, n, verb, flags);
    cgr_fmt_pad(b, s.p ? s.p : "", s.n, flags, width, 0);          /* (zeros with '0', as Go pads text too) */
    free(s.p);
}
static void cgr_fmtw_char(cgr_sb *b, int32_t c, int32_t verb, int64_t flags, int64_t width, int64_t prec) {
    if (verb == 'v') verb = 'c';   /* a char shows as the character, as with println */
    cgr_fmtw_int(b, c, verb, flags, width, prec);
}
static void cgr_fmtw_bool(cgr_sb *b, bool v, int64_t flags, int64_t width) {
    cgr_fmt_pad(b, v ? "true" : "false", v ? 4 : 5, flags, width, 0);
}
/* the public functions: one value, one verb */
/* a width or precision from the arguments (%*d): its size, at most 1000000 (as a width in the format) */
static inline int cgr_fmt_star(int64_t n) { if (n < 0) n = -n; return n > 1000000 ? 1000000 : (int)n; }
static cgr_str *cgr_fmt_int(int64_t v, int32_t verb, int64_t flags, int64_t width, int64_t prec) { if (verb == 'v') flags &= ~(CGR_F_PLUS | CGR_F_SHARP);
    cgr_sb b = {0}; cgr_fmtw_int(&b, v, verb, flags, width, prec); return cgr_sb_str(&b);
}
static cgr_str *cgr_fmt_uint(uint64_t v, int32_t verb, int64_t flags, int64_t width, int64_t prec) { if (verb == 'v') flags &= ~(CGR_F_PLUS | CGR_F_SHARP);
    cgr_sb b = {0}; cgr_fmtw_integer(&b, 0, v, verb, flags, width, prec); return cgr_sb_str(&b);
}
static cgr_str *cgr_fmt_flt(double v, int32_t verb, int64_t flags, int64_t width, int64_t prec) { if (verb == 'v') flags &= ~(CGR_F_PLUS | CGR_F_SHARP);
    cgr_sb b = {0}; cgr_fmtw_float(&b, v, verb, flags, width, prec); return cgr_sb_str(&b);
}
static cgr_str *cgr_fmt_str(cgr_str *s, int32_t verb, int64_t flags, int64_t width, int64_t prec) { if (verb == 'v') flags &= ~(CGR_F_PLUS | CGR_F_SHARP);
    cgr_sb b = {0}; cgr_fmtw_text(&b, s->data, s->size, verb, flags, width, prec); return cgr_sb_str(&b);
}
static cgr_str *cgr_fmt_bytes(cgr_arr *a, int32_t verb, int64_t flags, int64_t width, int64_t prec) { if (verb == 'v') flags &= ~(CGR_F_PLUS | CGR_F_SHARP);
    cgr_sb b = {0}; cgr_fmtw_text(&b, (const uint8_t *)a->data, a->len, verb, flags, width, prec); return cgr_sb_str(&b);
}
static cgr_str *cgr_fmt_char(int32_t c, int32_t verb, int64_t flags, int64_t width, int64_t prec) { if (verb == 'v') flags &= ~(CGR_F_PLUS | CGR_F_SHARP);
    cgr_sb b = {0}; cgr_fmtw_char(&b, c, verb, flags, width, prec); return cgr_sb_str(&b);
}
static cgr_str *cgr_fmt_bool(bool v, int32_t verb, int64_t flags, int64_t width, int64_t prec) { if (verb == 'v') flags &= ~(CGR_F_PLUS | CGR_F_SHARP);
    (void)verb; (void)prec;
    cgr_sb b = {0}; cgr_fmtw_bool(&b, v, flags, width); return cgr_sb_str(&b);
}
/* %v of an array: [a b c], with the flags, width and precision applied to every element (as in Go).
   k: 'i' int, 'b' byte, 'u' uint, 'f' float, 'B' bool, 'c' char, 's' string */
static cgr_str *cgr_fmt_arr(cgr_arr *a, int32_t k, int32_t verb, int64_t flags, int64_t width, int64_t prec) {
    if (verb == 'v') flags &= ~(CGR_F_PLUS | CGR_F_SHARP);   /* (%+v: names of struct fields; no sign) */
    cgr_sb b = {0};
    cgr_sb_ch(&b, '[');
    for (int64_t i = 0; i < a->len; i++) {
        if (i) cgr_sb_ch(&b, ' ');
        switch (k) {
        case 'i': cgr_fmtw_int(&b, ((int64_t *)a->data)[i], verb == 'v' ? 'd' : verb, flags, width, prec); break;
        case 'b': cgr_fmtw_int(&b, ((uint8_t *)a->data)[i], verb == 'v' ? 'd' : verb, flags, width, prec); break;
        case 'u': cgr_fmtw_integer(&b, 0, ((uint64_t *)a->data)[i], verb == 'v' ? 'd' : verb, flags, width, prec); break;
        case 'f': cgr_fmtw_float(&b, ((double *)a->data)[i], verb, flags, width, prec); break;
        case 'c': cgr_fmtw_char(&b, ((int32_t *)a->data)[i], verb, flags, width, prec); break;
        case 's': { cgr_str *s = ((cgr_str **)a->data)[i]; cgr_fmtw_text(&b, s->data, s->size, verb, flags, width, prec); break; }
        default: cgr_fmtw_bool(&b, ((bool *)a->data)[i], flags, width); break;
        }
    }
    cgr_sb_ch(&b, ']');
    return cgr_sb_str(&b);
}

/* ---- fmt.sscanf and fmt.scanf ----
   The compiler checks the format and gives cgr_scan a spec: the text of the format, with ' ' for white space (any
   amount, also none) and %k for a value of kind k: i (int), x (int in hex), b (byte), u (uint), U (uint in hex),
   f (float), s (a word: everything up to white space), c (one character), t (true or false); %% is a percent sign.
   Numbers, words and bools skip white space before them, as in C. The whole text must match (white space at the end
   is fine). On success the values are in v and the result is NULL; otherwise it is the message (a string). */
typedef struct { int64_t i; uint64_t u; double f; cgr_str *s; int32_t c; bool b; } cgr_scanv;
static int64_t cgr_scan_col(const uint8_t *t, const uint8_t *p) { return cgr_nchars((const char *)t, (size_t)(p - t)) + 1; }
static cgr_str *cgr_scan_err(const uint8_t *t, const uint8_t *p, const uint8_t *end, const char *what) {
    char buf[300];
    int k;
    if (p >= end) k = snprintf(buf, sizeof buf, "%s at column %lld, found the end of the text", what, (long long)cgr_scan_col(t, p));
    else {
        const uint8_t *e = p;
        int n = 0;
        while (e < end && *e != '\n' && n < 20) { int l; cgr_utf8_dec(e, end - e, &l); e += l; n++; }
        k = snprintf(buf, sizeof buf, "%s at column %lld, found \"%.*s%s\"", what, (long long)cgr_scan_col(t, p), (int)(e - p), p,
                     e < end && *e != '\n' ? "..." : "");
    }
    return cgr_str_from_buf((const uint8_t *)buf, k);
}
static int cgr_scan_space(uint8_t c) { return c == ' ' || c == '\t' || c == '\n' || c == '\r'; }
static cgr_str *cgr_scan(cgr_str *text, const char *spec, cgr_scanv *v) {
    if (!text) return cgr_str_from_buf((const uint8_t *)"end of input", 12);
    const uint8_t *t = text->data, *p = t, *end = t + text->size;
    int n = 0;
    char what[200];
    for (const char *f = spec; *f;) {
        if (*f == ' ') {                                   /* white space: any amount */
            while (p < end && cgr_scan_space(*p)) p++;
            f++;
            continue;
        }
        if (f[0] != '%' || f[1] == '%') {                  /* text that must be there: up to the next verb or space */
            const char *e = f;
            char lit[160];
            int ln = 0;
            while (*e && *e != ' ' && !(e[0] == '%' && e[1] != '%') && ln < 150) {
                if (e[0] == '%') e++;
                lit[ln++] = *e++;
            }
            lit[ln] = 0;
            if (end - p < ln || memcmp(p, lit, (size_t)ln) != 0) {
                snprintf(what, sizeof what, "expected \"%s\"", lit);
                return cgr_scan_err(t, p, end, what);
            }
            p += ln;
            f = e;
            continue;
        }
        char k = f[1];
        f += 2;
        cgr_scanv *out = &v[n++];
        if (k != 'c')
            while (p < end && cgr_scan_space(*p)) p++;
        const uint8_t *s = p;
        switch (k) {
        case 'i': case 'x': case 'b': case 'u': case 'U': {
            int base = (k == 'x' || k == 'U') ? 16 : 10;
            int neg = 0;
            if (p < end && (*p == '-' || *p == '+') && k != 'b' && k != 'u' && k != 'U') { neg = *p == '-'; p++; }
            if (base == 16 && end - p > 2 && p[0] == '0' && (p[1] == 'x' || p[1] == 'X')) p += 2;
            uint64_t u = 0;
            int digits = 0, over = 0;
            for (; p < end; p++) {
                int d = *p >= '0' && *p <= '9' ? *p - '0' : base == 16 && (*p | 32) >= 'a' && (*p | 32) <= 'f' ? (*p | 32) - 'a' + 10 : -1;
                if (d < 0) break;
                if (u > (UINT64_MAX - (uint64_t)d) / (uint64_t)base) over = 1;
                u = u * (uint64_t)base + (uint64_t)d;
                digits++;
            }
            if (!digits) return cgr_scan_err(t, s, end, base == 16 ? "expected a hexadecimal number" : "expected a number");
            if (over || (k != 'u' && k != 'U' && u > (neg ? (uint64_t)INT64_MAX + 1 : (uint64_t)INT64_MAX)))
                return cgr_scan_err(t, s, end, "the number does not fit");
            if (k == 'b' && u > 255) return cgr_scan_err(t, s, end, "the number does not fit in a byte (0..255)");
            out->u = u;
            out->i = neg ? (int64_t)(0 - u) : (int64_t)u;
            break;
        }
        case 'f': {
            const uint8_t *e = p;
            while (e < end && ((*e >= '0' && *e <= '9') || *e == '.' || *e == '-' || *e == '+' || *e == 'e' || *e == 'E')) e++;
            char buf[400];
            size_t len = (size_t)(e - p) < sizeof buf - 1 ? (size_t)(e - p) : sizeof buf - 1;
            memcpy(buf, p, len);
            buf[len] = 0;
            char *stop;
            double d = len ? strtod(buf, &stop) : 0;
            if (!len || stop == buf) return cgr_scan_err(t, s, end, "expected a number");
            out->f = d;
            p += stop - buf;
            break;
        }
        case 's': {
            while (p < end && !cgr_scan_space(*p)) p++;
            if (p == s) return cgr_scan_err(t, s, end, "expected a word");
            out->s = cgr_str_from_buf(s, (int64_t)(p - s));
            break;
        }
        case 'c': {
            if (p >= end) return cgr_scan_err(t, s, end, "expected a character");
            int l;
            out->c = cgr_utf8_dec(p, end - p, &l);
            p += l;
            break;
        }
        case 't':
            if (end - p >= 4 && !memcmp(p, "true", 4)) { out->b = true; p += 4; }
            else if (end - p >= 5 && !memcmp(p, "false", 5)) { out->b = false; p += 5; }
            else return cgr_scan_err(t, s, end, "expected true or false");
            break;
        }
    }
    while (p < end && cgr_scan_space(*p)) p++;
    if (p < end) return cgr_scan_err(t, p, end, "unexpected text");
    return NULL;
}

/* ---- function values ----
   A function value is a heap object whose first field (call) is the C function; the function gets the object itself as
   its first argument. A closure (a function literal) is a struct of its own with its captured values after call; a
   named function as a value is a cgr_fnobj of type cgr_fnval_type (generated with the type table). */
typedef struct cgr_fnobj { cgr_header h; int64_t call; } cgr_fnobj;
/* sameObject on function values: the same object, or the same function without captured values (every use of a named
   function as a value makes an object of its own) */
static bool cgr_fnval_same(const void *x, const void *y) {
    const cgr_fnobj *a = (const cgr_fnobj *)x, *b = (const cgr_fnobj *)y;
    if (a == b) return true;
    if (!a || !b || a->call != b->call || a->h.tid != b->h.tid) return false;
    return CGR_TYPE(&a->h)->size == sizeof(cgr_fnobj);
}
static const uint32_t cgr_fnval_offs[1] = { 0 };
static const cgr_type cgr_fnval_type = { "func", 0, cgr_fnval_offs, 0, 0, sizeof(cgr_fnobj) };
static cgr_fnobj *cgr_fnval_new(int tid, int64_t call) {
    cgr_fnobj *o = (cgr_fnobj *)cgr_alloc(sizeof(cgr_fnobj), (uint16_t)tid);
    o->call = call;
    return o;
}

/* ===== End of runtime ===== */



/* ===== standard library: functions implemented in C (functions without a body in lib/<module>.cgr) ===== */
#include <math.h>
static cgr_str *cgr_ext_strings_ftoa(double v) {
    char buf[64];
    cgr_fmt_float(v, buf);
    return cgr_str_lit(buf, (int64_t)strlen(buf), (int64_t)strlen(buf));
}
/* The string as a C string (with a 0 after it), or NULL if it contains a 0 itself. */
static char *cgr_cstr(cgr_str *s) {
    if (memchr(s->data, 0, (size_t)s->size)) return NULL;
    char *c = (char *)malloc((size_t)s->size + 1);
    if (!c) cgr_panic("out of memory", 0);
    memcpy(c, s->data, (size_t)s->size);
    c[s->size] = 0;
    return c;
}
static bool cgr_ext_strings_isFloat(cgr_str *s) {
    if (s->size == 0 || s->data[0] == ' ' || s->data[0] == '\t' || s->data[0] == '\n') return false;
    char *c = cgr_cstr(s), *end;
    if (!c) return false;
    errno = 0;
    double v = strtod(c, &end);
    bool ok = *end == 0 && !(errno == ERANGE && (v > 1.7976931348623157e308 || v < -1.7976931348623157e308));   /* 1e309: too large */
    free(c);
    return ok;
}
static double cgr_ext_strings_parseFloat(cgr_str *s) {
    char *c = cgr_cstr(s);
    double v = c ? strtod(c, NULL) : 0;
    free(c);
    return v;
}
/* ---- text ---- */
static atomic_int cgr_text_lang = -1;   /* the current language (index in the tables), shared by all workers */
static int64_t cgr_ext_text_storedLanguage(void) { return atomic_load(&cgr_text_lang); }
static void cgr_ext_text_storeLanguage(int64_t i) { atomic_store(&cgr_text_lang, (int)i); }
/* the language of the environment: CGR_LANG (for the program alone, as cgr GUI Designer runs a project in another
   language), LC_ALL, LC_MESSAGES or LANG (the first one that is set) */
static cgr_str *cgr_ext_text_envLanguage(void) {
    const char *v = getenv("CGR_LANG");
    if (!v || !*v) v = getenv("LC_ALL");
    if (!v || !*v) v = getenv("LC_MESSAGES");
    if (!v || !*v) v = getenv("LANG");
    if (!v) v = "";
#ifdef _WIN32
    char loc[LOCALE_NAME_MAX_LENGTH * 2] = "";
    wchar_t wl[LOCALE_NAME_MAX_LENGTH];
    if (!*v && GetUserDefaultLocaleName(wl, LOCALE_NAME_MAX_LENGTH) > 0) {   /* such as nl-NL */
        WideCharToMultiByte(CP_UTF8, 0, wl, -1, loc, sizeof loc, NULL, NULL);
        for (char *c = loc; *c; c++) if (*c == '-') *c = '_';
        v = loc;
    }
#endif
    size_t n = strlen(v);
    for (size_t i = 0; i < n; i++)
        if ((unsigned char)v[i] >= 0x80) { v = ""; n = 0; break; }   /* a locale name is ASCII */
    return cgr_str_lit(v, (int64_t)n, (int64_t)n);
}

/* ---- logging: one level and one output for the whole program (all workers) ---- */
static pthread_mutex_t cgr_log_mu = PTHREAD_MUTEX_INITIALIZER;
static int cgr_log_level = -1;             /* 0 debug, 1 info, 2 warn, 3 error, 4 off; -1: not read from CGR_LOG yet */
static FILE *cgr_log_out = NULL;           /* NULL: stderr */
static int cgr_log_levelof(const char *s) {
    static const char *const names[] = { "debug", "info", "warn", "error", "off" };
    for (int i = 0; i < 5; i++) if (s && !strcmp(s, names[i])) return i;
    return -1;
}
static int64_t cgr_ext_logging_sysLevel(void) {
    pthread_mutex_lock(&cgr_log_mu);
    if (cgr_log_level < 0) {
        int l = cgr_log_levelof(getenv("CGR_LOG"));
        cgr_log_level = l < 0 ? 1 : l;
    }
    int l = cgr_log_level;
    pthread_mutex_unlock(&cgr_log_mu);
    return l;
}
static void cgr_ext_logging_sysSetLevel(int64_t l) {
    pthread_mutex_lock(&cgr_log_mu);
    cgr_log_level = (int)l;
    pthread_mutex_unlock(&cgr_log_mu);
}
/* writes "2026-11-23 17:40:01.123 INFO  message" (local time) to the output */
static void cgr_ext_logging_sysWrite(int64_t level, cgr_str *msg) {
    static const char *const names[] = { "DEBUG", "INFO ", "WARN ", "ERROR" };
    struct timespec ts;
    clock_gettime(CLOCK_REALTIME, &ts);
    time_t t = ts.tv_sec;
    struct tm tm;
    char when[32] = "";
    if (localtime_r(&t, &tm)) strftime(when, sizeof when, "%Y-%m-%d %H:%M:%S", &tm);
    pthread_mutex_lock(&cgr_log_mu);
    FILE *f = cgr_log_out ? cgr_log_out : stderr;
    if (!cgr_log_out) fflush(stdout);
    fprintf(f, "%s.%03d %s ", when, (int)(ts.tv_nsec / 1000000), names[level < 0 || level > 3 ? 1 : level]);
    fwrite(msg->data, 1, (size_t)msg->size, f);
    fputc('\n', f);
    fflush(f);
    pthread_mutex_unlock(&cgr_log_mu);
}
/* path "": back to stderr; otherwise append to the file. 0 or an errno */
static int64_t cgr_ext_logging_sysOutput(cgr_str *path) {
    FILE *f = NULL;
    if (path->size) {
        char *p = cgr_cstr(path);
#ifdef _WIN32
        wchar_t *w = p ? cgr_w_wide(p) : NULL;
        f = w ? _wfopen(w, L"ab") : NULL;
        free(w);
#else
        f = p ? fopen(p, "ab") : NULL;
#endif
        free(p);
        if (!f) return errno ? errno : EINVAL;
    }
    pthread_mutex_lock(&cgr_log_mu);
    if (cgr_log_out) fclose(cgr_log_out);
    cgr_log_out = f;
    pthread_mutex_unlock(&cgr_log_mu);
    return 0;
}

/* ---- time ---- */
static int64_t cgr_ext_time_nowNano(void) {
    struct timespec ts;
    clock_gettime(CLOCK_REALTIME, &ts);
    return (int64_t)ts.tv_sec * 1000000000 + ts.tv_nsec;
}
/* how many seconds local time is ahead of UTC at that moment (with daylight saving time) */
static int64_t cgr_ext_time_offsetAt(int64_t sec) {
    time_t t = (time_t)sec;
    struct tm tm;
    if (!localtime_r(&t, &tm)) return 0;
#ifdef _WIN32
    return (int64_t)_mkgmtime(&tm) - sec;   /* the local fields read as UTC, minus the moment itself */
#else
    return (int64_t)tm.tm_gmtoff;
#endif
}
/* a local date and time as seconds since 1970 (mktime: values out of their range carry over; at the
   daylight saving switch the C library decides which of the two hours it is) */
static int64_t cgr_ext_time_localToUnix(int64_t y, int64_t mo, int64_t d, int64_t h, int64_t mi, int64_t s) {
    struct tm tm;
    memset(&tm, 0, sizeof tm);
    tm.tm_year = (int)(y - 1900); tm.tm_mon = (int)(mo - 1); tm.tm_mday = (int)d;
    tm.tm_hour = (int)h; tm.tm_min = (int)mi; tm.tm_sec = (int)s;
    tm.tm_isdst = -1;
    return (int64_t)mktime(&tm);
}
static void cgr_ext_time_sleep(int64_t ns) { cgr_sleep(ns); }

/* map<K, V>: m[k] with a key that is not in it (line is the line of m[k]). */
static void cgr_ext_map_missing(int64_t line) { cgr_panic("key not found in map", (int)line); }
static double cgr_ext_math_sqrt(double x) { return sqrt(x); }
static double cgr_ext_math_pow(double x, double y) { return pow(x, y); }
static double cgr_ext_math_floor(double x) { return floor(x); }
static double cgr_ext_math_ceil(double x) { return ceil(x); }
static double cgr_ext_math_sin(double x) { return sin(x); }
static double cgr_ext_math_cos(double x) { return cos(x); }
static double cgr_ext_math_exp(double x) { return exp(x); }
static double cgr_ext_math_log(double x) { return log(x); }

/* ---- os ----
   A file is a cgr_osfile (its address is the handle in os.File); the standard streams have fixed ones. The functions
   that can fail store the error in cgr_os_err (an errno, -2 for the end of a file, 0 for success), read by lastError. */
#ifndef _WIN32
#include <dirent.h>
#include <sys/stat.h>
#include <unistd.h>
#endif
static int cgr_argc;
static char **cgr_argv;
typedef struct cgr_osfile { FILE *f; int std; } cgr_osfile;
static cgr_osfile cgr_os_std[3] = { { NULL, 1 }, { NULL, 1 }, { NULL, 1 } };
static CGR_TLS int64_t cgr_os_err;
#ifndef _WIN32
static CGR_TLS struct stat cgr_os_st;
#endif
#define CGR_OSFILE(h) ((cgr_osfile *)(intptr_t)(h))

static int64_t cgr_ext_os_lastError(void) { return cgr_os_err; }
static cgr_str *cgr_os_cstr(const char *c) { return cgr_str_from_buf((const uint8_t *)c, (int64_t)strlen(c)); }
static cgr_str *cgr_ext_os_errorName(int64_t e) {
    const char *n = "";
    switch (e) {
    case ENOENT: n = "ENOENT"; break;
    case EACCES: case EPERM: n = "EACCES"; break;
    case EEXIST: n = "EEXIST"; break;
    case ENOTDIR: n = "ENOTDIR"; break;
    case EISDIR: n = "EISDIR"; break;
    case ENOTEMPTY: n = "ENOTEMPTY"; break;
    case ENOSPC: n = "ENOSPC"; break;
    case EROFS: n = "EROFS"; break;
    case EINVAL: n = "EINVAL"; break;
    case EBADF: n = "EBADF"; break;
    }
    return cgr_os_cstr(n);
}
static cgr_str *cgr_ext_os_errorText(int64_t e) {
    char buf[256];
    return cgr_os_cstr(strerror_r((int)e, buf, sizeof buf));
}
/* A path as a C string; NULL (with EINVAL) if it contains a 0. The caller frees it. */
static char *cgr_os_path(cgr_str *s) {
    char *c = cgr_cstr(s);
    cgr_os_err = c ? 0 : EINVAL;
    return c;
}
static int64_t cgr_ext_os_sysOpen(cgr_str *path, int64_t mode) {
    char *p = cgr_os_path(path);
    if (!p) return 0;
    FILE *f = fopen(p, mode == 0 ? "rb" : mode == 1 ? "wb" : "ab");
    free(p);
    if (!f) { cgr_os_err = errno; return 0; }
    cgr_osfile *o = (cgr_osfile *)malloc(sizeof *o);
    if (!o) cgr_panic("out of memory", 0);
    o->f = f;
    o->std = 0;
    return (int64_t)(intptr_t)o;
}
static int64_t cgr_ext_os_sysStd(int64_t n) {
    cgr_osfile *o = &cgr_os_std[n];
    o->f = n == 0 ? stdin : n == 1 ? stdout : stderr;
    return (int64_t)(intptr_t)o;
}
static bool cgr_ext_os_sysIsStd(int64_t h) { return CGR_OSFILE(h)->std; }
static cgr_str *cgr_ext_os_sysReadLine(int64_t h) {
    cgr_osfile *o = CGR_OSFILE(h);
    if (o->f == stdin) fflush(stdout);   /* a question is visible before the answer is read */
    char *line = NULL;
    size_t cap = 0;
    errno = 0;
    int r = cgr_read_begin(o->f);
    ssize_t n = getline(&line, &cap, o->f);
    cgr_read_end(r);
    if (n < 0) {
        cgr_os_err = ferror(o->f) ? (errno ? errno : EIO) : -2;
        clearerr(o->f);
        free(line);
        return cgr_str_lit("", 0, 0);
    }
    if (n > 0 && line[n - 1] == '\n') n--;
    if (n > 0 && line[n - 1] == '\r') n--;
    cgr_os_err = 0;
    cgr_str *s = cgr_str_from_buf((const uint8_t *)line, (int64_t)n);
    free(line);
    return s;
}
static cgr_str *cgr_ext_os_sysReadAll(int64_t h) {
    cgr_osfile *o = CGR_OSFILE(h);
    if (o->f == stdin) fflush(stdout);
    size_t n = 0, cap = 65536;
    char *buf = (char *)malloc(cap);
    if (!buf) cgr_panic("out of memory", 0);
    for (;;) {
        if (n == cap) {
            cap *= 2;
            buf = (char *)realloc(buf, cap);
            if (!buf) cgr_panic("out of memory", 0);
        }
        int r = cgr_read_begin(o->f);
        size_t k = fread(buf + n, 1, cap - n, o->f);
        cgr_read_end(r);
        n += k;
        if (k == 0) break;
    }
    cgr_os_err = ferror(o->f) ? (errno ? errno : EIO) : 0;
    clearerr(o->f);
    cgr_str *s = cgr_str_from_buf((const uint8_t *)buf, (int64_t)n);
    free(buf);
    return s;
}
static cgr_arr *cgr_ext_os_sysRead(int64_t h, int64_t n) {
    cgr_osfile *o = CGR_OSFILE(h);
    if (o->f == stdin) fflush(stdout);
    if (n < 0) n = 0;
    cgr_arr *b = cgr_bytes_new(n, 0);
    int r = cgr_read_begin(o->f);
    size_t k = n ? fread(b->data, 1, (size_t)n, o->f) : 0;
    cgr_read_end(r);
    b->len = (int64_t)k;
    cgr_os_err = ferror(o->f) ? (errno ? errno : EIO) : 0;
    clearerr(o->f);
    return b;
}
static int64_t cgr_ext_os_sysWrite(int64_t h, cgr_arr *b) {
    cgr_osfile *o = CGR_OSFILE(h);
    errno = 0;
    if (b->len && fwrite(b->data, 1, (size_t)b->len, o->f) != (size_t)b->len) {
        int e = errno ? errno : EIO;
        clearerr(o->f);
        return e;
    }
    return 0;
}
static int64_t cgr_ext_os_sysFlush(int64_t h) { return fflush(CGR_OSFILE(h)->f) ? errno : 0; }
static int64_t cgr_ext_os_sysClose(int64_t h) {
    cgr_osfile *o = CGR_OSFILE(h);
    if (o->std) return fflush(o->f) ? errno : 0;
    int r = fclose(o->f) ? errno : 0;
    free(o);
    return r;
}
#ifndef _WIN32
static int64_t cgr_ext_os_sysStat(cgr_str *path) {
    char *p = cgr_os_path(path);
    if (!p) return EINVAL;
    int r = stat(p, &cgr_os_st) ? errno : 0;
    free(p);
    return r;
}
static int64_t cgr_ext_os_statSize(void) { return (int64_t)cgr_os_st.st_size; }
static bool cgr_ext_os_statIsDir(void) { return S_ISDIR(cgr_os_st.st_mode); }
static int64_t cgr_ext_os_statModified(void) {
    return (int64_t)cgr_os_st.st_mtim.tv_sec * 1000000000 + cgr_os_st.st_mtim.tv_nsec;
}
/* The names in a directory, separated by a 0 byte (a name cannot contain one). */
static cgr_str *cgr_ext_os_sysListDir(cgr_str *path) {
    char *p = cgr_os_path(path);
    if (!p) return cgr_str_lit("", 0, 0);
    DIR *d = opendir(p);
    free(p);
    if (!d) { cgr_os_err = errno; return cgr_str_lit("", 0, 0); }
    size_t n = 0, cap = 256;
    char *buf = (char *)malloc(cap);
    if (!buf) cgr_panic("out of memory", 0);
    struct dirent *e;
    while ((e = readdir(d)) != NULL) {
        if (!strcmp(e->d_name, ".") || !strcmp(e->d_name, "..")) continue;
        size_t l = strlen(e->d_name);
        while (n + l + 1 > cap) {
            cap *= 2;
            buf = (char *)realloc(buf, cap);
            if (!buf) cgr_panic("out of memory", 0);
        }
        if (n) buf[n++] = 0;
        memcpy(buf + n, e->d_name, l);
        n += l;
    }
    closedir(d);
    cgr_os_err = 0;
    cgr_str *s = cgr_str_from_buf((const uint8_t *)buf, (int64_t)n);
    free(buf);
    return s;
}
static bool cgr_ext_os_sysIsLink(cgr_str *path) {
    char *p = cgr_os_path(path);
    struct stat st;
    bool r = p && lstat(p, &st) == 0 && S_ISLNK(st.st_mode);
    free(p);
    return r;
}
static int64_t cgr_ext_os_sysMkdir(cgr_str *path) {
    char *p = cgr_os_path(path);
    if (!p) return EINVAL;
    int r = mkdir(p, 0777) ? errno : 0;
    free(p);
    return r;
}
static int64_t cgr_ext_os_sysRemove(cgr_str *path) {
    char *p = cgr_os_path(path);
    if (!p) return EINVAL;
    int r = remove(p) ? errno : 0;
    free(p);
    return r;
}
static int64_t cgr_ext_os_sysRename(cgr_str *from, cgr_str *to) {
    char *a = cgr_os_path(from), *b = a ? cgr_os_path(to) : NULL;
    int r = a && b ? (rename(a, b) ? errno : 0) : EINVAL;
    free(a);
    free(b);
    return r;
}
static cgr_str *cgr_ext_os_sysWorkingDir(void) {
    char *d = getcwd(NULL, 0);
    if (!d) { cgr_os_err = errno; return cgr_str_lit("", 0, 0); }
    cgr_os_err = 0;
    cgr_str *s = cgr_os_cstr(d);
    free(d);
    return s;
}
static cgr_str *cgr_ext_os_sysArgs(void) {
    size_t n = 0;
    for (int i = 0; i < cgr_argc; i++) n += strlen(cgr_argv[i]) + 1;
    char *buf = (char *)malloc(n + 1);
    if (!buf) cgr_panic("out of memory", 0);
    size_t k = 0;
    for (int i = 0; i < cgr_argc; i++) {
        if (i) buf[k++] = 0;
        size_t l = strlen(cgr_argv[i]);
        memcpy(buf + k, cgr_argv[i], l);
        k += l;
    }
    cgr_str *s = cgr_str_from_buf((const uint8_t *)buf, (int64_t)k);
    free(buf);
    return s;
}
static bool cgr_ext_os_sysHasEnv(cgr_str *name) {
    char *c = cgr_cstr(name);
    bool r = c && getenv(c) != NULL;
    free(c);
    return r;
}
static cgr_str *cgr_ext_os_sysGetenv(cgr_str *name) {
    char *c = cgr_cstr(name);
    const char *v = c ? getenv(c) : NULL;
    free(c);
    return cgr_os_cstr(v ? v : "");
}
#else
/* Windows: the same functions on the wide-character API (cgr paths are UTF-8; / and \ both separate) */
static CGR_TLS WIN32_FILE_ATTRIBUTE_DATA cgr_os_wst;
static wchar_t *cgr_os_wpath(cgr_str *s) {
    char *c = cgr_os_path(s);
    if (!c) return NULL;
    wchar_t *w = cgr_w_wide(c);
    free(c);
    if (!w) cgr_os_err = EINVAL;
    return w;
}
static int64_t cgr_ext_os_sysStat(cgr_str *path) {
    wchar_t *p = cgr_os_wpath(path);
    if (!p) return EINVAL;
    size_t l = wcslen(p);
    while (l > 1 && (p[l - 1] == L'/' || p[l - 1] == L'\\') && p[l - 2] != L':') p[--l] = 0;
    int r = GetFileAttributesExW(p, GetFileExInfoStandard, &cgr_os_wst) ? 0 : cgr_w_errno(GetLastError());
    free(p);
    return r;
}
static int64_t cgr_ext_os_statSize(void) { return (int64_t)(((uint64_t)cgr_os_wst.nFileSizeHigh << 32) | cgr_os_wst.nFileSizeLow); }
static bool cgr_ext_os_statIsDir(void) { return (cgr_os_wst.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) != 0; }
static int64_t cgr_ext_os_statModified(void) {
    uint64_t t = ((uint64_t)cgr_os_wst.ftLastWriteTime.dwHighDateTime << 32) | cgr_os_wst.ftLastWriteTime.dwLowDateTime;
    return ((int64_t)t - 116444736000000000LL) * 100;   /* 100 ns since 1601 -> ns since 1970 */
}
static cgr_str *cgr_ext_os_sysListDir(cgr_str *path) {
    wchar_t *p = cgr_os_wpath(path);
    if (!p) return cgr_str_lit("", 0, 0);
    size_t l = wcslen(p);
    wchar_t *pat = (wchar_t *)malloc(sizeof(wchar_t) * (l + 3));
    if (!pat) cgr_panic("out of memory", 0);
    memcpy(pat, p, sizeof(wchar_t) * l);
    if (l && p[l - 1] != L'/' && p[l - 1] != L'\\') pat[l++] = L'\\';
    pat[l++] = L'*';
    pat[l] = 0;
    free(p);
    WIN32_FIND_DATAW fd;
    HANDLE h = FindFirstFileW(pat, &fd);
    free(pat);
    if (h == INVALID_HANDLE_VALUE) {
        DWORD e = GetLastError();
        cgr_os_err = e == ERROR_FILE_NOT_FOUND ? 0 : cgr_w_errno(e);   /* (an empty drive) */
        return cgr_str_lit("", 0, 0);
    }
    size_t n = 0, cap = 256;
    char *buf = (char *)malloc(cap);
    if (!buf) cgr_panic("out of memory", 0);
    do {
        if (!wcscmp(fd.cFileName, L".") || !wcscmp(fd.cFileName, L"..")) continue;
        char *name = cgr_w_utf8(fd.cFileName);
        if (!name) continue;
        size_t k = strlen(name);
        while (n + k + 1 > cap) {
            cap *= 2;
            buf = (char *)realloc(buf, cap);
            if (!buf) cgr_panic("out of memory", 0);
        }
        if (n) buf[n++] = 0;
        memcpy(buf + n, name, k);
        n += k;
        free(name);
    } while (FindNextFileW(h, &fd));
    FindClose(h);
    cgr_os_err = 0;
    cgr_str *s = cgr_str_from_buf((const uint8_t *)buf, (int64_t)n);
    free(buf);
    return s;
}
static bool cgr_ext_os_sysIsLink(cgr_str *path) {
    wchar_t *p = cgr_os_wpath(path);
    DWORD a = p ? GetFileAttributesW(p) : INVALID_FILE_ATTRIBUTES;
    free(p);
    return a != INVALID_FILE_ATTRIBUTES && (a & FILE_ATTRIBUTE_REPARSE_POINT);
}
static int64_t cgr_ext_os_sysMkdir(cgr_str *path) {
    wchar_t *p = cgr_os_wpath(path);
    if (!p) return EINVAL;
    int r = CreateDirectoryW(p, NULL) ? 0 : cgr_w_errno(GetLastError());
    free(p);
    return r;
}
static int64_t cgr_ext_os_sysRemove(cgr_str *path) {
    wchar_t *p = cgr_os_wpath(path);
    if (!p) return EINVAL;
    DWORD a = GetFileAttributesW(p);
    BOOL ok = a != INVALID_FILE_ATTRIBUTES && (a & FILE_ATTRIBUTE_DIRECTORY) ? RemoveDirectoryW(p) : DeleteFileW(p);
    int r = ok ? 0 : cgr_w_errno(GetLastError());
    free(p);
    return r;
}
static int64_t cgr_ext_os_sysRename(cgr_str *from, cgr_str *to) {
    wchar_t *a = cgr_os_wpath(from), *b = a ? cgr_os_wpath(to) : NULL;
    int r = a && b ? (MoveFileExW(a, b, MOVEFILE_REPLACE_EXISTING | MOVEFILE_COPY_ALLOWED) ? 0 : cgr_w_errno(GetLastError())) : EINVAL;
    free(a);
    free(b);
    return r;
}
static cgr_str *cgr_ext_os_sysWorkingDir(void) {
    wchar_t *w = _wgetcwd(NULL, 0);
    char *d = w ? cgr_w_utf8(w) : NULL;
    free(w);
    if (!d) { cgr_os_err = errno ? errno : EIO; return cgr_str_lit("", 0, 0); }
    for (char *c = d; *c; c++) if (*c == '\\') *c = '/';
    cgr_os_err = 0;
    cgr_str *s = cgr_os_cstr(d);
    free(d);
    return s;
}
static cgr_str *cgr_ext_os_sysArgs(void) {
    int argc = 0;
    wchar_t **wargv = CommandLineToArgvW(GetCommandLineW(), &argc);
    size_t cap = 256, k = 0;
    char *buf = (char *)malloc(cap);
    if (!buf) cgr_panic("out of memory", 0);
    for (int i = 0; i < argc; i++) {
        char *a = cgr_w_utf8(wargv[i]);
        if (!a) a = strdup("");
        size_t l = strlen(a);
        while (k + l + 2 > cap) {
            cap *= 2;
            buf = (char *)realloc(buf, cap);
            if (!buf) cgr_panic("out of memory", 0);
        }
        if (i) buf[k++] = 0;
        memcpy(buf + k, a, l);
        k += l;
        free(a);
    }
    LocalFree(wargv);
    cgr_str *s = cgr_str_from_buf((const uint8_t *)buf, (int64_t)k);
    free(buf);
    return s;
}
/* the value of an environment variable (malloc'd UTF-8), or NULL */
static char *cgr_w_getenv(const char *name) {
    wchar_t *w = cgr_w_wide(name);
    if (!w) return NULL;
    const wchar_t *v = _wgetenv(w);
    free(w);
    return v ? cgr_w_utf8(v) : NULL;
}
static bool cgr_ext_os_sysHasEnv(cgr_str *name) {
    char *c = cgr_cstr(name);
    char *v = c ? cgr_w_getenv(c) : NULL;
    free(c);
    free(v);
    return v != NULL;
}
static cgr_str *cgr_ext_os_sysGetenv(cgr_str *name) {
    char *c = cgr_cstr(name);
    char *v = c ? cgr_w_getenv(c) : NULL;
    free(c);
    cgr_str *s = cgr_os_cstr(v ? v : "");
    free(v);
    return s;
}
#endif
static cgr_str *cgr_ext_os_sysPlatform(void) {
#if defined(_WIN32)
    return cgr_os_cstr("windows");
#elif defined(__APPLE__)
    return cgr_os_cstr("macos");
#elif defined(__linux__)
    return cgr_os_cstr("linux");
#else
    return cgr_os_cstr("unix");
#endif
}
static void cgr_ext_os_exit(int64_t code) {
    atomic_store(&cgr_exit_code, (int)code);
    fflush(stdout);
    fflush(stderr);
    exit((int)code);
}

/* ---- net: TCP, UDP and DNS on non-blocking sockets (see "waiting for the network" above) ----
   A socket is a cgr_netfd; its address is the handle in net.Conn, net.Listener and net.UDPConn. A function that can
   fail stores the error in cgr_net_err (an errno, CGR_NE_EOF at the end of a connection, or one of the CGR_NE codes),
   read by lastError right after the call. Arrays and strings of cgr are only made after the last wait (when other
   coroutines may have run), and data to write is copied before a wait. A name is looked up (getaddrinfo) in a thread
   of its own, which reports through a pipe the coroutine waits on, so a slow DNS server does not stop the worker. */
#ifndef _WIN32
#include <sys/socket.h>
#include <netinet/in.h>
#include <netinet/tcp.h>
#include <arpa/inet.h>
#include <netdb.h>
#endif
#include <signal.h>
#ifndef MSG_NOSIGNAL
#define MSG_NOSIGNAL 0
#endif
enum { CGR_NE_EOF = -2, CGR_NE_NOHOST = 100001, CGR_NE_BADADDR = 100002, CGR_NE_TOOLONG = 100003, CGR_NE_TLS = 100004,
       CGR_NE_NOTLS = 100005, CGR_NE_GAI = 100100 };
static CGR_TLS char cgr_tls_msg[256];     /* the text of the last CGR_NE_TLS error */
static int cgr_tls_read(cgr_netfd *n, uint8_t *buf, size_t len, int64_t deadline, size_t *got);
static int cgr_tls_write(cgr_netfd *n, const uint8_t *p, size_t len, int64_t deadline, size_t *put);
#define CGR_NET_MAXLINE (1 << 20)
static CGR_TLS int64_t cgr_net_err;
static CGR_TLS char cgr_net_from[80];
#define CGR_NETFD(h) ((cgr_netfd *)(intptr_t)(h))

static int64_t cgr_ext_net_lastError(void) { return cgr_net_err; }

static void cgr_net_nosigpipe(void) {
#ifdef SIGPIPE
    signal(SIGPIPE, SIG_IGN);
#endif
}   /* a write to a closed connection is an error, not the end */

#ifdef CGR_ASAN
/* Under AddressSanitizer every netfd is on this list, only for the leak check. A cgr object (net.Conn) holds its
   netfd as a number, and when main returns, the objects of the coroutines that still wait are released without
   closing their sockets (the system closes them at the exit): without the list, the check would report each of
   those netfds as a leak (a server whose handler is still busy at the end of a test). */
static cgr_netfd *cgr_netall = NULL;
static pthread_mutex_t cgr_netall_lock = PTHREAD_MUTEX_INITIALIZER;
#endif

static cgr_netfd *cgr_netfd_new(int fd, int kind) {
    static pthread_once_t once = PTHREAD_ONCE_INIT;
    pthread_once(&once, cgr_net_nosigpipe);
    fcntl(fd, F_SETFL, fcntl(fd, F_GETFL) | O_NONBLOCK);
    fcntl(fd, F_SETFD, FD_CLOEXEC);
    cgr_netfd *n = (cgr_netfd *)calloc(1, sizeof *n);
    if (!n) cgr_panic("out of memory", 0);
    n->fd = fd;
    n->kind = kind;
    n->epfd = -1;
#ifdef CGR_ASAN
    pthread_mutex_lock(&cgr_netall_lock);
    n->anext = cgr_netall;
    if (cgr_netall) cgr_netall->aprev = n;
    cgr_netall = n;
    pthread_mutex_unlock(&cgr_netall_lock);
#endif
    return n;
}

/* Take n out of the poller (before the fd is closed or n is freed while the fd may stay open). */
static void cgr_net_forget(cgr_netfd *n) {
#ifdef CGR_EPOLL
    if (n->epfd >= 0 && n->fd >= 0) epoll_ctl(n->epfd, EPOLL_CTL_DEL, n->fd, NULL);
#endif
    n->epfd = -1;
}
static void cgr_tls_free(cgr_netfd *n);
static void cgr_netfd_free(cgr_netfd *n) {
#ifdef CGR_ASAN
    pthread_mutex_lock(&cgr_netall_lock);
    if (n->aprev) n->aprev->anext = n->anext; else cgr_netall = n->anext;
    if (n->anext) n->anext->aprev = n->aprev;
    pthread_mutex_unlock(&cgr_netall_lock);
#endif
    cgr_tls_free(n);
    free(n->rbuf);
    free(n);
}
static void cgr_net_discard(cgr_netfd *n) { cgr_net_forget(n); close(n->fd); cgr_netfd_free(n); }

/* Wait until n can be read (w = 0) or written (w = 1); the other coroutines run meanwhile. The result is 0, ETIMEDOUT
   (deadline passed), EALREADY (another coroutine already waits for the same), or EBADF: n was closed meanwhile, and is
   freed if no one else waits for it, so the caller must not use n anymore. */
static int cgr_net_wait(cgr_netfd *n, int w, int64_t deadline) {
    if (deadline && deadline <= cgr_mono()) return ETIMEDOUT;
    if (w ? n->wg : n->rg) return EALREADY;
    cgr_net_init();
#ifdef CGR_EPOLL
    if (n->epfd != cgr_pollfd) {     /* first wait, or it moved to another worker */
        if (n->epfd >= 0) epoll_ctl(n->epfd, EPOLL_CTL_DEL, n->fd, NULL);
        struct epoll_event ev = { .events = EPOLLIN | EPOLLOUT | EPOLLRDHUP | EPOLLET, .data = { .ptr = n } };
        if (epoll_ctl(cgr_pollfd, EPOLL_CTL_ADD, n->fd, &ev)) return errno;
        n->epfd = cgr_pollfd;
    }
#endif
    if (w) { n->wg = cgr_cur; n->wdl = deadline; n->wto = false; }
    else { n->rg = cgr_cur; n->rdl = deadline; n->rto = false; }
    if (!n->queued) {
        n->qprev = NULL;
        n->qnext = cgr_netq;
        if (cgr_netq) cgr_netq->qprev = n;
        cgr_netq = n;
        n->queued = true;
    }
    cgr_nnet++;
    n->users++;
    cgr_park();
    n->users--;
    if (n->closed) {
        if (!n->users) cgr_netfd_free(n);
        return EBADF;
    }
    return (w ? n->wto : n->rto) ? ETIMEDOUT : 0;
}

static int64_t cgr_net_deadline_of(cgr_netfd *n) { return n->timeout ? cgr_mono() + n->timeout : 0; }

/* "host:port", "[v6 address]:port" or ":port" (host NULL). 0 or CGR_NE_BADADDR; the parts point into a (changed). */
static int cgr_net_split(char *a, char **host, char **port) {
    char *c = strrchr(a, ':');
    if (!c || !c[1]) return CGR_NE_BADADDR;
    *c = 0;
    *port = c + 1;
    if (a[0] == '[') {
        size_t l = strlen(a);
        if (l < 2 || a[l - 1] != ']') return CGR_NE_BADADDR;
        a[l - 1] = 0;
        a++;
    } else if (strchr(a, ':')) return CGR_NE_BADADDR;   /* an IPv6 address needs [ ] */
    *host = a[0] ? a : NULL;
    return 0;
}

static int cgr_net_gaierr(int e) {
    switch (e) {
    case EAI_NONAME:
#ifdef EAI_NODATA
    case EAI_NODATA:
#endif
        return CGR_NE_NOHOST;
    case EAI_SYSTEM: return errno ? errno : EIO;
    }
    return CGR_NE_GAI + (e < 0 ? -e : e);
}

typedef struct cgr_gai {
    char *host, *port;
    int socktype, flags, err;
    struct addrinfo *res;
    int fds[2];
    atomic_int refs;                  /* the thread and the waiting coroutine: the last one frees it */
} cgr_gai;
static void cgr_gai_unref(cgr_gai *g) {
    if (atomic_fetch_sub(&g->refs, 1) != 1) return;
    free(g->host); free(g->port);
    if (g->res) freeaddrinfo(g->res);
    close(g->fds[0]); close(g->fds[1]);
    free(g);
}
static void *cgr_gai_thread(void *p) {
    cgr_gai *g = (cgr_gai *)p;
    struct addrinfo hints;
    memset(&hints, 0, sizeof hints);
    hints.ai_family = AF_UNSPEC;
    hints.ai_socktype = g->socktype;
    hints.ai_flags = g->flags;
    g->err = getaddrinfo(g->host, g->port, &hints, &g->res);
    if (g->err == EAI_SYSTEM) g->err = -1000 - errno;
    char c = 1;
    ssize_t r = write(g->fds[1], &c, 1);
    (void)r;
    cgr_gai_unref(g);
    return NULL;
}

/* Look up host and port (getaddrinfo); 0 with *res (freeaddrinfo it), or an error code. A numeric address is
   converted right away; a name is looked up in a thread while this coroutine waits. */
static int cgr_net_resolve(const char *host, const char *port, int socktype, bool passive, int64_t deadline,
                           struct addrinfo **res) {
    struct addrinfo hints;
    memset(&hints, 0, sizeof hints);
    hints.ai_family = AF_UNSPEC;
    hints.ai_socktype = socktype;
    hints.ai_flags = (passive ? AI_PASSIVE : 0) | AI_NUMERICHOST | AI_NUMERICSERV;
    int e = getaddrinfo(host, port, &hints, res);
    if (e == 0) return 0;
    if (e != EAI_NONAME) return cgr_net_gaierr(e);
    cgr_gai *g = (cgr_gai *)calloc(1, sizeof *g);
    if (!g) cgr_panic("out of memory", 0);
    g->host = host ? strdup(host) : NULL;
    g->port = port ? strdup(port) : NULL;
    g->socktype = socktype;
    g->flags = (passive ? AI_PASSIVE : 0) | AI_ADDRCONFIG;
    atomic_init(&g->refs, 2);
    if (pipe(g->fds)) { int r = errno; g->fds[0] = g->fds[1] = -1; atomic_store(&g->refs, 1); cgr_gai_unref(g); return r; }
    pthread_t th;
    pthread_attr_t at;
    pthread_attr_init(&at);
    pthread_attr_setdetachstate(&at, PTHREAD_CREATE_DETACHED);
    if (pthread_create(&th, &at, cgr_gai_thread, g) != 0) {
        pthread_attr_destroy(&at);
        atomic_store(&g->refs, 1);
        cgr_gai_unref(g);
        return EAGAIN;
    }
    pthread_attr_destroy(&at);
    cgr_netfd *n = cgr_netfd_new(g->fds[0], 3);
    int r;
    for (;;) {
        char c;
        ssize_t k = read(g->fds[0], &c, 1);
        if (k == 1) { r = 0; break; }
        if (k < 0 && errno == EINTR) continue;
        if (k < 0 && (errno == EAGAIN || errno == EWOULDBLOCK)) {
            if ((r = cgr_net_wait(n, 0, deadline))) break;
            continue;
        }
        r = EIO;
        break;
    }
    cgr_net_forget(n);
    cgr_netfd_free(n);                 /* the pipe itself belongs to g */
    if (!r) {
        if (g->err <= -1000) r = -1000 - g->err;
        else if (g->err) r = cgr_net_gaierr(g->err);
        else { *res = g->res; g->res = NULL; }
    }
    cgr_gai_unref(g);
    return r;
}

/* An address as text: 1.2.3.4:80 or [::1]:80 (an IPv4 address in IPv6 form as IPv4). */
static void cgr_net_fmt(const struct sockaddr *sa, char *out, size_t cap, bool withPort) {
    char ip[INET6_ADDRSTRLEN] = "?";
    int port = 0;
    bool v6 = false;
    if (sa->sa_family == AF_INET) {
        const struct sockaddr_in *a = (const struct sockaddr_in *)sa;
        inet_ntop(AF_INET, &a->sin_addr, ip, sizeof ip);
        port = ntohs(a->sin_port);
    } else if (sa->sa_family == AF_INET6) {
        const struct sockaddr_in6 *a = (const struct sockaddr_in6 *)sa;
        port = ntohs(a->sin6_port);
        if (IN6_IS_ADDR_V4MAPPED(&a->sin6_addr)) inet_ntop(AF_INET, (const uint8_t *)&a->sin6_addr + 12, ip, sizeof ip);
        else { inet_ntop(AF_INET6, &a->sin6_addr, ip, sizeof ip); v6 = true; }
    }
    if (!withPort) snprintf(out, cap, "%s", ip);
    else snprintf(out, cap, v6 ? "[%s]:%d" : "%s:%d", ip, port);
}

static char *cgr_net_addr(cgr_str *s) {
    char *a = cgr_cstr(s);
    if (!a) cgr_net_err = CGR_NE_BADADDR;
    return a;
}

/* dial(addr): a TCP connection; ms > 0 is the time limit for looking up and connecting together. */
static int64_t cgr_ext_net_sysDial(cgr_str *addr, int64_t ms) {
    int64_t deadline = ms > 0 ? cgr_mono() + ms * 1000000 : 0;
    char *a = cgr_net_addr(addr), *host, *port;
    if (!a) return 0;
    struct addrinfo *res = NULL;
    int r = cgr_net_split(a, &host, &port);
    if (!r) r = cgr_net_resolve(host, port, SOCK_STREAM, false, deadline, &res);
    free(a);
    if (r) { cgr_net_err = r; return 0; }
    r = ECONNREFUSED;
    for (struct addrinfo *ai = res; ai; ai = ai->ai_next) {   /* the addresses in turn, until one answers */
        int fd = socket(ai->ai_family, ai->ai_socktype, ai->ai_protocol);
        if (fd < 0) { r = errno; continue; }
        cgr_netfd *n = cgr_netfd_new(fd, 0);
        r = connect(fd, ai->ai_addr, ai->ai_addrlen) ? errno : 0;
        if (r == EINPROGRESS || r == EINTR) {
#ifdef _WIN32
            /* WSAPoll of Windows before 10 2004 never reports a connection that fails (refused): look at SO_ERROR
               every 50 ms. (A refused connection on Windows takes about 2 s anyway: it tries again twice.) */
            for (;;) {
                int64_t slice = cgr_mono() + 50000000;
                r = cgr_net_wait(n, 1, deadline && deadline < slice ? deadline : slice);
                if (r != ETIMEDOUT || (deadline && cgr_mono() >= deadline)) break;
                int se = 0;
                socklen_t l = sizeof se;
                getsockopt(fd, SOL_SOCKET, SO_ERROR, &se, &l);
                if (se) { r = se; break; }
            }
#else
            r = cgr_net_wait(n, 1, deadline);
#endif
            if (!r) {
                int se = 0;
                socklen_t l = sizeof se;
                getsockopt(fd, SOL_SOCKET, SO_ERROR, &se, &l);
                r = se;
            }
        }
        if (!r) {
            int one = 1;
            setsockopt(fd, IPPROTO_TCP, TCP_NODELAY, &one, sizeof one);
            freeaddrinfo(res);
            cgr_net_err = 0;
            return (int64_t)(intptr_t)n;
        }
        cgr_net_discard(n);
        if (r == ETIMEDOUT) break;
    }
    freeaddrinfo(res);
    cgr_net_err = r;
    return 0;
}

/* listen(addr) (kind 0), the same with SO_REUSEPORT so several workers can listen on one port (kind 1), or a UDP socket
   (kind 2). Without a host: every interface (IPv6 and IPv4 together if possible; UDP: IPv4). */
static int64_t cgr_ext_net_sysListen(cgr_str *addr, int64_t kind) {
#ifdef _WIN32
    if (kind == 1) { cgr_net_err = EOPNOTSUPP; return 0; }   /* Windows cannot share a port between sockets */
#endif
    char *a = cgr_net_addr(addr), *host, *port;
    if (!a) return 0;
    struct addrinfo *res = NULL;
    int udp = kind == 2;
    int r = cgr_net_split(a, &host, &port);
    if (!r) r = cgr_net_resolve(host, port, udp ? SOCK_DGRAM : SOCK_STREAM, true, 0, &res);
    bool any = !r && host == NULL;
    free(a);
    if (r) { cgr_net_err = r; return 0; }
    r = EADDRNOTAVAIL;
    for (int pass = 0; pass < 2; pass++) {
        for (struct addrinfo *ai = res; ai; ai = ai->ai_next) {
            /* without a host: first IPv6 (dual stack), then IPv4; UDP only IPv4 */
            if (any && (udp ? ai->ai_family != AF_INET || pass : (ai->ai_family == AF_INET6) != (pass == 0))) continue;
            if (!any && pass) continue;
            int fd = socket(ai->ai_family, ai->ai_socktype, ai->ai_protocol);
            if (fd < 0) { r = errno; continue; }
            int one = 1, zero = 0;
#ifdef _WIN32
            /* on Windows SO_REUSEADDR would let another socket take the port; what it means on Linux is the default */
            if (!udp) setsockopt(fd, SOL_SOCKET, SO_EXCLUSIVEADDRUSE, &one, sizeof one);
#else
            if (!udp) setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &one, sizeof one);
#endif
#ifdef SO_REUSEPORT
            if (kind == 1) setsockopt(fd, SOL_SOCKET, SO_REUSEPORT, &one, sizeof one);
#endif
#ifdef _WIN32
            if (udp) {   /* otherwise a packet to a closed port makes the next receive fail (WSAECONNRESET) */
                BOOL off = FALSE;
                DWORD got = 0;
                WSAIoctl(CGR_WS(fd), _WSAIOW(IOC_VENDOR, 12), &off, sizeof off, NULL, 0, &got, NULL, NULL);
            }
#endif
            if (any && ai->ai_family == AF_INET6) setsockopt(fd, IPPROTO_IPV6, IPV6_V6ONLY, &zero, sizeof zero);
            if (bind(fd, ai->ai_addr, ai->ai_addrlen) || (!udp && listen(fd, SOMAXCONN))) {
                r = errno;
                close(fd);
                continue;
            }
            freeaddrinfo(res);
            cgr_net_err = 0;
            return (int64_t)(intptr_t)cgr_netfd_new(fd, udp ? 2 : 1);
        }
    }
    freeaddrinfo(res);
    cgr_net_err = r;
    return 0;
}

static int cgr_tls_accept(cgr_netfd *c, void *ctx);
static int64_t cgr_ext_net_sysAccept(int64_t h) {
    cgr_netfd *n = CGR_NETFD(h);
    int64_t deadline = cgr_net_deadline_of(n);
    for (;;) {
        int fd = accept(n->fd, NULL, NULL);
        if (fd >= 0) {
            int one = 1;
            setsockopt(fd, IPPROTO_TCP, TCP_NODELAY, &one, sizeof one);
            cgr_net_err = 0;
            cgr_netfd *c = cgr_netfd_new(fd, 0);
            if (n->sslctx) {
                int r = cgr_tls_accept(c, n->sslctx);
                if (r) { cgr_net_discard(c); cgr_net_err = r; return 0; }
            }
            return (int64_t)(intptr_t)c;
        }
        int e = errno;
        if (e == EINTR || e == ECONNABORTED) continue;
        if (e == EAGAIN || e == EWOULDBLOCK) {
            int r = cgr_net_wait(n, 0, deadline);
            if (r) { cgr_net_err = r; return 0; }
            continue;
        }
        cgr_net_err = e;
        return 0;
    }
}

/* Read more into the buffer of n (at least one byte): 0, CGR_NE_EOF or an error (after EBADF n is gone). */
static int cgr_net_fill(cgr_netfd *n, int64_t deadline) {
    if (n->rpos == n->rlen) n->rpos = n->rlen = 0;
    if (n->rlen == n->rcap) {
        if (n->rpos > 0) {
            memmove(n->rbuf, n->rbuf + n->rpos, n->rlen - n->rpos);
            n->rlen -= n->rpos;
            n->rpos = 0;
        } else {
            size_t cap = n->rcap ? n->rcap * 2 : 16384;
            uint8_t *b = (uint8_t *)realloc(n->rbuf, cap);
            if (!b) cgr_panic("out of memory", 0);
            n->rbuf = b;
            n->rcap = cap;
        }
    }
    if (n->ssl) {
        size_t got = 0;
        int r = cgr_tls_read(n, n->rbuf + n->rlen, n->rcap - n->rlen, deadline, &got);
        n->rlen += got;
        return r;
    }
    for (;;) {
        ssize_t k = recv(n->fd, n->rbuf + n->rlen, n->rcap - n->rlen, 0);
        if (k > 0) { n->rlen += (size_t)k; return 0; }
        if (k == 0) return CGR_NE_EOF;
        if (errno == EINTR) continue;
        if (errno == EAGAIN || errno == EWOULDBLOCK) {
            int r = cgr_net_wait(n, 0, deadline);
            if (r) return r;
            continue;
        }
        return errno;
    }
}

static cgr_arr *cgr_net_take(cgr_netfd *n, size_t k) {
    cgr_arr *b = cgr_bytes_new((int64_t)k, 0);
    memcpy(b->data, n->rbuf + n->rpos, k);
    n->rpos += k;
    return b;
}

/* At most max bytes; an empty array at the end of the connection. */
static cgr_arr *cgr_ext_net_sysRead(int64_t h, int64_t max) {
    cgr_netfd *n = CGR_NETFD(h);
    cgr_net_err = 0;
    if (max <= 0) return cgr_bytes_new(0, 0);
    if (n->rpos == n->rlen) {
        int r = cgr_net_fill(n, cgr_net_deadline_of(n));
        if (r) { cgr_net_err = r == CGR_NE_EOF ? 0 : r; return cgr_bytes_new(0, 0); }
    }
    size_t k = n->rlen - n->rpos;
    return cgr_net_take(n, k < (size_t)max ? k : (size_t)max);
}

/* Exactly count bytes (CGR_NE_EOF if the connection ends before). */
static cgr_arr *cgr_ext_net_sysReadFull(int64_t h, int64_t count) {
    cgr_netfd *n = CGR_NETFD(h);
    cgr_net_err = 0;
    if (count <= 0) return cgr_bytes_new(0, 0);
    if (count > ((int64_t)1 << 32)) { cgr_net_err = CGR_NE_TOOLONG; return cgr_bytes_new(0, 0); }
    int64_t deadline = cgr_net_deadline_of(n);
    if (n->rcap - n->rpos < (size_t)count) {   /* room for everything at once */
        if (n->rlen > n->rpos) memmove(n->rbuf, n->rbuf + n->rpos, n->rlen - n->rpos);
        n->rlen -= n->rpos;
        n->rpos = 0;
        if (n->rcap < (size_t)count) {
            uint8_t *b = (uint8_t *)realloc(n->rbuf, (size_t)count);
            if (!b) cgr_panic("out of memory", 0);
            n->rbuf = b;
            n->rcap = (size_t)count;
        }
    }
    while (n->rlen - n->rpos < (size_t)count) {
        int r = cgr_net_fill(n, deadline);
        if (r) { cgr_net_err = r; return cgr_bytes_new(0, 0); }
    }
    return cgr_net_take(n, (size_t)count);
}

/* The next line without "\n" or "\r\n"; CGR_NE_EOF at the end (a last line without "\n" still counts). */
static cgr_str *cgr_ext_net_sysReadLine(int64_t h) {
    cgr_netfd *n = CGR_NETFD(h);
    int64_t deadline = cgr_net_deadline_of(n);
    size_t scanned = 0;
    for (;;) {
        uint8_t *p = n->rbuf + n->rpos;
        uint8_t *nl = n->rlen > n->rpos + scanned ? (uint8_t *)memchr(p + scanned, '\n', n->rlen - n->rpos - scanned) : NULL;
        if (nl) {
            size_t l = (size_t)(nl - p);
            n->rpos += l + 1;
            if (l > 0 && p[l - 1] == '\r') l--;
            cgr_net_err = 0;
            return cgr_str_from_buf(p, (int64_t)l);
        }
        scanned = n->rlen - n->rpos;
        if (scanned >= CGR_NET_MAXLINE) { cgr_net_err = CGR_NE_TOOLONG; return cgr_str_lit("", 0, 0); }
        int r = cgr_net_fill(n, deadline);
        if (r == CGR_NE_EOF && n->rlen > n->rpos) {
            size_t l = n->rlen - n->rpos;
            uint8_t *q = n->rbuf + n->rpos;
            n->rpos = n->rlen;
            cgr_net_err = 0;
            return cgr_str_from_buf(q, (int64_t)l);
        }
        if (r) { cgr_net_err = r; return cgr_str_lit("", 0, 0); }
    }
}

/* Everything up to the end of the connection, as text. */
static cgr_str *cgr_ext_net_sysReadAll(int64_t h) {
    cgr_netfd *n = CGR_NETFD(h);
    int64_t deadline = cgr_net_deadline_of(n);
    for (;;) {
        int r = cgr_net_fill(n, deadline);
        if (r == CGR_NE_EOF) break;
        if (r) { cgr_net_err = r; return cgr_str_lit("", 0, 0); }
    }
    cgr_str *s = cgr_str_from_buf(n->rbuf + n->rpos, (int64_t)(n->rlen - n->rpos));
    n->rpos = n->rlen;
    cgr_net_err = 0;
    return s;
}

/* Write all of b (0 or an error). Before waiting the rest is copied: b may change while other coroutines run. */
static int64_t cgr_ext_net_sysWrite(int64_t h, cgr_arr *b) {
    cgr_netfd *n = CGR_NETFD(h);
    int64_t deadline = cgr_net_deadline_of(n);
    const uint8_t *p = (const uint8_t *)b->data;
    size_t len = (size_t)b->len, off = 0;
    uint8_t *copy = NULL;
    if (n->ssl && len > 0) {      /* (the TLS layer copies what it still has to send itself) */
        size_t put = 0;
        return cgr_tls_write(n, p, len, deadline, &put);
    }
    while (off < len) {
        ssize_t k = send(n->fd, p + off, len - off, MSG_NOSIGNAL);
        if (k >= 0) { off += (size_t)k; continue; }
        if (errno == EINTR) continue;
        if (errno == EAGAIN || errno == EWOULDBLOCK) {
            if (!copy) {
                copy = (uint8_t *)malloc(len - off);
                if (!copy) cgr_panic("out of memory", 0);
                memcpy(copy, p + off, len - off);
                p = copy; len -= off; off = 0;
            }
            int r = cgr_net_wait(n, 1, deadline);
            if (r) { free(copy); return r; }
            continue;
        }
        int e = errno;
        free(copy);
        return e;
    }
    free(copy);
    return 0;
}

static void cgr_tls_shutdown(cgr_netfd *n);
static int64_t cgr_ext_net_sysCloseWrite(int64_t h) {
    cgr_tls_shutdown(CGR_NETFD(h));
    return shutdown(CGR_NETFD(h)->fd, SHUT_WR) ? errno : 0;
}

/* Close: a coroutine that waits for this socket (in this worker) wakes up with "closed". */
static int64_t cgr_ext_net_sysClose(int64_t h) {
    cgr_netfd *n = CGR_NETFD(h);
    cgr_tls_shutdown(n);
    cgr_net_forget(n);
    int r = close(n->fd) ? errno : 0;
    n->fd = -1;
    n->closed = true;
    cgr_net_wake(n, 0, false);
    cgr_net_wake(n, 1, false);
    if (!n->users) cgr_netfd_free(n);
    return r;
}

static void cgr_ext_net_sysSetTimeout(int64_t h, int64_t ms) { CGR_NETFD(h)->timeout = ms > 0 ? ms * 1000000 : 0; }

static cgr_str *cgr_net_name(int64_t h, bool peer) {
    struct sockaddr_storage ss;
    socklen_t l = sizeof ss;
    char buf[80];
    int r = peer ? getpeername(CGR_NETFD(h)->fd, (struct sockaddr *)&ss, &l) : getsockname(CGR_NETFD(h)->fd, (struct sockaddr *)&ss, &l);
    if (r) return cgr_str_lit("", 0, 0);
    cgr_net_fmt((struct sockaddr *)&ss, buf, sizeof buf, true);
    return cgr_os_cstr(buf);
}
static cgr_str *cgr_ext_net_sysLocalAddr(int64_t h) { return cgr_net_name(h, false); }
static cgr_str *cgr_ext_net_sysRemoteAddr(int64_t h) { return cgr_net_name(h, true); }

/* UDP: send one packet to addr (0 or an error). */
static int64_t cgr_ext_net_sysSendTo(int64_t h, cgr_arr *b, cgr_str *addr) {
    cgr_netfd *n = CGR_NETFD(h);
    int64_t deadline = cgr_net_deadline_of(n);
    size_t len = (size_t)b->len;
    uint8_t *copy = (uint8_t *)malloc(len ? len : 1);   /* looking up the address may wait */
    if (!copy) cgr_panic("out of memory", 0);
    memcpy(copy, b->data, len);
    char *a = cgr_net_addr(addr), *host, *port;
    if (!a) { free(copy); return CGR_NE_BADADDR; }
    struct addrinfo *res = NULL;
    int r = cgr_net_split(a, &host, &port);
    if (!r) r = cgr_net_resolve(host, port, SOCK_DGRAM, false, deadline, &res);
    free(a);
    if (r) { free(copy); return r; }
    if (n->closed) { freeaddrinfo(res); free(copy); return EBADF; }
    struct sockaddr_storage me;
    socklen_t ml = sizeof me;
    getsockname(n->fd, (struct sockaddr *)&me, &ml);
    struct addrinfo *ai = res;
    while (ai && ai->ai_family != me.ss_family) ai = ai->ai_next;
    if (!ai) { freeaddrinfo(res); free(copy); return EAFNOSUPPORT; }
    for (;;) {
        ssize_t k = sendto(n->fd, copy, len, MSG_NOSIGNAL, ai->ai_addr, ai->ai_addrlen);
        if (k >= 0) { r = 0; break; }
        if (errno == EINTR) continue;
        if (errno == EAGAIN || errno == EWOULDBLOCK) {
            if ((r = cgr_net_wait(n, 1, deadline))) break;
            continue;
        }
        r = errno;
        break;
    }
    freeaddrinfo(res);
    free(copy);
    return r;
}

/* UDP: the next packet (at most max bytes; the rest of a larger one is lost); lastFrom gives the sender. */
static cgr_arr *cgr_ext_net_sysReceive(int64_t h, int64_t max) {
    cgr_netfd *n = CGR_NETFD(h);
    int64_t deadline = cgr_net_deadline_of(n);
    if (max <= 0 || max > 65536) max = 65536;
    uint8_t *buf = (uint8_t *)malloc((size_t)max);
    if (!buf) cgr_panic("out of memory", 0);
    for (;;) {
        struct sockaddr_storage ss;
        socklen_t l = sizeof ss;
        ssize_t k = recvfrom(n->fd, buf, (size_t)max, 0, (struct sockaddr *)&ss, &l);
        if (k >= 0) {
            cgr_net_fmt((struct sockaddr *)&ss, cgr_net_from, sizeof cgr_net_from, true);
            cgr_arr *b = cgr_bytes_new((int64_t)k, 0);
            memcpy(b->data, buf, (size_t)k);
            free(buf);
            cgr_net_err = 0;
            return b;
        }
        int r = errno;
        if (r == EINTR) continue;
        if (r == EAGAIN || r == EWOULDBLOCK) {
            if (!(r = cgr_net_wait(n, 0, deadline))) continue;
        }
        free(buf);
        cgr_net_err = r;
        return cgr_bytes_new(0, 0);
    }
}
static cgr_str *cgr_ext_net_lastFrom(void) { return cgr_os_cstr(cgr_net_from); }

/* The addresses of a host name, separated by a 0 byte, without duplicates. */
static cgr_str *cgr_ext_net_sysLookup(cgr_str *host, int64_t ms) {
    char *hn = cgr_cstr(host);
    if (!hn || !hn[0]) { free(hn); cgr_net_err = CGR_NE_NOHOST; return cgr_str_lit("", 0, 0); }
    struct addrinfo *res = NULL;
    int r = cgr_net_resolve(hn, NULL, SOCK_STREAM, false, ms > 0 ? cgr_mono() + ms * 1000000 : 0, &res);
    free(hn);
    if (r) { cgr_net_err = r; return cgr_str_lit("", 0, 0); }
    size_t cap = 256, k = 0;
    char *out = (char *)malloc(cap);
    if (!out) cgr_panic("out of memory", 0);
    for (struct addrinfo *ai = res; ai; ai = ai->ai_next) {
        char ip[INET6_ADDRSTRLEN + 8];
        cgr_net_fmt(ai->ai_addr, ip, sizeof ip, false);
        size_t l = strlen(ip);
        bool dup = false;   /* already in out? */
        for (size_t i = 0; i < k; ) {
            size_t e = i;
            while (e < k && out[e]) e++;
            if (e - i == l && !memcmp(out + i, ip, l)) { dup = true; break; }
            i = e + 1;
        }
        if (dup) continue;
        while (k + l + 1 > cap) {
            cap *= 2;
            out = (char *)realloc(out, cap);
            if (!out) cgr_panic("out of memory", 0);
        }
        if (k) out[k++] = 0;
        memcpy(out + k, ip, l);
        k += l;
    }
    freeaddrinfo(res);
    cgr_str *s = cgr_str_from_buf((const uint8_t *)out, (int64_t)k);
    free(out);
    cgr_net_err = 0;
    return s;
}

static cgr_str *cgr_ext_net_errorName(int64_t e) {
    const char *n = "";
    switch (e) {
    case CGR_NE_EOF: n = "EOF"; break;
    case CGR_NE_NOHOST: n = "NOHOST"; break;
    case CGR_NE_BADADDR: n = "BADADDR"; break;
    case CGR_NE_TOOLONG: n = "TOOLONG"; break;
    case ECONNREFUSED: n = "ECONNREFUSED"; break;
    case ETIMEDOUT: n = "ETIMEDOUT"; break;
    case ECONNRESET: n = "ECONNRESET"; break;
    case EPIPE: n = "EPIPE"; break;
    case EADDRINUSE: n = "EADDRINUSE"; break;
    case EADDRNOTAVAIL: n = "EADDRNOTAVAIL"; break;
    case EHOSTUNREACH: case ENETUNREACH: n = "EHOSTUNREACH"; break;
    case EACCES: case EPERM: n = "EACCES"; break;
    case EBADF: n = "EBADF"; break;
    case EMSGSIZE: n = "EMSGSIZE"; break;
    case EALREADY: n = "EALREADY"; break;
    case EMFILE: case ENFILE: n = "EMFILE"; break;
    case EAFNOSUPPORT: n = "EAFNOSUPPORT"; break;
    }
    return cgr_os_cstr(n);
}
static cgr_str *cgr_ext_net_errorText(int64_t e) {
    if (e == CGR_NE_TLS) return cgr_os_cstr(cgr_tls_msg);
    if (e == CGR_NE_NOTLS) return cgr_os_cstr("this program was built without TLS (OpenSSL)");
    if (e >= CGR_NE_GAI) return cgr_os_cstr(gai_strerror((int)(e - CGR_NE_GAI) * (EAI_NONAME < 0 ? -1 : 1)));
    char buf[256];
    return cgr_os_cstr(strerror_r((int)e, buf, sizeof buf));
}

/* ---- running programs (os.Command.run) ----
   A thread of its own starts the program (posix_spawnp), gives it its input, collects its output and waits for it;
   meanwhile the coroutine that runs it waits on a pipe (as for a name lookup), so the worker goes on. */
#ifndef _WIN32
#include <spawn.h>
#include <sys/wait.h>
#include <sys/ioctl.h>
#include <termios.h>
extern char **environ;
typedef struct cgr_proc {
    char *name, **argv, **envp, *dir;
    uint8_t *input;
    size_t ninput;
    int err, code;
    uint8_t *buf[3];                  /* 1: stdout, 2: stderr */
    size_t len[3], cap[3];
    int fds[2];
    atomic_int refs;                  /* the thread and the waiting coroutine: the last one frees it */
} cgr_proc;

static void cgr_proc_unref(cgr_proc *p) {
    if (atomic_fetch_sub(&p->refs, 1) != 1) return;
    free(p->name); free(p->dir); free(p->input);
    for (char **a = p->argv; a && *a; a++) free(*a);
    free(p->argv);
    for (char **e = p->envp; e && *e; e++) free(*e);
    free(p->envp);
    free(p->buf[1]); free(p->buf[2]);
    if (p->fds[0] >= 0) close(p->fds[0]);
    if (p->fds[1] >= 0) close(p->fds[1]);
    free(p);
}

static void cgr_proc_append(cgr_proc *p, int k, const uint8_t *b, size_t n) {
    if (p->len[k] + n > p->cap[k]) {
        size_t c = p->cap[k] ? p->cap[k] * 2 : 4096;
        while (c < p->len[k] + n) c *= 2;
        uint8_t *nb = (uint8_t *)realloc(p->buf[k], c);
        if (!nb) { p->err = ENOMEM; return; }
        p->buf[k] = nb;
        p->cap[k] = c;
    }
    memcpy(p->buf[k] + p->len[k], b, n);
    p->len[k] += n;
}

static void *cgr_proc_thread(void *arg) {
    cgr_proc *p = (cgr_proc *)arg;
    int in[2] = { -1, -1 }, out[2] = { -1, -1 }, er[2] = { -1, -1 };
    posix_spawn_file_actions_t fa;
    bool fa_ok = false;
    pid_t pid = 0;
    if (pipe2(in, O_CLOEXEC) || pipe2(out, O_CLOEXEC) || pipe2(er, O_CLOEXEC)) { p->err = errno; goto done; }
    posix_spawn_file_actions_init(&fa);
    fa_ok = true;
    posix_spawn_file_actions_adddup2(&fa, in[0], 0);
    posix_spawn_file_actions_adddup2(&fa, out[1], 1);
    posix_spawn_file_actions_adddup2(&fa, er[1], 2);
    if (p->dir) {
#if defined(__GLIBC__) && (__GLIBC__ > 2 || (__GLIBC__ == 2 && __GLIBC_MINOR__ >= 29))
        posix_spawn_file_actions_addchdir_np(&fa, p->dir);
#else
        p->err = ENOSYS;
        goto done;
#endif
    }
    int r = posix_spawnp(&pid, p->name, &fa, NULL, p->argv, p->envp);
    if (r) { p->err = r; goto done; }
    close(in[0]); close(out[1]); close(er[1]);
    in[0] = out[1] = er[1] = -1;
    /* write the input and read both outputs at the same time (a program that writes much before it reads its input,
       or much to stderr, must not get stuck) */
    size_t off = 0;
    if (p->ninput == 0) { close(in[1]); in[1] = -1; }
    else fcntl(in[1], F_SETFL, fcntl(in[1], F_GETFL) | O_NONBLOCK);
    while (out[0] >= 0 || er[0] >= 0 || in[1] >= 0) {
        struct pollfd pf[3];
        int np = 0, who[3];
        if (in[1] >= 0) { pf[np].fd = in[1]; pf[np].events = POLLOUT; who[np++] = 0; }
        if (out[0] >= 0) { pf[np].fd = out[0]; pf[np].events = POLLIN; who[np++] = 1; }
        if (er[0] >= 0) { pf[np].fd = er[0]; pf[np].events = POLLIN; who[np++] = 2; }
        if (poll(pf, (nfds_t)np, -1) < 0) { if (errno == EINTR) continue; break; }
        for (int i = 0; i < np; i++) {
            if (!pf[i].revents) continue;
            if (who[i] == 0) {
                ssize_t k = write(in[1], p->input + off, p->ninput - off);
                if (k > 0) off += (size_t)k;
                if ((k < 0 && errno != EAGAIN && errno != EINTR) || off == p->ninput) { close(in[1]); in[1] = -1; }
            } else {
                int *fd = who[i] == 1 ? &out[0] : &er[0];
                uint8_t b[65536];
                ssize_t k = read(*fd, b, sizeof b);
                if (k > 0) cgr_proc_append(p, who[i], b, (size_t)k);
                else if (k == 0 || (errno != EAGAIN && errno != EINTR)) { close(*fd); *fd = -1; }
            }
        }
    }
    int st = 0;
    while (waitpid(pid, &st, 0) < 0 && errno == EINTR) {}
    p->code = WIFEXITED(st) ? WEXITSTATUS(st) : WIFSIGNALED(st) ? 128 + WTERMSIG(st) : 1;
done:
    if (fa_ok) posix_spawn_file_actions_destroy(&fa);
    int fds[] = { in[0], in[1], out[0], out[1], er[0], er[1] };
    for (int i = 0; i < 6; i++) if (fds[i] >= 0) close(fds[i]);
    char c = 1;
    ssize_t w = write(p->fds[1], &c, 1);
    (void)w;
    cgr_proc_unref(p);
    return NULL;
}

#else
/* Windows: CreateProcessW with the command line quoted as the C runtime of the program splits it again; a thread of
   its own writes the input and one reads stderr while this one reads stdout. */
typedef struct cgr_proc {
    char *name, **argv, **envp, *dir;
    uint8_t *input;
    size_t ninput;
    int err, code;
    uint8_t *buf[3];
    size_t len[3], cap[3];
    int fds[2];
    atomic_int refs;
} cgr_proc;
static pthread_mutex_t cgr_proc_lock = PTHREAD_MUTEX_INITIALIZER;   /* no other start inherits our pipe ends */

static void cgr_proc_unref(cgr_proc *p) {
    if (atomic_fetch_sub(&p->refs, 1) != 1) return;
    free(p->name); free(p->dir); free(p->input);
    for (char **a = p->argv; a && *a; a++) free(*a);
    free(p->argv);
    for (char **e = p->envp; e && *e; e++) free(*e);
    free(p->envp);
    free(p->buf[1]); free(p->buf[2]);
    if (p->fds[0] >= 0) close(p->fds[0]);
    if (p->fds[1] >= 0) close(p->fds[1]);
    free(p);
}

static void cgr_proc_append(cgr_proc *p, int k, const uint8_t *b, size_t n) {
    if (p->len[k] + n > p->cap[k]) {
        size_t c = p->cap[k] ? p->cap[k] * 2 : 4096;
        while (c < p->len[k] + n) c *= 2;
        uint8_t *nb = (uint8_t *)realloc(p->buf[k], c);
        if (!nb) { p->err = ENOMEM; return; }
        p->buf[k] = nb;
        p->cap[k] = c;
    }
    memcpy(p->buf[k] + p->len[k], b, n);
    p->len[k] += n;
}

/* argv as one command line (the rules of CommandLineToArgvW and the C runtime) */
static char *cgr_w_cmdline(char **argv) {
    size_t cap = 256, n = 0;
    char *s = (char *)malloc(cap);
    if (!s) return NULL;
    for (char **a = argv; *a; a++) {
        size_t l = strlen(*a);
        while (n + 2 * l + 4 > cap) { cap *= 2; s = (char *)realloc(s, cap); if (!s) return NULL; }
        if (a != argv) s[n++] = ' ';
        if (l && !strpbrk(*a, " \t\n\v\"")) { memcpy(s + n, *a, l); n += l; continue; }
        s[n++] = '"';
        for (const char *c = *a;; c++) {
            size_t bs = 0;
            while (*c == '\\') { bs++; c++; }
            if (!*c) { while (bs--) { s[n++] = '\\'; s[n++] = '\\'; } break; }
            if (*c == '"') { for (size_t i = 0; i < 2 * bs + 1; i++) s[n++] = '\\'; s[n++] = '"'; }
            else { while (bs--) s[n++] = '\\'; s[n++] = *c; }
        }
        s[n++] = '"';
    }
    s[n] = 0;
    return s;
}

typedef struct { HANDLE h; cgr_proc *p; int k; } cgr_w_pio;
static void *cgr_w_proc_writer(void *arg) {
    cgr_w_pio *io = (cgr_w_pio *)arg;
    size_t off = 0;
    while (off < io->p->ninput) {
        DWORD put = 0, want = (DWORD)(io->p->ninput - off > 1 << 20 ? 1 << 20 : io->p->ninput - off);
        if (!WriteFile(io->h, io->p->input + off, want, &put, NULL)) break;
        off += put;
    }
    CloseHandle(io->h);
    return NULL;
}
static void *cgr_w_proc_reader(void *arg) {
    cgr_w_pio *io = (cgr_w_pio *)arg;
    uint8_t b[65536];
    DWORD got;
    while (ReadFile(io->h, b, sizeof b, &got, NULL) && got > 0) cgr_proc_append(io->p, io->k, b, got);
    CloseHandle(io->h);
    return NULL;
}

static void *cgr_proc_thread(void *arg) {
    cgr_proc *p = (cgr_proc *)arg;
    HANDLE in[2] = { 0, 0 }, out[2] = { 0, 0 }, er[2] = { 0, 0 };
    SECURITY_ATTRIBUTES sa = { sizeof sa, NULL, TRUE };
    wchar_t *wcmd = NULL, *wdir = NULL, *wenv = NULL;
    char *cmd = cgr_w_cmdline(p->argv);
    wcmd = cmd ? cgr_w_wide(cmd) : NULL;
    free(cmd);
    if (!wcmd) { p->err = EINVAL; goto done; }
    if (p->dir && !(wdir = cgr_w_wide(p->dir))) { p->err = EINVAL; goto done; }
    {   /* the environment block: NAME=value\0...\0 in UTF-16 */
        size_t n = 1, k = 0;
        for (char **e = p->envp; *e; e++) n += strlen(*e) + 1;
        wenv = (wchar_t *)malloc(sizeof(wchar_t) * (n + 1));
        if (!wenv) { p->err = ENOMEM; goto done; }
        for (char **e = p->envp; *e; e++) {
            int m = MultiByteToWideChar(CP_UTF8, 0, *e, -1, wenv + k, (int)(n - k));
            if (m > 0) k += (size_t)m;
        }
        wenv[k++] = 0;
        if (k == 1) wenv[k++] = 0;
    }
    pthread_mutex_lock(&cgr_proc_lock);
    if (!CreatePipe(&in[0], &in[1], &sa, 0) || !CreatePipe(&out[0], &out[1], &sa, 0) || !CreatePipe(&er[0], &er[1], &sa, 0)) {
        p->err = cgr_w_errno(GetLastError());
        pthread_mutex_unlock(&cgr_proc_lock);
        goto done;
    }
    SetHandleInformation(in[1], HANDLE_FLAG_INHERIT, 0);   /* our ends stay here */
    SetHandleInformation(out[0], HANDLE_FLAG_INHERIT, 0);
    SetHandleInformation(er[0], HANDLE_FLAG_INHERIT, 0);
    STARTUPINFOW si;
    PROCESS_INFORMATION pi;
    memset(&si, 0, sizeof si);
    memset(&pi, 0, sizeof pi);
    si.cb = sizeof si;
    si.dwFlags = STARTF_USESTDHANDLES;
    si.hStdInput = in[0];
    si.hStdOutput = out[1];
    si.hStdError = er[1];
    BOOL ok = CreateProcessW(NULL, wcmd, NULL, NULL, TRUE, CREATE_UNICODE_ENVIRONMENT | CREATE_NO_WINDOW, wenv, wdir, &si, &pi);
    DWORD cerr = ok ? 0 : GetLastError();
    CloseHandle(in[0]); CloseHandle(out[1]); CloseHandle(er[1]);
    in[0] = out[1] = er[1] = 0;
    pthread_mutex_unlock(&cgr_proc_lock);
    if (!ok) { p->err = cgr_w_errno(cerr); goto done; }
    CloseHandle(pi.hThread);
    cgr_w_pio wio = { in[1], p, 0 }, eio = { er[0], p, 2 }, oio = { out[0], p, 1 };
    in[1] = er[0] = out[0] = 0;
    pthread_t wt, et;
    bool wok = pthread_create(&wt, NULL, cgr_w_proc_writer, &wio) == 0;
    if (!wok) CloseHandle(wio.h);
    bool eok = pthread_create(&et, NULL, cgr_w_proc_reader, &eio) == 0;
    if (!eok) CloseHandle(eio.h);
    cgr_w_proc_reader(&oio);
    if (eok) pthread_join(et, NULL);
    WaitForSingleObject(pi.hProcess, INFINITE);
    if (wok) pthread_join(wt, NULL);
    DWORD code = 1;
    GetExitCodeProcess(pi.hProcess, &code);
    p->code = (int)code;
    CloseHandle(pi.hProcess);
done:
    {
        HANDLE hs[] = { in[0], in[1], out[0], out[1], er[0], er[1] };
        for (int i = 0; i < 6; i++) if (hs[i]) CloseHandle(hs[i]);
    }
    free(wcmd); free(wdir); free(wenv);
    char c = 1;
    ssize_t w = write(p->fds[1], &c, 1);
    (void)w;
    cgr_proc_unref(p);
    return NULL;
}
/* the environment of this program as NAME=value strings (UTF-8), NULL-terminated */
static char **cgr_w_environ(void) {
    wchar_t *blk = GetEnvironmentStringsW();
    size_t n = 0;
    for (wchar_t *e = blk; e && *e; e += wcslen(e) + 1) n++;
    char **v = (char **)calloc(n + 1, sizeof(char *));
    if (!v) cgr_panic("out of memory", 0);
    size_t k = 0;
    for (wchar_t *e = blk; e && *e; e += wcslen(e) + 1)
        if (*e != L'=' && (v[k] = cgr_w_utf8(e)) != NULL) k++;   /* (=C:=C:\... are the current directories of cmd) */
    if (blk) FreeEnvironmentStringsW(blk);
    return v;
}
#define pipe2(fds, fl) pipe(fds)
#endif

#ifdef _WIN32
#define CGR_ENVCMP _strnicmp   /* names of environment variables ignore case on Windows */
#else
#define CGR_ENVCMP strncmp
#endif
/* parts of a string separated by NUL bytes, as a NULL-terminated array (with first in front, if given) */
static char **cgr_proc_list(const char *first, cgr_str *s, int64_t n, char **base) {
    size_t nb = 0;
    if (base) while (base[nb]) nb++;
    char **v = (char **)calloc((size_t)n + nb + 2, sizeof(char *));
    if (!v) cgr_panic("out of memory", 0);
    size_t k = 0;
    if (first) v[k++] = strdup(first);
    for (size_t i = 0; i < nb; i++) v[k++] = strdup(base[i]);
    const char *d = (const char *)s->data, *end = d + s->size;
    for (int64_t i = 0; i < n; i++) {
        const char *z = memchr(d, 0, (size_t)(end - d));
        if (!z) z = end;
        char *part = (char *)malloc((size_t)(z - d) + 1);
        if (!part) cgr_panic("out of memory", 0);
        memcpy(part, d, (size_t)(z - d));
        part[z - d] = 0;
        if (base) {                    /* an environment variable: replace one of the same name */
            size_t eq = strcspn(part, "=");
            for (size_t j = 0; j < k; j++)
                if (!CGR_ENVCMP(v[j], part, eq) && v[j][eq] == '=') { free(v[j]); v[j] = v[--k]; v[k] = NULL; break; }
        }
        v[k++] = part;
        d = z + 1;
    }
    return v;
}

static int64_t cgr_ext_os_sysRun(cgr_str *name, cgr_str *args, int64_t nargs, cgr_str *input, cgr_str *dir, cgr_str *env,
                                 int64_t nenv) {
    cgr_proc *p = (cgr_proc *)calloc(1, sizeof *p);
    if (!p) cgr_panic("out of memory", 0);
    p->fds[0] = p->fds[1] = -1;
    p->name = cgr_cstr(name);
    if (!p->name || !*p->name) { p->err = ENOENT; atomic_init(&p->refs, 1); return (int64_t)(intptr_t)p; }
    p->argv = cgr_proc_list(p->name, args, nargs, NULL);
#ifdef _WIN32
    char **base = cgr_w_environ();
    p->envp = cgr_proc_list(NULL, env, nenv, base);
    for (char **e = base; *e; e++) free(*e);
    free(base);
#else
    p->envp = cgr_proc_list(NULL, env, nenv, environ);
#endif
    if (dir->size) p->dir = cgr_cstr(dir);
    if (input->size) {
        p->input = (uint8_t *)malloc((size_t)input->size);
        if (!p->input) cgr_panic("out of memory", 0);
        memcpy(p->input, input->data, (size_t)input->size);
        p->ninput = (size_t)input->size;
    }
    atomic_init(&p->refs, 2);
    if (pipe2(p->fds, O_CLOEXEC)) { p->err = errno; atomic_store(&p->refs, 1); return (int64_t)(intptr_t)p; }
    cgr_netfd *n = cgr_netfd_new(p->fds[0], 3);   /* (also: SIGPIPE is ignored from now on) */
    pthread_t th;
    pthread_attr_t at;
    pthread_attr_init(&at);
    pthread_attr_setdetachstate(&at, PTHREAD_CREATE_DETACHED);
    if (pthread_create(&th, &at, cgr_proc_thread, p) != 0) {
        p->err = EAGAIN;
        atomic_store(&p->refs, 1);
    } else {
        for (;;) {
            char c;
            ssize_t k = read(p->fds[0], &c, 1);
            if (k == 1) break;
            if (k < 0 && errno == EINTR) continue;
            if (k < 0 && (errno == EAGAIN || errno == EWOULDBLOCK)) {
                if (cgr_net_wait(n, 0, 0)) break;
                continue;
            }
            break;
        }
    }
    pthread_attr_destroy(&at);
    cgr_net_forget(n);
    cgr_netfd_free(n);                 /* the pipe itself belongs to p */
    return (int64_t)(intptr_t)p;
}
static int64_t cgr_ext_os_sysProcError(int64_t h) { return ((cgr_proc *)(intptr_t)h)->err; }
static int64_t cgr_ext_os_sysProcCode(int64_t h) { return ((cgr_proc *)(intptr_t)h)->code; }
static cgr_str *cgr_ext_os_sysProcOut(int64_t h, int64_t which) {
    cgr_proc *p = (cgr_proc *)(intptr_t)h;
    return cgr_str_from_buf(p->buf[which] ? p->buf[which] : (const uint8_t *)"", (int64_t)p->len[which]);
}
static void cgr_ext_os_sysProcFree(int64_t h) { cgr_proc_unref((cgr_proc *)(intptr_t)h); }

/* ---- programs that run alongside (os.Command.start) ----
   The program's standard output and error go into one pipe, its input is empty. A thread of its own reads that pipe
   into a buffer and waits for the program; every time it adds something it writes a byte to a notify pipe, on which the
   coroutine that reads waits (the worker goes on meanwhile). When the program has ended but something it started
   keeps the output open, the thread stops reading two seconds later (as Go's WaitDelay). On Unix the program gets a
   process group of its own, so that kill can stop everything it started.
   With inherit (Command.inherit) the program gets the standard input, output and error of this program instead and
   stays in its process group (on Windows: its console), as a program started from a shell; the thread only waits.
   With terminal (Command.terminal) its standard input, output and error are a pseudo-terminal instead: the program
   runs in a session of its own with that terminal as its controlling terminal (as in a terminal window), the thread
   reads what it shows from the master side, and sysStartWrite types into it. */
typedef struct cgr_sproc {
    pthread_mutex_t mu;
    uint8_t *buf;
    size_t len, cap;
    uint8_t *ebuf;                    /* the standard error, when it is kept apart (Command.separateErrors) */
    size_t elen, ecap;
    bool pipe;                        /* the standard input is a pipe that sysStartWrite writes to */
    bool separate;                    /* the standard error goes to ebuf */
    bool done;
    int err, code;
    int64_t pid;
    bool inherit;                     /* the program has the standard input, output and error of this program */
    bool terminal;                    /* the program has a pseudo-terminal (Command.terminal) */
    int cols, rows;                   /* its size at the start */
    int fds[2];                       /* the notify pipe */
    cgr_netfd *n;                     /* fds[0], for the waiting coroutine */
    atomic_int refs;                  /* the thread and the program: the last one frees it */
#ifdef _WIN32
    HANDLE proc, rd, erd, wr;         /* the program, its output, its standard error, its input */
    void *hpc;                        /* its pseudo-console (Command.terminal; ConPTY), or NULL */
    atomic_llong lastread;            /* when output came last (cgr_mono), to close the pseudo-console after it */
    HANDLE reader, ereader;           /* the reading threads, to cancel a read that never ends */
    atomic_bool rdone, erdone;
#else
    int rd, erd;                      /* its output and its standard error (-1: none) */
    int ptm;                          /* the master side of its pseudo-terminal, for sysStartResize (-1: none) */
    cgr_netfd *wn;                    /* its input, for the coroutine that writes (NULL: none or closed) */
#endif
} cgr_sproc;

static void cgr_sproc_unref(cgr_sproc *p) {
    if (atomic_fetch_sub(&p->refs, 1) != 1) return;
    pthread_mutex_destroy(&p->mu);
    free(p->buf);
    free(p->ebuf);
    if (p->fds[1] >= 0) close(p->fds[1]);
    free(p);
}
static void cgr_sproc_notify(cgr_sproc *p) {
    char c = 1;
    ssize_t w = write(p->fds[1], &c, 1);   /* non-blocking: a full pipe already wakes the reader */
    (void)w;
}
static void cgr_sproc_append(uint8_t **buf, size_t *len, size_t *cap, const uint8_t *b, size_t n) {
    if (*len + n > *cap) {
        size_t c = *cap ? *cap * 2 : 4096;
        while (c < *len + n) c *= 2;
        uint8_t *nb = (uint8_t *)realloc(*buf, c);
        if (nb) { *buf = nb; *cap = c; }
    }
    if (*len + n <= *cap) { memcpy(*buf + *len, b, n); *len += n; }
}
static void cgr_sproc_add(cgr_sproc *p, const uint8_t *b, size_t n) {
    pthread_mutex_lock(&p->mu);
    cgr_sproc_append(&p->buf, &p->len, &p->cap, b, n);
    pthread_mutex_unlock(&p->mu);
    cgr_sproc_notify(p);
}
static void cgr_sproc_adderr(cgr_sproc *p, const uint8_t *b, size_t n) {
    pthread_mutex_lock(&p->mu);
    cgr_sproc_append(&p->ebuf, &p->elen, &p->ecap, b, n);
    pthread_mutex_unlock(&p->mu);
}
static void cgr_sproc_end(cgr_sproc *p, int code) {
    pthread_mutex_lock(&p->mu);
    p->code = code;
    p->done = true;
    pthread_mutex_unlock(&p->mu);
    cgr_sproc_notify(p);
    cgr_sproc_unref(p);
}

#ifndef _WIN32
static void *cgr_sproc_thread(void *arg) {
    cgr_sproc *p = (cgr_sproc *)arg;
    pid_t pid = (pid_t)p->pid;
    int st = 0;
    bool exited = false;
    int64_t until = 0;
    while (p->rd >= 0 || p->erd >= 0) {   /* (with inherit there is nothing to read: only wait) */
        struct pollfd pf[2] = { { .fd = p->rd, .events = POLLIN }, { .fd = p->erd, .events = POLLIN } };
        int r = poll(pf, 2, 200);   /* (poll leaves out a negative fd) */
        if (r < 0 && errno != EINTR) break;
        for (int i = 0; r > 0 && i < 2; i++) {
            int *fd = i == 0 ? &p->rd : &p->erd;
            if (*fd < 0 || !pf[i].revents) continue;
            uint8_t b[65536];
            ssize_t k = read(*fd, b, sizeof b);
            if (k > 0) {
                if (i == 0) cgr_sproc_add(p, b, (size_t)k);
                else cgr_sproc_adderr(p, b, (size_t)k);
            } else if (k == 0 || (errno != EAGAIN && errno != EINTR)) {
                close(*fd);
                *fd = -1;
            }
        }
        if (!exited) {
            if (waitpid(pid, &st, WNOHANG) == pid) { exited = true; until = cgr_mono() + 2000000000LL; }
        } else if (cgr_mono() > until) break;
    }
    if (p->rd >= 0) close(p->rd);
    if (p->erd >= 0) close(p->erd);
    if (!exited) while (waitpid(pid, &st, 0) < 0 && errno == EINTR) {}
    cgr_sproc_end(p, WIFEXITED(st) ? WEXITSTATUS(st) : WIFSIGNALED(st) ? 128 + WTERMSIG(st) : 1);
    return NULL;
}

/* starts the program with a pseudo-terminal as its standard input, output and error (Command.terminal): in a session of
   its own (POSIX_SPAWN_SETSID, which glibc applies before the file actions), in which opening the terminal makes it the
   controlling terminal (Linux). This program never opens the other side, so reading the master side ends (EIO) when
   the program and what it started have closed it. */
static int cgr_sproc_spawn_tty(cgr_sproc *p, char *name, char **argv, char **envp, char *dir) {
#if defined(__linux__) && defined(POSIX_SPAWN_SETSID)
    int m = posix_openpt(O_RDWR | O_NOCTTY | O_CLOEXEC);
    if (m < 0) return errno;
    char tty[128];
    if (grantpt(m) || unlockpt(m) || ptsname_r(m, tty, sizeof tty)) {
        int e = errno;
        close(m);
        return e;
    }
    struct winsize ws = { .ws_row = (unsigned short)p->rows, .ws_col = (unsigned short)p->cols };
    ioctl(m, TIOCSWINSZ, &ws);
    posix_spawn_file_actions_t fa;
    posix_spawnattr_t at;
    posix_spawn_file_actions_init(&fa);
    posix_spawnattr_init(&at);
    posix_spawnattr_setflags(&at, POSIX_SPAWN_SETSID);
    posix_spawn_file_actions_addopen(&fa, 0, tty, O_RDWR, 0);
    posix_spawn_file_actions_adddup2(&fa, 0, 1);
    posix_spawn_file_actions_adddup2(&fa, 0, 2);
    int r = 0;
    if (dir) {
#if defined(__GLIBC__) && (__GLIBC__ > 2 || (__GLIBC__ == 2 && __GLIBC_MINOR__ >= 29))
        posix_spawn_file_actions_addchdir_np(&fa, dir);
#else
        r = ENOSYS;
#endif
    }
    pid_t pid = 0;
    if (!r) r = posix_spawnp(&pid, name, &fa, &at, argv, envp);
    posix_spawn_file_actions_destroy(&fa);
    posix_spawnattr_destroy(&at);
    int rd = r ? -1 : fcntl(m, F_DUPFD_CLOEXEC, 0), wr = r ? -1 : fcntl(m, F_DUPFD_CLOEXEC, 0);
    if (!r && (rd < 0 || wr < 0)) r = errno;
    if (r) {
        if (rd >= 0) close(rd);
        if (wr >= 0) close(wr);
        close(m);
        if (pid > 0) {   /* (it started, but there is no way to read it: stop it) */
            kill(-pid, SIGKILL);
            while (waitpid(pid, NULL, 0) < 0 && errno == EINTR) {}
        }
        return r;
    }
    p->pid = pid;
    p->ptm = m;
    p->rd = rd;
    p->wn = cgr_netfd_new(wr, 3);   /* (this makes the master side non-blocking, also for the thread: it polls first) */
    return 0;
#else
    (void)p; (void)name; (void)argv; (void)envp; (void)dir;
    return ENOSYS;
#endif
}

/* sets the size of the pseudo-terminal of the program (Command.terminal), which gets SIGWINCH; 0, -1 when it has
   none, or an errno */
static int64_t cgr_ext_os_sysStartResize(int64_t h, int64_t cols, int64_t rows) {
    cgr_sproc *p = (cgr_sproc *)(intptr_t)h;
    if (p->ptm < 0) return -1;
    struct winsize ws = { .ws_row = (unsigned short)rows, .ws_col = (unsigned short)cols };
    return ioctl(p->ptm, TIOCSWINSZ, &ws) ? errno : 0;
}

static int cgr_sproc_spawn(cgr_sproc *p, char *name, char **argv, char **envp, char *dir) {
    int out[2] = { -1, -1 }, in[2] = { -1, -1 }, er[2] = { -1, -1 };
    p->rd = p->erd = -1;
    if (p->terminal) return cgr_sproc_spawn_tty(p, name, argv, envp, dir);
    if (!p->inherit && pipe2(out, O_CLOEXEC)) return errno;
    if (!p->inherit && ((p->pipe && pipe2(in, O_CLOEXEC)) || (p->separate && pipe2(er, O_CLOEXEC)))) {
        int e = errno;
        int fs[] = { out[0], out[1], in[0], in[1], er[0], er[1] };
        for (int i = 0; i < 6; i++) if (fs[i] >= 0) close(fs[i]);
        return e;
    }
    posix_spawn_file_actions_t fa;
    posix_spawnattr_t at;
    posix_spawn_file_actions_init(&fa);
    posix_spawnattr_init(&at);
    if (!p->inherit) {
        posix_spawnattr_setflags(&at, POSIX_SPAWN_SETPGROUP);
        posix_spawnattr_setpgroup(&at, 0);
        if (in[0] >= 0) posix_spawn_file_actions_adddup2(&fa, in[0], 0);
        else posix_spawn_file_actions_addopen(&fa, 0, "/dev/null", O_RDONLY, 0);
        posix_spawn_file_actions_adddup2(&fa, out[1], 1);
        posix_spawn_file_actions_adddup2(&fa, er[1] >= 0 ? er[1] : out[1], 2);
    } else {
        fflush(stdout);   /* (what this program wrote comes before what the other one writes) */
        fflush(stderr);
    }
    int r = 0;
    if (dir) {
#if defined(__GLIBC__) && (__GLIBC__ > 2 || (__GLIBC__ == 2 && __GLIBC_MINOR__ >= 29))
        posix_spawn_file_actions_addchdir_np(&fa, dir);
#else
        r = ENOSYS;
#endif
    }
    pid_t pid = 0;
    if (!r) r = posix_spawnp(&pid, name, &fa, &at, argv, envp);
    posix_spawn_file_actions_destroy(&fa);
    posix_spawnattr_destroy(&at);
    if (out[1] >= 0) close(out[1]);
    if (in[0] >= 0) close(in[0]);
    if (er[1] >= 0) close(er[1]);
    if (r) {
        int fs[] = { out[0], in[1], er[0] };
        for (int i = 0; i < 3; i++) if (fs[i] >= 0) close(fs[i]);
        return r;
    }
    p->pid = pid;
    p->rd = out[0];
    p->erd = er[0];
    if (in[1] >= 0) p->wn = cgr_netfd_new(in[1], 3);   /* (non-blocking: a full pipe makes the coroutine wait) */
    return 0;
}
#else
/* ConPTY (Windows 10 1809 and newer), looked up when it is needed: a program for older Windows still starts, and
   Command.terminal gives an error there. */
typedef HRESULT (WINAPI *cgr_create_pc_fn)(COORD, HANDLE, HANDLE, DWORD, void **);
typedef HRESULT (WINAPI *cgr_resize_pc_fn)(void *, COORD);
typedef void (WINAPI *cgr_close_pc_fn)(void *);
static cgr_create_pc_fn cgr_create_pc;
static cgr_resize_pc_fn cgr_resize_pc;
static cgr_close_pc_fn cgr_close_pc;
static bool cgr_conpty(void) {
    static atomic_int state;   /* 0 not looked up, 1 there, 2 missing */
    int s = atomic_load(&state);
    if (!s) {
        HMODULE k = GetModuleHandleW(L"kernel32.dll");
        cgr_create_pc = k ? (cgr_create_pc_fn)(void (*)(void))GetProcAddress(k, "CreatePseudoConsole") : NULL;
        cgr_resize_pc = k ? (cgr_resize_pc_fn)(void (*)(void))GetProcAddress(k, "ResizePseudoConsole") : NULL;
        cgr_close_pc = k ? (cgr_close_pc_fn)(void (*)(void))GetProcAddress(k, "ClosePseudoConsole") : NULL;
        s = cgr_create_pc && cgr_resize_pc && cgr_close_pc ? 1 : 2;
        atomic_store(&state, s);
    }
    return s == 1;
}
#ifndef PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE
#define PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE 0x00020016
#endif
/* whether this process ignores Ctrl+C (SetConsoleCtrlHandler(NULL, TRUE), or inherited: a process started with
   CREATE_NEW_PROCESS_GROUP and its children ignore it): bit 0 of ConsoleFlags in the process parameters of the PEB,
   which no function gives (x64: the PEB at gs:0x60, its ProcessParameters at 0x20, their ConsoleFlags at 0x18) */
static bool cgr_ignores_ctrl_c(void) {
    const char *peb = (const char *)__readgsqword(0x60);
    const char *params = peb ? *(const char *const *)(peb + 0x20) : NULL;
    return params && (*(const ULONG *)(params + 0x18) & 1);
}
static int64_t cgr_ext_os_sysStartResize(int64_t h, int64_t cols, int64_t rows) {
    cgr_sproc *p = (cgr_sproc *)(intptr_t)h;
    if (!p->hpc) return -1;
    COORD size = { (SHORT)(cols > 32767 ? 32767 : cols), (SHORT)(rows > 32767 ? 32767 : rows) };
    HRESULT r = cgr_resize_pc(p->hpc, size);
    return r == S_OK ? 0 : cgr_w_errno((DWORD)(r & 0xFFFF));
}
static void *cgr_sproc_reader(void *arg) {
    cgr_sproc *p = (cgr_sproc *)arg;
    uint8_t b[65536];
    DWORD got;
    while (ReadFile(p->rd, b, sizeof b, &got, NULL) && got > 0) {
        atomic_store(&p->lastread, cgr_mono());
        cgr_sproc_add(p, b, got);
    }
    atomic_store(&p->rdone, true);
    return NULL;
}
static void *cgr_sproc_ereader(void *arg) {
    cgr_sproc *p = (cgr_sproc *)arg;
    uint8_t b[65536];
    DWORD got;
    while (ReadFile(p->erd, b, sizeof b, &got, NULL) && got > 0) cgr_sproc_adderr(p, b, got);
    atomic_store(&p->erdone, true);
    return NULL;
}
static void *cgr_sproc_thread(void *arg) {
    cgr_sproc *p = (cgr_sproc *)arg;
    pthread_t rt, et;
    bool rok = !p->inherit && pthread_create(&rt, NULL, cgr_sproc_reader, p) == 0;
    if (rok) p->reader = pthread_gethandle(rt);
    bool eok = p->erd && pthread_create(&et, NULL, cgr_sproc_ereader, p) == 0;
    if (eok) p->ereader = pthread_gethandle(et);
    WaitForSingleObject(p->proc, INFINITE);
    DWORD code = 1;
    GetExitCodeProcess(p->proc, &code);
    CloseHandle(p->proc);
    if (p->hpc) {
        /* The output of a pseudo-console only ends when it is closed: first what the program showed last (until no
           output came for 100 ms, at most two seconds), then close it, which the reader reads to the end. */
        int64_t until = cgr_mono() + 2000000000LL;
        while (cgr_mono() < until && cgr_mono() - atomic_load(&p->lastread) < 100000000LL) Sleep(20);
        cgr_close_pc(p->hpc);
        p->hpc = NULL;
    }
    for (int i = 0; i < 200 && ((rok && !atomic_load(&p->rdone)) || (eok && !atomic_load(&p->erdone))); i++) Sleep(10);
    if (rok) {
        while (!atomic_load(&p->rdone)) { CancelSynchronousIo(p->reader); Sleep(10); }
        pthread_join(rt, NULL);
    }
    if (eok) {
        while (!atomic_load(&p->erdone)) { CancelSynchronousIo(p->ereader); Sleep(10); }
        pthread_join(et, NULL);
    }
    if (p->rd) CloseHandle(p->rd);
    if (p->erd) CloseHandle(p->erd);
    cgr_sproc_end(p, (int)code);
    return NULL;
}
static int cgr_sproc_spawn(cgr_sproc *p, char *name, char **argv, char **envp, char *dir) {
    (void)name;
    SECURITY_ATTRIBUTES sa = { sizeof sa, NULL, TRUE };
    int err = 0;
    char *cmd = cgr_w_cmdline(argv);
    wchar_t *wcmd = cmd ? cgr_w_wide(cmd) : NULL, *wdir = NULL, *wenv = NULL;
    free(cmd);
    if (!wcmd) return EINVAL;
    if (dir && !(wdir = cgr_w_wide(dir))) { free(wcmd); return EINVAL; }
    size_t n = 1, k = 0;
    for (char **e = envp; *e; e++) n += strlen(*e) + 1;
    wenv = (wchar_t *)malloc(sizeof(wchar_t) * (n + 1));
    if (!wenv) { free(wcmd); free(wdir); return ENOMEM; }
    for (char **e = envp; *e; e++) {
        int m = MultiByteToWideChar(CP_UTF8, 0, *e, -1, wenv + k, (int)(n - k));
        if (m > 0) k += (size_t)m;
    }
    wenv[k++] = 0;
    if (k == 1) wenv[k++] = 0;
    HANDLE in[2] = { 0, 0 }, out[2] = { 0, 0 }, er[2] = { 0, 0 };
    pthread_mutex_lock(&cgr_proc_lock);
    if (p->inherit) {   /* this program's standard handles (copies that the program inherits), and its console */
        fflush(stdout);
        fflush(stderr);
        HANDLE std[3] = { 0, 0, 0 };
        DWORD ids[3] = { STD_INPUT_HANDLE, STD_OUTPUT_HANDLE, STD_ERROR_HANDLE };
        for (int i = 0; i < 3; i++) {
            HANDLE h = GetStdHandle(ids[i]);
            if (h && h != INVALID_HANDLE_VALUE)
                DuplicateHandle(GetCurrentProcess(), h, GetCurrentProcess(), &std[i], 0, TRUE, DUPLICATE_SAME_ACCESS);
        }
        STARTUPINFOW si;
        PROCESS_INFORMATION pi;
        memset(&si, 0, sizeof si);
        memset(&pi, 0, sizeof pi);
        si.cb = sizeof si;
        si.dwFlags = STARTF_USESTDHANDLES;
        si.hStdInput = std[0];
        si.hStdOutput = std[1];
        si.hStdError = std[2];
        if (CreateProcessW(NULL, wcmd, NULL, NULL, TRUE, CREATE_UNICODE_ENVIRONMENT, wenv, wdir, &si, &pi)) {
            CloseHandle(pi.hThread);
            p->proc = pi.hProcess;
            p->pid = (int64_t)pi.dwProcessId;
        } else err = cgr_w_errno(GetLastError());
        for (int i = 0; i < 3; i++) if (std[i]) CloseHandle(std[i]);
    } else if (p->terminal) {   /* a pseudo-console (ConPTY): it has the pipes, the program only the console */
        SECURITY_ATTRIBUTES own = { sizeof own, NULL, FALSE };
        void *hpc = NULL;
        LPPROC_THREAD_ATTRIBUTE_LIST attrs = NULL;
        SIZE_T size = 0;
        COORD wh = { (SHORT)(p->cols > 32767 ? 32767 : p->cols), (SHORT)(p->rows > 32767 ? 32767 : p->rows) };
        if (!cgr_conpty()) err = ENOSYS;
        else if (!CreatePipe(&in[0], &in[1], &own, 0) || !CreatePipe(&out[0], &out[1], &own, 0)) err = cgr_w_errno(GetLastError());
        else if (cgr_create_pc(wh, in[0], out[1], 0, &hpc) != S_OK) err = EIO;
        else {
            InitializeProcThreadAttributeList(NULL, 1, 0, &size);
            attrs = (LPPROC_THREAD_ATTRIBUTE_LIST)malloc(size);
            if (!attrs || !InitializeProcThreadAttributeList(attrs, 1, 0, &size) ||
                !UpdateProcThreadAttribute(attrs, 0, PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, hpc, sizeof hpc, NULL, NULL)) {
                err = attrs ? cgr_w_errno(GetLastError()) : ENOMEM;
            } else {
                STARTUPINFOEXW si;
                PROCESS_INFORMATION pi;
                memset(&si, 0, sizeof si);
                memset(&pi, 0, sizeof pi);
                si.StartupInfo.cb = sizeof si;
                /* (invalid standard handles: else a program can take those of this program instead of the console) */
                si.StartupInfo.dwFlags = STARTF_USESTDHANDLES;
                si.StartupInfo.hStdInput = si.StartupInfo.hStdOutput = si.StartupInfo.hStdError = INVALID_HANDLE_VALUE;
                si.lpAttributeList = attrs;
                /* A program inherits ignoring Ctrl+C; in a terminal, Ctrl+C typed should reach it (cgr_proc_lock is
                   held: no other program starts meanwhile). */
                bool ignored = cgr_ignores_ctrl_c() && SetConsoleCtrlHandler(NULL, FALSE);
                BOOL made = CreateProcessW(NULL, wcmd, NULL, NULL, FALSE, CREATE_UNICODE_ENVIRONMENT | EXTENDED_STARTUPINFO_PRESENT,
                                           wenv, wdir, &si.StartupInfo, &pi);
                DWORD made_err = made ? 0 : GetLastError();
                if (ignored) SetConsoleCtrlHandler(NULL, TRUE);
                if (made) {
                    CloseHandle(pi.hThread);
                    p->proc = pi.hProcess;
                    p->pid = (int64_t)pi.dwProcessId;
                    p->hpc = hpc;
                    hpc = NULL;
                    p->rd = out[0];
                    out[0] = 0;
                    p->wr = in[1];
                    in[1] = 0;
                    atomic_store(&p->lastread, cgr_mono());
                } else err = cgr_w_errno(made_err);
            }
            if (attrs) {
                DeleteProcThreadAttributeList(attrs);
                free(attrs);
            }
        }
        if (hpc) cgr_close_pc(hpc);
    } else if (!CreatePipe(&in[0], &in[1], &sa, 0) || !CreatePipe(&out[0], &out[1], &sa, 0) ||
               (p->separate && !CreatePipe(&er[0], &er[1], &sa, 0))) {
        err = cgr_w_errno(GetLastError());
    } else {
        SetHandleInformation(in[1], HANDLE_FLAG_INHERIT, 0);
        SetHandleInformation(out[0], HANDLE_FLAG_INHERIT, 0);
        if (er[0]) SetHandleInformation(er[0], HANDLE_FLAG_INHERIT, 0);
        STARTUPINFOW si;
        PROCESS_INFORMATION pi;
        memset(&si, 0, sizeof si);
        memset(&pi, 0, sizeof pi);
        si.cb = sizeof si;
        si.dwFlags = STARTF_USESTDHANDLES;
        si.hStdInput = in[0];
        si.hStdOutput = out[1];
        si.hStdError = er[1] ? er[1] : out[1];
        if (CreateProcessW(NULL, wcmd, NULL, NULL, TRUE, CREATE_UNICODE_ENVIRONMENT | CREATE_NO_WINDOW, wenv, wdir, &si, &pi)) {
            CloseHandle(pi.hThread);
            p->proc = pi.hProcess;
            p->pid = (int64_t)pi.dwProcessId;
            p->rd = out[0];
            out[0] = 0;
            p->erd = er[0];
            er[0] = 0;
            if (p->pipe) { p->wr = in[1]; in[1] = 0; }   /* (else the input ends at once: closed below) */
        } else err = cgr_w_errno(GetLastError());
    }
    HANDLE hs[] = { in[0], in[1], out[0], out[1], er[0], er[1] };
    for (int i = 0; i < 6; i++) if (hs[i]) CloseHandle(hs[i]);
    pthread_mutex_unlock(&cgr_proc_lock);
    free(wcmd); free(wdir); free(wenv);
    return err;
}
#endif

/* starts the program; the handle, also when it failed (sysProcStartError tells) */
static int64_t cgr_ext_os_sysStart(cgr_str *name, cgr_str *args, int64_t nargs, cgr_str *dir, cgr_str *env, int64_t nenv,
                                   cgr_str *unset, int64_t nunset, bool inherit, bool pipe, bool separate, bool terminal,
                                   int64_t cols, int64_t rows) {
    cgr_sproc *p = (cgr_sproc *)calloc(1, sizeof *p);
    if (!p) cgr_panic("out of memory", 0);
    p->terminal = terminal && !inherit;
    p->inherit = inherit;
    p->pipe = (pipe || p->terminal) && !inherit;
    p->separate = separate && !inherit && !p->terminal;
    p->cols = cols > 0 && cols < 65536 ? (int)cols : 80;
    p->rows = rows > 0 && rows < 65536 ? (int)rows : 24;
#ifndef _WIN32
    p->rd = p->erd = p->ptm = -1;
#endif
    pthread_mutex_init(&p->mu, NULL);
    p->fds[0] = p->fds[1] = -1;
    atomic_init(&p->refs, 1);
    char *cname = cgr_cstr(name);
    if (!cname || !*cname) { free(cname); p->err = ENOENT; p->done = true; return (int64_t)(intptr_t)p; }
    char **argv = cgr_proc_list(cname, args, nargs, NULL);
#ifdef _WIN32
    char **base = cgr_w_environ();
#else
    char **base = environ;
#endif
    char **envp = cgr_proc_list(NULL, env, nenv, base);
#ifdef _WIN32
    for (char **e = base; *e; e++) free(*e);
    free(base);
#endif
    {   /* leave out the variables of unset (NUL-separated names) */
        const char *d = (const char *)unset->data, *end = d + unset->size;
        for (int64_t i = 0; i < nunset; i++) {
            const char *z = memchr(d, 0, (size_t)(end - d));
            if (!z) z = end;
            size_t l = (size_t)(z - d);
            for (char **e = envp; *e;) {
                if (l && !CGR_ENVCMP(*e, d, l) && (*e)[l] == '=') {
                    free(*e);
                    char **m = e;
                    while ((m[0] = m[1]) != NULL) m++;
                } else e++;
            }
            d = z + 1;
        }
    }
    char *cdir = dir->size ? cgr_cstr(dir) : NULL;
    p->err = cgr_sproc_spawn(p, cname, argv, envp, cdir);
    free(cname); free(cdir);
    for (char **a = argv; *a; a++) free(*a);
    free(argv);
    for (char **e = envp; *e; e++) free(*e);
    free(envp);
    if (p->err) { p->done = true; return (int64_t)(intptr_t)p; }
    if (pipe2(p->fds, O_CLOEXEC)) {
        p->err = errno;                       /* (the program runs; this is very unlikely) */
        p->done = true;
        return (int64_t)(intptr_t)p;
    }
#ifndef _WIN32
    fcntl(p->fds[1], F_SETFL, fcntl(p->fds[1], F_GETFL) | O_NONBLOCK);
#endif
    p->n = cgr_netfd_new(p->fds[0], 3);
    atomic_store(&p->refs, 2);
    pthread_t th;
    pthread_attr_t at;
    pthread_attr_init(&at);
    pthread_attr_setdetachstate(&at, PTHREAD_CREATE_DETACHED);
    if (pthread_create(&th, &at, cgr_sproc_thread, p) != 0) {
        atomic_store(&p->refs, 1);
        p->err = EAGAIN;
        p->done = true;
    }
    pthread_attr_destroy(&at);
    return (int64_t)(intptr_t)p;
}
static bool cgr_ext_os_sysExecutable(cgr_str *path) {
#ifdef _WIN32
    (void)path;
    return true;
#else
    char *c = cgr_cstr(path);
    bool ok = c && access(c, X_OK) == 0;
    free(c);
    return ok;
#endif
}
static int64_t cgr_ext_os_sysStartError(int64_t h) { return ((cgr_sproc *)(intptr_t)h)->err; }
static int64_t cgr_ext_os_sysStartPid(int64_t h) { return ((cgr_sproc *)(intptr_t)h)->pid; }

/* The number of bytes of b[0..n) up to the end of its last whole UTF-8 character: a character that the program has
   only partly written yet (its first bytes at the end of b) is left out, so that it is not turned into U+FFFD
   characters when the output is made into a string a piece at a time. Bytes that cannot start or continue a character
   are counted (they become U+FFFD anyway). */
static size_t cgr_utf8_whole(const uint8_t *b, size_t n) {
    size_t i = n, back = 0;
    while (i > 0 && back < 3 && (b[i - 1] & 0xC0) == 0x80) { i--; back++; }   /* continuation bytes at the end */
    if (i == 0) return n;
    uint8_t c = b[i - 1];
    size_t need = c >= 0xF0 && c <= 0xF4 ? 4 : c >= 0xE0 && c < 0xF0 ? 3 : c >= 0xC2 && c < 0xE0 ? 2 : 1;
    return need > back + 1 ? i - 1 : n;   /* the character that starts at i - 1 has not come in completely */
}
/* takes the first k bytes of *buf (of *len) as a string, and moves the rest to the front */
static cgr_str *cgr_sproc_take(uint8_t *buf, size_t *len, size_t k) {
    cgr_str *s = cgr_str_from_buf(buf ? buf : (const uint8_t *)"", (int64_t)k);
    if (k < *len) memmove(buf, buf + k, *len - k);
    *len -= k;
    return s;
}

/* waits until there is output or the program has ended; with take, gives (and removes) the output so far: up to the
   last whole character while the program runs (the rest comes with the next output), everything at the end */
static cgr_str *cgr_ext_os_sysStartRead(int64_t h, bool take) {
    cgr_sproc *p = (cgr_sproc *)(intptr_t)h;
    for (;;) {
        pthread_mutex_lock(&p->mu);
        size_t whole = p->done ? p->len : cgr_utf8_whole(p->buf, p->len);
        if ((take && whole) || p->done) {
            cgr_str *s = take ? cgr_sproc_take(p->buf, &p->len, whole) : cgr_str_from_buf((const uint8_t *)"", 0);
            pthread_mutex_unlock(&p->mu);
            return s;
        }
        pthread_mutex_unlock(&p->mu);
        if (!p->n) return cgr_str_from_buf((const uint8_t *)"", 0);
        char b[256];
        ssize_t k = read(p->fds[0], b, sizeof b);
        if (k > 0) continue;
        if (k < 0 && errno == EINTR) continue;
        if (k < 0 && (errno == EAGAIN || errno == EWOULDBLOCK)) {
            if (cgr_net_wait(p->n, 0, 0)) return cgr_str_from_buf((const uint8_t *)"", 0);
            continue;
        }
        return cgr_str_from_buf((const uint8_t *)"", 0);
    }
}
static bool cgr_ext_os_sysStartDone(int64_t h) {
    cgr_sproc *p = (cgr_sproc *)(intptr_t)h;
    pthread_mutex_lock(&p->mu);
    bool d = p->done && p->len == 0;
    pthread_mutex_unlock(&p->mu);
    return d;
}
static int64_t cgr_ext_os_sysStartCode(int64_t h) { return ((cgr_sproc *)(intptr_t)h)->code; }

/* writes s to the input of the program (Command.pipe); 0, -1 when the input is not a pipe or was closed, -2 when the
   program no longer reads it (a broken pipe), or another errno. On Unix the coroutine waits while the pipe is full (the others
   go on); on Windows the write waits until the program has taken it. */
static int64_t cgr_ext_os_sysStartWrite(int64_t h, cgr_str *s) {
    cgr_sproc *p = (cgr_sproc *)(intptr_t)h;
    const uint8_t *d = s->data;
    size_t left = (size_t)s->size;
#ifdef _WIN32
    if (!p->wr) return -1;
    while (left) {
        DWORD put = 0;
        if (!WriteFile(p->wr, d, left > 0x40000000 ? 0x40000000 : (DWORD)left, &put, NULL)) {
            DWORD e = GetLastError();
            return e == ERROR_BROKEN_PIPE || e == ERROR_NO_DATA ? -2 : cgr_w_errno(e);
        }
        d += put;
        left -= put;
    }
#else
    if (!p->wn) return -1;
    while (left) {
        ssize_t k = write(p->wn->fd, d, left);
        if (k > 0) { d += k; left -= (size_t)k; continue; }
        if (k < 0 && errno == EINTR) continue;
        if (k < 0 && (errno == EAGAIN || errno == EWOULDBLOCK)) {
            cgr_netfd *n = p->wn;
            int e = cgr_net_wait(n, 1, 0);   /* (EBADF: closeInput closed it meanwhile, and p->wn is NULL) */
            if (e == EBADF) return -1;
            if (e) return e;
            if (!p->wn) return -1;
            continue;
        }
        return k < 0 ? (errno == EPIPE ? -2 : errno) : EIO;
    }
#endif
    return 0;
}
/* closes the input of the program: it reads the end of its input */
static void cgr_ext_os_sysStartCloseInput(int64_t h) {
    cgr_sproc *p = (cgr_sproc *)(intptr_t)h;
#ifdef _WIN32
    if (p->wr) { CloseHandle(p->wr); p->wr = 0; }
#else
    cgr_netfd *n = p->wn;
    if (!n) return;
    p->wn = NULL;
    cgr_net_forget(n);   /* as net's close: a coroutine that waits in sysStartWrite wakes up with EBADF */
    close(n->fd);
    n->fd = -1;
    n->closed = true;
    cgr_net_wake(n, 0, false);
    cgr_net_wake(n, 1, false);
    if (!n->users) cgr_netfd_free(n);
#endif
}
/* gives (and removes) what the program wrote to its standard error so far, without waiting (Command.separateErrors):
   up to the last whole character while it runs, everything at the end */
static cgr_str *cgr_ext_os_sysStartErrors(int64_t h) {
    cgr_sproc *p = (cgr_sproc *)(intptr_t)h;
    pthread_mutex_lock(&p->mu);
    cgr_str *s = cgr_sproc_take(p->ebuf, &p->elen, p->done ? p->elen : cgr_utf8_whole(p->ebuf, p->elen));
    pthread_mutex_unlock(&p->mu);
    return s;
}
/* releases the handle (after the end) */
static void cgr_ext_os_sysStartFree(int64_t h) {
    cgr_sproc *p = (cgr_sproc *)(intptr_t)h;
    cgr_ext_os_sysStartCloseInput(h);
#ifndef _WIN32
    if (p->ptm >= 0) { close(p->ptm); p->ptm = -1; }
#endif
    if (p->n) {
        cgr_net_forget(p->n);
        cgr_netfd_free(p->n);
        p->n = NULL;
        close(p->fds[0]);
        p->fds[0] = -1;
    }
    cgr_sproc_unref(p);
}
/* Unix: SIGTERM to the process group pid (without group: to the program pid alone), and three seconds later SIGKILL (no
   effect when it is gone); 0 or an errno */
#ifndef _WIN32
static void *cgr_killer(void *arg) {
    struct timespec ts = { 3, 0 };
    while (nanosleep(&ts, &ts) && errno == EINTR) {}
    kill(-(pid_t)(intptr_t)arg, SIGKILL);
    return NULL;
}
#endif
/* os.stopSignals: from sysCatchStop on, Ctrl+C and the requests to end the program no longer end it; the handler
   only notes the last one (1: interrupt, 2: terminate), which sysTakeStop takes (a coroutine of os asks every 50 ms).
   Unix: SIGINT and SIGTERM. Windows: Ctrl+C and Ctrl+Break are interrupts; closing the console window, logging off
   and shutting down are terminate, and for those the handler does not return (Windows would end the program right
   after it): the program ends itself, or Windows ends it after a few seconds. */
static atomic_int cgr_stop_sig;
#ifdef _WIN32
static BOOL WINAPI cgr_stop_handler(DWORD ev) {
    if (ev == CTRL_C_EVENT || ev == CTRL_BREAK_EVENT) {
        atomic_store(&cgr_stop_sig, 1);
        return TRUE;
    }
    atomic_store(&cgr_stop_sig, 2);
    for (;;) Sleep(1000);
}
#else
static void cgr_stop_handler(int sig) { atomic_store(&cgr_stop_sig, sig == SIGINT ? 1 : 2); }
#endif
static void cgr_ext_os_sysCatchStop(void) {
#ifdef _WIN32
    SetConsoleCtrlHandler(cgr_stop_handler, TRUE);
#else
    struct sigaction sa;
    memset(&sa, 0, sizeof sa);
    sa.sa_handler = cgr_stop_handler;
    sigemptyset(&sa.sa_mask);
    sa.sa_flags = SA_RESTART;
    sigaction(SIGINT, &sa, NULL);
    sigaction(SIGTERM, &sa, NULL);
#endif
}
static int64_t cgr_ext_os_sysTakeStop(void) { return atomic_exchange(&cgr_stop_sig, 0); }

static int64_t cgr_ext_os_sysKillGroup(int64_t pid, bool group) {
#ifdef _WIN32
    (void)pid; (void)group;
    return ENOSYS;
#else
    if (pid <= 0) return EINVAL;
    if (!group) pid = -pid;   /* (only the program: cgr_killer sends SIGKILL to -pid) */
    if (kill(-(pid_t)pid, SIGTERM)) return errno;
    pthread_t th;
    pthread_attr_t at;
    pthread_attr_init(&at);
    pthread_attr_setdetachstate(&at, PTHREAD_CREATE_DETACHED);
    pthread_create(&th, &at, cgr_killer, (void *)(intptr_t)pid);
    pthread_attr_destroy(&at);
    return 0;
#endif
}

/* ---- TLS (net.dialTLS, net.listenTLS, https) with OpenSSL ----
   A TLS connection is an ordinary cgr_netfd with an SSL on its non-blocking socket. Reading and writing go through
   SSL_read/SSL_write; when OpenSSL needs the socket (SSL_ERROR_WANT_READ/WRITE, also during the handshake) the
   coroutine waits for it like any other, so a TLS connection does not stop the worker either. The client checks the
   certificate of the server (the system's trusted certificates, or caFile) and its name. The code is only compiled
   (and libssl/libcrypto only linked) when the program uses TLS: the compiler then defines CGR_OPENSSL. */
#ifdef CGR_OPENSSL
#ifdef _WIN32
#include <wincrypt.h>
#endif
#include <openssl/ssl.h>
#include <openssl/err.h>
#include <openssl/x509v3.h>

/* errno after a failed socket call inside OpenSSL */
static int cgr_tls_syserr(void) {
#ifdef _WIN32
    int w = WSAGetLastError();
    return w ? cgr_w_errno((DWORD)w) : 0;
#else
    return errno;
#endif
}

#ifdef _WIN32
/* Windows keeps the trusted certificates in its own store (ROOT), not in files: copy them into the context */
static int cgr_tls_winroots(SSL_CTX *ctx) {
    HCERTSTORE st = CertOpenSystemStoreW(0, L"ROOT");
    if (!st) return 0;
    X509_STORE *xs = SSL_CTX_get_cert_store(ctx);
    int n = 0;
    PCCERT_CONTEXT c = NULL;
    while ((c = CertEnumCertificatesInStore(st, c)) != NULL) {
        const unsigned char *p = c->pbCertEncoded;
        X509 *x = d2i_X509(NULL, &p, (long)c->cbCertEncoded);
        if (x) {
            if (X509_STORE_add_cert(xs, x)) n++;
            X509_free(x);
        }
    }
    CertCloseStore(st, 0);
    return n > 0;
}
#define SSL_CTX_set_default_verify_paths(ctx) cgr_tls_winroots(ctx)
#endif

static void cgr_tls_error(const char *what) {
    unsigned long e = ERR_get_error();
    char buf[200] = "";
    if (e) ERR_error_string_n(e, buf, sizeof buf);
    ERR_clear_error();
    snprintf(cgr_tls_msg, sizeof cgr_tls_msg, "%s%s%s", what, *buf ? ": " : "", buf);
}

/* Wait for what OpenSSL needs after a call that returned k: 0 (go on), CGR_NE_EOF, or an error. */
static int cgr_tls_need(cgr_netfd *n, int k, int64_t deadline, const char *what) {
    int e = SSL_get_error((SSL *)n->ssl, k);
    switch (e) {
    case SSL_ERROR_WANT_READ: return cgr_net_wait(n, 0, deadline);
    case SSL_ERROR_WANT_WRITE: return cgr_net_wait(n, 1, deadline);
    case SSL_ERROR_ZERO_RETURN: ERR_clear_error(); return CGR_NE_EOF;
    case SSL_ERROR_SYSCALL:
        {
            int r = cgr_tls_syserr();
            if (r && r != EAGAIN && r != EWOULDBLOCK) { ERR_clear_error(); return r; }
        }
        ERR_clear_error();
        return CGR_NE_EOF;     /* the other side closed without a TLS close_notify */
    }
#ifdef SSL_R_UNEXPECTED_EOF_WHILE_READING
    /* OpenSSL 3: the other side closed without a close_notify */
    if (e == SSL_ERROR_SSL && ERR_GET_REASON(ERR_peek_error()) == SSL_R_UNEXPECTED_EOF_WHILE_READING) { ERR_clear_error(); return CGR_NE_EOF; }
#endif
    long v = SSL_get_verify_result((SSL *)n->ssl);
    if (v != X509_V_OK && !SSL_is_init_finished((SSL *)n->ssl)) {   /* (a rejected certificate only matters in the handshake) */
        ERR_clear_error();
        snprintf(cgr_tls_msg, sizeof cgr_tls_msg, "%s: the certificate is not accepted: %s", what, X509_verify_cert_error_string(v));
    } else {
        cgr_tls_error(what);
    }
    return CGR_NE_TLS;
}

static int cgr_tls_read(cgr_netfd *n, uint8_t *buf, size_t len, int64_t deadline, size_t *got) {
    for (;;) {
        int k = SSL_read((SSL *)n->ssl, buf, len > INT32_MAX ? INT32_MAX : (int)len);
        if (k > 0) { *got = (size_t)k; return 0; }
        int r = cgr_tls_need(n, k, deadline, "TLS");
        if (r) return r;
    }
}

static int cgr_tls_write(cgr_netfd *n, const uint8_t *p, size_t len, int64_t deadline, size_t *put) {
    uint8_t *copy = NULL;          /* before a wait: a copy (the array may change while others run) */
    size_t off = 0;
    while (off < len) {
        size_t chunk = len - off > (1 << 30) ? (1 << 30) : len - off;
        int k = SSL_write((SSL *)n->ssl, p + off, (int)chunk);
        if (k > 0) { off += (size_t)k; continue; }
        if (!copy) {
            copy = (uint8_t *)malloc(len - off);
            if (!copy) cgr_panic("out of memory", 0);
            memcpy(copy, p + off, len - off);
            p = copy; len -= off; off = 0;
        }
        int r = cgr_tls_need(n, k, deadline, "TLS");
        if (r) { free(copy); return r == CGR_NE_EOF ? EPIPE : r; }
    }
    free(copy);
    *put = off;
    return 0;
}

static SSL_CTX *cgr_tls_client_ctx(const char *ca, bool insecure, int *err) {
    SSL_CTX *ctx = SSL_CTX_new(TLS_client_method());
    if (!ctx) { cgr_tls_error("TLS"); *err = CGR_NE_TLS; return NULL; }
    SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
    SSL_CTX_set_mode(ctx, SSL_MODE_ENABLE_PARTIAL_WRITE | SSL_MODE_ACCEPT_MOVING_WRITE_BUFFER);
    if (insecure) SSL_CTX_set_verify(ctx, SSL_VERIFY_NONE, NULL);
    else {
        SSL_CTX_set_verify(ctx, SSL_VERIFY_PEER, NULL);
        int ok = ca && *ca ? SSL_CTX_load_verify_locations(ctx, ca, NULL) : SSL_CTX_set_default_verify_paths(ctx);
        if (!ok) {
            cgr_tls_error(ca && *ca ? "cannot load the trusted certificates" : "cannot load the system's trusted certificates");
            SSL_CTX_free(ctx);
            *err = CGR_NE_TLS;
            return NULL;
        }
    }
    return ctx;
}

/* Make connection h a TLS client connection and do the handshake: 0 or an error. */
static int64_t cgr_ext_net_sysTLSClient(int64_t h, cgr_str *server, cgr_str *ca, bool insecure, int64_t ms) {
    cgr_netfd *n = CGR_NETFD(h);
    int64_t deadline = ms > 0 ? cgr_mono() + ms * 1000000 : cgr_net_deadline_of(n);
    char *name = cgr_cstr(server), *caf = cgr_cstr(ca);
    int err = 0;
    SSL_CTX *ctx = cgr_tls_client_ctx(caf, insecure, &err);
    free(caf);
    if (!ctx) { free(name); return err; }
    SSL *s = SSL_new(ctx);
    SSL_CTX_free(ctx);             /* the SSL holds it */
    if (!s) { free(name); cgr_tls_error("TLS"); return CGR_NE_TLS; }
    SSL_set_fd(s, n->fd);
    if (name && *name) {
        SSL_set_tlsext_host_name(s, name);         /* SNI */
        if (!insecure) {
            SSL_set_hostflags(s, X509_CHECK_FLAG_NO_PARTIAL_WILDCARDS);
            if (!SSL_set1_host(s, name)) { free(name); SSL_free(s); cgr_tls_error("TLS"); return CGR_NE_TLS; }
        }
    }
    free(name);
    SSL_set_connect_state(s);
    n->ssl = s;
    for (;;) {
        int k = SSL_do_handshake(s);
        if (k == 1) return 0;
        int r = cgr_tls_need(n, k, deadline, "TLS handshake");
        if (r) return r == CGR_NE_EOF ? ECONNRESET : r;
    }
}

/* Make listener h a TLS listener with this certificate (chain) and key (PEM files): 0 or an error. */
static int64_t cgr_ext_net_sysTLSServer(int64_t h, cgr_str *cert, cgr_str *key) {
    cgr_netfd *n = CGR_NETFD(h);
    char *c = cgr_cstr(cert), *k = cgr_cstr(key);
    SSL_CTX *ctx = SSL_CTX_new(TLS_server_method());
    int r = 0;
    if (!ctx) { cgr_tls_error("TLS"); r = CGR_NE_TLS; }
    else {
        SSL_CTX_set_min_proto_version(ctx, TLS1_2_VERSION);
        SSL_CTX_set_mode(ctx, SSL_MODE_ENABLE_PARTIAL_WRITE | SSL_MODE_ACCEPT_MOVING_WRITE_BUFFER);
        if (SSL_CTX_use_certificate_chain_file(ctx, c ? c : "") != 1) { cgr_tls_error("cannot load the certificate"); r = CGR_NE_TLS; }
        else if (SSL_CTX_use_PrivateKey_file(ctx, k ? k : "", SSL_FILETYPE_PEM) != 1) { cgr_tls_error("cannot load the key"); r = CGR_NE_TLS; }
        else if (SSL_CTX_check_private_key(ctx) != 1) { cgr_tls_error("the key does not belong to the certificate"); r = CGR_NE_TLS; }
        if (r) SSL_CTX_free(ctx);
        else n->sslctx = ctx;
    }
    free(c);
    free(k);
    return r;
}

/* A connection of a TLS listener: the handshake happens with the first read or write (in the coroutine that
   handles the connection, not in the one that accepts). */
static int cgr_tls_accept(cgr_netfd *c, void *ctx) {
    SSL *s = SSL_new((SSL_CTX *)ctx);
    if (!s) { cgr_tls_error("TLS"); return CGR_NE_TLS; }
    SSL_set_fd(s, c->fd);
    SSL_set_accept_state(s);
    c->ssl = s;
    return 0;
}

/* close_notify, once, without waiting for the answer. */
static void cgr_tls_shutdown(cgr_netfd *n) {
    if (n->ssl && SSL_is_init_finished((SSL *)n->ssl) && !(SSL_get_shutdown((SSL *)n->ssl) & SSL_SENT_SHUTDOWN))
        SSL_shutdown((SSL *)n->ssl);
    ERR_clear_error();
}

static void cgr_tls_free(cgr_netfd *n) {
    if (n->ssl) SSL_free((SSL *)n->ssl);
    if (n->sslctx) SSL_CTX_free((SSL_CTX *)n->sslctx);
    n->ssl = n->sslctx = NULL;
}
#endif
static bool cgr_ext_net_sysIsTLS(int64_t h) { return CGR_NETFD(h)->ssl != NULL; }
#ifndef CGR_OPENSSL
static int cgr_tls_read(cgr_netfd *n, uint8_t *b, size_t l, int64_t d, size_t *g) { (void)n; (void)b; (void)l; (void)d; (void)g; return CGR_NE_NOTLS; }
static int cgr_tls_write(cgr_netfd *n, const uint8_t *p, size_t l, int64_t d, size_t *g) { (void)n; (void)p; (void)l; (void)d; (void)g; return CGR_NE_NOTLS; }
static int cgr_tls_accept(cgr_netfd *c, void *ctx) { (void)c; (void)ctx; return CGR_NE_NOTLS; }
static void cgr_tls_shutdown(cgr_netfd *n) { (void)n; }
static void cgr_tls_free(cgr_netfd *n) { (void)n; }
#endif

/* ---- crypto (AES-256-GCM, Ed25519, scrypt) with OpenSSL's libcrypto; compiled only when the program uses it ---- */
#ifdef CGR_OPENSSL
#include <openssl/evp.h>
#include <openssl/crypto.h>
static CGR_TLS char cgr_crypto_err[160];
static void cgr_crypto_fail(const char *what) {
    snprintf(cgr_crypto_err, sizeof cgr_crypto_err, "%s", what);
}
static cgr_str *cgr_ext_crypto_sysError(void) { return cgr_os_cstr(cgr_crypto_err); }

/* AES-256-GCM: the result is nonce (12) + ciphertext + tag (16) */
static cgr_arr *cgr_ext_crypto_sysSeal(cgr_arr *key, cgr_arr *nonce, cgr_arr *plain, cgr_arr *ad) {
    cgr_crypto_err[0] = 0;
    cgr_arr *out = cgr_bytes_new(12 + plain->len + 16, 0);
    uint8_t *o = (uint8_t *)out->data;
    memcpy(o, nonce->data, 12);
    EVP_CIPHER_CTX *x = EVP_CIPHER_CTX_new();
    int n = 0, ok = x && EVP_EncryptInit_ex(x, EVP_aes_256_gcm(), NULL, NULL, NULL) &&
        EVP_CIPHER_CTX_ctrl(x, EVP_CTRL_GCM_SET_IVLEN, 12, NULL) &&
        EVP_EncryptInit_ex(x, NULL, NULL, (const uint8_t *)key->data, (const uint8_t *)nonce->data) &&
        (ad->len == 0 || EVP_EncryptUpdate(x, NULL, &n, (const uint8_t *)ad->data, (int)ad->len)) &&
        (plain->len == 0 || EVP_EncryptUpdate(x, o + 12, &n, (const uint8_t *)plain->data, (int)plain->len)) &&
        EVP_EncryptFinal_ex(x, o + 12 + plain->len, &n) &&
        EVP_CIPHER_CTX_ctrl(x, EVP_CTRL_GCM_GET_TAG, 16, o + 12 + plain->len);
    if (x) EVP_CIPHER_CTX_free(x);
    if (!ok) cgr_crypto_fail("crypto.seal: encrypting failed");
    return out;
}
static cgr_arr *cgr_ext_crypto_sysOpen(cgr_arr *key, cgr_arr *sealed, cgr_arr *ad) {
    cgr_crypto_err[0] = 0;
    const uint8_t *in = (const uint8_t *)sealed->data;
    int64_t len = sealed->len - 28;
    cgr_arr *out = cgr_bytes_new(len, 0);
    EVP_CIPHER_CTX *x = EVP_CIPHER_CTX_new();
    int n = 0, ok = x && EVP_DecryptInit_ex(x, EVP_aes_256_gcm(), NULL, NULL, NULL) &&
        EVP_CIPHER_CTX_ctrl(x, EVP_CTRL_GCM_SET_IVLEN, 12, NULL) &&
        EVP_DecryptInit_ex(x, NULL, NULL, (const uint8_t *)key->data, in) &&
        (ad->len == 0 || EVP_DecryptUpdate(x, NULL, &n, (const uint8_t *)ad->data, (int)ad->len)) &&
        (len == 0 || EVP_DecryptUpdate(x, (uint8_t *)out->data, &n, in + 12, (int)len)) &&
        EVP_CIPHER_CTX_ctrl(x, EVP_CTRL_GCM_SET_TAG, 16, (void *)(in + 12 + len)) &&
        EVP_DecryptFinal_ex(x, (uint8_t *)out->data + len, &n) > 0;
    if (x) EVP_CIPHER_CTX_free(x);
    if (!ok) {   /* (nothing of the unchecked plain text stays behind) */
        cgr_crypto_fail("crypto.open: the data is not authentic (wrong key, or changed)");
        if (len > 0) OPENSSL_cleanse(out->data, (size_t)len);
    }
    return out;
}

/* Ed25519: a private key is its 32-byte seed */
static cgr_arr *cgr_ext_crypto_sysPublicKey(cgr_arr *seed) {
    cgr_crypto_err[0] = 0;
    cgr_arr *out = cgr_bytes_new(32, 0);
    size_t n = 32;
    EVP_PKEY *k = EVP_PKEY_new_raw_private_key(EVP_PKEY_ED25519, NULL, (const uint8_t *)seed->data, 32);
    if (!k || !EVP_PKEY_get_raw_public_key(k, (uint8_t *)out->data, &n)) cgr_crypto_fail("crypto: not an Ed25519 key");
    if (k) EVP_PKEY_free(k);
    return out;
}
static cgr_arr *cgr_ext_crypto_sysSign(cgr_arr *seed, cgr_arr *msg) {
    cgr_crypto_err[0] = 0;
    cgr_arr *out = cgr_bytes_new(64, 0);
    size_t n = 64;
    EVP_PKEY *k = EVP_PKEY_new_raw_private_key(EVP_PKEY_ED25519, NULL, (const uint8_t *)seed->data, 32);
    EVP_MD_CTX *m = EVP_MD_CTX_new();
    int ok = k && m && EVP_DigestSignInit(m, NULL, NULL, NULL, k) &&
        EVP_DigestSign(m, (uint8_t *)out->data, &n, (const uint8_t *)msg->data, (size_t)msg->len);
    if (m) EVP_MD_CTX_free(m);
    if (k) EVP_PKEY_free(k);
    if (!ok) cgr_crypto_fail("crypto.sign: signing failed");
    return out;
}
static bool cgr_ext_crypto_sysVerify(cgr_arr *pub, cgr_arr *msg, cgr_arr *sig) {
    EVP_PKEY *k = EVP_PKEY_new_raw_public_key(EVP_PKEY_ED25519, NULL, (const uint8_t *)pub->data, 32);
    EVP_MD_CTX *m = EVP_MD_CTX_new();
    int ok = k && m && EVP_DigestVerifyInit(m, NULL, NULL, NULL, k) &&
        EVP_DigestVerify(m, (const uint8_t *)sig->data, (size_t)sig->len, (const uint8_t *)msg->data, (size_t)msg->len) == 1;
    if (m) EVP_MD_CTX_free(m);
    if (k) EVP_PKEY_free(k);
    return ok;
}

/* scrypt (for passwords) */
static cgr_arr *cgr_ext_crypto_sysScrypt(cgr_arr *pass, cgr_arr *salt, int64_t n, int64_t r, int64_t p, int64_t len) {
    cgr_crypto_err[0] = 0;
    cgr_arr *out = cgr_bytes_new(len, 0);
    uint64_t maxmem = 128 * (uint64_t)r * (uint64_t)n * 2 + 1024 * 1024;
    if (!EVP_PBE_scrypt((const char *)pass->data, (size_t)pass->len, (const uint8_t *)salt->data, (size_t)salt->len,
            (uint64_t)n, (uint64_t)r, (uint64_t)p, maxmem, (uint8_t *)out->data, (size_t)len))
        cgr_crypto_fail("crypto: scrypt failed (invalid parameters?)");
    return out;
}
static bool cgr_ext_crypto_sysEqual(cgr_arr *a, cgr_arr *b) {
    return a->len == b->len && CRYPTO_memcmp(a->data, b->data, (size_t)a->len) == 0;
}
#endif

/* ---- gzip (with zlib; compiled and linked only when the program uses it: CGR_ZLIB) ---- */
#ifdef CGR_ZLIB
#include <zlib.h>
static CGR_TLS char cgr_gzip_err[160];
static cgr_arr *cgr_ext_gzip_sysCompress(cgr_arr *b, int64_t level) {
    z_stream z;
    memset(&z, 0, sizeof z);
    if (deflateInit2(&z, (int)level, Z_DEFLATED, 15 + 16, 8, Z_DEFAULT_STRATEGY) != Z_OK) cgr_panic("gzip: cannot start", 0);
    uLong cap = deflateBound(&z, (uLong)b->len);
    uint8_t *out = (uint8_t *)malloc(cap ? cap : 1);
    if (!out) cgr_panic("out of memory", 0);
    z.next_in = (Bytef *)b->data;
    z.avail_in = (uInt)b->len;
    z.next_out = out;
    z.avail_out = (uInt)cap;
    if (deflate(&z, Z_FINISH) != Z_STREAM_END) cgr_panic("gzip: compressing failed", 0);
    int64_t n = (int64_t)z.total_out;
    deflateEnd(&z);
    cgr_arr *r = cgr_bytes_new(n, 0);
    memcpy(r->data, out, (size_t)n);
    free(out);
    return r;
}
static cgr_arr *cgr_ext_gzip_sysDecompress(cgr_arr *b) {
    z_stream z;
    memset(&z, 0, sizeof z);
    cgr_gzip_err[0] = 0;
    if (inflateInit2(&z, 15 + 32) != Z_OK) cgr_panic("gzip: cannot start", 0);   /* +32: gzip or zlib */
    size_t cap = (size_t)b->len * 4 + 64, n = 0;
    uint8_t *out = (uint8_t *)malloc(cap);
    if (!out) cgr_panic("out of memory", 0);
    z.next_in = (Bytef *)b->data;
    z.avail_in = (uInt)b->len;
    int r;
    do {
        if (n == cap) {
            cap *= 2;
            out = (uint8_t *)realloc(out, cap);
            if (!out) cgr_panic("out of memory", 0);
        }
        z.next_out = out + n;
        z.avail_out = (uInt)(cap - n);
        r = inflate(&z, Z_NO_FLUSH);
        n = cap - z.avail_out;
        if (r == Z_STREAM_END && z.avail_in > 0) {   /* several gzip members after each other (as gzip -c a b) */
            if (inflateReset(&z) != Z_OK) break;
            r = Z_OK;
        }
    } while (r == Z_OK || (r == Z_BUF_ERROR && z.avail_out == 0));
    if (r != Z_STREAM_END) {
        snprintf(cgr_gzip_err, sizeof cgr_gzip_err, "%s", r == Z_BUF_ERROR ? "the data ends too early" : z.msg ? z.msg : "invalid compressed data");
        n = 0;
    }
    inflateEnd(&z);
    cgr_arr *res = cgr_bytes_new((int64_t)n, 0);
    if (n) memcpy(res->data, out, n);
    free(out);
    return res;
}
static cgr_str *cgr_ext_gzip_sysError(void) { return cgr_os_cstr(cgr_gzip_err); }

/* zip: raw deflate (no header), as zip archives store it */
static cgr_arr *cgr_ext_zip_sysDeflate(cgr_arr *b) {
    z_stream z;
    memset(&z, 0, sizeof z);
    if (deflateInit2(&z, 6, Z_DEFLATED, -15, 8, Z_DEFAULT_STRATEGY) != Z_OK) cgr_panic("zip: cannot start", 0);
    uLong cap = deflateBound(&z, (uLong)b->len);
    uint8_t *out = (uint8_t *)malloc(cap ? cap : 1);
    if (!out) cgr_panic("out of memory", 0);
    z.next_in = (Bytef *)b->data;
    z.avail_in = (uInt)b->len;
    z.next_out = out;
    z.avail_out = (uInt)cap;
    if (deflate(&z, Z_FINISH) != Z_STREAM_END) cgr_panic("zip: compressing failed", 0);
    int64_t n = (int64_t)z.total_out;
    deflateEnd(&z);
    cgr_arr *r = cgr_bytes_new(n, 0);
    memcpy(r->data, out, (size_t)n);
    free(out);
    return r;
}
/* inflates exactly size bytes; an empty result and an error (sysError) otherwise */
static cgr_arr *cgr_ext_zip_sysInflate(cgr_arr *b, int64_t size) {
    z_stream z;
    memset(&z, 0, sizeof z);
    cgr_gzip_err[0] = 0;
    if (inflateInit2(&z, -15) != Z_OK) cgr_panic("zip: cannot start", 0);
    cgr_arr *res = cgr_bytes_new(size, 0);
    z.next_in = (Bytef *)b->data;
    z.avail_in = (uInt)b->len;
    uint8_t one;
    z.next_out = size ? (Bytef *)res->data : &one;   /* (zlib refuses a NULL output) */
    z.avail_out = (uInt)size;
    int r = inflate(&z, Z_FINISH);
    if (r != Z_STREAM_END || (int64_t)z.total_out != size) {
        snprintf(cgr_gzip_err, sizeof cgr_gzip_err, "%s", r == Z_STREAM_END || r == Z_BUF_ERROR ? "the size does not match" :
                 z.msg ? z.msg : "invalid compressed data");
        res->len = 0;
    }
    inflateEnd(&z);
    return res;
}
static cgr_str *cgr_ext_zip_sysError(void) { return cgr_os_cstr(cgr_gzip_err); }
#endif

/* ---- webview: windows with a web page (compiled and linked only when the program uses it: CGR_WEBVIEW) ----
   Linux: GTK 3 with WebKitGTK; Windows: WebView2 (the Edge engine that comes with Windows), through its COM interface
   from C. All windows live on one GUI thread of their own, which runs the event loop of the system. A call from cgr
   (from any coroutine, in main or a worker) is a cgr_wv_cmd: it is handed to the GUI thread (g_idle_add_full,
   PostMessage to its message-only window), and the coroutine waits on a pipe until the GUI thread has done it, as for a name lookup, so the
   other coroutines run meanwhile. Some commands finish later: loading a page when the page has loaded, wait when the
   window is closed (by the user or by close), open on Windows when WebView2 is ready. */
#ifdef CGR_WEBVIEW
#include <ctype.h>
#ifdef _WIN32
#include <objbase.h>
#include <commdlg.h>
#include <shlobj.h>
#include <shlwapi.h>
#define strncasecmp _strnicmp
#else
#include <strings.h>
#include <gtk/gtk.h>
#include <locale.h>
#include <webkit2/webkit2.h>
#endif
enum { CGR_WV_OPEN, CGR_WV_HTML, CGR_WV_URL, CGR_WV_TITLE, CGR_WV_SIZE, CGR_WV_CLOSE, CGR_WV_PAGETITLE, CGR_WV_WAIT,
       CGR_WV_BIND, CGR_WV_EVAL, CGR_WV_NEXT, CGR_WV_REPLY, CGR_WV_OPENFILE, CGR_WV_SAVEFILE, CGR_WV_FOLDER,
       CGR_WV_MESSAGE, CGR_WV_WINDOW, CGR_WV_MENU, CGR_WV_CLIPGET, CGR_WV_CLIPSET, CGR_WV_SCREENS, CGR_WV_ASK,
       CGR_WV_POPUP, CGR_WV_ASSETREPLY, CGR_WV_TRAY, CGR_WV_NOTIFY, CGR_WV_DARK, CGR_WV_ICON, CGR_WV_PDF, CGR_WV_SYSCOLORS };
/* flags of open; the backdrop (Windows 11: 1 mica, 2 acrylic, 3 tabbed) is flags >> 6 */
enum { CGR_WVO_FRAMELESS = 1, CGR_WVO_TOP = 2, CGR_WVO_HIDDEN = 4, CGR_WVO_TRANSLUCENT = 8, CGR_WVO_LIGHT = 16, CGR_WVO_DARK = 32 };
typedef struct cgr_wv_msg { char *s; struct cgr_wv_msg *next; } cgr_wv_msg;
struct cgr_wv_win;
typedef struct cgr_wv_cmd {
    int op;
    struct cgr_wv_win *w;
    char *s;                          /* the text argument (UTF-8) */
    int a, b;                         /* numbers (open: width, height) */
    bool fixed, devtools;             /* open */
    int flags, minw, minh;            /* open: CGR_WVO_..., the smallest size */
    char *err;                        /* the result: an error (malloc'd), or NULL */
    atomic_bool released;             /* a wait that ended because the user closed the window (see cgr_wv_busycheck) */
    char *res;                        /* a text result (malloc'd), or NULL */
    uint8_t *data;                    /* bytes (the answer of the asset handler, an icon), malloc'd */
    size_t len;
    int fds[2];
    atomic_int refs;                  /* the GUI thread and the waiting coroutine: the last one frees it */
    struct cgr_wv_cmd *next;          /* in the list of a window that waits to be closed */
} cgr_wv_cmd;

typedef struct cgr_wv_win {
    atomic_bool closed;
    cgr_wv_cmd *opening;              /* open, until the web view is ready (Windows) */
    cgr_wv_cmd *loading;              /* the command that waits until the current page has loaded */
    cgr_wv_cmd *waiting;              /* the commands that wait until the window is closed */
    bool started;                     /* the load that loading waits for has begun (Linux) */
    cgr_wv_msg *inbox, *inbox_last;   /* calls from JavaScript that cgr has not taken yet */
    cgr_wv_cmd *receiving;            /* the command (of the dispatcher of webview.cgr) that waits for the next one */
    bool closehook;                   /* a close by the user asks cgr first (the event cgr:close) */
    bool progclose;                   /* closed by the program (close), not by the user */
    bool wantready, wantdrop;         /* the events cgr:domready and cgr:drop are wanted */
    int minw, minh, maxw, maxh;       /* limits of the size of the page area (0: none) */
    struct cgr_wv_key { int key, mods, id; } *keys;   /* the shortcuts of the menu (and of w.shortcut) */
    int nkeys;
    bool wantconsole, wanttheme;      /* the events cgr:console (the console of the page) and cgr:theme are wanted */
    bool wantcolors;                  /* the event cgr:syscolors (the colours of the system changed) is wanted */
    int theme;                        /* 0 as the system, 1 light, 2 dark */
    bool assethandler;                /* requests for assets that are not there go to cgr (cgr:asset) */
    int nextreq;
    struct cgr_wv_req { int id; void *obj, *deferral; struct cgr_wv_req *next; } *reqs;   /* waiting for their answer */
    struct cgr_wv_win *nextwin;       /* all windows (cgr_wv_wins), for the events of the system */
    struct cgr_wv_tray *tray;         /* its icon in the tray (setTray), or NULL */
#ifdef _WIN32
    HWND hwnd;
    void *ctrl, *view, *env;          /* ICoreWebView2Controller, ICoreWebView2, ICoreWebView2Environment */
    bool devtools, dropobjects;       /* the runtime can give the paths of dropped files (113 and later) */
    HMENU menu;
    bool fullscreen;
    LONG_PTR savedstyle;              /* before fullscreen */
    RECT savedrect;
    bool hasbg, translucent;          /* Options.background, Options.translucent */
    HICON bigicon, smallicon;         /* set with setIcon, or NULL (the icon of the program) */
    COLORREF bg;
    BYTE bgalpha;
    int backdrop, lastdark;
#else
    GtkWidget *win, *view, *box, *menubar;
    GtkAccelGroup *accel;
    WebKitUserContentManager *ucm;
#endif
} cgr_wv_win;

static CGR_TLS char *cgr_wv_lasterr = NULL, *cgr_wv_lastres = NULL;
static cgr_wv_win *cgr_wv_wins = NULL;   /* every window that was opened (GUI thread) */
static cgr_wv_win cgr_wv_appwin;         /* the "window" of the commands that belong to no window (screens, notify) */
static char *cgr_wv_starterr = NULL;  /* why the GUI thread could not start (no display, ...) */

static void cgr_wv_unref(cgr_wv_cmd *c) {
    if (atomic_fetch_sub(&c->refs, 1) != 1) return;
    free(c->s); free(c->err); free(c->res); free(c->data);
    if (c->fds[0] >= 0) close(c->fds[0]);
    if (c->fds[1] >= 0) close(c->fds[1]);
    free(c);
}

/* The GUI thread is done with c: err (copied) is NULL for success. */
static void cgr_wv_done(cgr_wv_cmd *c, const char *err) {
    if (err) c->err = strdup(err);
    char x = 1;
    ssize_t k = write(c->fds[1], &x, 1);
    (void)k;
    cgr_wv_unref(c);
}

/* The user closes the last window, and the program cannot even react: the coroutine that waits for the window (w.wait)
   does not get its turn, because another one keeps computing (typically a function called from the page, such as a
   long or endless calculation: coroutines take turns only where they wait). Then the program would go on without a
   window. If none of the waits that the close ended has continued after CGR_WV_BUSYWAIT ms while no window is open,
   the program is stopped, with a message on stderr. (A program that continues after its wait, to save something, is
   left alone.) */
#define CGR_WV_BUSYWAIT 3000
static atomic_int cgr_wv_released, cgr_wv_resumed;
static void cgr_wv_busywatch(void);   /* per platform: cgr_wv_busycheck on the GUI thread after CGR_WV_BUSYWAIT ms */
static void cgr_wv_busycheck(void) {
    if (atomic_load(&cgr_wv_released) <= atomic_load(&cgr_wv_resumed)) return;
    for (cgr_wv_win *w = cgr_wv_wins; w; w = w->nextwin)
        if (!atomic_load(&w->closed)) return;
    fflush(stdout);
    fprintf(stderr, "\ncgr: the window was closed while the program was still busy (a function called from the page had "
                    "not finished), so the program is stopped\n");
    fflush(NULL);
    _exit(1);
}

/* The window is gone: whoever waits for it hears so. */
static void cgr_wv_gone(cgr_wv_win *w) {
    if (atomic_load(&w->closed)) return;
    atomic_store(&w->closed, true);
    if (w->opening) { cgr_wv_done(w->opening, "the window was closed before it was ready"); w->opening = NULL; }
    if (w->loading) { cgr_wv_done(w->loading, "the window was closed"); w->loading = NULL; }
    bool released = false;
    while (w->waiting) {
        cgr_wv_cmd *c = w->waiting;
        w->waiting = c->next;
        if (!w->progclose) {
            atomic_store(&c->released, true);
            atomic_fetch_add(&cgr_wv_released, 1);
            released = true;
        }
        cgr_wv_done(c, NULL);
    }
    if (released) cgr_wv_busywatch();
    if (w->receiving) { cgr_wv_done(w->receiving, "the window is closed"); w->receiving = NULL; }
    while (w->inbox) {
        cgr_wv_msg *m = w->inbox;
        w->inbox = m->next;
        free(m->s);
        free(m);
    }
    w->inbox_last = NULL;
}

/* A message from the page (window.__cgr posts one per call): to the dispatcher if it waits, otherwise into the inbox. */
static void cgr_wv_winop(cgr_wv_win *w, const char *op, const char *text, int a, int b, char **res);   /* per platform */
static void cgr_wv_deliver(cgr_wv_win *w, char *s);
static void cgr_wv_message(cgr_wv_win *w, char *s) {
    if (atomic_load(&w->closed)) { free(s); return; }
    if (s[0] == 1) {   /* cgr.window.op(...) in the page: "\1op|a|b" or "\1title|text", done here on the GUI thread */
        char *op = s + 1, *rest = strchr(op, '|');
        if (rest) *rest++ = 0;
        int a = rest ? atoi(rest) : 0, b = 0;
        const char *bar = rest ? strchr(rest, '|') : NULL;
        if (bar) b = atoi(bar + 1);
        cgr_wv_winop(w, op, rest ? rest : "", a, b, NULL);
        free(s);
        return;
    }
    if (!w->wantready && strstr(s, "\"event\":\"cgr:domready\"")) {
        free(s);       /* nobody listens: not into the inbox */
        return;
    }
    if (strncmp(s, "{\"event\":\"cgr:console\"", 22) == 0) {   /* console.log in the page (onConsole) */
        if (w->wantconsole) cgr_wv_deliver(w, s); else free(s);
        return;
    }
    if (strncmp(s, "{\"event\":\"cgr:", 14) == 0 && strncmp(s, "{\"event\":\"cgr:domready\"", 23) != 0 &&
        strncmp(s, "{\"event\":\"cgr:contextmenu\"", 26) != 0) {
        free(s);       /* the page cannot fake the events of the runtime (a menu item, a close, a drop) */
        return;
    }
    cgr_wv_deliver(w, s);
}

/* into the inbox, or to the dispatcher that waits */
static void cgr_wv_deliver(cgr_wv_win *w, char *s) {
    if (w->receiving) {
        w->receiving->res = s;
        cgr_wv_done(w->receiving, NULL);
        w->receiving = NULL;
        return;
    }
    cgr_wv_msg *m = (cgr_wv_msg *)malloc(sizeof *m);
    if (!m) cgr_panic("out of memory", 0);
    m->s = s;
    m->next = NULL;
    if (w->inbox_last) w->inbox_last->next = m; else w->inbox = m;
    w->inbox_last = m;
}

/* an event made by the GUI thread itself (cgr:close, cgr:menu, cgr:drop): {"event": name, "data": json} */
static void cgr_wv_event(cgr_wv_win *w, const char *name, const char *json) {
    size_t n = strlen(name) + strlen(json) + 32;
    char *m = (char *)malloc(n);
    if (!m) cgr_panic("out of memory", 0);
    snprintf(m, n, "{\"event\":\"%s\",\"data\":%s}", name, json);
    if (atomic_load(&w->closed) || (!strcmp(name, "cgr:drop") && !w->wantdrop) || (!strcmp(name, "cgr:theme") && !w->wanttheme) ||
        (!strcmp(name, "cgr:syscolors") && !w->wantcolors)) { free(m); return; }
    cgr_wv_deliver(w, m);
}

/* a JSON string of s (malloc'd) */
static char *cgr_wv_jsonstr(const char *s) {
    size_t n = 3;
    for (const char *c = s; *c; c++) n += (unsigned char)*c < 32 || *c == '"' || *c == '\\' ? 6 : 1;
    char *r = (char *)malloc(n), *o = r;
    if (!r) cgr_panic("out of memory", 0);
    *o++ = '"';
    for (const char *c = s; *c; c++) {
        if (*c == '"' || *c == '\\') { *o++ = '\\'; *o++ = *c; }
        else if ((unsigned char)*c < 32) o += sprintf(o, "\\u%04x", (unsigned char)*c);
        else *o++ = *c;
    }
    *o++ = '"';
    *o = 0;
    return r;
}

/* "#rrggbb" or "#rrggbbaa" (also without #): false if it is not a colour */
static bool cgr_wv_color(const char *s, int *r, int *g, int *b, int *a) {
    if (*s == '#') s++;
    size_t n = strlen(s);
    if (n != 6 && n != 8) return false;
    for (size_t i = 0; i < n; i++) if (!isxdigit((unsigned char)s[i])) return false;
    unsigned v[4] = { 0, 0, 0, 255 };
    for (size_t i = 0; i < n / 2; i++) { char h[3] = { s[2 * i], s[2 * i + 1], 0 }; v[i] = (unsigned)strtoul(h, NULL, 16); }
    *r = (int)v[0]; *g = (int)v[1]; *b = (int)v[2]; *a = (int)v[3];
    return true;
}

/* base64 of n bytes (malloc'd) */
static char *cgr_wv_b64(const uint8_t *p, size_t n) {
    static const char t[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    char *r = (char *)malloc(4 * ((n + 2) / 3) + 1), *o = r;
    if (!r) cgr_panic("out of memory", 0);
    for (size_t i = 0; i < n; i += 3) {
        unsigned v = (unsigned)p[i] << 16 | (i + 1 < n ? (unsigned)p[i + 1] << 8 : 0) | (i + 2 < n ? p[i + 2] : 0);
        *o++ = t[v >> 18 & 63];
        *o++ = t[v >> 12 & 63];
        *o++ = i + 1 < n ? t[v >> 6 & 63] : '=';
        *o++ = i + 2 < n ? t[v & 63] : '=';
    }
    *o = 0;
    return r;
}

/* the event of an asset request for the asset handler: {"id":..,"method":..,"path":..,"query":..,"body":base64} */
static void cgr_wv_asset_event(cgr_wv_win *w, int id, const char *method, const char *uri_path, const uint8_t *body, size_t blen) {
    const char *q = strchr(uri_path, '?');
    size_t pn = q ? (size_t)(q - uri_path) : strcspn(uri_path, "#");
    char *path = (char *)malloc(pn + 1);
    if (!path) cgr_panic("out of memory", 0);
    memcpy(path, uri_path, pn);
    path[pn] = 0;
    char *query = strdup(q ? q + 1 : "");
    query[strcspn(query, "#")] = 0;
    char *jm = cgr_wv_jsonstr(method && *method ? method : "GET"), *jp = cgr_wv_jsonstr(path), *jq = cgr_wv_jsonstr(query),
         *b = cgr_wv_b64(body ? body : (const uint8_t *)"", body ? blen : 0);
    size_t n = strlen(jm) + strlen(jp) + strlen(jq) + strlen(b) + 80;
    char *json = (char *)malloc(n);
    if (!json) cgr_panic("out of memory", 0);
    snprintf(json, n, "{\"id\":%d,\"method\":%s,\"path\":%s,\"query\":%s,\"body\":\"%s\"}", id, jm, jp, jq, b);
    cgr_wv_event(w, "cgr:asset", json);
    free(json); free(jm); free(jp); free(jq); free(b); free(path); free(query);
}

/* a waiting asset request by its number (removed from the list), or NULL */
static struct cgr_wv_req *cgr_wv_takereq(cgr_wv_win *w, int id) {
    for (struct cgr_wv_req **r = &w->reqs; *r; r = &(*r)->next)
        if ((*r)->id == id) { struct cgr_wv_req *f = *r; *r = f->next; return f; }
    return NULL;
}
static void cgr_wv_addreq(cgr_wv_win *w, int id, void *obj, void *deferral) {
    struct cgr_wv_req *r = (struct cgr_wv_req *)malloc(sizeof *r);
    if (!r) cgr_panic("out of memory", 0);
    r->id = id;
    r->obj = obj;
    r->deferral = deferral;
    r->next = w->reqs;
    w->reqs = r;
}

/* Single instance (webview.singleInstance): the messages of later instances ({"args":[...],"dir":...}) wait here
   until the GUI thread hands them to the window of onSecondInstance (as the event cgr:second). */
typedef struct cgr_wv_smsg { char *s; struct cgr_wv_smsg *next; } cgr_wv_smsg;
static cgr_wv_smsg *cgr_wv_squeue = NULL;
static pthread_mutex_t cgr_wv_smu = PTHREAD_MUTEX_INITIALIZER;
static cgr_wv_win *cgr_wv_swin = NULL;   /* (GUI thread) */
static void cgr_wv_postflush(void);       /* per platform: cgr_wv_sflush on the GUI thread */
static void cgr_wv_sflush(void) {
    if (!cgr_wv_swin || atomic_load(&cgr_wv_swin->closed)) return;
    pthread_mutex_lock(&cgr_wv_smu);
    cgr_wv_smsg *m = cgr_wv_squeue, *rev = NULL;
    cgr_wv_squeue = NULL;
    pthread_mutex_unlock(&cgr_wv_smu);
    while (m) { cgr_wv_smsg *n = m->next; m->next = rev; rev = m; m = n; }   /* (in the order they came) */
    while (rev) {
        cgr_wv_smsg *n = rev->next;
        cgr_wv_event(cgr_wv_swin, "cgr:second", rev->s);
        free(rev->s);
        free(rev);
        rev = n;
    }
}
static int cgr_wv_state = 0;           /* 0 not started, 1 starting, 2 running, 3 failed */
static void cgr_wv_sreceived(char *s, size_t n) {   /* (the listening thread) */
    if (!n || s[0] != '{') { free(s); return; }
    cgr_wv_smsg *m = (cgr_wv_smsg *)malloc(sizeof *m);
    if (!m) { free(s); return; }
    m->s = s;
    pthread_mutex_lock(&cgr_wv_smu);
    m->next = cgr_wv_squeue;
    cgr_wv_squeue = m;
    pthread_mutex_unlock(&cgr_wv_smu);
    if (cgr_wv_state == 2) cgr_wv_postflush();
}

/* Shortcuts: "Ctrl+Shift+S", "Alt+F4", "F5", "Ctrl+/" -> a key (a character, lower case, or one of CGR_K_...)
   and modifiers (1 Ctrl, 2 Shift, 4 Alt); key 0 if it is not a shortcut. */
enum { CGR_K_F1 = 0x10000, CGR_K_ENTER = 0x10100, CGR_K_ESCAPE, CGR_K_TAB, CGR_K_SPACE, CGR_K_BACKSPACE, CGR_K_DELETE,
       CGR_K_INSERT, CGR_K_HOME, CGR_K_END, CGR_K_PAGEUP, CGR_K_PAGEDOWN, CGR_K_UP, CGR_K_DOWN, CGR_K_LEFT, CGR_K_RIGHT };
static int cgr_wv_parsekey(const char *s, int *mods) {
    *mods = 0;
    char buf[64];
    snprintf(buf, sizeof buf, "%s", s);
    char *part = buf, *next;
    int key = 0;
    static const struct { const char *name; int key; } names[] = {
        { "enter", CGR_K_ENTER }, { "return", CGR_K_ENTER }, { "escape", CGR_K_ESCAPE }, { "esc", CGR_K_ESCAPE },
        { "tab", CGR_K_TAB }, { "space", CGR_K_SPACE }, { "backspace", CGR_K_BACKSPACE }, { "delete", CGR_K_DELETE },
        { "del", CGR_K_DELETE }, { "insert", CGR_K_INSERT }, { "home", CGR_K_HOME }, { "end", CGR_K_END },
        { "pageup", CGR_K_PAGEUP }, { "pagedown", CGR_K_PAGEDOWN }, { "up", CGR_K_UP }, { "down", CGR_K_DOWN },
        { "left", CGR_K_LEFT }, { "right", CGR_K_RIGHT }, { "plus", '+' } };
    for (;; part = next) {
        next = strchr(part, '+');
        if (next == part) next = NULL;   /* "Ctrl++" */
        if (next) *next++ = 0;
        for (char *c = part; *c; c++) *c = (char)tolower((unsigned char)*c);
        if (!strcmp(part, "ctrl") || !strcmp(part, "control") || !strcmp(part, "cmd") || !strcmp(part, "cmdorctrl")) *mods |= 1;
        else if (!strcmp(part, "shift")) *mods |= 2;
        else if (!strcmp(part, "alt") || !strcmp(part, "option")) *mods |= 4;
        else {
            key = 0;
            if (part[0] && !part[1]) key = (unsigned char)part[0];
            else if (part[0] == 'f' && part[1] >= '1' && part[1] <= '9' && atoi(part + 1) <= 24) key = CGR_K_F1 + atoi(part + 1) - 1;
            else for (size_t i = 0; i < sizeof names / sizeof names[0]; i++) if (!strcmp(part, names[i].name)) key = names[i].key;
        }
        if (!next) break;
    }
    return key;
}

/* the shortcut of the menu (or of w.shortcut) for key and modifiers: its id, or 0 */
static int cgr_wv_findkey(cgr_wv_win *w, int key, int mods) {
    for (int i = 0; i < w->nkeys; i++)
        if (w->keys[i].key == key && w->keys[i].mods == mods) return w->keys[i].id;
    return 0;
}

/* CGR_WV_NEXT: the next message, now or when it comes. */
static void cgr_wv_next(cgr_wv_win *w, cgr_wv_cmd *c) {
    if (w->inbox) {
        cgr_wv_msg *m = w->inbox;
        w->inbox = m->next;
        if (!w->inbox) w->inbox_last = NULL;
        c->res = m->s;
        free(m);
        cgr_wv_done(c, NULL);
    } else if (w->receiving) cgr_wv_done(c, "another coroutine already receives the calls of this window");
    else w->receiving = c;
}

/* The bridge in every page: window.__cgr.call(name, args) posts {id, name, args} as JSON and gives a Promise, which
   window.__cgr.done(id, ok, value) (run by cgr with the answer) settles; bind(name) makes window.name (or a.b.c) a
   function that calls name. Events: window.cgr.on(name, f) and off, cgr.emit(name, data) posts {event, data};
   window.__cgr.event(name, data) (run by w.emit) calls the listeners. The messages go through window.chrome.webview (WebView2) or
   window.webkit.messageHandlers.cgr (WebKit). */
static const char cgr_wv_bridge[] =
    "(function(){if(window.__cgr)return;"
    "var post=window.chrome&&window.chrome.webview?function(s){window.chrome.webview.postMessage(s)}"
    ":function(s){window.webkit.messageHandlers.cgr.postMessage(s)};"
    "var calls={},next=1;"
    "window.__cgr={call:function(name,args){return new Promise(function(res,rej){var id=next++;"
    "calls[id]={res:res,rej:rej};post(JSON.stringify({id:id,name:name,args:args}))})},"
    "done:function(id,ok,v){var c=calls[id];if(!c)return;delete calls[id];if(ok)c.res(v);else c.rej(new Error(v))},"
    "bind:function(name){var parts=name.split('.'),o=window;"
    "for(var i=0;i<parts.length-1;i++){if(typeof o[parts[i]]!=='object'||o[parts[i]]===null)o[parts[i]]={};o=o[parts[i]]}"
    "o[parts[parts.length-1]]=function(){return window.__cgr.call(name,Array.prototype.slice.call(arguments))}},"
    "event:function(n,d){(listeners[n]||[]).slice().forEach(function(f){try{f(d)}catch(e){console.error(e)}})}};"
    "var listeners={};"
    "window.cgr={on:function(n,f){(listeners[n]=listeners[n]||[]).push(f)},"
    "off:function(n,f){if(!f){delete listeners[n];return}var l=listeners[n]||[],i=l.indexOf(f);if(i>=0)l.splice(i,1)},"
    "emit:function(n,d){post(JSON.stringify({event:String(n),data:d===undefined?null:d}))},"
    "once:function(n,f){var g=function(d){window.cgr.off(n,g);f(d)};window.cgr.on(n,g)},"
    "onMultiple:function(n,f,k){var g=function(d){if(--k<=0)window.cgr.off(n,g);f(d)};if(k>0)window.cgr.on(n,g)}};"
    "['log','info','warn','error','debug'].forEach(function(l){var o=console[l];console[l]=function(){try{"
    "post(JSON.stringify({event:'cgr:console',data:{level:l,text:Array.prototype.map.call(arguments,function(a){"
    "if(typeof a==='string')return a;if(a instanceof Error)return String(a.stack||a);try{return JSON.stringify(a)}"
    "catch(e){return String(a)}}).join(' ')}}))}catch(e){}return o.apply(console,arguments)}});"
    "window.addEventListener('error',function(e){var x=e.error;console.error(x&&x.message?String(x.message)+(e.filename?' ('+e.filename+':'+e.lineno+')':''):e.message||'error')});"
    "window.addEventListener('unhandledrejection',function(e){var r=e.reason;console.error('unhandled rejection: '+(r&&r.message||r))});"
    "document.addEventListener('contextmenu',function(e){var t=e.target&&e.target.closest&&e.target.closest('[data-cgr-menu]');"
    "if(!t)return;e.preventDefault();post(JSON.stringify({event:'cgr:contextmenu',data:{target:t.getAttribute('data-cgr-menu'),"
    "x:e.clientX,y:e.clientY}}))});"
    "function op(){post('\\u0001'+Array.prototype.join.call(arguments,'|'))}"
    "window.cgr.window={setTitle:function(t){op('title',String(t).replace(/[\\r\\n]/g,' '))},"
    "setSize:function(w,h){op('size',w|0,h|0)},setPosition:function(x,y){op('pos',x|0,y|0)},center:function(){op('center')},"
    "maximize:function(){op('maximize')},minimize:function(){op('minimize')},restore:function(){op('restore')},"
    "toggleMaximize:function(){op('togglemax')},setFullscreen:function(b){op('fullscreen',b?1:0)},"
    "setAlwaysOnTop:function(b){op('top',b?1:0)},hide:function(){op('hide')},show:function(){op('show')},"
    "close:function(){op('close')},startDrag:function(){op('drag')}};"
    "document.addEventListener('mousedown',function(e){var t=e.target;if(e.button!==0||!t.closest)return;"
    "if(t.closest('[data-cgr-drag]')&&!t.closest('input,button,select,textarea,a,[data-cgr-nodrag]')){e.preventDefault();"
    "if(e.detail===2)op('togglemax');else op('drag')}});"
    "document.addEventListener('DOMContentLoaded',function(){post(JSON.stringify({event:'cgr:domready',data:location.href}))});"
    "if(window.chrome&&window.chrome.webview){"
    "document.addEventListener('dragover',function(e){if(window.__cgrDrop){e.preventDefault();e.dataTransfer.dropEffect='copy'}});"
    "document.addEventListener('drop',function(e){if(!window.__cgrDrop)return;e.preventDefault();"
    "if(e.dataTransfer.files.length)window.chrome.webview.postMessageWithAdditionalObjects('\\u0002drop',e.dataTransfer.files)})}"
    "})();";

/* cgrc app dev: a page of the assets asks every 400 ms whether the frontend has changed, and loads itself again */
static const char cgr_wv_devscript[] =
    "(function(){var h=location.href;if(h.indexOf('cgr://app/')!==0&&h.indexOf('https://cgr.localhost/')!==0)return;"
    "var base=h.indexOf('cgr:')===0?'cgr://app/':'https://cgr.localhost/',last=null;"
    "function check(){fetch(base+'__cgr_dev/version',{cache:'no-store'}).then(function(r){return r.text()})"
    ".then(function(v){if(last!==null&&v!==last)location.reload();last=v}).catch(function(){})}"
    "check();setInterval(check,400)})();";
static const char *cgr_wv_env(int k);
/* cgrc app dev: the assets from disk (CGR_DEV_ASSETS), or through the dev server of the frontend (CGR_DEV_SERVER) */
static bool cgr_wv_devassets(void) { const char *d = cgr_wv_env(0); return d && *d; }
static bool cgr_wv_devserver(void) { const char *d = cgr_wv_env(2); return d && *d; }
static bool cgr_wv_dev(void) { return cgr_wv_devassets() || cgr_wv_devserver(); }

/* the script that binds name in a page (name is checked by webview.cgr: letters, digits, _ and dots) */
static char *cgr_wv_bind_script(const char *name) {
    size_t n = strlen(cgr_wv_bridge) + strlen(name) + 40;
    char *s = (char *)malloc(n);
    if (!s) cgr_panic("out of memory", 0);
    snprintf(s, n, "%swindow.__cgr.bind('%s');", cgr_wv_bridge, name);
    return s;
}

/* A page has loaded (err NULL) or failed. */
static void cgr_wv_loaded(cgr_wv_win *w, const char *err) {
    if (!w->loading) return;
    cgr_wv_done(w->loading, err);
    w->loading = NULL;
}

/* Starting a new page: the command that waited for the previous one is done (that page is no longer wanted). */
static void cgr_wv_start_load(cgr_wv_win *w, cgr_wv_cmd *c) {
    if (w->loading) cgr_wv_done(w->loading, NULL);
    w->loading = c;
    w->started = false;
}

/* The assets of webview.setAssets: files the pages load from the program itself (cgr://app/... on Linux,
   https://cgr.localhost/... on Windows), copied into C memory, so the GUI thread can answer requests without cgr. */
typedef struct cgr_wv_asset { char *name; uint8_t *data; size_t len; struct cgr_wv_asset *next; } cgr_wv_asset;
static cgr_wv_asset *cgr_wv_assets = NULL;
static pthread_mutex_t cgr_wv_assetmu = PTHREAD_MUTEX_INITIALIZER;

static void cgr_ext_webview_sysClearAssets(void) {
    pthread_mutex_lock(&cgr_wv_assetmu);
    while (cgr_wv_assets) {
        cgr_wv_asset *a = cgr_wv_assets;
        cgr_wv_assets = a->next;
        free(a->name); free(a->data); free(a);
    }
    pthread_mutex_unlock(&cgr_wv_assetmu);
}
static uint8_t *cgr_wv_asset_get(const char *path, size_t *len);
static bool cgr_ext_webview_sysHasAsset(cgr_str *name) {
    if (cgr_wv_devserver()) return true;   /* (the dev server has them) */
    char *n = cgr_cstr(name);
    size_t len = 0;
    uint8_t *d = n ? cgr_wv_asset_get(n, &len) : NULL;
    free(n);
    free(d);
    return d != NULL;
}
static void cgr_ext_webview_sysAsset(cgr_str *name, cgr_arr *data) {
    cgr_wv_asset *a = (cgr_wv_asset *)calloc(1, sizeof *a);
    if (!a) cgr_panic("out of memory", 0);
    a->name = cgr_cstr(name);
    if (!a->name) a->name = strdup("");
    a->len = (size_t)data->len;
    a->data = (uint8_t *)malloc(a->len ? a->len : 1);
    if (!a->data) cgr_panic("out of memory", 0);
    if (a->len) memcpy(a->data, data->data, a->len);
    pthread_mutex_lock(&cgr_wv_assetmu);
    a->next = cgr_wv_assets;
    cgr_wv_assets = a;
    pthread_mutex_unlock(&cgr_wv_assetmu);
}

/* CGR_DEV_ASSETS (0), CGR_DEV_VERSION (1) and CGR_DEV_SERVER (2), set by cgrc app dev: read once, as UTF-8 (also on
   Windows) */
static const char *cgr_wv_env(int k) {
    static const char *v[3];
    static bool read[3];
    if (!read[k]) {
        const char *name = k == 2 ? "CGR_DEV_SERVER" : k ? "CGR_DEV_VERSION" : "CGR_DEV_ASSETS";
#ifdef _WIN32
        v[k] = cgr_w_getenv(name);
#else
        const char *e = getenv(name);
        v[k] = e ? strdup(e) : NULL;
#endif
        read[k] = true;
    }
    return v[k];
}

/* A copy of asset path (without a leading /; "" is index.html), or NULL. path is percent-decoded here. */
static uint8_t *cgr_wv_asset_get(const char *path, size_t *len) {
    char *p = (char *)malloc(strlen(path) + 1), *o = p;
    if (!p) return NULL;
    while (*path == '/') path++;
    for (const char *c = path; *c && *c != '?' && *c != '#'; c++) {
        if (*c == '%' && isxdigit((unsigned char)c[1]) && isxdigit((unsigned char)c[2])) {
            char h[3] = { c[1], c[2], 0 };
            *o++ = (char)strtol(h, NULL, 16);
            c += 2;
        } else *o++ = *c;
    }
    *o = 0;
    const char *want = *p ? p : "index.html";
    uint8_t *r = NULL;
    if (cgr_wv_devserver()) { free(p); return NULL; }   /* every request goes to webview.cgr, which asks the dev server */
    const char *dev = cgr_wv_env(0);
    if (dev && *dev) {   /* cgrc app dev: the files on disk, so a change shows after a reload */
        const char *vf = cgr_wv_env(1);
        bool bad = strstr(want, "..") != NULL;
        char *full = (char *)malloc(strlen(dev) + strlen(want) + 2);
        if (full) {
            if (!strcmp(want, "__cgr_dev/version")) strcpy(full, vf ? vf : "");
            else sprintf(full, "%s/%s", dev, want);
            FILE *f = bad || !*full ? NULL : fopen(full, "rb");
            if (f) {
                size_t cap = 65536, n = 0, k;
                r = (uint8_t *)malloc(cap);
                while (r && (k = fread(r + n, 1, cap - n, f)) > 0) {
                    n += k;
                    if (n == cap) { cap *= 2; uint8_t *nr = (uint8_t *)realloc(r, cap); if (!nr) { free(r); r = NULL; } else r = nr; }
                }
                fclose(f);
                *len = n;
            }
            free(full);
        }
        free(p);
        return r;
    }
    pthread_mutex_lock(&cgr_wv_assetmu);
    for (cgr_wv_asset *a = cgr_wv_assets; a; a = a->next)
        if (!strcmp(a->name, want)) {
            r = (uint8_t *)malloc(a->len ? a->len : 1);
            if (r) { memcpy(r, a->data, a->len); *len = a->len; }
            break;
        }
    pthread_mutex_unlock(&cgr_wv_assetmu);
    free(p);
    return r;
}

/* the MIME type of a file by its extension */
static const char *cgr_wv_mime(const char *path) {
    static const char *map[][2] = {
        { ".html", "text/html; charset=utf-8" }, { ".htm", "text/html; charset=utf-8" }, { ".css", "text/css; charset=utf-8" },
        { ".js", "text/javascript; charset=utf-8" }, { ".mjs", "text/javascript; charset=utf-8" },
        { ".json", "application/json" }, { ".map", "application/json" }, { ".svg", "image/svg+xml" }, { ".png", "image/png" },
        { ".jpg", "image/jpeg" }, { ".jpeg", "image/jpeg" }, { ".gif", "image/gif" }, { ".webp", "image/webp" },
        { ".ico", "image/x-icon" }, { ".woff", "font/woff" }, { ".woff2", "font/woff2" }, { ".ttf", "font/ttf" },
        { ".otf", "font/otf" }, { ".wasm", "application/wasm" }, { ".txt", "text/plain; charset=utf-8" },
        { ".xml", "application/xml" }, { ".pdf", "application/pdf" }, { ".mp3", "audio/mpeg" }, { ".mp4", "video/mp4" },
        { ".webm", "video/webm" }, { ".wav", "audio/wav" } };
    size_t n = strcspn(path, "?#");
    for (size_t i = 0; i < sizeof map / sizeof map[0]; i++) {
        size_t l = strlen(map[i][0]);
        if (n >= l && !strncasecmp(path + n - l, map[i][0], l)) return map[i][1];
    }
    if (n == 0 || path[n - 1] == '/') return "text/html; charset=utf-8";
    return "application/octet-stream";
}

/* the parts of the text argument of a dialog command: title \n rest (lines) */
static char *cgr_wv_part(const char *s, int k) {
    for (int i = 0; i < k && s; i++) {
        s = strchr(s, '\n');
        if (s) s++;
    }
    if (!s) return strdup("");
    size_t n = strcspn(s, "\n");
    char *r = (char *)malloc(n + 1);
    if (!r) cgr_panic("out of memory", 0);
    memcpy(r, s, n);
    r[n] = 0;
    return r;
}

static void cgr_wv_exec(cgr_wv_cmd *c);   /* on the GUI thread, per platform below */
static void cgr_wv_quit(void);           /* asks the GUI thread to end its event loop (per platform) */
static atomic_bool cgr_wv_ended;         /* the GUI thread has finished */

/* At the end of the program the GUI thread stops first, so the libraries of the system (WebKit) do not clean up
   while it still uses them. (Registered by the GUI thread after it has started: atexit runs the functions in reverse
   order, so this one comes before the clean-ups those libraries registered while starting.) */
static void cgr_wv_atexit(void) {
    cgr_wv_quit();
    for (int i = 0; i < 2000 && !atomic_load(&cgr_wv_ended); i++) {
        struct timespec ts = { 0, 1000000 };
        nanosleep(&ts, NULL);
    }
}

/* The text of a JSON value as WebView2 gives the result of a script: a string is decoded ("a\"b" -> a"b), null is
   empty, anything else stays as it is. (malloc'd) */
static char *cgr_wv_unjson(const char *j) {
    size_t n = strlen(j);
    if (!strcmp(j, "null")) return strdup("");
    if (n < 2 || j[0] != '"') return strdup(j);
    char *out = (char *)malloc(n + 1), *o = out;
    if (!out) cgr_panic("out of memory", 0);
    for (size_t i = 1; i < n - 1; i++) {
        char ch = j[i];
        if (ch != '\\' || i + 1 >= n - 1) { *o++ = ch; continue; }
        ch = j[++i];
        switch (ch) {
        case 'n': *o++ = '\n'; break;
        case 't': *o++ = '\t'; break;
        case 'r': *o++ = '\r'; break;
        case 'b': *o++ = '\b'; break;
        case 'f': *o++ = '\f'; break;
        case 'u': {
            unsigned v = 0;
            for (int k = 0; k < 4 && i + 1 < n - 1; k++) {
                char d = j[++i];
                v = v * 16 + (unsigned)(d >= '0' && d <= '9' ? d - '0' : (d | 32) - 'a' + 10);
            }
            if (v >= 0xD800 && v < 0xDC00 && i + 6 < n - 1 && j[i + 1] == '\\' && j[i + 2] == 'u') {   /* a surrogate pair */
                unsigned lo = 0;
                for (int k = 0; k < 4; k++) {
                    char d = j[i + 3 + k];
                    lo = lo * 16 + (unsigned)(d >= '0' && d <= '9' ? d - '0' : (d | 32) - 'a' + 10);
                }
                v = 0x10000 + ((v - 0xD800) << 10) + (lo - 0xDC00);
                i += 6;
            }
            if (v < 0x80) *o++ = (char)v;
            else if (v < 0x800) { *o++ = (char)(0xC0 | v >> 6); *o++ = (char)(0x80 | (v & 63)); }
            else if (v < 0x10000) { *o++ = (char)(0xE0 | v >> 12); *o++ = (char)(0x80 | (v >> 6 & 63)); *o++ = (char)(0x80 | (v & 63)); }
            else { *o++ = (char)(0xF0 | v >> 18); *o++ = (char)(0x80 | (v >> 12 & 63)); *o++ = (char)(0x80 | (v >> 6 & 63)); *o++ = (char)(0x80 | (v & 63)); }
            break;
        }
        default: *o++ = ch;
        }
    }
    *o = 0;
    return out;
}

#ifdef _WIN32
/* ---- Windows: WebView2 through COM. Only the methods cgr uses are called, by their place in the vtable (the order of
   the interfaces in WebView2.idl, which never changes for a published interface). */
#define CGR_VT(o) (*(void ***)(o))
#define CGR_COM(o, i, T) ((T)CGR_VT(o)[i])
typedef HRESULT (STDMETHODCALLTYPE *cgr_com0)(void *);
typedef ULONG (STDMETHODCALLTYPE *cgr_comrel)(void *);
#define CGR_RELEASE(o) CGR_COM(o, 2, cgr_comrel)(o)
#define CGR_ADDREF(o) CGR_COM(o, 1, cgr_comrel)(o)
#define CGR_WV_MSG (WM_APP + 1)

static DWORD cgr_wv_tid;               /* the GUI thread */
static HWND cgr_wv_msgwnd;             /* its message-only window: commands come as messages to it, which also arrive while
                                          a dialog runs its own message loop (a thread message would get lost there) */

/* a handler object (environment created, controller created, navigation completed): IUnknown + Invoke */
typedef struct cgr_wv_handler { void **vtbl; LONG refs; cgr_wv_win *w; cgr_wv_cmd *cmd; } cgr_wv_handler;
static HRESULT STDMETHODCALLTYPE cgr_wvh_qi(cgr_wv_handler *h, REFIID r, void **out) {
    /* A handler is IUnknown and its one handler interface (a WebView2 IID): refuse the system interfaces of COM
       (IMarshal and friends, xxxxxxxx-0000-0000-C000-000000000046), except IUnknown itself. */
    static const unsigned char com4[8] = { 0xC0, 0, 0, 0, 0, 0, 0, 0x46 };
    if (!memcmp(r->Data4, com4, 8) && r->Data2 == 0 && r->Data3 == 0 && r->Data1 != 0) {
        *out = NULL;
        return E_NOINTERFACE;
    }
    *out = h;
    InterlockedIncrement(&h->refs);
    return S_OK;
}
static ULONG STDMETHODCALLTYPE cgr_wvh_addref(cgr_wv_handler *h) { return (ULONG)InterlockedIncrement(&h->refs); }
static ULONG STDMETHODCALLTYPE cgr_wvh_release(cgr_wv_handler *h) {
    LONG r = InterlockedDecrement(&h->refs);
    if (!r) free(h);
    return (ULONG)r;
}
static void *cgr_wv_handler_new(void **vtbl, cgr_wv_win *w) {
    cgr_wv_handler *h = (cgr_wv_handler *)malloc(sizeof *h);
    if (!h) cgr_panic("out of memory", 0);
    h->vtbl = vtbl;
    h->refs = 1;
    h->w = w;
    h->cmd = NULL;
    return h;
}

static void cgr_wv_fit(cgr_wv_win *w) {   /* the web view fills the window */
    if (!w->ctrl) return;
    RECT r;
    GetClientRect(w->hwnd, &r);
    CGR_COM(w->ctrl, 6, HRESULT (STDMETHODCALLTYPE *)(void *, RECT))(w->ctrl, r);   /* put_Bounds */
}

/* ICoreWebView2NavigationCompletedEventHandler::Invoke */
static HRESULT STDMETHODCALLTYPE cgr_wvh_navdone(cgr_wv_handler *h, void *sender, void *args) {
    (void)sender;
    BOOL ok = FALSE;
    int status = 0;
    CGR_COM(args, 3, HRESULT (STDMETHODCALLTYPE *)(void *, BOOL *))(args, &ok);     /* get_IsSuccess */
    CGR_COM(args, 4, HRESULT (STDMETHODCALLTYPE *)(void *, int *))(args, &status);  /* get_WebErrorStatus */
    if (ok) {
        static bool first = true;
        if (first) { first = false; cgr_ptime("first page loaded"); }
        cgr_wv_loaded(h->w, NULL);
    } else if (status != 14) {   /* (14: canceled, because another page was started: its own event follows) */
        static const char *why[] = { "unknown error", "the certificate is for another name", "the certificate has expired",
            "the client certificate has errors", "the certificate was revoked", "the certificate is not valid",
            "the server cannot be reached", "the time limit passed", "invalid answer of the server",
            "the connection was aborted", "the connection was reset", "the network connection is gone",
            "cannot connect", "unknown host name" };
        char m[160];
        snprintf(m, sizeof m, "the page could not be loaded: %s", status >= 0 && status < 14 ? why[status] : "error");
        cgr_wv_loaded(h->w, m);
    }
    return S_OK;
}
static void *cgr_wv_vt_nav[] = { (void *)cgr_wvh_qi, (void *)cgr_wvh_addref, (void *)cgr_wvh_release, (void *)cgr_wvh_navdone };

/* ICoreWebView2ExecuteScriptCompletedHandler::Invoke: the result of a script, as JSON */
static HRESULT STDMETHODCALLTYPE cgr_wvh_scriptdone(cgr_wv_handler *h, HRESULT hr, LPCWSTR json) {
    if (!h->cmd) return S_OK;
    char *j = SUCCEEDED(hr) && json ? cgr_w_utf8(json) : NULL;
    h->cmd->res = j ? cgr_wv_unjson(j) : NULL;
    free(j);
    cgr_wv_done(h->cmd, SUCCEEDED(hr) ? NULL : "the script failed");
    h->cmd = NULL;
    return S_OK;
}
static void *cgr_wv_vt_script[] = { (void *)cgr_wvh_qi, (void *)cgr_wvh_addref, (void *)cgr_wvh_release, (void *)cgr_wvh_scriptdone };

/* ICoreWebView2PrintToPdfCompletedHandler::Invoke: the PDF of savePdf is written (or not) */
static HRESULT STDMETHODCALLTYPE cgr_wvh_pdfdone(cgr_wv_handler *h, HRESULT hr, BOOL ok) {
    if (!h->cmd) return S_OK;
    cgr_wv_done(h->cmd, SUCCEEDED(hr) && ok ? NULL : "the PDF cannot be written (does the folder exist, and is the file not open?)");
    h->cmd = NULL;
    return S_OK;
}
static void *cgr_wv_vt_pdf[] = { (void *)cgr_wvh_qi, (void *)cgr_wvh_addref, (void *)cgr_wvh_release, (void *)cgr_wvh_pdfdone };

/* CGR_WV_PDF: the page shown as a PDF file (ICoreWebView2_7::PrintToPdf), on the paper of the system (A4, or Letter
   where that is used) with the backgrounds of the page. The indices are those of WebView2.h. */
static void cgr_wv_pdf(cgr_wv_win *w, cgr_wv_cmd *c, const wchar_t *path) {
    static const GUID iid7 = { 0x79c24d83, 0x09a3, 0x45ae, { 0x94, 0x18, 0x48, 0x7f, 0x32, 0xa5, 0x87, 0x40 } };
    static const GUID iidenv6 = { 0xe59ee362, 0xacbd, 0x4857, { 0x9a, 0x8e, 0xd3, 0x64, 0x4d, 0x94, 0x59, 0xa9 } };
    typedef HRESULT (STDMETHODCALLTYPE *qi_t)(void *, REFIID, void **);
    void *v7 = NULL, *env6 = NULL, *ps = NULL;
    if (!w->view || FAILED(CGR_COM(w->view, 0, qi_t)(w->view, &iid7, &v7)) || !v7) {
        cgr_wv_done(c, "saving as PDF needs a newer WebView2 runtime (1.0.1185 or later)");
        return;
    }
    if (w->env && SUCCEEDED(CGR_COM(w->env, 0, qi_t)(w->env, &iidenv6, &env6)) && env6) {
        CGR_COM(env6, 14, HRESULT (STDMETHODCALLTYPE *)(void *, void **))(env6, &ps);   /* CreatePrintSettings */
        CGR_RELEASE(env6);
    }
    if (ps) {
        double pw = 8.27, ph = 11.69;   /* A4, in inches */
        wchar_t paper[8];
        if (GetLocaleInfoEx(LOCALE_NAME_USER_DEFAULT, LOCALE_IPAPERSIZE, paper, 8) && _wtoi(paper) == 1) pw = 8.5, ph = 11;
        CGR_COM(ps, 8, HRESULT (STDMETHODCALLTYPE *)(void *, double))(ps, pw);    /* put_PageWidth */
        CGR_COM(ps, 10, HRESULT (STDMETHODCALLTYPE *)(void *, double))(ps, ph);   /* put_PageHeight */
        CGR_COM(ps, 20, HRESULT (STDMETHODCALLTYPE *)(void *, BOOL))(ps, TRUE);   /* put_ShouldPrintBackgrounds */
    }
    cgr_wv_handler *h = (cgr_wv_handler *)cgr_wv_handler_new(cgr_wv_vt_pdf, w);
    h->cmd = c;
    wchar_t full[MAX_PATH * 4];   /* PrintToPdf wants an absolute path */
    if (!_wfullpath(full, path, MAX_PATH * 4)) wcsncpy(full, path, MAX_PATH * 4 - 1), full[MAX_PATH * 4 - 1] = 0;
    HRESULT hr = CGR_COM(v7, 80, HRESULT (STDMETHODCALLTYPE *)(void *, LPCWSTR, void *, void *))(v7, full, ps, h);   /* PrintToPdf */
    if (FAILED(hr)) h->cmd = NULL;
    CGR_RELEASE(h);
    if (ps) CGR_RELEASE(ps);
    CGR_RELEASE(v7);
    if (FAILED(hr)) cgr_wv_done(c, "the PDF cannot be made");
}

/* ICoreWebView2WebMessageReceivedEventHandler::Invoke: window.chrome.webview.postMessage(text) */
static HRESULT STDMETHODCALLTYPE cgr_wvh_message(cgr_wv_handler *h, void *sender, void *args) {
    (void)sender;
    LPWSTR t = NULL;
    if (SUCCEEDED(CGR_COM(args, 5, HRESULT (STDMETHODCALLTYPE *)(void *, LPWSTR *))(args, &t)) && t) {   /* TryGetWebMessageAsString */
        char *s = cgr_w_utf8(t);
        CoTaskMemFree(t);
        if (s && !strcmp(s, "\002drop")) {   /* dropped files: their paths are in the additional objects */
            free(s);
            void *list = NULL;
            if (!h->w->dropobjects || !h->w->wantdrop) return S_OK;
            CGR_COM(args, 6, HRESULT (STDMETHODCALLTYPE *)(void *, void **))(args, &list);   /* get_AdditionalObjects */
            if (!list) return S_OK;
            UINT n = 0;
            CGR_COM(list, 3, HRESULT (STDMETHODCALLTYPE *)(void *, UINT *))(list, &n);   /* get_Count */
            size_t cap = 64, len = 1;
            char *json = (char *)malloc(cap);
            strcpy(json, "[");
            for (UINT i = 0; i < n; i++) {
                void *f = NULL;
                LPWSTR path = NULL;
                CGR_COM(list, 4, HRESULT (STDMETHODCALLTYPE *)(void *, UINT, void **))(list, i, &f);   /* GetValueAtIndex */
                if (!f) continue;
                CGR_COM(f, 3, HRESULT (STDMETHODCALLTYPE *)(void *, LPWSTR *))(f, &path);   /* ICoreWebView2File::get_Path */
                CGR_RELEASE(f);
                if (!path) continue;
                char *u = cgr_w_utf8(path);
                CoTaskMemFree(path);
                if (!u) continue;
                for (char *q = u; *q; q++) if (*q == '\\') *q = '/';
                char *js = cgr_wv_jsonstr(u);
                free(u);
                while (len + strlen(js) + 3 > cap) { cap *= 2; json = (char *)realloc(json, cap); }
                if (len > 1) json[len++] = ',';
                strcpy(json + len, js);
                len += strlen(js);
                free(js);
            }
            CGR_RELEASE(list);
            strcpy(json + len, "]");
            cgr_wv_event(h->w, "cgr:drop", json);
            free(json);
            return S_OK;
        }
        if (s) cgr_wv_message(h->w, s);
    }
    return S_OK;
}
static void *cgr_wv_vt_msg[] = { (void *)cgr_wvh_qi, (void *)cgr_wvh_addref, (void *)cgr_wvh_release, (void *)cgr_wvh_message };

/* ICoreWebView2WebResourceRequestedEventHandler::Invoke: a request for https://cgr.localhost/... (an asset) */
static HRESULT STDMETHODCALLTYPE cgr_wvh_resource(cgr_wv_handler *h, void *sender, void *args) {
    (void)sender;
    cgr_wv_win *w = h->w;
    void *req = NULL;
    LPWSTR uri = NULL;
    if (!w->env || FAILED(CGR_COM(args, 3, HRESULT (STDMETHODCALLTYPE *)(void *, void **))(args, &req)) || !req) return S_OK;   /* get_Request */
    CGR_COM(req, 3, HRESULT (STDMETHODCALLTYPE *)(void *, LPWSTR *))(req, &uri);   /* get_Uri */
    char *u = uri ? cgr_w_utf8(uri) : NULL;
    if (uri) CoTaskMemFree(uri);
    CGR_RELEASE(req);
    if (!u) return S_OK;
    const char *path = strncmp(u, "https://cgr.localhost/", 22) ? "" : u + 22;
    size_t len = 0;
    uint8_t *data = cgr_wv_asset_get(path, &len);
    if (!data && w->assethandler && !atomic_load(&w->closed)) {   /* the asset handler of the window answers */
        void *def = NULL;
        CGR_COM(args, 6, HRESULT (STDMETHODCALLTYPE *)(void *, void **))(args, &def);   /* GetDeferral */
        if (def) {
            LPWSTR wm = NULL;
            void *content = NULL;
            uint8_t *body = NULL;
            size_t blen = 0;
            req = NULL;
            CGR_COM(args, 3, HRESULT (STDMETHODCALLTYPE *)(void *, void **))(args, &req);
            if (req) {
                CGR_COM(req, 5, HRESULT (STDMETHODCALLTYPE *)(void *, LPWSTR *))(req, &wm);         /* get_Method */
                CGR_COM(req, 7, HRESULT (STDMETHODCALLTYPE *)(void *, void **))(req, &content);     /* get_Content */
                CGR_RELEASE(req);
            }
            if (content) {   /* IStream: Read */
                size_t cap = 4096;
                body = (uint8_t *)malloc(cap);
                ULONG got = 0;
                while (body && SUCCEEDED(CGR_COM(content, 3, HRESULT (STDMETHODCALLTYPE *)(void *, void *, ULONG, ULONG *))(
                                   content, body + blen, (ULONG)(cap - blen), &got)) && got > 0) {
                    blen += got;
                    if (blen == cap) { cap *= 2; if (cap > (64u << 20)) break; body = (uint8_t *)realloc(body, cap); }
                }
                CGR_RELEASE(content);
            }
            char *method = wm ? cgr_w_utf8(wm) : NULL;
            if (wm) CoTaskMemFree(wm);
            CGR_ADDREF(args);
            int id = ++w->nextreq;
            cgr_wv_addreq(w, id, args, def);
            cgr_wv_asset_event(w, id, method ? method : "GET", u + 21, body, blen);
            free(method);
            free(body);
            free(u);
            return S_OK;
        }
    }
    void *stream = data ? (void *)SHCreateMemStream(data, (UINT)len) : NULL;
    wchar_t headers[240];
    swprintf(headers, 240, L"Content-Type: %hs\r\nAccess-Control-Allow-Origin: *%ls", data ? cgr_wv_mime(path) : "text/plain",
             cgr_wv_dev() ? L"\r\nCache-Control: no-store" : L"");
    void *resp = NULL;
    CGR_COM(w->env, 4, HRESULT (STDMETHODCALLTYPE *)(void *, void *, int, LPCWSTR, LPCWSTR, void **))(
        w->env, stream, data ? 200 : 404, data ? L"OK" : L"Not Found", headers, &resp);   /* CreateWebResourceResponse */
    if (resp) {
        CGR_COM(args, 5, HRESULT (STDMETHODCALLTYPE *)(void *, void *))(args, resp);   /* put_Response */
        CGR_RELEASE(resp);
    }
    if (stream) CGR_RELEASE(stream);
    free(data);
    free(u);
    return S_OK;
}
static void *cgr_wv_vt_res[] = { (void *)cgr_wvh_qi, (void *)cgr_wvh_addref, (void *)cgr_wvh_release, (void *)cgr_wvh_resource };

/* the key of a virtual key code (for the shortcuts), as cgr_wv_parsekey gives it */
static int cgr_wv_vkey(UINT vk) {
    if (vk >= 'A' && vk <= 'Z') return vk - 'A' + 'a';
    if (vk >= '0' && vk <= '9') return (int)vk;
    if (vk >= VK_F1 && vk <= VK_F24) return CGR_K_F1 + (int)(vk - VK_F1);
    switch (vk) {
    case VK_RETURN: return CGR_K_ENTER; case VK_ESCAPE: return CGR_K_ESCAPE; case VK_TAB: return CGR_K_TAB;
    case VK_SPACE: return CGR_K_SPACE; case VK_BACK: return CGR_K_BACKSPACE; case VK_DELETE: return CGR_K_DELETE;
    case VK_INSERT: return CGR_K_INSERT; case VK_HOME: return CGR_K_HOME; case VK_END: return CGR_K_END;
    case VK_PRIOR: return CGR_K_PAGEUP; case VK_NEXT: return CGR_K_PAGEDOWN; case VK_UP: return CGR_K_UP;
    case VK_DOWN: return CGR_K_DOWN; case VK_LEFT: return CGR_K_LEFT; case VK_RIGHT: return CGR_K_RIGHT;
    }
    UINT ch = MapVirtualKeyW(vk, MAPVK_VK_TO_CHAR) & 0x7fff;   /* punctuation: the character of the key */
    return ch ? (int)tolower((int)ch) : 0;
}
static int cgr_wv_mods(void) {
    return (GetKeyState(VK_CONTROL) < 0 ? 1 : 0) | (GetKeyState(VK_SHIFT) < 0 ? 2 : 0) | (GetKeyState(VK_MENU) < 0 ? 4 : 0);
}
/* a key pressed while the window (not the page) has the focus: a shortcut? */
static bool cgr_wv_trykey(cgr_wv_win *w, UINT vk) {
    int id = cgr_wv_findkey(w, cgr_wv_vkey(vk), cgr_wv_mods());
    if (!id) return false;
    char num[16];
    snprintf(num, sizeof num, "%d", id);
    cgr_wv_event(w, "cgr:menu", num);
    return true;
}
/* ICoreWebView2AcceleratorKeyPressedEventHandler::Invoke: a key with Ctrl, Alt or a function key in the page */
static HRESULT STDMETHODCALLTYPE cgr_wvh_accel(cgr_wv_handler *h, void *sender, void *args) {
    (void)sender;
    int kind = 0;
    UINT vk = 0;
    CGR_COM(args, 3, HRESULT (STDMETHODCALLTYPE *)(void *, int *))(args, &kind);   /* get_KeyEventKind */
    CGR_COM(args, 4, HRESULT (STDMETHODCALLTYPE *)(void *, UINT *))(args, &vk);   /* get_VirtualKey */
    if ((kind == 0 || kind == 2) && cgr_wv_trykey(h->w, vk))   /* KEY_DOWN, SYSTEM_KEY_DOWN */
        CGR_COM(args, 8, HRESULT (STDMETHODCALLTYPE *)(void *, BOOL))(args, TRUE);   /* put_Handled */
    return S_OK;
}
static void *cgr_wv_vt_accel[] = { (void *)cgr_wvh_qi, (void *)cgr_wvh_addref, (void *)cgr_wvh_release, (void *)cgr_wvh_accel };

typedef struct { BYTE A, R, G, B; } cgr_wv_rgba4;   /* COREWEBVIEW2_COLOR */
/* the background of the web view (ICoreWebView2Controller2::put_DefaultBackgroundColor): seen before the page
   paints, and through a transparent page; WebView2 knows only opaque and fully transparent */
static void cgr_wv_setbg(cgr_wv_win *w) {
    static const GUID iid = { 0xc979903e, 0xd4ca, 0x4228, { 0x92, 0xeb, 0x47, 0xee, 0x3f, 0xa9, 0x6e, 0xab } };
    void *c2 = NULL;
    if (!w->ctrl || FAILED(CGR_COM(w->ctrl, 0, HRESULT (STDMETHODCALLTYPE *)(void *, REFIID, void **))(w->ctrl, &iid, &c2)) || !c2) return;
    cgr_wv_rgba4 col = { (BYTE)(w->translucent || w->bgalpha < 128 ? 0 : 255), GetRValue(w->bg), GetGValue(w->bg), GetBValue(w->bg) };
    CGR_COM(c2, 27, HRESULT (STDMETHODCALLTYPE *)(void *, cgr_wv_rgba4))(c2, col);
    CGR_RELEASE(c2);
}

/* DwmSetWindowAttribute (dwmapi.dll, loaded when needed) */
static void cgr_wv_dwm(HWND h, DWORD attr, DWORD value) {
    static HRESULT (WINAPI *f)(HWND, DWORD, LPCVOID, DWORD);
    static bool tried;
    if (!tried) {
        tried = true;
        HMODULE m = LoadLibraryW(L"dwmapi.dll");
        if (m) f = (HRESULT (WINAPI *)(HWND, DWORD, LPCVOID, DWORD))(void *)GetProcAddress(m, "DwmSetWindowAttribute");
    }
    if (f) f(h, attr, &value, sizeof value);
}
/* Is Windows in dark mode (for apps)? */
static bool cgr_wv_isdark(void) {
    DWORD v = 1, size = sizeof v;
    if (RegGetValueW(HKEY_CURRENT_USER, L"Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize",
                     L"AppsUseLightTheme", RRF_RT_REG_DWORD, NULL, &v, &size) != ERROR_SUCCESS) return false;
    return v == 0;
}
/* the title bar of the window light or dark (DWMWA_USE_IMMERSIVE_DARK_MODE, Windows 10 20H1 and later) */
static void cgr_wv_titletheme(cgr_wv_win *w) {
    bool dark = w->theme == 2 || (w->theme == 0 && cgr_wv_isdark());
    cgr_wv_dwm(w->hwnd, 20, dark ? 1 : 0);
}

/* The colours of the system, a line each ("name #rrggbb"), after "dark 0|1" and "hc 0|1": the accent colour with its
   shades (AccentPalette of Explorer, else the accent of DWM), and the classic colours that a contrast theme sets. */
static void cgr_wv_hexline(char *out, size_t cap, const char *name, int r, int g, int b) {
    size_t n = strlen(out);
    snprintf(out + n, cap - n, "%s #%02x%02x%02x\n", name, r & 255, g & 255, b & 255);
}
static char *cgr_wv_syscolors(void) {
    size_t cap = 1024;
    char *out = (char *)calloc(cap, 1);
    if (!out) cgr_panic("out of memory", 0);
    HIGHCONTRASTW hc;
    memset(&hc, 0, sizeof hc);
    hc.cbSize = sizeof hc;
    bool on = SystemParametersInfoW(SPI_GETHIGHCONTRAST, sizeof hc, &hc, 0) && (hc.dwFlags & HCF_HIGHCONTRASTON);
    snprintf(out, cap, "dark %d\nhc %d\n", cgr_wv_isdark() ? 1 : 0, on ? 1 : 0);
    BYTE pal[32];
    DWORD size = sizeof pal;
    if (RegGetValueW(HKEY_CURRENT_USER, L"Software\\Microsoft\\Windows\\CurrentVersion\\Explorer\\Accent", L"AccentPalette",
                     RRF_RT_REG_BINARY, NULL, pal, &size) == ERROR_SUCCESS && size >= 28) {
        static const char *names[] = { "accentLight3", "accentLight2", "accentLight1", "accent", "accentDark1", "accentDark2", "accentDark3" };
        for (int i = 0; i < 7; i++) cgr_wv_hexline(out, cap, names[i], pal[4 * i], pal[4 * i + 1], pal[4 * i + 2]);
    } else {
        DWORD c = 0;
        size = sizeof c;
        if (RegGetValueW(HKEY_CURRENT_USER, L"Software\\Microsoft\\Windows\\DWM", L"AccentColor", RRF_RT_REG_DWORD, NULL, &c, &size) == ERROR_SUCCESS)
            cgr_wv_hexline(out, cap, "accent", (int)(c & 255), (int)((c >> 8) & 255), (int)((c >> 16) & 255));   /* (ABGR) */
    }
    static const struct { const char *name; int index; } sys[] = {
        { "window", COLOR_WINDOW }, { "windowText", COLOR_WINDOWTEXT }, { "buttonFace", COLOR_BTNFACE }, { "buttonText", COLOR_BTNTEXT },
        { "highlight", COLOR_HIGHLIGHT }, { "highlightText", COLOR_HIGHLIGHTTEXT }, { "grayText", COLOR_GRAYTEXT }, { "hotlight", COLOR_HOTLIGHT },
    };
    for (size_t i = 0; i < sizeof sys / sizeof sys[0]; i++) {
        COLORREF c = GetSysColor(sys[i].index);
        cgr_wv_hexline(out, cap, sys[i].name, GetRValue(c), GetGValue(c), GetBValue(c));
    }
    return out;
}

/* the screens, one line each: "x y width height workx worky workwidth workheight scale primary current" (in the
   pixels of the page: the size on the screen divided by its scale) */
typedef struct { char *out; HMONITOR cur; } cgr_wv_screenlist;
static BOOL CALLBACK cgr_wv_onmonitor(HMONITOR m, HDC dc, LPRECT r, LPARAM p) {
    (void)dc; (void)r;
    cgr_wv_screenlist *l = (cgr_wv_screenlist *)p;
    MONITORINFO mi = { sizeof mi };
    GetMonitorInfoW(m, &mi);
    UINT dx = 96, dy = 96;
    static HRESULT (WINAPI *gd)(HMONITOR, int, UINT *, UINT *);
    static bool tried;
    if (!tried) {
        tried = true;
        HMODULE sh = LoadLibraryW(L"shcore.dll");
        if (sh) gd = (HRESULT (WINAPI *)(HMONITOR, int, UINT *, UINT *))(void *)GetProcAddress(sh, "GetDpiForMonitor");
    }
    if (gd) gd(m, 0, &dx, &dy);   /* MDT_EFFECTIVE_DPI */
    int d = (int)dx;
    RECT a = mi.rcMonitor, wk = mi.rcWork;
    size_t n = strlen(l->out);
    l->out = (char *)realloc(l->out, n + 160);
    snprintf(l->out + n, 160, "%d %d %d %d %d %d %d %d %g %d %d\n", MulDiv(a.left, 96, d), MulDiv(a.top, 96, d),
             MulDiv(a.right - a.left, 96, d), MulDiv(a.bottom - a.top, 96, d), MulDiv(wk.left, 96, d), MulDiv(wk.top, 96, d),
             MulDiv(wk.right - wk.left, 96, d), MulDiv(wk.bottom - wk.top, 96, d), d / 96.0,
             (mi.dwFlags & MONITORINFOF_PRIMARY) ? 1 : 0, m == l->cur ? 1 : 0);
    return TRUE;
}

/* A message box with buttons of its own: a standard set (OK/Cancel, Yes/No, ...) whose buttons get the labels when
   the box is activated (a CBT hook of this thread, removed right then). */
static struct { HHOOK hook; int n, ids[3]; wchar_t *labels[3]; } cgr_wv_ask;
static LRESULT CALLBACK cgr_wv_askhook(int code, WPARAM wp, LPARAM lp) {
    if (code == HCBT_ACTIVATE && cgr_wv_ask.hook) {
        for (int i = 0; i < cgr_wv_ask.n; i++) SetDlgItemTextW((HWND)wp, cgr_wv_ask.ids[i], cgr_wv_ask.labels[i]);
        HHOOK h = cgr_wv_ask.hook;
        cgr_wv_ask.hook = NULL;
        UnhookWindowsHookEx(h);
        return 0;
    }
    return CallNextHookEx(NULL, code, wp, lp);
}

/* The items of a menu from lines "depth\tid\tlabel\tshortcut\tflags" (flags: p submenu, s separator, d disabled,
   h no item) into root (a menu bar or a popup menu); with keys the shortcuts become those of the window. */
static bool cgr_wv_buildmenu(cgr_wv_win *w, const char *s, HMENU root, bool keys) {
    HMENU stack[8];
    int depth = 0;
    stack[0] = root;
    if (keys) {
        free(w->keys);
        w->keys = NULL;
        w->nkeys = 0;
    }
    bool any = false;
    for (int k = 0;; k++) {
        char *line = cgr_wv_part(s, k);
        if (!*line) { free(line); break; }
        int d = atoi(line), id = 0;
        char *f1 = strchr(line, '\t'), *f2 = f1 ? strchr(f1 + 1, '\t') : NULL, *f3 = f2 ? strchr(f2 + 1, '\t') : NULL,
             *f4 = f3 ? strchr(f3 + 1, '\t') : NULL;
        if (!f4) { free(line); continue; }
        *f2 = *f3 = *f4 = 0;
        id = atoi(f1 + 1);
        const char *label = f2 + 1, *ks = f3 + 1, *flags = f4 + 1;
        int mods = 0, key = *ks ? cgr_wv_parsekey(ks, &mods) : 0;
        if (key && keys && !strchr(flags, 'd')) {   /* (a disabled item: its shortcut does nothing either) */
            w->keys = (struct cgr_wv_key *)realloc(w->keys, sizeof *w->keys * (size_t)(w->nkeys + 1));
            w->keys[w->nkeys].key = key;
            w->keys[w->nkeys].mods = mods;
            w->keys[w->nkeys++].id = id;
        }
        if (strchr(flags, 'h') || d < 1 || d > 7) { free(line); continue; }
        if (d > depth + 1) d = depth + 1;
        depth = d;
        HMENU parent = stack[d - 1];
        if (strchr(flags, 's')) AppendMenuW(parent, MF_SEPARATOR, 0, NULL);
        else if (strchr(flags, 'p')) {   /* a submenu: the next lines one deeper belong to it */
            HMENU sub = CreatePopupMenu();
            wchar_t *wl = cgr_w_wide(label);
            AppendMenuW(parent, MF_POPUP | (strchr(flags, 'd') ? MF_GRAYED : 0), (UINT_PTR)sub, wl ? wl : L"");
            free(wl);
            stack[d] = sub;
            any = true;
        } else {
            char text[600];
            snprintf(text, sizeof text, "%s%s%s", label, *ks ? "\t" : "", ks);
            wchar_t *wl = cgr_w_wide(text);
            AppendMenuW(parent, MF_STRING | (strchr(flags, 'd') ? MF_GRAYED : 0), (UINT_PTR)id, wl ? wl : L"");
            free(wl);
            any = true;
        }
        free(line);
    }
    return any;
}

/* ICoreWebView2CreateCoreWebView2ControllerCompletedHandler::Invoke */
static HRESULT STDMETHODCALLTYPE cgr_wvh_ctrldone(cgr_wv_handler *h, HRESULT hr, void *ctrl) {
    cgr_wv_win *w = h->w;
    if (atomic_load(&w->closed)) {
        if (SUCCEEDED(hr) && ctrl) CGR_COM(ctrl, 24, cgr_com0)(ctrl);   /* Close */
        return S_OK;
    }
    if (FAILED(hr) || !ctrl) {
        char m[96];
        snprintf(m, sizeof m, "WebView2 could not be started (error 0x%08lx)", (unsigned long)hr);
        if (w->opening) { cgr_wv_done(w->opening, m); w->opening = NULL; }
        atomic_store(&w->closed, true);
        DestroyWindow(w->hwnd);
        return S_OK;
    }
    cgr_ptime("WebView2: view ready");
    CGR_ADDREF(ctrl);
    w->ctrl = ctrl;
    CGR_COM(ctrl, 25, HRESULT (STDMETHODCALLTYPE *)(void *, void **))(ctrl, &w->view);   /* get_CoreWebView2 */
    void *settings = NULL;
    CGR_COM(w->view, 3, HRESULT (STDMETHODCALLTYPE *)(void *, void **))(w->view, &settings);   /* get_Settings */
    if (settings) {
        CGR_COM(settings, 12, HRESULT (STDMETHODCALLTYPE *)(void *, BOOL))(settings, w->devtools);   /* put_AreDevToolsEnabled */
        CGR_RELEASE(settings);
    }
    void *nav = cgr_wv_handler_new(cgr_wv_vt_nav, w);
    struct { int64_t value; } tok;
    CGR_COM(w->view, 15, HRESULT (STDMETHODCALLTYPE *)(void *, void *, void *))(w->view, nav, &tok);   /* add_NavigationCompleted */
    CGR_RELEASE(nav);
    {   /* the bridge in every page */
        wchar_t *wb = cgr_w_wide(cgr_wv_bridge);
        void *sh = cgr_wv_handler_new(cgr_wv_vt_script, w);
        CGR_COM(w->view, 27, HRESULT (STDMETHODCALLTYPE *)(void *, LPCWSTR, void *))(w->view, wb, sh);   /* AddScriptToExecuteOnDocumentCreated */
        free(wb);
        if (cgr_wv_devassets()) {   /* (runs at document creation: it waits for the load itself) */
            char dj[sizeof cgr_wv_devscript + 80];
            snprintf(dj, sizeof dj, "window.addEventListener('load',function(){%s});", cgr_wv_devscript);
            wchar_t *wd = cgr_w_wide(dj);
            CGR_COM(w->view, 27, HRESULT (STDMETHODCALLTYPE *)(void *, LPCWSTR, void *))(w->view, wd, sh);
            free(wd);
        }
        CGR_RELEASE(sh);
    }
    {   /* the assets */
        CGR_COM(w->view, 57, HRESULT (STDMETHODCALLTYPE *)(void *, LPCWSTR, int))(w->view, L"https://cgr.localhost/*", 0);   /* AddWebResourceRequestedFilter(ALL) */
        void *rh = cgr_wv_handler_new(cgr_wv_vt_res, w);
        CGR_COM(w->view, 55, HRESULT (STDMETHODCALLTYPE *)(void *, void *, void *))(w->view, rh, &tok);   /* add_WebResourceRequested */
        CGR_RELEASE(rh);
    }
    {   /* the shortcuts */
        void *ah = cgr_wv_handler_new(cgr_wv_vt_accel, w);
        CGR_COM(ctrl, 19, HRESULT (STDMETHODCALLTYPE *)(void *, void *, void *))(ctrl, ah, &tok);   /* add_AcceleratorKeyPressed */
        CGR_RELEASE(ah);
    }
    void *msg = cgr_wv_handler_new(cgr_wv_vt_msg, w);
    CGR_COM(w->view, 34, HRESULT (STDMETHODCALLTYPE *)(void *, void *, void *))(w->view, msg, &tok);   /* add_WebMessageReceived */
    CGR_RELEASE(msg);
    if (w->hasbg || w->translucent) cgr_wv_setbg(w);
    cgr_wv_fit(w);
    CGR_COM(ctrl, 4, HRESULT (STDMETHODCALLTYPE *)(void *, BOOL))(ctrl, TRUE);   /* put_IsVisible */
    CGR_COM(ctrl, 12, HRESULT (STDMETHODCALLTYPE *)(void *, int))(ctrl, 0);      /* MoveFocus(programmatic) */
    if (w->opening) { cgr_wv_done(w->opening, NULL); w->opening = NULL; }
    return S_OK;
}
static void *cgr_wv_vt_ctrl[] = { (void *)cgr_wvh_qi, (void *)cgr_wvh_addref, (void *)cgr_wvh_release, (void *)cgr_wvh_ctrldone };

/* ICoreWebView2CreateCoreWebView2EnvironmentCompletedHandler::Invoke */
static HRESULT STDMETHODCALLTYPE cgr_wvh_envdone(cgr_wv_handler *h, HRESULT hr, void *env) {
    cgr_wv_win *w = h->w;
    if (atomic_load(&w->closed)) return S_OK;
    if (FAILED(hr) || !env) {
        char m[96];
        snprintf(m, sizeof m, "WebView2 could not be started (error 0x%08lx)", (unsigned long)hr);
        if (w->opening) { cgr_wv_done(w->opening, m); w->opening = NULL; }
        atomic_store(&w->closed, true);
        DestroyWindow(w->hwnd);
        return S_OK;
    }
    cgr_ptime("WebView2: environment ready");
    CGR_ADDREF(env);
    w->env = env;
    LPWSTR ver = NULL;   /* the paths of dropped files need runtime 113 or later */
    CGR_COM(env, 5, HRESULT (STDMETHODCALLTYPE *)(void *, LPWSTR *))(env, &ver);   /* get_BrowserVersionString */
    if (ver) { w->dropobjects = _wtoi(ver) >= 113; CoTaskMemFree(ver); }
    void *ch = cgr_wv_handler_new(cgr_wv_vt_ctrl, w);
    CGR_COM(env, 3, HRESULT (STDMETHODCALLTYPE *)(void *, HWND, void *))(env, w->hwnd, ch);   /* CreateCoreWebView2Controller */
    CGR_RELEASE(ch);
    return S_OK;
}
static void *cgr_wv_vt_env[] = { (void *)cgr_wvh_qi, (void *)cgr_wvh_addref, (void *)cgr_wvh_release, (void *)cgr_wvh_envdone };

/* Start making a WebView2 environment, without WebView2Loader.dll: the runtime that Windows has installed (the Edge
   WebView2 Runtime, found through the registry as the loader of the SDK does it), or a WebView2Loader.dll if the
   program comes with one. The data of the web view (cache, cookies) goes to %LOCALAPPDATA%\cgr\webview\<program>. */
static const char *cgr_wv_create_env(void *handler) {
    static wchar_t udd[MAX_PATH * 2];
    if (!udd[0]) {
        wchar_t exe[MAX_PATH], *base;
        GetModuleFileNameW(NULL, exe, MAX_PATH);
        base = wcsrchr(exe, L'\\');
        base = base ? base + 1 : exe;
        wchar_t *dot = wcsrchr(base, L'.');
        if (dot) *dot = 0;
        const wchar_t *lad = _wgetenv(L"LOCALAPPDATA");
        if (!lad) lad = L".";
        swprintf(udd, MAX_PATH * 2, L"%ls\\cgr", lad);
        CreateDirectoryW(udd, NULL);
        swprintf(udd, MAX_PATH * 2, L"%ls\\cgr\\webview", lad);
        CreateDirectoryW(udd, NULL);
        swprintf(udd, MAX_PATH * 2, L"%ls\\cgr\\webview\\%ls", lad, base);
    }
    /* sound may play without a click first (WebView2 is Chromium, which normally waits for the user): the extra
       arguments of the browser, added to what the environment may already give it */
    {
        static const wchar_t *autoplay = L"--autoplay-policy=no-user-gesture-required";
        wchar_t old[2048] = L"", now[2200];
        DWORD n = GetEnvironmentVariableW(L"WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", old, 2048);
        if (n < 2048 && !wcsstr(old, L"autoplay-policy")) {
            swprintf(now, 2200, n > 0 ? L"%ls %ls" : L"%ls%ls", old, autoplay);
            SetEnvironmentVariableW(L"WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", now);
        }
    }
    cgr_ptime("WebView2: starting");
    HMODULE lib = LoadLibraryW(L"WebView2Loader.dll");
    if (lib) {
        typedef HRESULT (STDMETHODCALLTYPE *create_t)(PCWSTR, PCWSTR, void *, void *);
        create_t f = (create_t)(void *)GetProcAddress(lib, "CreateCoreWebView2EnvironmentWithOptions");
        if (f) return SUCCEEDED(f(NULL, udd, NULL, handler)) ? NULL : "WebView2Loader.dll could not start WebView2";
    }
    static const wchar_t *key = L"SOFTWARE\\Microsoft\\EdgeUpdate\\ClientState\\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}";
    HKEY roots[2] = { HKEY_LOCAL_MACHINE, HKEY_CURRENT_USER };
    for (int i = 0; i < 2; i++) {
        HKEY k;
        if (RegOpenKeyExW(roots[i], key, 0, KEY_READ | KEY_WOW64_32KEY, &k) != ERROR_SUCCESS) continue;
        wchar_t dir[MAX_PATH];
        DWORD size = sizeof dir - sizeof(wchar_t), type = 0;
        LONG r = RegQueryValueExW(k, L"EBWebView", NULL, &type, (BYTE *)dir, &size);
        RegCloseKey(k);
        if (r != ERROR_SUCCESS || type != REG_SZ) continue;
        dir[size / sizeof(wchar_t)] = 0;
        wchar_t dll[MAX_PATH * 2];
        swprintf(dll, MAX_PATH * 2, L"%ls\\EBWebView\\x64\\EmbeddedBrowserWebView.dll", dir);
        HMODULE m = LoadLibraryW(dll);
        if (!m) continue;
        typedef HRESULT (STDMETHODCALLTYPE *internal_t)(BOOL, int, PCWSTR, void *, void *);
        internal_t f = (internal_t)(void *)GetProcAddress(m, "CreateWebViewEnvironmentWithOptionsInternal");
        if (!f) continue;
        return SUCCEEDED(f(TRUE, 0, udd, NULL, handler)) ? NULL : "the WebView2 runtime could not be started";
    }
    return "the Microsoft Edge WebView2 Runtime is not installed (https://developer.microsoft.com/microsoft-edge/webview2)";
}

/* ---- the tray (Shell_NotifyIcon, with the window as the receiver of its messages) and notifications (a balloon
   of a tray icon, which Windows 10 and 11 show as a notification) ---- */
#define CGR_WV_TRAYMSG (WM_APP + 10)
struct cgr_wv_tray { UINT id; char *menutext; HICON icon; bool owned, added; NOTIFYICONDATAW nid; };
static UINT cgr_wv_taskbarmsg;          /* "TaskbarCreated": the shell started again, the icons must come back */
static bool cgr_wv_tempicon;            /* the icon that only shows a notification (no tray of a window) */
static HICON cgr_wv_appicon(void) {
    HICON i = LoadIconW(GetModuleHandleW(NULL), MAKEINTRESOURCEW(1));
    return i ? i : LoadIconW(NULL, (LPCWSTR)IDI_APPLICATION);
}
static void cgr_wv_trayadd(struct cgr_wv_tray *t) {
    if (!Shell_NotifyIconW(NIM_ADD, &t->nid)) return;
    t->added = true;
    t->nid.uVersion = NOTIFYICON_VERSION_4;
    Shell_NotifyIconW(NIM_SETVERSION, &t->nid);
}
/* CGR_WV_TRAY: s = tooltip \n menu lines, data = the icon (PNG; none: the icon of the program) */
static const char *cgr_wv_trayset(cgr_wv_win *w, cgr_wv_cmd *c) {
    static UINT ntrays;
    struct cgr_wv_tray *t = w->tray;
    HICON icon = NULL;
    if (c->len) {
        icon = CreateIconFromResourceEx(c->data, (DWORD)c->len, TRUE, 0x00030000, GetSystemMetrics(SM_CXSMICON),
                                        GetSystemMetrics(SM_CYSMICON), LR_DEFAULTCOLOR);
        if (!icon) return "the icon of the tray is not an image (PNG)";
    }
    if (!t) {
        t = (struct cgr_wv_tray *)calloc(1, sizeof *t);
        if (!t) cgr_panic("out of memory", 0);
        t->id = ++ntrays;
        w->tray = t;
    }
    char *tip = cgr_wv_part(c->s, 0), *nl = strchr(c->s, '\n');
    free(t->menutext);
    t->menutext = strdup(nl ? nl + 1 : "");
    if (t->owned && t->icon) DestroyIcon(t->icon);
    t->icon = icon ? icon : cgr_wv_appicon();
    t->owned = icon != NULL;
    t->nid.cbSize = sizeof t->nid;
    t->nid.hWnd = w->hwnd;
    t->nid.uID = t->id;
    t->nid.uFlags = NIF_ICON | NIF_TIP | NIF_MESSAGE | NIF_SHOWTIP;
    t->nid.uCallbackMessage = CGR_WV_TRAYMSG;
    t->nid.hIcon = t->icon;
    wchar_t *wt = cgr_w_wide(tip);
    t->nid.szTip[0] = 0;
    if (wt) { wcsncpy(t->nid.szTip, wt, 127); t->nid.szTip[127] = 0; free(wt); }
    free(tip);
    if (!t->added) cgr_wv_trayadd(t);
    else Shell_NotifyIconW(NIM_MODIFY, &t->nid);
    return t->added ? NULL : "the icon could not be put in the tray";
}
static void cgr_wv_trayoff(cgr_wv_win *w) {
    struct cgr_wv_tray *t = w->tray;
    if (!t || !t->added) return;
    Shell_NotifyIconW(NIM_DELETE, &t->nid);
    t->added = false;
}
/* a message of the tray icon of window w (version 4: the event in LOWORD(lp), the place in wp) */
static void cgr_wv_traymsg(cgr_wv_win *w, WPARAM wp, LPARAM lp) {
    struct cgr_wv_tray *t = w->tray;
    if (!t) return;
    UINT ev = LOWORD(lp);
    if (ev == NIN_SELECT || ev == NIN_KEYSELECT) cgr_wv_event(w, "cgr:tray", "null");
    else if (ev == WM_CONTEXTMENU) {
        HMENU menu = CreatePopupMenu();
        if (cgr_wv_buildmenu(w, t->menutext, menu, false)) {
            SetForegroundWindow(w->hwnd);   /* (so the menu closes when the user clicks elsewhere) */
            int id = (int)TrackPopupMenu(menu, TPM_RETURNCMD | TPM_RIGHTBUTTON | TPM_NONOTIFY, (short)LOWORD(wp),
                                         (short)HIWORD(wp), 0, w->hwnd, NULL);
            PostMessageW(w->hwnd, WM_NULL, 0, 0);
            if (id > 0) {
                char num[16];
                snprintf(num, sizeof num, "%d", id);
                cgr_wv_event(w, "cgr:menu", num);
            }
        }
        DestroyMenu(menu);
    }
}
/* a notification: the balloon of the tray icon of a window, or of an icon of its own that goes when it is gone */
static const char *cgr_wv_notify(cgr_wv_cmd *c) {
    char *title = cgr_wv_part(c->s, 0), *nl = strchr(c->s, '\n');
    wchar_t *wt = cgr_w_wide(title), *wx = cgr_w_wide(nl ? nl + 1 : "");
    free(title);
    cgr_wv_win *tw = NULL;
    for (cgr_wv_win *w = cgr_wv_wins; w && !tw; w = w->nextwin)
        if (!atomic_load(&w->closed) && w->tray && w->tray->added) tw = w;
    NOTIFYICONDATAW nid;
    memset(&nid, 0, sizeof nid);
    nid.cbSize = sizeof nid;
    DWORD how = NIM_MODIFY;
    if (tw) {
        nid.hWnd = tw->hwnd;
        nid.uID = tw->tray->id;
        nid.uFlags = NIF_INFO;
    } else {
        nid.hWnd = cgr_wv_msgwnd;
        nid.uID = 0xC0DE;
        nid.uFlags = NIF_ICON | NIF_TIP | NIF_MESSAGE | NIF_INFO;
        nid.uCallbackMessage = CGR_WV_TRAYMSG;
        nid.hIcon = cgr_wv_appicon();
        wchar_t exe[MAX_PATH], *base;
        GetModuleFileNameW(NULL, exe, MAX_PATH);
        base = wcsrchr(exe, L'\\');
        wcsncpy(nid.szTip, base ? base + 1 : exe, 127);
        if (!cgr_wv_tempicon) how = NIM_ADD;
    }
    if (wt) wcsncpy(nid.szInfoTitle, wt, 63);
    if (wx) wcsncpy(nid.szInfo, wx, 255);
    nid.dwInfoFlags = NIIF_INFO;
    free(wt);
    free(wx);
    if (!Shell_NotifyIconW(how, &nid)) return "the notification could not be shown";
    if (how == NIM_ADD) {
        cgr_wv_tempicon = true;
        nid.uVersion = NOTIFYICON_VERSION_4;
        Shell_NotifyIconW(NIM_SETVERSION, &nid);
    }
    return NULL;
}
static void cgr_wv_tempicon_off(void) {
    if (!cgr_wv_tempicon) return;
    NOTIFYICONDATAW nid;
    memset(&nid, 0, sizeof nid);
    nid.cbSize = sizeof nid;
    nid.hWnd = cgr_wv_msgwnd;
    nid.uID = 0xC0DE;
    Shell_NotifyIconW(NIM_DELETE, &nid);
    cgr_wv_tempicon = false;
}

static void cgr_wv_outer(int width, int height, DWORD style, int *ow, int *oh);
#define CGR_WV_BUSYTIMER 7701
static void cgr_wv_busywatch(void) { SetTimer(cgr_wv_msgwnd, CGR_WV_BUSYTIMER, CGR_WV_BUSYWAIT, NULL); }
static LRESULT CALLBACK cgr_wv_wndproc(HWND hwnd, UINT m, WPARAM wp, LPARAM lp) {
    if (m == CGR_WV_MSG && hwnd == cgr_wv_msgwnd) {
        cgr_wv_exec((cgr_wv_cmd *)lp);
        return 0;
    }
    if (m == CGR_WV_MSG + 1 && hwnd == cgr_wv_msgwnd) {
        PostQuitMessage(0);
        return 0;
    }
    if (m == WM_TIMER && hwnd == cgr_wv_msgwnd && wp == CGR_WV_BUSYTIMER) {
        KillTimer(hwnd, CGR_WV_BUSYTIMER);
        cgr_wv_busycheck();
        return 0;
    }
    if (m == CGR_WV_MSG + 2 && hwnd == cgr_wv_msgwnd) {   /* messages of later instances (singleInstance) */
        cgr_wv_sflush();
        return 0;
    }
    if (m == CGR_WV_TRAYMSG && hwnd == cgr_wv_msgwnd) {   /* the icon of a notification: gone with the notification */
        UINT ev = LOWORD(lp);
        if (ev == NIN_BALLOONTIMEOUT || ev == NIN_BALLOONUSERCLICK || ev == NIN_BALLOONHIDE) cgr_wv_tempicon_off();
        return 0;
    }
    cgr_wv_win *w = (cgr_wv_win *)GetWindowLongPtrW(hwnd, GWLP_USERDATA);
    if (m == cgr_wv_taskbarmsg && m && w && w->tray && w->tray->added) {   /* Explorer started again */
        w->tray->added = false;
        cgr_wv_trayadd(w->tray);
        return 0;
    }
    switch (m) {
    case CGR_WV_TRAYMSG:
        if (w) cgr_wv_traymsg(w, wp, lp);
        return 0;
    case WM_SIZE:
        if (w) cgr_wv_fit(w);
        break;
    case WM_SETFOCUS:
        if (w && w->ctrl) CGR_COM(w->ctrl, 12, HRESULT (STDMETHODCALLTYPE *)(void *, int))(w->ctrl, 0);
        break;
    case WM_ERASEBKGND:
        if (w && (w->hasbg || w->translucent)) {   /* (black is transparent where the frame is extended) */
            RECT r;
            GetClientRect(hwnd, &r);
            HBRUSH b = CreateSolidBrush(w->translucent ? RGB(0, 0, 0) : w->bg);
            FillRect((HDC)wp, &r, b);
            DeleteObject(b);
            return 1;
        }
        break;
    case WM_SETTINGCHANGE:
        if (w && !wp && lp && !wcscmp((LPCWSTR)lp, L"ImmersiveColorSet")) {   /* the light or dark mode of Windows changed */
            int dark = cgr_wv_isdark();
            if (w->theme == 0) cgr_wv_titletheme(w);
            if (dark != w->lastdark) {
                w->lastdark = dark;
                cgr_wv_event(w, "cgr:theme", dark ? "true" : "false");
            }
        }
        /* the accent colour, light or dark, or a contrast theme (SPI_SETHIGHCONTRAST) */
        if (w && ((!wp && lp && !wcscmp((LPCWSTR)lp, L"ImmersiveColorSet")) || wp == SPI_SETHIGHCONTRAST)) cgr_wv_event(w, "cgr:syscolors", "null");
        break;
    case WM_SYSCOLORCHANGE:
    case 0x0320:   /* WM_DWMCOLORIZATIONCOLORCHANGED: the accent colour */
        if (w) cgr_wv_event(w, "cgr:syscolors", "null");
        break;
    case WM_CLOSE:
        if (w && w->closehook && !atomic_load(&w->closed)) cgr_wv_event(w, "cgr:close", "null");   /* cgr decides */
        else DestroyWindow(hwnd);
        return 0;
    case WM_COMMAND:
        if (w && HIWORD(wp) == 0 && LOWORD(wp) > 0) {   /* a menu item */
            char num[16];
            snprintf(num, sizeof num, "%d", (int)LOWORD(wp));
            cgr_wv_event(w, "cgr:menu", num);
            return 0;
        }
        break;
    case WM_GETMINMAXINFO:
        if (w && (w->minw || w->minh || w->maxw || w->maxh)) {
            MINMAXINFO *mm = (MINMAXINFO *)lp;
            DWORD style = (DWORD)GetWindowLongW(hwnd, GWL_STYLE);
            int ow, oh;
            if (w->minw || w->minh) {
                cgr_wv_outer(w->minw, w->minh, style, &ow, &oh);
                if (w->minw) mm->ptMinTrackSize.x = ow;
                if (w->minh) mm->ptMinTrackSize.y = oh + (w->menu ? GetSystemMetrics(SM_CYMENU) : 0);
            }
            if (w->maxw || w->maxh) {
                cgr_wv_outer(w->maxw ? w->maxw : 30000, w->maxh ? w->maxh : 30000, style, &ow, &oh);
                mm->ptMaxTrackSize.x = ow;
                mm->ptMaxTrackSize.y = oh + (w->menu ? GetSystemMetrics(SM_CYMENU) : 0);
            }
            return 0;
        }
        break;
    case WM_DESTROY:
        if (w) {
            if (w->ctrl) {
                CGR_COM(w->ctrl, 24, cgr_com0)(w->ctrl);   /* Close */
                if (w->view) CGR_RELEASE(w->view);
                CGR_RELEASE(w->ctrl);
                w->ctrl = w->view = NULL;
            }
            if (w->env) { CGR_RELEASE(w->env); w->env = NULL; }
            while (w->reqs) {   /* asset requests without an answer */
                struct cgr_wv_req *r = w->reqs;
                w->reqs = r->next;
                CGR_COM(r->deferral, 3, cgr_com0)(r->deferral);   /* Complete */
                CGR_RELEASE(r->deferral);
                CGR_RELEASE(r->obj);
                free(r);
            }
            cgr_wv_trayoff(w);
            if (w->bigicon) { DestroyIcon(w->bigicon); w->bigicon = NULL; }
            if (w->smallicon) { DestroyIcon(w->smallicon); w->smallicon = NULL; }
            cgr_wv_gone(w);
        }
        return 0;
    }
    return DefWindowProcW(hwnd, m, wp, lp);
}

/* the size of the window for a page of width x height (logical pixels, scaled for the screen) */
static void cgr_wv_outer(int width, int height, DWORD style, int *ow, int *oh) {
    UINT dpi = 96;
    HMODULE u = GetModuleHandleW(L"user32.dll");
    typedef UINT (WINAPI *dpi_t)(void);
    dpi_t f = u ? (dpi_t)(void *)GetProcAddress(u, "GetDpiForSystem") : NULL;
    if (f) dpi = f();
    RECT r = { 0, 0, MulDiv(width, (int)dpi, 96), MulDiv(height, (int)dpi, 96) };
    AdjustWindowRect(&r, style, FALSE);
    *ow = r.right - r.left;
    *oh = r.bottom - r.top;
}

static void cgr_wv_exec(cgr_wv_cmd *c) {
    cgr_wv_win *w = c->w;
    if (c->op != CGR_WV_OPEN && c->op != CGR_WV_WAIT && c->op != CGR_WV_CLOSE && atomic_load(&w->closed)) {
        cgr_wv_done(c, "the window is closed");
        return;
    }
    wchar_t *ws = c->s ? cgr_w_wide(c->s) : NULL;
    if (c->s && !ws) { cgr_wv_done(c, "the text is not valid UTF-8"); return; }
    switch (c->op) {
    case CGR_WV_OPEN: {   /* s: title \n background */
        char *bgs = cgr_wv_part(c->s, 1), *nl = strchr(c->s, '\n');
        if (nl) { *nl = 0; free(ws); ws = cgr_w_wide(c->s); }
        int r, g, b, al;
        if (cgr_wv_color(bgs, &r, &g, &b, &al)) { w->hasbg = true; w->bg = RGB(r, g, b); w->bgalpha = (BYTE)al; }
        free(bgs);
        w->translucent = (c->flags & CGR_WVO_TRANSLUCENT) != 0;
        w->backdrop = (c->flags >> 6) & 3;
        w->theme = (c->flags & CGR_WVO_DARK) ? 2 : (c->flags & CGR_WVO_LIGHT) ? 1 : 0;
        w->lastdark = cgr_wv_isdark();
        DWORD style = WS_OVERLAPPEDWINDOW;
        if (c->fixed) style &= ~(DWORD)(WS_THICKFRAME | WS_MAXIMIZEBOX);
        if (c->flags & CGR_WVO_FRAMELESS) style = WS_POPUP | WS_SYSMENU | WS_MINIMIZEBOX | WS_MAXIMIZEBOX | (c->fixed ? 0 : WS_THICKFRAME);
        int ow, oh;
        cgr_wv_outer(c->a, c->b, style, &ow, &oh);
        w->devtools = c->devtools || cgr_wv_dev();
        w->minw = c->minw;
        w->minh = c->minh;
        w->hwnd = CreateWindowExW((c->flags & CGR_WVO_TOP) ? WS_EX_TOPMOST : 0, L"cgr_webview", ws, style, CW_USEDEFAULT,
                                  CW_USEDEFAULT, ow, oh, NULL, NULL, GetModuleHandleW(NULL), NULL);
        if (!w->hwnd) { atomic_store(&w->closed, true); cgr_wv_done(c, "cannot create a window"); break; }
        SetWindowLongPtrW(w->hwnd, GWLP_USERDATA, (LONG_PTR)w);
        cgr_ptime("window created");
        w->nextwin = cgr_wv_wins;
        cgr_wv_wins = w;
        cgr_wv_titletheme(w);
        if (w->translucent || w->backdrop) {   /* the frame (and its backdrop material) under the whole window */
            static HRESULT (WINAPI *ext)(HWND, const int *);
            static bool tried;
            if (!tried) {
                tried = true;
                HMODULE dm = LoadLibraryW(L"dwmapi.dll");
                if (dm) ext = (HRESULT (WINAPI *)(HWND, const int *))(void *)GetProcAddress(dm, "DwmExtendFrameIntoClientArea");
            }
            static const int margins[4] = { -1, -1, -1, -1 };
            if (ext) ext(w->hwnd, margins);
            w->translucent = true;
            if (w->backdrop) cgr_wv_dwm(w->hwnd, 38, (DWORD)(w->backdrop + 1));   /* DWMWA_SYSTEMBACKDROP_TYPE: 2 mica, 3 acrylic, 4 tabbed */
        }
        if (!(c->flags & CGR_WVO_HIDDEN)) {
            ShowWindow(w->hwnd, SW_SHOWNORMAL);
            UpdateWindow(w->hwnd);
            SetForegroundWindow(w->hwnd);
        }
        w->opening = c;
        void *eh = cgr_wv_handler_new(cgr_wv_vt_env, w);
        const char *e = cgr_wv_create_env(eh);
        CGR_RELEASE(eh);
        if (e) {
            w->opening = NULL;
            atomic_store(&w->closed, true);
            DestroyWindow(w->hwnd);
            cgr_wv_done(c, e);
        }
        break;
    }
    case CGR_WV_HTML:
    case CGR_WV_URL: {
        HRESULT hr = CGR_COM(w->view, c->op == CGR_WV_HTML ? 6 : 5, HRESULT (STDMETHODCALLTYPE *)(void *, LPCWSTR))(w->view, ws);
        if (FAILED(hr)) cgr_wv_done(c, c->op == CGR_WV_URL ? "not a valid URL" : "the page cannot be shown (too large?)");
        else cgr_wv_start_load(w, c);   /* NavigateToString / Navigate */
        break;
    }
    case CGR_WV_TITLE:
        SetWindowTextW(w->hwnd, ws);
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_SIZE:
        cgr_wv_winop(w, "size", "", c->a, c->b, NULL);
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_CLOSE:
        w->progclose = true;
        if (!atomic_load(&w->closed)) DestroyWindow(w->hwnd);
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_PAGETITLE:     /* (the document itself knows its title right after loading; the browser later) */
    case CGR_WV_EVAL:
    case CGR_WV_REPLY: {
        cgr_wv_handler *h = (cgr_wv_handler *)cgr_wv_handler_new(cgr_wv_vt_script, w);
        h->cmd = c->op == CGR_WV_REPLY ? NULL : c;
        HRESULT hr = CGR_COM(w->view, 29, HRESULT (STDMETHODCALLTYPE *)(void *, LPCWSTR, void *))(
            w->view, c->op == CGR_WV_PAGETITLE ? L"document.title" : ws, h);   /* ExecuteScript */
        CGR_RELEASE(h);
        if (FAILED(hr)) cgr_wv_done(c, "cannot run a script in the page");
        else if (c->op == CGR_WV_REPLY) cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_BIND: {        /* in every page from now on, and in the page that is shown */
        char *js = cgr_wv_bind_script(c->s);
        wchar_t *wjs = cgr_w_wide(js);
        free(js);
        void *h = cgr_wv_handler_new(cgr_wv_vt_script, w);
        CGR_COM(w->view, 27, HRESULT (STDMETHODCALLTYPE *)(void *, LPCWSTR, void *))(w->view, wjs, h);   /* AddScriptToExecuteOnDocumentCreated */
        CGR_COM(w->view, 29, HRESULT (STDMETHODCALLTYPE *)(void *, LPCWSTR, void *))(w->view, wjs, h);   /* ExecuteScript */
        CGR_RELEASE(h);
        free(wjs);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_OPENFILE:
    case CGR_WV_SAVEFILE: {   /* s: title \n directory \n name \n filters ("Name\tpattern;pattern" per line); a: several */
        wchar_t *file = (wchar_t *)calloc(65536, sizeof(wchar_t));
        char *title = cgr_wv_part(c->s, 0), *dir = cgr_wv_part(c->s, 1), *name = cgr_wv_part(c->s, 2);
        wchar_t *wtitle = cgr_w_wide(title), *wdir = *dir ? cgr_w_wide(dir) : NULL;
        if (wdir) for (wchar_t *q = wdir; *q; q++) if (*q == L'/') *q = L'\\';
        if (*name) { wchar_t *wn = cgr_w_wide(name); if (wn) { wcsncpy(file, wn, 32767); free(wn); } }
        wchar_t filter[8192];   /* "Name (patterns)\0patterns\0...All files\0*.*\0\0" */
        size_t fn = 0;
        for (int k = 3;; k++) {
            char *line = cgr_wv_part(c->s, k);
            if (!*line) { free(line); break; }
            char *tab = strchr(line, '\t');
            if (tab) {
                *tab = 0;
                char shown[1024];
                snprintf(shown, sizeof shown, "%s (%s)", line, tab + 1);
                wchar_t *a1 = cgr_w_wide(shown), *a2 = cgr_w_wide(tab + 1);
                if (a1 && a2 && fn + wcslen(a1) + wcslen(a2) + 40 < 8192) {
                    fn += (size_t)swprintf(filter + fn, 8192 - fn, L"%ls", a1) + 1;
                    fn += (size_t)swprintf(filter + fn, 8192 - fn, L"%ls", a2) + 1;
                }
                free(a1);
                free(a2);
            }
            free(line);
        }
        fn += (size_t)swprintf(filter + fn, 8192 - fn, L"All files (*.*)") + 1;
        fn += (size_t)swprintf(filter + fn, 8192 - fn, L"*.*") + 1;
        filter[fn] = 0;
        OPENFILENAMEW ofn;
        memset(&ofn, 0, sizeof ofn);
        ofn.lStructSize = sizeof ofn;
        ofn.hwndOwner = w->hwnd;
        ofn.lpstrFilter = filter;
        ofn.lpstrFile = file;
        ofn.nMaxFile = 65535;
        ofn.lpstrInitialDir = wdir;
        ofn.lpstrTitle = wtitle && *wtitle ? wtitle : NULL;
        ofn.Flags = OFN_EXPLORER | OFN_NOCHANGEDIR | OFN_PATHMUSTEXIST |
                    (c->op == CGR_WV_OPENFILE ? OFN_FILEMUSTEXIST | (c->a ? OFN_ALLOWMULTISELECT : 0) : OFN_OVERWRITEPROMPT);
        BOOL ok = c->op == CGR_WV_OPENFILE ? GetOpenFileNameW(&ofn) : GetSaveFileNameW(&ofn);
        if (ok) {   /* several files: the directory, then the names, each ending with a 0 */
            size_t total = 0;
            char *out = NULL;
            const wchar_t *first = file, *next = file + wcslen(file) + 1;
            if (c->a && *next) {
                for (const wchar_t *f = next; *f; f += wcslen(f) + 1) {
                    size_t n = wcslen(first) + wcslen(f) + 2;
                    wchar_t *full = (wchar_t *)malloc(n * sizeof(wchar_t));
                    swprintf(full, n, L"%ls\\%ls", first, f);
                    char *u = cgr_w_utf8(full);
                    free(full);
                    if (!u) continue;
                    out = (char *)realloc(out, total + strlen(u) + 2);
                    if (total) out[total++] = '\n';
                    strcpy(out + total, u);
                    total += strlen(u);
                    free(u);
                }
            } else out = cgr_w_utf8(file);
            for (char *q = out; q && *q; q++) if (*q == '\\') *q = '/';
            c->res = out;
        }
        free(file); free(title); free(dir); free(name); free(wtitle); free(wdir);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_FOLDER: {
        BROWSEINFOW bi;
        memset(&bi, 0, sizeof bi);
        char *ftitle = cgr_wv_part(c->s, 0);
        wchar_t *wft = cgr_w_wide(ftitle);
        free(ftitle);
        bi.hwndOwner = w->hwnd;
        bi.lpszTitle = wft && *wft ? wft : NULL;
        bi.ulFlags = BIF_RETURNONLYFSDIRS | BIF_NEWDIALOGSTYLE;
        PIDLIST_ABSOLUTE id = SHBrowseForFolderW(&bi);
        if (id) {
            wchar_t dir[MAX_PATH * 2];
            if (SHGetPathFromIDListW(id, dir)) {
                c->res = cgr_w_utf8(dir);
                for (char *q = c->res; q && *q; q++) if (*q == '\\') *q = '/';
            }
            CoTaskMemFree(id);
        }
        free(wft);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_MESSAGE: {
        char *title = cgr_wv_part(c->s, 0), *text = strchr(c->s, '\n');
        wchar_t *wt = cgr_w_wide(title), *wx = cgr_w_wide(text ? text + 1 : "");
        static const UINT kinds[] = { MB_OK | MB_ICONINFORMATION, MB_YESNO | MB_ICONQUESTION, MB_OK | MB_ICONWARNING, MB_OK | MB_ICONERROR };
        int r = MessageBoxW(w->hwnd, wx ? wx : L"", wt ? wt : L"", kinds[c->a & 3]);
        c->res = strdup(r == IDYES ? "yes" : "no");
        free(title); free(wt); free(wx);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_WINDOW: {
        char *res = NULL;
        char *op = cgr_wv_part(c->s, 0), *nl = strchr(c->s, '\n');
        cgr_wv_winop(w, op, nl ? nl + 1 : "", c->a, c->b, &res);
        c->res = res;
        free(op);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_MENU: {   /* lines "depth\tid\tlabel\tshortcut\tflags" */
        HMENU bar = CreateMenu();
        bool any = cgr_wv_buildmenu(w, c->s, bar, true);
        HMENU old = w->menu;
        w->menu = any ? bar : NULL;
        SetMenu(w->hwnd, w->menu);
        if (!any) DestroyMenu(bar);
        if (old) DestroyMenu(old);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_POPUP: {   /* a context menu at a, b (pixels of the page) */
        HMENU menu = CreatePopupMenu();
        if (cgr_wv_buildmenu(w, c->s, menu, false)) {
            UINT dpi = 96;
            HMODULE um = GetModuleHandleW(L"user32.dll");
            typedef UINT (WINAPI *dpiw_t)(HWND);
            dpiw_t gd = um ? (dpiw_t)(void *)GetProcAddress(um, "GetDpiForWindow") : NULL;
            if (gd) dpi = gd(w->hwnd);
            double zoom = 1;
            if (w->ctrl) CGR_COM(w->ctrl, 7, HRESULT (STDMETHODCALLTYPE *)(void *, double *))(w->ctrl, &zoom);   /* get_ZoomFactor */
            POINT pt = { (LONG)(c->a * zoom * dpi / 96), (LONG)(c->b * zoom * dpi / 96) };
            ClientToScreen(w->hwnd, &pt);
            SetForegroundWindow(w->hwnd);
            int id = (int)TrackPopupMenu(menu, TPM_RETURNCMD | TPM_RIGHTBUTTON | TPM_NONOTIFY, pt.x, pt.y, 0, w->hwnd, NULL);
            if (id > 0) {
                char num[16];
                snprintf(num, sizeof num, "%d", id);
                cgr_wv_event(w, "cgr:menu", num);
            }
        }
        DestroyMenu(menu);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_TRAY:   /* a: 1 show (again), 0 remove */
        if (c->a) cgr_wv_done(c, cgr_wv_trayset(w, c));
        else { cgr_wv_trayoff(w); cgr_wv_done(c, NULL); }
        break;
    case CGR_WV_NOTIFY:
        cgr_wv_done(c, cgr_wv_notify(c));
        break;
    case CGR_WV_SCREENS: {
        cgr_wv_screenlist l = { (char *)calloc(1, 1), c->a && w->hwnd ? MonitorFromWindow(w->hwnd, MONITOR_DEFAULTTONEAREST) : NULL };
        EnumDisplayMonitors(NULL, NULL, cgr_wv_onmonitor, (LPARAM)&l);
        c->res = l.out;
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_DARK:
        c->res = strdup(cgr_wv_isdark() ? "dark" : "light");
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_SYSCOLORS:
        c->res = cgr_wv_syscolors();
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_PDF:   /* s: the path of the PDF */
        cgr_wv_pdf(w, c, ws);
        break;
    case CGR_WV_ICON: {   /* data: a PNG image, in the size of the title bar and of the taskbar */
        HICON big = CreateIconFromResourceEx(c->data, (DWORD)c->len, TRUE, 0x00030000, GetSystemMetrics(SM_CXICON),
                                             GetSystemMetrics(SM_CYICON), LR_DEFAULTCOLOR);
        HICON small = CreateIconFromResourceEx(c->data, (DWORD)c->len, TRUE, 0x00030000, GetSystemMetrics(SM_CXSMICON),
                                               GetSystemMetrics(SM_CYSMICON), LR_DEFAULTCOLOR);
        if (!big || !small) {
            if (big) DestroyIcon(big);
            if (small) DestroyIcon(small);
            cgr_wv_done(c, "the icon is not an image (PNG)");
            break;
        }
        SendMessageW(w->hwnd, WM_SETICON, ICON_BIG, (LPARAM)big);
        SendMessageW(w->hwnd, WM_SETICON, ICON_SMALL, (LPARAM)small);
        if (w->bigicon) DestroyIcon(w->bigicon);
        if (w->smallicon) DestroyIcon(w->smallicon);
        w->bigicon = big;
        w->smallicon = small;
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_ASK: {   /* a: kind; s: title \n default \n cancel \n button 1..3 \n message */
        char *title = cgr_wv_part(c->s, 0), *def = cgr_wv_part(c->s, 1), *can = cgr_wv_part(c->s, 2), *lab[3];
        const char *msg = c->s;
        for (int k = 0; k < 6 && msg; k++) { msg = strchr(msg, '\n'); if (msg) msg++; }
        int nb = 0, ci = atoi(can), di = atoi(def);
        for (int k = 0; k < 3; k++) { lab[k] = cgr_wv_part(c->s, 3 + k); if (*lab[k]) nb = k + 1; }
        /* the standard set and, in its order, which of our buttons each of its buttons is */
        UINT type;
        int order[3] = { 0, 1, 2 }, ids[3];
        if (nb <= 1) { type = MB_OK; ids[0] = IDOK; nb = 1; }
        else if (nb == 2 && ci >= 0 && ci < 2) { type = MB_OKCANCEL; order[0] = 1 - ci; order[1] = ci; ids[0] = IDOK; ids[1] = IDCANCEL; }
        else if (nb == 2) { type = MB_YESNO; ids[0] = IDYES; ids[1] = IDNO; }
        else if (ci >= 0 && ci < 3) {
            type = MB_YESNOCANCEL;
            int k = 0;
            for (int i = 0; i < 3; i++) if (i != ci) order[k++] = i;
            order[2] = ci;
            ids[0] = IDYES; ids[1] = IDNO; ids[2] = IDCANCEL;
        } else { type = MB_ABORTRETRYIGNORE; ids[0] = IDABORT; ids[1] = IDRETRY; ids[2] = IDIGNORE; }
        static const UINT kinds[] = { MB_ICONINFORMATION, MB_ICONQUESTION, MB_ICONWARNING, MB_ICONERROR };
        static const UINT defs[] = { MB_DEFBUTTON1, MB_DEFBUTTON2, MB_DEFBUTTON3 };
        UINT defflag = MB_DEFBUTTON1;
        cgr_wv_ask.n = nb;
        for (int i = 0; i < nb; i++) {
            cgr_wv_ask.ids[i] = ids[i];
            cgr_wv_ask.labels[i] = cgr_w_wide(lab[order[i]]);
            if (order[i] == di) defflag = defs[i];
        }
        wchar_t *wt = cgr_w_wide(title), *wm = cgr_w_wide(msg ? msg : "");
        cgr_wv_ask.hook = SetWindowsHookExW(WH_CBT, cgr_wv_askhook, NULL, GetCurrentThreadId());
        int r = MessageBoxW(w->hwnd, wm ? wm : L"", wt ? wt : L"", type | kinds[c->a & 3] | defflag);
        if (cgr_wv_ask.hook) { UnhookWindowsHookEx(cgr_wv_ask.hook); cgr_wv_ask.hook = NULL; }
        int chosen = ci;
        for (int i = 0; i < nb; i++) if (ids[i] == r) chosen = order[i];
        char num[16];
        snprintf(num, sizeof num, "%d", chosen);
        c->res = strdup(num);
        for (int i = 0; i < nb; i++) free(cgr_wv_ask.labels[i]);
        for (int k = 0; k < 3; k++) free(lab[k]);
        free(title); free(def); free(can); free(wt); free(wm);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_ASSETREPLY: {   /* a: the request, b: the status, s: type \n path, data: the body */
        struct cgr_wv_req *r = cgr_wv_takereq(w, c->a);
        {
            char *mt = cgr_wv_part(c->s, 0), *nl = strchr(c->s, '\n');
            if (!*mt) { free(mt); mt = strdup(cgr_wv_mime(nl ? nl + 1 : "")); }
            free(c->s);
            c->s = mt;
        }
        if (r && w->env) {
            void *stream = (void *)SHCreateMemStream(c->data, (UINT)c->len);
            wchar_t headers[400];   /* (under cgrc app dev never from the cache: a reload must get what the dev server has now) */
            swprintf(headers, 400, L"Content-Type: %hs\r\nAccess-Control-Allow-Origin: *%ls", c->s,
                     cgr_wv_devserver() ? L"\r\nCache-Control: no-store" : L"");
            void *resp = NULL;
            CGR_COM(w->env, 4, HRESULT (STDMETHODCALLTYPE *)(void *, void *, int, LPCWSTR, LPCWSTR, void **))(
                w->env, stream, c->b, c->b < 400 ? L"OK" : L"Error", headers, &resp);   /* CreateWebResourceResponse */
            if (resp) {
                CGR_COM(r->obj, 5, HRESULT (STDMETHODCALLTYPE *)(void *, void *))(r->obj, resp);   /* put_Response */
                CGR_RELEASE(resp);
            }
            if (stream) CGR_RELEASE(stream);
        }
        if (r) {
            CGR_COM(r->deferral, 3, cgr_com0)(r->deferral);   /* Complete */
            CGR_RELEASE(r->deferral);
            CGR_RELEASE(r->obj);
            free(r);
        }
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_CLIPGET:
    case CGR_WV_CLIPSET:
        if (!OpenClipboard(w->hwnd)) { cgr_wv_done(c, "the clipboard is in use"); break; }
        if (c->op == CGR_WV_CLIPSET) {
            EmptyClipboard();
            size_t n = wcslen(ws) + 1;
            HGLOBAL g = GlobalAlloc(GMEM_MOVEABLE, n * sizeof(wchar_t));
            if (g) {
                memcpy(GlobalLock(g), ws, n * sizeof(wchar_t));
                GlobalUnlock(g);
                if (!SetClipboardData(CF_UNICODETEXT, g)) GlobalFree(g);
            }
        } else if (IsClipboardFormatAvailable(CF_UNICODETEXT)) {
            HGLOBAL g = GetClipboardData(CF_UNICODETEXT);
            const wchar_t *t = g ? (const wchar_t *)GlobalLock(g) : NULL;
            if (t) { c->res = cgr_w_utf8(t); GlobalUnlock(g); }
            if (!c->res) c->res = strdup("\001");   /* (text, but empty) */
        }
        CloseClipboard();
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_NEXT:
        cgr_wv_next(w, c);
        break;
    case CGR_WV_WAIT:
        if (atomic_load(&w->closed)) cgr_wv_done(c, NULL);
        else { c->next = w->waiting; w->waiting = c; }
        break;
    }
    free(ws);
}

/* window operations (w.center(), cgr.window.maximize(), ...); *res gets bounds as "x y width height" */
static void cgr_wv_winop(cgr_wv_win *w, const char *op, const char *text, int a, int b, char **res) {
    if (atomic_load(&w->closed) || !w->hwnd) return;
    HWND h = w->hwnd;
    UINT dpi = 96;
    HMODULE u = GetModuleHandleW(L"user32.dll");
    typedef UINT (WINAPI *dpiw_t)(HWND);
    dpiw_t gd = u ? (dpiw_t)(void *)GetProcAddress(u, "GetDpiForWindow") : NULL;
    if (gd) dpi = gd(h);
    if (!strcmp(op, "title")) {
        wchar_t *wt = cgr_w_wide(text);
        if (wt) { SetWindowTextW(h, wt); free(wt); }
    } else if (!strcmp(op, "size")) {
        int ow, oh;
        cgr_wv_outer(a, b, (DWORD)GetWindowLongW(h, GWL_STYLE), &ow, &oh);
        if (w->menu) oh += GetSystemMetrics(SM_CYMENU);
        SetWindowPos(h, NULL, 0, 0, ow, oh, SWP_NOMOVE | SWP_NOZORDER | SWP_NOACTIVATE);
    } else if (!strcmp(op, "pos")) {
        SetWindowPos(h, NULL, MulDiv(a, (int)dpi, 96), MulDiv(b, (int)dpi, 96), 0, 0, SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE);
    } else if (!strcmp(op, "center")) {
        MONITORINFO mi = { sizeof mi };
        RECT r;
        GetWindowRect(h, &r);
        GetMonitorInfoW(MonitorFromWindow(h, MONITOR_DEFAULTTONEAREST), &mi);
        int x = mi.rcWork.left + ((mi.rcWork.right - mi.rcWork.left) - (r.right - r.left)) / 2;
        int y = mi.rcWork.top + ((mi.rcWork.bottom - mi.rcWork.top) - (r.bottom - r.top)) / 2;
        SetWindowPos(h, NULL, x, y, 0, 0, SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE);
    } else if (!strcmp(op, "minsize")) { w->minw = a; w->minh = b; SetWindowPos(h, NULL, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_FRAMECHANGED); }
    else if (!strcmp(op, "maxsize")) { w->maxw = a; w->maxh = b; SetWindowPos(h, NULL, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_FRAMECHANGED); }
    else if (!strcmp(op, "maximize")) ShowWindow(h, SW_MAXIMIZE);
    else if (!strcmp(op, "minimize")) ShowWindow(h, SW_MINIMIZE);
    else if (!strcmp(op, "restore")) ShowWindow(h, SW_RESTORE);
    else if (!strcmp(op, "togglemax")) ShowWindow(h, IsZoomed(h) ? SW_RESTORE : SW_MAXIMIZE);
    else if (!strcmp(op, "fullscreen")) {
        if (a && !w->fullscreen) {
            MONITORINFO mi = { sizeof mi };
            w->savedstyle = GetWindowLongPtrW(h, GWL_STYLE);
            GetWindowRect(h, &w->savedrect);
            GetMonitorInfoW(MonitorFromWindow(h, MONITOR_DEFAULTTONEAREST), &mi);
            SetWindowLongPtrW(h, GWL_STYLE, (w->savedstyle & ~(LONG_PTR)WS_OVERLAPPEDWINDOW) | WS_POPUP);
            SetWindowPos(h, HWND_TOP, mi.rcMonitor.left, mi.rcMonitor.top, mi.rcMonitor.right - mi.rcMonitor.left,
                         mi.rcMonitor.bottom - mi.rcMonitor.top, SWP_FRAMECHANGED | SWP_SHOWWINDOW);
            w->fullscreen = true;
        } else if (!a && w->fullscreen) {
            SetWindowLongPtrW(h, GWL_STYLE, w->savedstyle);
            RECT r = w->savedrect;
            SetWindowPos(h, NULL, r.left, r.top, r.right - r.left, r.bottom - r.top, SWP_FRAMECHANGED | SWP_NOZORDER | SWP_SHOWWINDOW);
            w->fullscreen = false;
        }
    } else if (!strcmp(op, "top")) SetWindowPos(h, a ? HWND_TOPMOST : HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_NOACTIVATE);
    else if (!strcmp(op, "hide")) ShowWindow(h, SW_HIDE);
    else if (!strcmp(op, "show")) { ShowWindow(h, IsIconic(h) ? SW_RESTORE : SW_SHOW); SetForegroundWindow(h); }
    else if (!strcmp(op, "focus")) { if (IsIconic(h)) ShowWindow(h, SW_RESTORE); SetForegroundWindow(h); }
    else if (!strcmp(op, "drag")) { ReleaseCapture(); SendMessageW(h, WM_NCLBUTTONDOWN, HTCAPTION, 0); }
    else if (!strcmp(op, "close")) SendMessageW(h, WM_CLOSE, 0, 0);   /* (as the user: the close hook applies) */
    else if (!strcmp(op, "closehook")) w->closehook = a != 0;
    else if (!strcmp(op, "ready")) w->wantready = a != 0;
    else if (!strcmp(op, "drop")) {
        w->wantdrop = a != 0;
        const wchar_t *js = a ? L"window.__cgrDrop=true;" : L"window.__cgrDrop=false;";
        void *sh = cgr_wv_handler_new(cgr_wv_vt_script, w);
        if (w->view) {
            CGR_COM(w->view, 27, HRESULT (STDMETHODCALLTYPE *)(void *, LPCWSTR, void *))(w->view, js, sh);
            CGR_COM(w->view, 29, HRESULT (STDMETHODCALLTYPE *)(void *, LPCWSTR, void *))(w->view, js, sh);
        }
        CGR_RELEASE(sh);
    } else if (!strcmp(op, "console")) w->wantconsole = a != 0;
    else if (!strcmp(op, "assets")) w->assethandler = a != 0;
    else if (!strcmp(op, "theme")) w->wanttheme = a != 0;
    else if (!strcmp(op, "syscolors")) w->wantcolors = a != 0;
    else if (!strcmp(op, "settheme")) {   /* a: 0 as the system, 1 light, 2 dark: the title bar now */
        w->theme = a;
        cgr_wv_titletheme(w);
        SetWindowPos(h, NULL, 0, 0, 0, 0, SWP_NOMOVE | SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE | SWP_FRAMECHANGED);
    }
    else if (!strcmp(op, "second")) { cgr_wv_swin = w; cgr_wv_sflush(); }
    else if (!strcmp(op, "zoom")) {
        if (w->ctrl) CGR_COM(w->ctrl, 8, HRESULT (STDMETHODCALLTYPE *)(void *, double))(w->ctrl, atof(text) > 0 ? atof(text) : 1.0);   /* put_ZoomFactor */
    } else if (!strcmp(op, "getzoom") && res) {
        double z = 1;
        if (w->ctrl) CGR_COM(w->ctrl, 7, HRESULT (STDMETHODCALLTYPE *)(void *, double *))(w->ctrl, &z);   /* get_ZoomFactor */
        char buf[32];
        snprintf(buf, sizeof buf, "%g", z);
        *res = strdup(buf);
    } else if (!strcmp(op, "background")) {
        int r, g, b, al;
        if (cgr_wv_color(text, &r, &g, &b, &al)) {
            w->hasbg = true;
            w->bg = RGB(r, g, b);
            w->bgalpha = (BYTE)al;
            cgr_wv_setbg(w);
            InvalidateRect(h, NULL, TRUE);
        }
    } else if (!strcmp(op, "bounds") && res) {
        RECT r, cr;
        GetWindowRect(h, &r);
        GetClientRect(h, &cr);
        char buf[96];
        snprintf(buf, sizeof buf, "%d %d %d %d", MulDiv(r.left, 96, (int)dpi), MulDiv(r.top, 96, (int)dpi),
                 MulDiv(cr.right, 96, (int)dpi), MulDiv(cr.bottom, 96, (int)dpi));
        *res = strdup(buf);
    } else if (!strcmp(op, "state") && res) {
        *res = strdup(!IsWindowVisible(h) ? "hidden" : IsIconic(h) ? "minimized" : w->fullscreen ? "fullscreen" : IsZoomed(h) ? "maximized" : "normal");
    }
}

static pthread_mutex_t cgr_wv_mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t cgr_wv_cv = PTHREAD_COND_INITIALIZER;

static void *cgr_wv_thread(void *arg) {
    (void)arg;
    CoInitializeEx(NULL, COINIT_APARTMENTTHREADED);
    HMODULE u = GetModuleHandleW(L"user32.dll");   /* sharp on screens with scaling (Windows 10 1703 and later) */
    typedef BOOL (WINAPI *aware_t)(HANDLE);
    aware_t aw = u ? (aware_t)(void *)GetProcAddress(u, "SetProcessDpiAwarenessContext") : NULL;
    if (aw) aw((HANDLE)-4);   /* DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 */
    WNDCLASSEXW wc;
    memset(&wc, 0, sizeof wc);
    wc.cbSize = sizeof wc;
    wc.lpfnWndProc = cgr_wv_wndproc;
    wc.hInstance = GetModuleHandleW(NULL);
    wc.hCursor = LoadCursorW(NULL, (LPCWSTR)IDC_ARROW);
    wc.hIcon = LoadIconW(GetModuleHandleW(NULL), MAKEINTRESOURCEW(1));
    if (!wc.hIcon) wc.hIcon = LoadIconW(NULL, (LPCWSTR)IDI_APPLICATION);
    wc.lpszClassName = L"cgr_webview";
    RegisterClassExW(&wc);
    MSG msg;
    PeekMessageW(&msg, NULL, WM_USER, WM_USER, PM_NOREMOVE);   /* the thread gets its message queue */
    cgr_wv_msgwnd = CreateWindowExW(0, L"cgr_webview", L"", 0, 0, 0, 0, 0, HWND_MESSAGE, NULL, GetModuleHandleW(NULL), NULL);
    cgr_wv_taskbarmsg = RegisterWindowMessageW(L"TaskbarCreated");
    pthread_mutex_lock(&cgr_wv_mu);
    cgr_wv_tid = GetCurrentThreadId();
    cgr_wv_state = 2;
    pthread_cond_broadcast(&cgr_wv_cv);
    pthread_mutex_unlock(&cgr_wv_mu);
    atexit(cgr_wv_atexit);
    while (GetMessageW(&msg, NULL, 0, 0) > 0) {
        if ((msg.message == WM_KEYDOWN || msg.message == WM_SYSKEYDOWN) && msg.hwnd) {
            cgr_wv_win *kw = (cgr_wv_win *)GetWindowLongPtrW(GetAncestor(msg.hwnd, GA_ROOT), GWLP_USERDATA);
            if (kw && GetAncestor(msg.hwnd, GA_ROOT) != cgr_wv_msgwnd && cgr_wv_trykey(kw, (UINT)msg.wParam)) continue;
        }
        TranslateMessage(&msg);
        DispatchMessageW(&msg);
    }
    cgr_wv_tempicon_off();
    for (cgr_wv_win *w = cgr_wv_wins; w; w = w->nextwin) cgr_wv_trayoff(w);   /* (no icons stay behind) */
    atomic_store(&cgr_wv_ended, true);
    return NULL;
}
static void cgr_wv_quit(void) { PostMessageW(cgr_wv_msgwnd, CGR_WV_MSG + 1, 0, 0); }
static void cgr_wv_post(cgr_wv_cmd *c) {
    while (!PostMessageW(cgr_wv_msgwnd, CGR_WV_MSG, 0, (LPARAM)c)) Sleep(1);   /* (only fails with a full queue) */
}
static void cgr_wv_postflush(void) { PostMessageW(cgr_wv_msgwnd, CGR_WV_MSG + 2, 0, 0); }

/* Single instance: a named pipe \\.\pipe\cgr-<user>-<id>. The first instance makes it (FILE_FLAG_FIRST_PIPE_INSTANCE)
   and a thread of its own reads the messages; a later instance writes its message into it and ends. */
static wchar_t cgr_wv_pipename[400];
static HANDLE cgr_wv_newpipe(bool first) {
    return CreateNamedPipeW(cgr_wv_pipename, PIPE_ACCESS_INBOUND | (first ? FILE_FLAG_FIRST_PIPE_INSTANCE : 0),
                            PIPE_TYPE_BYTE | PIPE_WAIT | PIPE_REJECT_REMOTE_CLIENTS, PIPE_UNLIMITED_INSTANCES, 0, 65536, 0, NULL);
}
static void *cgr_wv_slisten(void *arg) {
    HANDLE p = (HANDLE)arg;
    for (;;) {
        BOOL ok = ConnectNamedPipe(p, NULL) || GetLastError() == ERROR_PIPE_CONNECTED;
        HANDLE next = cgr_wv_newpipe(false);   /* (made before this one closes, so the name stays ours) */
        if (ok) {
            size_t cap = 4096, n = 0;
            char *buf = (char *)malloc(cap);
            DWORD k = 0;
            while (buf && ReadFile(p, buf + n, (DWORD)(cap - n - 1), &k, NULL) && k > 0) {
                n += k;
                if (n + 1 == cap) { if (cap > (1u << 20)) break; cap *= 2; buf = (char *)realloc(buf, cap); }
            }
            if (buf) { buf[n] = 0; cgr_wv_sreceived(buf, n); }
        }
        DisconnectNamedPipe(p);
        CloseHandle(p);
        if (next == INVALID_HANDLE_VALUE) break;
        p = next;
    }
    return NULL;
}
static int64_t cgr_ext_webview_sysSingle(cgr_str *id, cgr_str *msg) {
    free(cgr_wv_lasterr);
    cgr_wv_lasterr = NULL;
    char *ids = cgr_cstr(id), *m = cgr_cstr(msg);
    wchar_t user[128] = L"user";
    DWORD un = 128;
    GetUserNameW(user, &un);
    wchar_t *wid = cgr_w_wide(ids ? ids : "");
    swprintf(cgr_wv_pipename, 400, L"\\\\.\\pipe\\cgr-%ls-%ls", user, wid ? wid : L"");
    free(wid);
    free(ids);
    int64_t result = -1;
    wchar_t mname[420];   /* the mutex decides who is first; the pipe carries the messages */
    swprintf(mname, 420, L"Local\\%ls", cgr_wv_pipename + 9);
    HANDLE mx = CreateMutexW(NULL, FALSE, mname);
    bool first = mx && GetLastError() != ERROR_ALREADY_EXISTS;
    HANDLE p = first ? cgr_wv_newpipe(true) : INVALID_HANDLE_VALUE;
    if (first && p == INVALID_HANDLE_VALUE) cgr_wv_lasterr = strdup("singleInstance: cannot make a pipe");
    else if (first) {
        pthread_t th;
        pthread_attr_t at;
        pthread_attr_init(&at);
        pthread_attr_setdetachstate(&at, PTHREAD_CREATE_DETACHED);
        if (pthread_create(&th, &at, cgr_wv_slisten, (void *)p) == 0) result = 1;
        else cgr_wv_lasterr = strdup("singleInstance: cannot start a thread");
        pthread_attr_destroy(&at);
    } else {   /* another instance: hand it the message */
        if (mx) CloseHandle(mx);
        HANDLE f = INVALID_HANDLE_VALUE;
        for (int i = 0; i < 50 && f == INVALID_HANDLE_VALUE; i++) {
            f = CreateFileW(cgr_wv_pipename, GENERIC_WRITE, 0, NULL, OPEN_EXISTING, 0, NULL);
            if (f == INVALID_HANDLE_VALUE) WaitNamedPipeW(cgr_wv_pipename, 100);
        }
        if (f != INVALID_HANDLE_VALUE) {
            DWORD k;
            WriteFile(f, m ? m : "", m ? (DWORD)strlen(m) : 0, &k, NULL);
            CloseHandle(f);
            result = 0;
        } else cgr_wv_lasterr = strdup("singleInstance: another instance holds the name but does not answer");
    }
    free(m);
    return result;
}
#else
/* ---- Linux (and other systems with GTK): GTK 3 and WebKitGTK ---- */

/* At the end of the program: stop the GUI thread, flush the output, and end without the clean-ups that WebKit
   registered, which may only run on the thread that started WebKit (they would abort the program on this one). */
static void cgr_wv_onexit(int status, void *arg) {
    (void)arg;
    cgr_wv_atexit();
    fflush(NULL);
    _exit(status);
}

static gboolean cgr_wv_busytimer(gpointer p) {
    (void)p;
    cgr_wv_busycheck();
    return G_SOURCE_REMOVE;
}
static void cgr_wv_busywatch(void) { g_timeout_add(CGR_WV_BUSYWAIT, cgr_wv_busytimer, NULL); }

static void cgr_wv_trayoff(cgr_wv_win *w);
static void cgr_wv_on_destroy(GtkWidget *win, gpointer p) {
    (void)win;
    cgr_wv_win *w = (cgr_wv_win *)p;
    while (w->reqs) {   /* asset requests without an answer */
        struct cgr_wv_req *r = w->reqs;
        w->reqs = r->next;
        GError *e = g_error_new(G_IO_ERROR, G_IO_ERROR_CANCELLED, "the window was closed");
        webkit_uri_scheme_request_finish_error((WebKitURISchemeRequest *)r->obj, e);
        g_error_free(e);
        g_object_unref(r->obj);
        free(r);
    }
    cgr_wv_trayoff(w);
    cgr_wv_gone(w);
}
/* Only the events of the load that a command started count: not the end of an earlier one (started is set by the
   first event of the new load). */
static void cgr_wv_on_load(WebKitWebView *v, WebKitLoadEvent e, gpointer p) {
    (void)v;
    cgr_wv_win *w = (cgr_wv_win *)p;
    if (e == WEBKIT_LOAD_STARTED) w->started = true;
    else if (e == WEBKIT_LOAD_FINISHED && w->started) cgr_wv_loaded(w, NULL);
}
static gboolean cgr_wv_on_fail(WebKitWebView *v, WebKitLoadEvent e, gchar *uri, GError *err, gpointer p) {
    (void)v; (void)e; (void)uri;
    cgr_wv_win *w = (cgr_wv_win *)p;
    if (!w->loading || !w->started) return FALSE;
    if (err && g_error_matches(err, WEBKIT_NETWORK_ERROR, WEBKIT_NETWORK_ERROR_CANCELLED)) return FALSE;
    char m[300];
    snprintf(m, sizeof m, "the page could not be loaded: %s", err && err->message ? err->message : "unknown error");
    cgr_wv_loaded(w, m);
    w->started = false;
    return TRUE;   /* no error page: the program hears it */
}

/* a request for cgr://app/<path>: an asset (see webview.setAssets) */
static void cgr_wv_on_scheme(WebKitURISchemeRequest *req, gpointer p) {
    (void)p;
    const char *path = webkit_uri_scheme_request_get_path(req);
    size_t len = 0;
    uint8_t *data = cgr_wv_asset_get(path ? path : "", &len);
    WebKitWebView *rv = webkit_uri_scheme_request_get_web_view(req);
    cgr_wv_win *w = rv ? (cgr_wv_win *)g_object_get_data(G_OBJECT(rv), "cgr-win") : NULL;
    if (!data && w && w->assethandler && !atomic_load(&w->closed)) {   /* the asset handler of the window answers */
        const char *uri = webkit_uri_scheme_request_get_uri(req), *method = "GET";
        const char *rest = uri && !strncmp(uri, "cgr://app", 9) ? uri + 9 : (path ? path : "/");
        uint8_t *body = NULL;
        size_t blen = 0;
#if WEBKIT_CHECK_VERSION(2, 36, 0)
        method = webkit_uri_scheme_request_get_http_method(req);
#endif
#if WEBKIT_CHECK_VERSION(2, 40, 0)
        GInputStream *in = webkit_uri_scheme_request_get_http_body(req);
        if (in) {
            size_t cap = 4096;
            body = (uint8_t *)malloc(cap);
            gsize got = 0;
            while (body && g_input_stream_read_all(in, body + blen, cap - blen, &got, NULL, NULL) && got > 0) {
                blen += got;
                if (blen == cap) { cap *= 2; if (cap > (64u << 20)) break; body = (uint8_t *)realloc(body, cap); }
            }
            g_object_unref(in);
        }
#endif
        int id = ++w->nextreq;
        cgr_wv_addreq(w, id, g_object_ref(req), NULL);
        cgr_wv_asset_event(w, id, method, *rest ? rest : "/", body, blen);
        free(body);
        return;
    }
    if (!data) {
#if WEBKIT_CHECK_VERSION(2, 36, 0)
        static const char nf[] = "not found";   /* a 404 answer, as on Windows (fetch gives status 404) */
        GInputStream *st = g_memory_input_stream_new_from_data(nf, sizeof nf - 1, NULL);
        WebKitURISchemeResponse *r = webkit_uri_scheme_response_new(st, sizeof nf - 1);
        webkit_uri_scheme_response_set_status(r, 404, "Not Found");
        webkit_uri_scheme_response_set_content_type(r, "text/plain");
        webkit_uri_scheme_request_finish_with_response(req, r);
        g_object_unref(r);
        g_object_unref(st);
#else
        GError *e = g_error_new(G_IO_ERROR, G_IO_ERROR_NOT_FOUND, "no asset %s", path ? path : "");
        webkit_uri_scheme_request_finish_error(req, e);
        g_error_free(e);
#endif
        return;
    }
    GInputStream *st = g_memory_input_stream_new_from_data(data, (gssize)len, free);
    webkit_uri_scheme_request_finish(req, st, (gint64)len, cgr_wv_mime(path ? path : ""));
    g_object_unref(st);
}

/* window.webkit.messageHandlers.cgr.postMessage(text) */
static void cgr_wv_on_message(WebKitUserContentManager *m, WebKitJavascriptResult *r, gpointer p) {
    (void)m;
    JSCValue *v = webkit_javascript_result_get_js_value(r);
    char *t = v ? jsc_value_to_string(v) : NULL;
    if (t) cgr_wv_message((cgr_wv_win *)p, strdup(t));
    g_free(t);
}

/* the window's close button (or Alt+F4): ask cgr first if it wants that (onClose) */
static gboolean cgr_wv_on_delete(GtkWidget *win, GdkEvent *e, gpointer p) {
    (void)win; (void)e;
    cgr_wv_win *w = (cgr_wv_win *)p;
    if (!w->closehook) return FALSE;
    cgr_wv_event(w, "cgr:close", "null");
    return TRUE;
}

/* the key of a GDK key value, as cgr_wv_parsekey gives it */
static int cgr_wv_gkey(guint kv) {
    if (kv >= GDK_KEY_F1 && kv <= GDK_KEY_F24) return CGR_K_F1 + (int)(kv - GDK_KEY_F1);
    switch (kv) {
    case GDK_KEY_Return: case GDK_KEY_KP_Enter: return CGR_K_ENTER; case GDK_KEY_Escape: return CGR_K_ESCAPE;
    case GDK_KEY_Tab: case GDK_KEY_ISO_Left_Tab: return CGR_K_TAB; case GDK_KEY_space: return CGR_K_SPACE;
    case GDK_KEY_BackSpace: return CGR_K_BACKSPACE; case GDK_KEY_Delete: return CGR_K_DELETE;
    case GDK_KEY_Insert: return CGR_K_INSERT; case GDK_KEY_Home: return CGR_K_HOME; case GDK_KEY_End: return CGR_K_END;
    case GDK_KEY_Page_Up: return CGR_K_PAGEUP; case GDK_KEY_Page_Down: return CGR_K_PAGEDOWN; case GDK_KEY_Up: return CGR_K_UP;
    case GDK_KEY_Down: return CGR_K_DOWN; case GDK_KEY_Left: return CGR_K_LEFT; case GDK_KEY_Right: return CGR_K_RIGHT;
    }
    guint32 u = gdk_keyval_to_unicode(gdk_keyval_to_lower(kv));
    return u < 0x10000 ? (int)u : 0;
}
/* a key in the window: a shortcut (before the page gets it)? */
static gboolean cgr_wv_on_key(GtkWidget *win, GdkEventKey *e, gpointer p) {
    (void)win;
    cgr_wv_win *w = (cgr_wv_win *)p;
    if (!w->nkeys) return FALSE;
    int mods = ((e->state & GDK_CONTROL_MASK) ? 1 : 0) | ((e->state & GDK_SHIFT_MASK) ? 2 : 0) | ((e->state & GDK_MOD1_MASK) ? 4 : 0);
    guint kv = e->keyval;
    if (mods & 2) {   /* Shift+1 gives '!': take the key without Shift */
        GdkKeymap *km = gdk_keymap_get_for_display(gdk_display_get_default());
        guint plain = 0;
        if (gdk_keymap_translate_keyboard_state(km, e->hardware_keycode, (GdkModifierType)0, 0, &plain, NULL, NULL, NULL)) kv = plain;
    }
    int id = cgr_wv_findkey(w, cgr_wv_gkey(kv), mods);
    if (!id) return FALSE;
    char num[16];
    snprintf(num, sizeof num, "%d", id);
    cgr_wv_event(w, "cgr:menu", num);
    return TRUE;
}

/* files dropped on the page (when onFileDrop is on): their paths go to cgr, and WebKit does not open them */
static void cgr_wv_on_drop(GtkWidget *v, GdkDragContext *ctx, gint x, gint y, GtkSelectionData *data, guint info, guint time, gpointer p) {
    (void)x; (void)y; (void)info;
    cgr_wv_win *w = (cgr_wv_win *)p;
    if (!w->wantdrop) return;
    gchar **uris = gtk_selection_data_get_uris(data);
    if (!uris) return;
    size_t cap = 64, len = 1;
    char *json = (char *)malloc(cap);
    strcpy(json, "[");
    for (int i = 0; uris[i]; i++) {
        gchar *path = g_filename_from_uri(uris[i], NULL, NULL);
        if (!path) continue;
        char *js = cgr_wv_jsonstr(path);
        g_free(path);
        while (len + strlen(js) + 3 > cap) { cap *= 2; json = (char *)realloc(json, cap); }
        if (len > 1) json[len++] = ',';
        strcpy(json + len, js);
        len += strlen(js);
        free(js);
    }
    strcpy(json + len, "]");
    g_strfreev(uris);
    if (len > 1) cgr_wv_event(w, "cgr:drop", json);
    free(json);
    gtk_drag_finish(ctx, TRUE, FALSE, time);
    g_signal_stop_emission_by_name(v, "drag-data-received");
}

/* a menu item was chosen: its id is in the widget */
static void cgr_wv_on_menu(GtkMenuItem *item, gpointer p) {
    char num[16];
    snprintf(num, sizeof num, "%d", GPOINTER_TO_INT(g_object_get_data(G_OBJECT(item), "cgr-id")));
    cgr_wv_event((cgr_wv_win *)p, "cgr:menu", num);
}

/* the result of a script (the command waits for it) */
static void cgr_wv_on_script(GObject *src, GAsyncResult *res, gpointer p) {
    cgr_wv_cmd *c = (cgr_wv_cmd *)p;
    GError *err = NULL;
#if WEBKIT_CHECK_VERSION(2, 40, 0)
    JSCValue *v = webkit_web_view_evaluate_javascript_finish(WEBKIT_WEB_VIEW(src), res, &err);
#else
    WebKitJavascriptResult *r = webkit_web_view_run_javascript_finish(WEBKIT_WEB_VIEW(src), res, &err);
    JSCValue *v = r ? webkit_javascript_result_get_js_value(r) : NULL;
#endif
    if (!v) {
        char m[300];
        snprintf(m, sizeof m, "the script failed: %s", err && err->message ? err->message : "unknown error");
        if (err) g_error_free(err);
        cgr_wv_done(c, m);
        return;
    }
    char *t = jsc_value_is_null(v) || jsc_value_is_undefined(v) ? NULL : jsc_value_to_string(v);
    c->res = strdup(t ? t : "");
    g_free(t);
#if WEBKIT_CHECK_VERSION(2, 40, 0)
    g_object_unref(v);
#else
    webkit_javascript_result_unref(r);
#endif
    cgr_wv_done(c, NULL);
}

/* The items of a menu from lines "depth\tid\tlabel\tshortcut\tflags" (flags: p submenu, s separator, d disabled,
   h no item) into root (a menu bar or a menu); with keys the shortcuts become those of the window. */
static bool cgr_wv_buildmenu(cgr_wv_win *w, const char *s, GtkWidget *root, bool keys) {
    if (keys) {
        free(w->keys);
        w->keys = NULL;
        w->nkeys = 0;
    }
    GtkWidget *stack[8];
    stack[0] = root;
    int depth = 0;
    bool any = false;
    for (int k = 0;; k++) {
        char *line = cgr_wv_part(s, k);
        if (!*line) { free(line); break; }
        int d = atoi(line);
        char *f1 = strchr(line, '\t'), *f2 = f1 ? strchr(f1 + 1, '\t') : NULL, *f3 = f2 ? strchr(f2 + 1, '\t') : NULL,
             *f4 = f3 ? strchr(f3 + 1, '\t') : NULL;
        if (!f4) { free(line); continue; }
        *f2 = *f3 = *f4 = 0;
        int id = atoi(f1 + 1);
        const char *ks = f3 + 1, *flags = f4 + 1;
        char label[512];   /* &File (as on Windows) is _File for GTK; a _ itself is __ */
        size_t n = 0;
        for (const char *q = f2 + 1; *q && n < sizeof label - 3; q++) {
            if (*q == '&' && q[1] == '&') { label[n++] = '&'; q++; }
            else if (*q == '&') label[n++] = '_';
            else if (*q == '_') { label[n++] = '_'; label[n++] = '_'; }
            else label[n++] = *q;
        }
        label[n] = 0;
        int mods = 0, key = *ks ? cgr_wv_parsekey(ks, &mods) : 0;
        if (key && keys && !strchr(flags, 'd')) {   /* (a disabled item: its shortcut does nothing either) */
            w->keys = (struct cgr_wv_key *)realloc(w->keys, sizeof *w->keys * (size_t)(w->nkeys + 1));
            w->keys[w->nkeys].key = key;
            w->keys[w->nkeys].mods = mods;
            w->keys[w->nkeys++].id = id;
        }
        if (strchr(flags, 'h') || d < 1 || d > 7) { free(line); continue; }
        if (d > depth + 1) d = depth + 1;
        depth = d;
        GtkWidget *parent = stack[d - 1], *item;
        if (strchr(flags, 's')) item = gtk_separator_menu_item_new();
        else {
            item = gtk_menu_item_new_with_mnemonic(label);
            GtkWidget *child = gtk_bin_get_child(GTK_BIN(item));
            if (key && GTK_IS_ACCEL_LABEL(child)) {   /* the shortcut next to the item (the key: cgr_wv_on_key) */
                static const guint special[] = { GDK_KEY_Return, GDK_KEY_Escape, GDK_KEY_Tab, GDK_KEY_space,
                    GDK_KEY_BackSpace, GDK_KEY_Delete, GDK_KEY_Insert, GDK_KEY_Home, GDK_KEY_End, GDK_KEY_Page_Up,
                    GDK_KEY_Page_Down, GDK_KEY_Up, GDK_KEY_Down, GDK_KEY_Left, GDK_KEY_Right };
                guint kv = key >= CGR_K_ENTER && key <= CGR_K_RIGHT ? special[key - CGR_K_ENTER]
                         : key >= CGR_K_F1 && key < CGR_K_F1 + 24 ? GDK_KEY_F1 + (guint)(key - CGR_K_F1)
                         : gdk_unicode_to_keyval((guint32)key);
                gtk_accel_label_set_accel(GTK_ACCEL_LABEL(child), kv,
                    (GdkModifierType)(((mods & 1) ? GDK_CONTROL_MASK : 0) | ((mods & 2) ? GDK_SHIFT_MASK : 0) | ((mods & 4) ? GDK_MOD1_MASK : 0)));
            }
            if (strchr(flags, 'd')) gtk_widget_set_sensitive(item, FALSE);
            if (strchr(flags, 'p')) {
                GtkWidget *sub = gtk_menu_new();
                gtk_menu_item_set_submenu(GTK_MENU_ITEM(item), sub);
                stack[d] = sub;
            } else {
                g_object_set_data(G_OBJECT(item), "cgr-id", GINT_TO_POINTER(id));
                g_signal_connect(item, "activate", G_CALLBACK(cgr_wv_on_menu), w);
            }
        }
        gtk_menu_shell_append(GTK_MENU_SHELL(parent), item);
        any = true;
        free(line);
    }
    return any;
}

/* Is the system in dark mode? The setting of the desktop (the portal org.freedesktop.appearance color-scheme), else
   the GTK theme (prefers dark, or a name with "dark"). */
static GDBusConnection *cgr_wv_bus(void) {
    static GDBusConnection *bus;
    static bool tried;
    if (!tried) {
        tried = true;
        const char *addr = getenv("DBUS_SESSION_BUS_ADDRESS");
        if (addr && *addr) bus = g_bus_get_sync(G_BUS_TYPE_SESSION, NULL, NULL);
    }
    return bus;
}
static bool cgr_wv_isdark(void) {
    GDBusConnection *bus = cgr_wv_bus();
    if (bus) {
        GVariant *r = g_dbus_connection_call_sync(bus, "org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop",
            "org.freedesktop.portal.Settings", "Read", g_variant_new("(ss)", "org.freedesktop.appearance", "color-scheme"),
            NULL, G_DBUS_CALL_FLAGS_NONE, 300, NULL, NULL);
        if (r) {
            GVariant *v = NULL;
            g_variant_get(r, "(v)", &v);
            while (v && g_variant_is_of_type(v, G_VARIANT_TYPE_VARIANT)) { GVariant *in = g_variant_get_variant(v); g_variant_unref(v); v = in; }
            int u = v && g_variant_is_of_type(v, G_VARIANT_TYPE_UINT32) ? (int)g_variant_get_uint32(v) : 0;
            if (v) g_variant_unref(v);
            g_variant_unref(r);
            if (u == 1 || u == 2) return u == 1;   /* (0: no preference) */
        }
    }
    gboolean pref = FALSE;
    gchar *name = NULL;
    g_object_get(gtk_settings_get_default(), "gtk-application-prefer-dark-theme", &pref, "gtk-theme-name", &name, NULL);
    bool dark = pref || (name && strcasestr(name, "dark"));
    g_free(name);
    return dark;
}
/* High contrast: the setting of the desktop (the portal's contrast, GNOME's a11y high-contrast), or a HighContrast
   theme of GTK. */
static bool cgr_wv_ishc(void) {
    GDBusConnection *bus = cgr_wv_bus();
    if (bus) {
        GVariant *r = g_dbus_connection_call_sync(bus, "org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop",
            "org.freedesktop.portal.Settings", "Read", g_variant_new("(ss)", "org.freedesktop.appearance", "contrast"),
            NULL, G_DBUS_CALL_FLAGS_NONE, 300, NULL, NULL);
        if (r) {
            GVariant *v = NULL;
            g_variant_get(r, "(v)", &v);
            while (v && g_variant_is_of_type(v, G_VARIANT_TYPE_VARIANT)) { GVariant *in = g_variant_get_variant(v); g_variant_unref(v); v = in; }
            int u = v && g_variant_is_of_type(v, G_VARIANT_TYPE_UINT32) ? (int)g_variant_get_uint32(v) : 0;
            if (v) g_variant_unref(v);
            g_variant_unref(r);
            if (u == 1) return true;
        }
    }
    GSettingsSchemaSource *src = g_settings_schema_source_get_default();
    GSettingsSchema *schema = src ? g_settings_schema_source_lookup(src, "org.gnome.desktop.a11y.interface", TRUE) : NULL;
    if (schema) {
        bool has = g_settings_schema_has_key(schema, "high-contrast");
        g_settings_schema_unref(schema);
        if (has) {
            GSettings *gs = g_settings_new("org.gnome.desktop.a11y.interface");
            bool on = g_settings_get_boolean(gs, "high-contrast");
            g_object_unref(gs);
            if (on) return true;
        }
    }
    const char *env = getenv("GTK_THEME");   /* (a theme for this program only) */
    if (env && strcasestr(env, "highcontrast")) return true;
    gchar *name = NULL;
    g_object_get(gtk_settings_get_default(), "gtk-theme-name", &name, NULL);
    bool hc = name && strcasestr(name, "highcontrast");
    g_free(name);
    return hc;
}
/* The colours of the system, a line each ("name #rrggbb"), after "dark 0|1" and "hc 0|1": those of the GTK theme
   (the selection colour is the accent). */
static char *cgr_wv_syscolors(void) {
    size_t cap = 1024;
    char *out = (char *)calloc(cap, 1);
    if (!out) cgr_panic("out of memory", 0);
    snprintf(out, cap, "dark %d\nhc %d\n", cgr_wv_isdark() ? 1 : 0, cgr_wv_ishc() ? 1 : 0);
    GtkWidget *probe = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    GtkStyleContext *sc = gtk_widget_get_style_context(probe);
    static const struct { const char *name, *gtk; } map[] = {
        { "accent", "theme_selected_bg_color" }, { "window", "theme_base_color" }, { "windowText", "theme_text_color" },
        { "buttonFace", "theme_bg_color" }, { "buttonText", "theme_fg_color" }, { "highlight", "theme_selected_bg_color" },
        { "highlightText", "theme_selected_fg_color" }, { "grayText", "insensitive_fg_color" }, { "hotlight", "theme_selected_bg_color" },
    };
    for (size_t i = 0; i < sizeof map / sizeof map[0]; i++) {
        GdkRGBA c;
        if (gtk_style_context_lookup_color(sc, map[i].gtk, &c)) {
            size_t n = strlen(out);
            snprintf(out + n, cap - n, "%s #%02x%02x%02x\n", map[i].name, (int)(c.red * 255 + 0.5), (int)(c.green * 255 + 0.5), (int)(c.blue * 255 + 0.5));
        }
    }
    gtk_widget_destroy(probe);
    return out;
}
/* the theme of the system may have changed: cgr:theme to the windows that want it (when light or dark changed), and
   cgr:syscolors (its colours may have changed) */
static void cgr_wv_themecheck(void) {
    static int last = -1;
    int dark = cgr_wv_isdark();
    for (cgr_wv_win *w = cgr_wv_wins; w; w = w->nextwin) cgr_wv_event(w, "cgr:syscolors", "null");
    if (dark == last) return;
    last = dark;
    for (cgr_wv_win *w = cgr_wv_wins; w; w = w->nextwin) cgr_wv_event(w, "cgr:theme", dark ? "true" : "false");
}
static void cgr_wv_on_themesetting(GObject *o, GParamSpec *ps, gpointer p) { (void)o; (void)ps; (void)p; cgr_wv_themecheck(); }
static void cgr_wv_on_a11y(GSettings *gs, const gchar *key, gpointer p) { (void)gs; (void)key; (void)p; cgr_wv_themecheck(); }
static void cgr_wv_on_portal(GDBusConnection *c, const gchar *snd, const gchar *path, const gchar *ifc, const gchar *sig,
                             GVariant *args, gpointer p) {
    (void)c; (void)snd; (void)path; (void)ifc; (void)sig; (void)args; (void)p;
    cgr_wv_themecheck();
}
static void cgr_wv_watchtheme(void) {
    static bool watching;
    if (watching) return;
    watching = true;
    cgr_wv_themecheck();
    g_signal_connect(gtk_settings_get_default(), "notify::gtk-theme-name", G_CALLBACK(cgr_wv_on_themesetting), NULL);
    g_signal_connect(gtk_settings_get_default(), "notify::gtk-application-prefer-dark-theme", G_CALLBACK(cgr_wv_on_themesetting), NULL);
    {   /* GNOME's high contrast switch */
        GSettingsSchemaSource *src = g_settings_schema_source_get_default();
        GSettingsSchema *schema = src ? g_settings_schema_source_lookup(src, "org.gnome.desktop.a11y.interface", TRUE) : NULL;
        if (schema) {
            if (g_settings_schema_has_key(schema, "high-contrast")) {
                static GSettings *a11y;
                a11y = g_settings_new("org.gnome.desktop.a11y.interface");
                g_signal_connect(a11y, "changed::high-contrast", G_CALLBACK(cgr_wv_on_a11y), NULL);
            }
            g_settings_schema_unref(schema);
        }
    }
    if (cgr_wv_bus())
        g_dbus_connection_signal_subscribe(cgr_wv_bus(), "org.freedesktop.portal.Desktop", "org.freedesktop.portal.Settings",
            "SettingChanged", "/org/freedesktop/portal/desktop", NULL, G_DBUS_SIGNAL_FLAGS_NONE, cgr_wv_on_portal, NULL, NULL);
}

/* the screens, one line each: "x y width height workx worky workwidth workheight scale primary current" */
static char *cgr_wv_screens(cgr_wv_win *w) {
    GdkDisplay *d = gdk_display_get_default();
    GdkWindow *gw = w && w->win ? gtk_widget_get_window(w->win) : NULL;
    GdkMonitor *cur = gw ? gdk_display_get_monitor_at_window(d, gw) : NULL;
    int n = gdk_display_get_n_monitors(d);
    char *out = (char *)calloc((size_t)n + 1, 128);
    if (!out) cgr_panic("out of memory", 0);
    for (int i = 0; i < n; i++) {
        GdkMonitor *m = gdk_display_get_monitor(d, i);
        GdkRectangle g, wa;
        gdk_monitor_get_geometry(m, &g);
        gdk_monitor_get_workarea(m, &wa);
        sprintf(out + strlen(out), "%d %d %d %d %d %d %d %d %d %d %d\n", g.x, g.y, g.width, g.height, wa.x, wa.y, wa.width,
                wa.height, gdk_monitor_get_scale_factor(m), gdk_monitor_is_primary(m) ? 1 : 0, m == cur ? 1 : 0);
    }
    return out;
}

/* the deactivated popup menu is destroyed after its item has been activated */
static gboolean cgr_wv_destroy_later(gpointer p) { gtk_widget_destroy(GTK_WIDGET(p)); return G_SOURCE_REMOVE; }
static void cgr_wv_on_popdown(GtkMenuShell *m, gpointer p) { (void)p; g_idle_add(cgr_wv_destroy_later, m); }

/* ---- the tray: a StatusNotifierItem with its menu as com.canonical.dbusmenu on the session bus (KDE, the GNOME
   of Ubuntu, XFCE, ...: the hosts that follow that protocol), or else GTK's icon in the X11 tray. */
struct cgr_wv_tnode { int parent, action; char *label; bool sep, disabled, sub; };
struct cgr_wv_tray {
    cgr_wv_win *w;
    char *tooltip, *menutext;
    GdkPixbuf *pix;
    struct cgr_wv_tnode *nodes;        /* the items of the menu: node i has the dbusmenu id i + 1 (0 is the root) */
    int nn;
    unsigned revision;
    char path[64], menupath[64];
    guint regitem, regmenu;
    bool active;
    GtkStatusIcon *icon;               /* (without a host on the bus) */
};
static int cgr_wv_ntrays;

static void cgr_wv_tparse(struct cgr_wv_tray *t) {
    for (int i = 0; i < t->nn; i++) free(t->nodes[i].label);
    free(t->nodes);
    t->nodes = NULL;
    t->nn = 0;
    int stack[8] = { 0 }, depth = 0;
    for (int k = 0;; k++) {
        char *line = cgr_wv_part(t->menutext, k);
        if (!*line) { free(line); break; }
        int d = atoi(line);
        char *f1 = strchr(line, '\t'), *f2 = f1 ? strchr(f1 + 1, '\t') : NULL, *f3 = f2 ? strchr(f2 + 1, '\t') : NULL,
             *f4 = f3 ? strchr(f3 + 1, '\t') : NULL;
        if (!f4 || d < 1 || d > 7 || strchr(f4 + 1, 'h')) { free(line); continue; }
        *f2 = *f3 = 0;
        if (d > depth + 1) d = depth + 1;
        depth = d;
        t->nodes = (struct cgr_wv_tnode *)realloc(t->nodes, sizeof *t->nodes * (size_t)(t->nn + 1));
        struct cgr_wv_tnode *n = &t->nodes[t->nn++];
        n->parent = stack[d - 1];
        n->action = atoi(f1 + 1);
        n->label = strdup(f2 + 1);
        for (char *q = n->label; *q; q++) if (*q == '&') *q = '_';
        n->sep = strchr(f4 + 1, 's') != NULL;
        n->disabled = strchr(f4 + 1, 'd') != NULL;
        n->sub = strchr(f4 + 1, 'p') != NULL;
        stack[d] = t->nn;
        free(line);
    }
}
static GVariant *cgr_wv_tprops(struct cgr_wv_tray *t, int id) {
    GVariantBuilder b;
    g_variant_builder_init(&b, G_VARIANT_TYPE("a{sv}"));
    if (id == 0) g_variant_builder_add(&b, "{sv}", "children-display", g_variant_new_string("submenu"));
    else if (id <= t->nn) {
        struct cgr_wv_tnode *n = &t->nodes[id - 1];
        if (n->sep) g_variant_builder_add(&b, "{sv}", "type", g_variant_new_string("separator"));
        else {
            g_variant_builder_add(&b, "{sv}", "label", g_variant_new_string(n->label));
            if (n->disabled) g_variant_builder_add(&b, "{sv}", "enabled", g_variant_new_boolean(FALSE));
            if (n->sub) g_variant_builder_add(&b, "{sv}", "children-display", g_variant_new_string("submenu"));
        }
    }
    return g_variant_builder_end(&b);
}
static GVariant *cgr_wv_tlayout(struct cgr_wv_tray *t, int id, int depth) {
    GVariantBuilder ch;
    g_variant_builder_init(&ch, G_VARIANT_TYPE("av"));
    if (depth != 0)
        for (int i = 0; i < t->nn; i++)
            if (t->nodes[i].parent == id) g_variant_builder_add(&ch, "v", cgr_wv_tlayout(t, i + 1, depth > 0 ? depth - 1 : -1));
    return g_variant_new("(i@a{sv}av)", id, cgr_wv_tprops(t, id), &ch);
}
static void cgr_wv_tclick(struct cgr_wv_tray *t, int action) {
    if (!action) { cgr_wv_event(t->w, "cgr:tray", "null"); return; }
    char num[16];
    snprintf(num, sizeof num, "%d", action);
    cgr_wv_event(t->w, "cgr:menu", num);
}
static void cgr_wv_menu_call(GDBusConnection *c, const gchar *snd, const gchar *path, const gchar *ifc, const gchar *m,
                             GVariant *args, GDBusMethodInvocation *inv, gpointer p) {
    (void)c; (void)snd; (void)path; (void)ifc;
    struct cgr_wv_tray *t = (struct cgr_wv_tray *)p;
    if (!strcmp(m, "GetLayout")) {
        gint32 parent = 0, depth = -1;
        g_variant_get(args, "(ii@as)", &parent, &depth, NULL);
        g_dbus_method_invocation_return_value(inv, g_variant_new("(u@(ia{sv}av))", t->revision, cgr_wv_tlayout(t, parent, depth)));
    } else if (!strcmp(m, "GetGroupProperties")) {
        GVariantIter *ids;
        gint32 id;
        g_variant_get(args, "(aias)", &ids, NULL);
        GVariantBuilder b;
        g_variant_builder_init(&b, G_VARIANT_TYPE("a(ia{sv})"));
        while (g_variant_iter_loop(ids, "i", &id)) g_variant_builder_add(&b, "(i@a{sv})", id, cgr_wv_tprops(t, id));
        g_variant_iter_free(ids);
        g_dbus_method_invocation_return_value(inv, g_variant_new("(a(ia{sv}))", &b));
    } else if (!strcmp(m, "GetProperty")) {
        gint32 id;
        const gchar *name;
        g_variant_get(args, "(i&s)", &id, &name);
        GVariant *props = cgr_wv_tprops(t, id), *v = g_variant_lookup_value(props, name, NULL);
        g_variant_unref(g_variant_ref_sink(props));
        if (v) g_dbus_method_invocation_return_value(inv, g_variant_new("(v)", v));
        else g_dbus_method_invocation_return_dbus_error(inv, "com.canonical.dbusmenu.Error", "no such property");
        if (v) g_variant_unref(v);
    } else if (!strcmp(m, "Event") || !strcmp(m, "EventGroup")) {
        if (!strcmp(m, "Event")) {
            gint32 id;
            const gchar *ev;
            g_variant_get(args, "(i&svu)", &id, &ev, NULL, NULL);
            if (!strcmp(ev, "clicked") && id > 0 && id <= t->nn && t->nodes[id - 1].action) cgr_wv_tclick(t, t->nodes[id - 1].action);
            g_dbus_method_invocation_return_value(inv, NULL);
        } else {
            GVariantIter *evs;
            gint32 id;
            const gchar *ev;
            g_variant_get(args, "(a(isvu))", &evs);
            while (g_variant_iter_loop(evs, "(i&svu)", &id, &ev, NULL, NULL))
                if (!strcmp(ev, "clicked") && id > 0 && id <= t->nn && t->nodes[id - 1].action) cgr_wv_tclick(t, t->nodes[id - 1].action);
            g_variant_iter_free(evs);
            g_dbus_method_invocation_return_value(inv, g_variant_new("(ai)", NULL));
        }
    } else if (!strcmp(m, "AboutToShow")) g_dbus_method_invocation_return_value(inv, g_variant_new("(b)", FALSE));
    else if (!strcmp(m, "AboutToShowGroup")) g_dbus_method_invocation_return_value(inv, g_variant_new("(aiai)", NULL, NULL));
    else g_dbus_method_invocation_return_dbus_error(inv, "org.freedesktop.DBus.Error.UnknownMethod", m);
}
static GVariant *cgr_wv_menu_prop(GDBusConnection *c, const gchar *snd, const gchar *path, const gchar *ifc, const gchar *name,
                                  GError **err, gpointer p) {
    (void)c; (void)snd; (void)path; (void)ifc; (void)err; (void)p;
    if (!strcmp(name, "Version")) return g_variant_new_uint32(3);
    if (!strcmp(name, "TextDirection")) return g_variant_new_string("ltr");
    if (!strcmp(name, "Status")) return g_variant_new_string("normal");
    return g_variant_new_strv(NULL, 0);   /* IconThemePath */
}
static GVariant *cgr_wv_tpixmap(struct cgr_wv_tray *t) {   /* a(iiay): ARGB32, in network byte order */
    GVariantBuilder b;
    g_variant_builder_init(&b, G_VARIANT_TYPE("a(iiay)"));
    if (t->pix) {
        GdkPixbuf *p = gdk_pixbuf_get_has_alpha(t->pix) ? g_object_ref(t->pix) : gdk_pixbuf_add_alpha(t->pix, FALSE, 0, 0, 0);
        int wd = gdk_pixbuf_get_width(p), ht = gdk_pixbuf_get_height(p), rs = gdk_pixbuf_get_rowstride(p);
        const guchar *px = gdk_pixbuf_read_pixels(p);
        guchar *out = (guchar *)g_malloc((gsize)wd * (gsize)ht * 4);
        for (int y = 0; y < ht; y++)
            for (int x = 0; x < wd; x++) {
                const guchar *s = px + y * rs + x * 4;
                guchar *o = out + ((gsize)y * (gsize)wd + (gsize)x) * 4;
                o[0] = s[3]; o[1] = s[0]; o[2] = s[1]; o[3] = s[2];
            }
        g_variant_builder_add(&b, "(ii@ay)", wd, ht,
                              g_variant_new_from_data(G_VARIANT_TYPE("ay"), out, (gsize)wd * (gsize)ht * 4, TRUE, g_free, out));
        g_object_unref(p);
    }
    return g_variant_builder_end(&b);
}
static GVariant *cgr_wv_item_prop(GDBusConnection *c, const gchar *snd, const gchar *path, const gchar *ifc, const gchar *name,
                                  GError **err, gpointer p) {
    (void)c; (void)snd; (void)path; (void)ifc; (void)err;
    struct cgr_wv_tray *t = (struct cgr_wv_tray *)p;
    if (!strcmp(name, "Category")) return g_variant_new_string("ApplicationStatus");
    if (!strcmp(name, "Id")) return g_variant_new_string(g_get_prgname() ? g_get_prgname() : "cgr");
    if (!strcmp(name, "Title")) return g_variant_new_string(t->tooltip);
    if (!strcmp(name, "Status")) return g_variant_new_string(t->active ? "Active" : "Passive");
    if (!strcmp(name, "WindowId")) return g_variant_new_int32(0);
    if (!strcmp(name, "IconPixmap")) return cgr_wv_tpixmap(t);
    if (!strcmp(name, "AttentionIconPixmap")) return g_variant_new("a(iiay)", NULL);
    if (!strcmp(name, "ToolTip")) return g_variant_new("(s@a(iiay)ss)", "", g_variant_new("a(iiay)", NULL), t->tooltip, "");
    if (!strcmp(name, "ItemIsMenu")) return g_variant_new_boolean(FALSE);
    if (!strcmp(name, "Menu")) return g_variant_new_object_path(t->menupath);
    return g_variant_new_string("");   /* IconName, OverlayIconName, AttentionIconName */
}
static void cgr_wv_item_call(GDBusConnection *c, const gchar *snd, const gchar *path, const gchar *ifc, const gchar *m,
                             GVariant *args, GDBusMethodInvocation *inv, gpointer p) {
    (void)c; (void)snd; (void)path; (void)ifc; (void)args;
    if (!strcmp(m, "Activate") || !strcmp(m, "SecondaryActivate")) cgr_wv_tclick((struct cgr_wv_tray *)p, 0);
    g_dbus_method_invocation_return_value(inv, NULL);
}
static const char cgr_wv_sni_xml[] =
    "<node><interface name='org.kde.StatusNotifierItem'>"
    "<property name='Category' type='s' access='read'/><property name='Id' type='s' access='read'/>"
    "<property name='Title' type='s' access='read'/><property name='Status' type='s' access='read'/>"
    "<property name='WindowId' type='i' access='read'/><property name='IconName' type='s' access='read'/>"
    "<property name='IconPixmap' type='a(iiay)' access='read'/><property name='OverlayIconName' type='s' access='read'/>"
    "<property name='AttentionIconName' type='s' access='read'/><property name='AttentionIconPixmap' type='a(iiay)' access='read'/>"
    "<property name='ToolTip' type='(sa(iiay)ss)' access='read'/><property name='ItemIsMenu' type='b' access='read'/>"
    "<property name='Menu' type='o' access='read'/>"
    "<method name='ContextMenu'><arg type='i' direction='in'/><arg type='i' direction='in'/></method>"
    "<method name='Activate'><arg type='i' direction='in'/><arg type='i' direction='in'/></method>"
    "<method name='SecondaryActivate'><arg type='i' direction='in'/><arg type='i' direction='in'/></method>"
    "<method name='Scroll'><arg type='i' direction='in'/><arg type='s' direction='in'/></method>"
    "<signal name='NewTitle'/><signal name='NewIcon'/><signal name='NewToolTip'/>"
    "<signal name='NewStatus'><arg type='s'/></signal></interface></node>";
static const char cgr_wv_menu_xml[] =
    "<node><interface name='com.canonical.dbusmenu'>"
    "<property name='Version' type='u' access='read'/><property name='TextDirection' type='s' access='read'/>"
    "<property name='Status' type='s' access='read'/><property name='IconThemePath' type='as' access='read'/>"
    "<method name='GetLayout'><arg type='i' direction='in'/><arg type='i' direction='in'/><arg type='as' direction='in'/>"
    "<arg type='u' direction='out'/><arg type='(ia{sv}av)' direction='out'/></method>"
    "<method name='GetGroupProperties'><arg type='ai' direction='in'/><arg type='as' direction='in'/>"
    "<arg type='a(ia{sv})' direction='out'/></method>"
    "<method name='GetProperty'><arg type='i' direction='in'/><arg type='s' direction='in'/><arg type='v' direction='out'/></method>"
    "<method name='Event'><arg type='i' direction='in'/><arg type='s' direction='in'/><arg type='v' direction='in'/>"
    "<arg type='u' direction='in'/></method>"
    "<method name='EventGroup'><arg type='a(isvu)' direction='in'/><arg type='ai' direction='out'/></method>"
    "<method name='AboutToShow'><arg type='i' direction='in'/><arg type='b' direction='out'/></method>"
    "<method name='AboutToShowGroup'><arg type='ai' direction='in'/><arg type='ai' direction='out'/><arg type='ai' direction='out'/></method>"
    "<signal name='ItemsPropertiesUpdated'><arg type='a(ia{sv})'/><arg type='a(ias)'/></signal>"
    "<signal name='LayoutUpdated'><arg type='u'/><arg type='i'/></signal>"
    "<signal name='ItemActivationRequested'><arg type='i'/><arg type='u'/></signal></interface></node>";

/* the fallback: GTK's icon in the X11 tray (deprecated in GTK 3, but the only one without a host on the bus) */
static void cgr_wv_on_iconclick(GtkStatusIcon *i, gpointer p) { (void)i; cgr_wv_tclick((struct cgr_wv_tray *)p, 0); }
static void cgr_wv_on_iconmenu(GtkStatusIcon *i, guint button, guint time, gpointer p) {
    struct cgr_wv_tray *t = (struct cgr_wv_tray *)p;
    GtkWidget *menu = gtk_menu_new();
    if (!cgr_wv_buildmenu(t->w, t->menutext, menu, false)) { gtk_widget_destroy(menu); return; }
    g_signal_connect(menu, "deactivate", G_CALLBACK(cgr_wv_on_popdown), NULL);
    gtk_widget_show_all(menu);
G_GNUC_BEGIN_IGNORE_DEPRECATIONS
    gtk_menu_popup(GTK_MENU(menu), NULL, NULL, gtk_status_icon_position_menu, i, button, time);
G_GNUC_END_IGNORE_DEPRECATIONS
}

static void cgr_wv_trayoff(cgr_wv_win *w) {
    struct cgr_wv_tray *t = w->tray;
    if (!t) return;
    t->active = false;
    GDBusConnection *bus = cgr_wv_bus();
    if (t->regitem && bus)   /* (hosts hide a passive item; the object stays until the program ends) */
        g_dbus_connection_emit_signal(bus, NULL, t->path, "org.kde.StatusNotifierItem", "NewStatus", g_variant_new("(s)", "Passive"), NULL);
G_GNUC_BEGIN_IGNORE_DEPRECATIONS
    if (t->icon) gtk_status_icon_set_visible(t->icon, FALSE);
G_GNUC_END_IGNORE_DEPRECATIONS
}

/* savePdf: the print operation to a file has failed, or finished (after failed too) */
static void cgr_wv_on_pdffail(WebKitPrintOperation *op, GError *err, gpointer p) {
    (void)op; (void)err;
    cgr_wv_cmd *c = (cgr_wv_cmd *)p;
    if (!c->err) c->err = strdup("the PDF cannot be written (does the folder exist, and is the file not open?)");
}
static void cgr_wv_on_pdfdone(WebKitPrintOperation *op, gpointer p) {
    cgr_wv_cmd *c = (cgr_wv_cmd *)p;
    char *e = c->err;
    c->err = NULL;
    cgr_wv_done(c, e);
    free(e);
    g_object_unref(op);
}

/* CGR_WV_TRAY: s = tooltip \n menu lines, data = the icon (PNG; none: the icon of the theme for programs) */
static const char *cgr_wv_trayset(cgr_wv_win *w, cgr_wv_cmd *c) {
    struct cgr_wv_tray *t = w->tray;
    if (!t) {
        t = (struct cgr_wv_tray *)calloc(1, sizeof *t);
        if (!t) cgr_panic("out of memory", 0);
        t->w = w;
        int n = ++cgr_wv_ntrays;
        snprintf(t->path, sizeof t->path, "/StatusNotifierItem/cgr%d", n);
        snprintf(t->menupath, sizeof t->menupath, "/MenuBar/cgr%d", n);
        w->tray = t;
    }
    free(t->tooltip);
    char *nl = strchr(c->s, '\n');
    t->tooltip = cgr_wv_part(c->s, 0);
    free(t->menutext);
    t->menutext = strdup(nl ? nl + 1 : "");
    cgr_wv_tparse(t);
    t->revision++;
    if (t->pix) { g_object_unref(t->pix); t->pix = NULL; }
    if (c->len) {
        GdkPixbufLoader *ld = gdk_pixbuf_loader_new();
        bool ok = gdk_pixbuf_loader_write(ld, c->data, c->len, NULL);
        ok = gdk_pixbuf_loader_close(ld, NULL) && ok;
        GdkPixbuf *p = ok ? gdk_pixbuf_loader_get_pixbuf(ld) : NULL;
        if (p) t->pix = g_object_ref(p);
        g_object_unref(ld);
        if (!t->pix) return "the icon of the tray is not an image (PNG)";
    }
    t->active = true;
    GDBusConnection *bus = cgr_wv_bus();
    if (!t->icon && bus) {
        if (!t->regitem) {
            static GDBusNodeInfo *ni, *nm;
            if (!ni) { ni = g_dbus_node_info_new_for_xml(cgr_wv_sni_xml, NULL); nm = g_dbus_node_info_new_for_xml(cgr_wv_menu_xml, NULL); }
            static const GDBusInterfaceVTable vi = { cgr_wv_item_call, cgr_wv_item_prop, NULL, { 0 } };
            static const GDBusInterfaceVTable vm = { cgr_wv_menu_call, cgr_wv_menu_prop, NULL, { 0 } };
            t->regitem = g_dbus_connection_register_object(bus, t->path, ni->interfaces[0], &vi, t, NULL, NULL);
            t->regmenu = g_dbus_connection_register_object(bus, t->menupath, nm->interfaces[0], &vm, t, NULL, NULL);
            GVariant *r = t->regitem ? g_dbus_connection_call_sync(bus, "org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher",
                "org.kde.StatusNotifierWatcher", "RegisterStatusNotifierItem", g_variant_new("(s)", t->path), NULL,
                G_DBUS_CALL_FLAGS_NONE, 1000, NULL, NULL) : NULL;
            if (r) g_variant_unref(r);
            else {   /* no host on the bus */
                if (t->regitem) g_dbus_connection_unregister_object(bus, t->regitem);
                if (t->regmenu) g_dbus_connection_unregister_object(bus, t->regmenu);
                t->regitem = t->regmenu = 0;
            }
        } else {
            g_dbus_connection_emit_signal(bus, NULL, t->path, "org.kde.StatusNotifierItem", "NewIcon", NULL, NULL);
            g_dbus_connection_emit_signal(bus, NULL, t->path, "org.kde.StatusNotifierItem", "NewToolTip", NULL, NULL);
            g_dbus_connection_emit_signal(bus, NULL, t->path, "org.kde.StatusNotifierItem", "NewTitle", NULL, NULL);
            g_dbus_connection_emit_signal(bus, NULL, t->path, "org.kde.StatusNotifierItem", "NewStatus", g_variant_new("(s)", "Active"), NULL);
            g_dbus_connection_emit_signal(bus, NULL, t->menupath, "com.canonical.dbusmenu", "LayoutUpdated",
                                          g_variant_new("(ui)", t->revision, 0), NULL);
        }
    }
    if (!t->regitem) {
G_GNUC_BEGIN_IGNORE_DEPRECATIONS
        if (!t->icon) {
            t->icon = gtk_status_icon_new();
            g_signal_connect(t->icon, "activate", G_CALLBACK(cgr_wv_on_iconclick), t);
            g_signal_connect(t->icon, "popup-menu", G_CALLBACK(cgr_wv_on_iconmenu), t);
        }
        if (t->pix) gtk_status_icon_set_from_pixbuf(t->icon, t->pix);
        else gtk_status_icon_set_from_icon_name(t->icon, "application-x-executable");
        gtk_status_icon_set_tooltip_text(t->icon, t->tooltip);
        gtk_status_icon_set_title(t->icon, t->tooltip);
        gtk_status_icon_set_visible(t->icon, TRUE);
G_GNUC_END_IGNORE_DEPRECATIONS
    }
    return NULL;
}

/* a notification: org.freedesktop.Notifications (s = title \n text) */
static const char *cgr_wv_notify(cgr_wv_cmd *c) {
    GDBusConnection *bus = cgr_wv_bus();
    if (!bus) return "notifications need a D-Bus session";
    char *title = cgr_wv_part(c->s, 0), *nl = strchr(c->s, '\n');
    GError *err = NULL;
    GVariant *r = g_dbus_connection_call_sync(bus, "org.freedesktop.Notifications", "/org/freedesktop/Notifications",
        "org.freedesktop.Notifications", "Notify",
        g_variant_new("(susssasa{sv}i)", g_get_prgname() ? g_get_prgname() : "cgr", 0, "", title, nl ? nl + 1 : "", NULL, NULL, -1),
        G_VARIANT_TYPE("(u)"), G_DBUS_CALL_FLAGS_NONE, 2000, NULL, &err);
    free(title);
    if (r) { g_variant_unref(r); return NULL; }
    static char m[300];
    snprintf(m, sizeof m, "the notification could not be shown: %s", err && err->message ? err->message : "no notification service");
    if (err) g_error_free(err);
    return m;
}

static void cgr_wv_exec(cgr_wv_cmd *c) {
    cgr_wv_win *w = c->w;
    if (c->op != CGR_WV_OPEN && c->op != CGR_WV_WAIT && c->op != CGR_WV_CLOSE && atomic_load(&w->closed)) {
        cgr_wv_done(c, "the window is closed");
        return;
    }
    switch (c->op) {
    case CGR_WV_OPEN: {   /* s: title \n background */
        char *title = cgr_wv_part(c->s, 0), *bgs = cgr_wv_part(c->s, 1);
        w->win = gtk_window_new(GTK_WINDOW_TOPLEVEL);
        gtk_window_set_title(GTK_WINDOW(w->win), title);
        w->theme = (c->flags & CGR_WVO_DARK) ? 2 : (c->flags & CGR_WVO_LIGHT) ? 1 : 0;
        if (w->theme) g_object_set(gtk_settings_get_default(), "gtk-application-prefer-dark-theme", w->theme == 2, NULL);
        if (c->flags & CGR_WVO_TRANSLUCENT) {   /* a window with an alpha channel (a compositor shows what is behind it) */
            GdkVisual *vis = gdk_screen_get_rgba_visual(gtk_widget_get_screen(w->win));
            if (vis) gtk_widget_set_visual(w->win, vis);
            gtk_widget_set_app_paintable(w->win, TRUE);
        }
        gtk_window_set_default_size(GTK_WINDOW(w->win), c->a, c->b);
        gtk_window_set_resizable(GTK_WINDOW(w->win), !c->fixed);
        if (c->fixed) gtk_widget_set_size_request(w->win, c->a, c->b);
        if (c->flags & CGR_WVO_FRAMELESS) gtk_window_set_decorated(GTK_WINDOW(w->win), FALSE);
        if (c->flags & CGR_WVO_TOP) gtk_window_set_keep_above(GTK_WINDOW(w->win), TRUE);
        g_signal_connect(w->win, "delete-event", G_CALLBACK(cgr_wv_on_delete), w);
        g_signal_connect(w->win, "key-press-event", G_CALLBACK(cgr_wv_on_key), w);
        w->ucm = webkit_user_content_manager_new();
        g_signal_connect(w->ucm, "script-message-received::cgr", G_CALLBACK(cgr_wv_on_message), w);
        webkit_user_content_manager_register_script_message_handler(w->ucm, "cgr");
        {
            WebKitUserScript *us = webkit_user_script_new(cgr_wv_bridge, WEBKIT_USER_CONTENT_INJECT_TOP_FRAME,
                                                          WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START, NULL, NULL);
            webkit_user_content_manager_add_script(w->ucm, us);
            webkit_user_script_unref(us);
            if (cgr_wv_devassets()) {
                us = webkit_user_script_new(cgr_wv_devscript, WEBKIT_USER_CONTENT_INJECT_TOP_FRAME,
                                            WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_END, NULL, NULL);
                webkit_user_content_manager_add_script(w->ucm, us);
                webkit_user_script_unref(us);
            }
        }
        {   /* sound may play without a click first (WebKit's default only allows silent media) */
            WebKitWebsitePolicies *pol = webkit_website_policies_new_with_policies("autoplay", WEBKIT_AUTOPLAY_ALLOW, NULL);
            w->view = GTK_WIDGET(g_object_new(WEBKIT_TYPE_WEB_VIEW, "user-content-manager", w->ucm, "website-policies", pol, NULL));
            g_object_unref(pol);
        }
        if (c->devtools || cgr_wv_dev()) webkit_settings_set_enable_developer_extras(webkit_web_view_get_settings(WEBKIT_WEB_VIEW(w->view)), TRUE);
        w->box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 0);
        gtk_box_pack_end(GTK_BOX(w->box), w->view, TRUE, TRUE, 0);
        gtk_container_add(GTK_CONTAINER(w->win), w->box);
        g_signal_connect(w->view, "drag-data-received", G_CALLBACK(cgr_wv_on_drop), w);
        g_signal_connect(w->win, "destroy", G_CALLBACK(cgr_wv_on_destroy), w);
        g_signal_connect(w->view, "load-changed", G_CALLBACK(cgr_wv_on_load), w);
        g_signal_connect(w->view, "load-failed", G_CALLBACK(cgr_wv_on_fail), w);
        g_object_set_data(G_OBJECT(w->view), "cgr-win", w);
        {
            int r, g, b, a;
            if (cgr_wv_color(bgs, &r, &g, &b, &a) || (c->flags & CGR_WVO_TRANSLUCENT)) {
                if (!*bgs || !cgr_wv_color(bgs, &r, &g, &b, &a)) r = g = b = a = 0;
                GdkRGBA col = { r / 255.0, g / 255.0, b / 255.0, a / 255.0 };
                webkit_web_view_set_background_color(WEBKIT_WEB_VIEW(w->view), &col);
            }
        }
        if (c->minw || c->minh) cgr_wv_winop(w, "minsize", "", c->minw, c->minh, NULL);
        if (c->flags & CGR_WVO_HIDDEN) gtk_widget_show_all(w->box);
        else gtk_widget_show_all(w->win);
        gtk_widget_grab_focus(w->view);
        w->nextwin = cgr_wv_wins;
        cgr_wv_wins = w;
        free(title);
        free(bgs);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_HTML:
        cgr_wv_start_load(w, c);
        webkit_web_view_load_html(WEBKIT_WEB_VIEW(w->view), c->s, NULL);
        break;
    case CGR_WV_URL:
        cgr_wv_start_load(w, c);
        webkit_web_view_load_uri(WEBKIT_WEB_VIEW(w->view), c->s);
        break;
    case CGR_WV_TITLE:
        gtk_window_set_title(GTK_WINDOW(w->win), c->s);
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_SIZE:
        if (!gtk_window_get_resizable(GTK_WINDOW(w->win))) gtk_widget_set_size_request(w->win, c->a, c->b);
        cgr_wv_winop(w, "size", "", c->a, c->b, NULL);
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_CLOSE:
        w->progclose = true;
        if (!atomic_load(&w->closed)) gtk_widget_destroy(w->win);
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_PAGETITLE:   /* (the document itself knows its title right after loading; WebKit tells it later) */
    case CGR_WV_EVAL:
    case CGR_WV_REPLY: {
        const char *js = c->op == CGR_WV_PAGETITLE ? "document.title" : c->s;
        GAsyncReadyCallback cb = c->op == CGR_WV_REPLY ? NULL : cgr_wv_on_script;
#if WEBKIT_CHECK_VERSION(2, 40, 0)
        webkit_web_view_evaluate_javascript(WEBKIT_WEB_VIEW(w->view), js, -1, NULL, NULL, NULL, cb, cb ? c : NULL);
#else
        webkit_web_view_run_javascript(WEBKIT_WEB_VIEW(w->view), js, NULL, cb, cb ? c : NULL);
#endif
        if (!cb) cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_BIND: {        /* in every page from now on, and in the page that is shown */
        char *js = cgr_wv_bind_script(c->s);
        WebKitUserScript *us = webkit_user_script_new(js, WEBKIT_USER_CONTENT_INJECT_TOP_FRAME,
                                                      WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START, NULL, NULL);
        webkit_user_content_manager_add_script(w->ucm, us);
        webkit_user_script_unref(us);
#if WEBKIT_CHECK_VERSION(2, 40, 0)
        webkit_web_view_evaluate_javascript(WEBKIT_WEB_VIEW(w->view), js, -1, NULL, NULL, NULL, NULL, NULL);
#else
        webkit_web_view_run_javascript(WEBKIT_WEB_VIEW(w->view), js, NULL, NULL, NULL);
#endif
        free(js);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_OPENFILE:
    case CGR_WV_SAVEFILE:
    case CGR_WV_FOLDER: {   /* s: title \n directory \n name \n filters ("Name\tpattern;pattern" per line); a: several */
        char *title = cgr_wv_part(c->s, 0), *dir = cgr_wv_part(c->s, 1), *name = cgr_wv_part(c->s, 2);
        GtkFileChooserAction act = c->op == CGR_WV_SAVEFILE ? GTK_FILE_CHOOSER_ACTION_SAVE
                                 : c->op == CGR_WV_FOLDER ? GTK_FILE_CHOOSER_ACTION_SELECT_FOLDER : GTK_FILE_CHOOSER_ACTION_OPEN;
        GtkWidget *d = gtk_file_chooser_dialog_new(*title ? title : NULL, GTK_WINDOW(w->win), act, "_Cancel", GTK_RESPONSE_CANCEL,
                                                   c->op == CGR_WV_SAVEFILE ? "_Save" : "_Open", GTK_RESPONSE_ACCEPT, NULL);
        GtkFileChooser *fc = GTK_FILE_CHOOSER(d);
        if (*dir) gtk_file_chooser_set_current_folder(fc, dir);
        if (c->op == CGR_WV_SAVEFILE) {
            gtk_file_chooser_set_do_overwrite_confirmation(fc, TRUE);
            if (*name) gtk_file_chooser_set_current_name(fc, name);
        }
        if (c->op == CGR_WV_OPENFILE && c->a) gtk_file_chooser_set_select_multiple(fc, TRUE);
        bool filters = false;
        for (int k = 3; c->op != CGR_WV_FOLDER; k++) {
            char *line = cgr_wv_part(c->s, k);
            if (!*line) { free(line); break; }
            char *tab = strchr(line, '\t');
            if (tab) {
                *tab = 0;
                GtkFileFilter *f = gtk_file_filter_new();
                char shown[1024];
                snprintf(shown, sizeof shown, "%s (%s)", line, tab + 1);
                gtk_file_filter_set_name(f, shown);
                for (char *pat = strtok(tab + 1, ";"); pat; pat = strtok(NULL, ";")) gtk_file_filter_add_pattern(f, pat);
                gtk_file_chooser_add_filter(fc, f);
                filters = true;
            }
            free(line);
        }
        if (filters) {
            GtkFileFilter *all = gtk_file_filter_new();
            gtk_file_filter_set_name(all, "All files");
            gtk_file_filter_add_pattern(all, "*");
            gtk_file_chooser_add_filter(fc, all);
        }
        if (gtk_dialog_run(GTK_DIALOG(d)) == GTK_RESPONSE_ACCEPT) {   /* (a nested event loop: the rest goes on) */
            GSList *names = gtk_file_chooser_get_filenames(fc);
            size_t total = 0;
            char *out = NULL;
            for (GSList *l = names; l; l = l->next) {
                const char *fnm = (const char *)l->data;
                out = (char *)realloc(out, total + strlen(fnm) + 2);
                if (total) out[total++] = '\n';
                strcpy(out + total, fnm);
                total += strlen(fnm);
            }
            g_slist_free_full(names, g_free);
            c->res = out;
        }
        gtk_widget_destroy(d);
        free(title); free(dir); free(name);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_MESSAGE: {
        char *title = cgr_wv_part(c->s, 0), *text = strchr(c->s, '\n');
        static const GtkMessageType types[] = { GTK_MESSAGE_INFO, GTK_MESSAGE_QUESTION, GTK_MESSAGE_WARNING, GTK_MESSAGE_ERROR };
        GtkWidget *d = gtk_message_dialog_new(GTK_WINDOW(w->win), GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT, types[c->a & 3],
                                              (c->a & 3) == 1 ? GTK_BUTTONS_YES_NO : GTK_BUTTONS_OK, "%s", text ? text + 1 : "");
        gtk_window_set_title(GTK_WINDOW(d), title);
        if ((c->a & 3) == 1) gtk_dialog_set_default_response(GTK_DIALOG(d), GTK_RESPONSE_YES);   /* (as on Windows) */
        g_object_ref(d);
        int r = gtk_dialog_run(GTK_DIALOG(d));
        if (GTK_IS_WIDGET(d)) gtk_widget_destroy(d);
        g_object_unref(d);
        c->res = strdup(r == GTK_RESPONSE_YES ? "yes" : "no");
        free(title);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_WINDOW: {
        char *res = NULL;
        char *op = cgr_wv_part(c->s, 0), *nl = strchr(c->s, '\n');
        cgr_wv_winop(w, op, nl ? nl + 1 : "", c->a, c->b, &res);
        c->res = res;
        free(op);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_MENU: {   /* lines "depth\tid\tlabel\tshortcut\tflags" */
        if (w->menubar) { gtk_widget_destroy(w->menubar); w->menubar = NULL; }
        GtkWidget *bar = gtk_menu_bar_new();
        if (cgr_wv_buildmenu(w, c->s, bar, true)) {
            w->menubar = bar;
            gtk_box_pack_start(GTK_BOX(w->box), bar, FALSE, FALSE, 0);
            gtk_widget_show_all(bar);
        } else gtk_widget_destroy(bar);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_POPUP: {   /* a context menu at a, b in the page */
        GtkWidget *menu = gtk_menu_new();
        if (!cgr_wv_buildmenu(w, c->s, menu, false)) { gtk_widget_destroy(menu); cgr_wv_done(c, NULL); break; }
        gtk_menu_attach_to_widget(GTK_MENU(menu), w->view, NULL);
        g_signal_connect(menu, "deactivate", G_CALLBACK(cgr_wv_on_popdown), NULL);
        gtk_widget_show_all(menu);
        GdkRectangle r = { c->a, c->b, 1, 1 };
        GdkEvent *ev = gdk_event_new(GDK_BUTTON_PRESS);   /* (the right click itself went to the page) */
        ev->button.window = GDK_WINDOW(g_object_ref(gtk_widget_get_window(w->view)));
        ev->button.button = 3;
        ev->button.time = GDK_CURRENT_TIME;
        gdk_event_set_device(ev, gdk_seat_get_pointer(gdk_display_get_default_seat(gdk_display_get_default())));
        gtk_menu_popup_at_rect(GTK_MENU(menu), gtk_widget_get_window(w->view), &r, GDK_GRAVITY_NORTH_WEST, GDK_GRAVITY_NORTH_WEST, ev);
        gdk_event_free(ev);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_TRAY:   /* a: 1 show (again), 0 remove */
        if (c->a) cgr_wv_done(c, cgr_wv_trayset(w, c));
        else { cgr_wv_trayoff(w); cgr_wv_done(c, NULL); }
        break;
    case CGR_WV_NOTIFY:
        cgr_wv_done(c, cgr_wv_notify(c));
        break;
    case CGR_WV_SCREENS:
        c->res = cgr_wv_screens(c->a ? w : NULL);
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_DARK:
        c->res = strdup(cgr_wv_isdark() ? "dark" : "light");
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_SYSCOLORS:
        c->res = cgr_wv_syscolors();
        cgr_wv_done(c, NULL);
        break;
    case CGR_WV_PDF: {   /* s: the path of the PDF; the page shown, on the paper of the system */
        WebKitPrintOperation *op = webkit_print_operation_new(WEBKIT_WEB_VIEW(w->view));
        GtkPrintSettings *ps = gtk_print_settings_new();
        GError *err = NULL;
        gchar *abspath = g_canonicalize_filename(c->s, NULL);   /* relative to the working directory */
        gchar *uri = g_filename_to_uri(abspath, NULL, &err);
        g_free(abspath);
        if (!uri) {
            cgr_wv_done(c, "not a valid path for the PDF");
            if (err) g_error_free(err);
            g_object_unref(ps);
            g_object_unref(op);
            break;
        }
        gtk_print_settings_set_printer(ps, "Print to File");
        gtk_print_settings_set(ps, GTK_PRINT_SETTINGS_OUTPUT_FILE_FORMAT, "pdf");
        gtk_print_settings_set(ps, GTK_PRINT_SETTINGS_OUTPUT_URI, uri);
        g_free(uri);
        GtkPageSetup *setup = gtk_page_setup_new();
        GtkPaperSize *paper = gtk_paper_size_new(NULL);   /* the paper of the locale: A4, or Letter */
        gtk_page_setup_set_paper_size_and_default_margins(setup, paper);
        gtk_paper_size_free(paper);
        webkit_print_operation_set_print_settings(op, ps);
        webkit_print_operation_set_page_setup(op, setup);
        g_object_unref(ps);
        g_object_unref(setup);
        g_signal_connect(op, "failed", G_CALLBACK(cgr_wv_on_pdffail), c);
        g_signal_connect(op, "finished", G_CALLBACK(cgr_wv_on_pdfdone), c);
        webkit_print_operation_print(op);
        break;
    }
    case CGR_WV_ICON: {   /* data: a PNG image */
        GdkPixbufLoader *ld = gdk_pixbuf_loader_new();
        bool ok = gdk_pixbuf_loader_write(ld, c->data, c->len, NULL);
        ok = gdk_pixbuf_loader_close(ld, NULL) && ok;
        GdkPixbuf *p = ok ? gdk_pixbuf_loader_get_pixbuf(ld) : NULL;
        if (p) gtk_window_set_icon(GTK_WINDOW(w->win), p);
        g_object_unref(ld);
        cgr_wv_done(c, p ? NULL : "the icon is not an image (PNG)");
        break;
    }
    case CGR_WV_ASK: {   /* a: kind; s: title \n default \n cancel \n button 1..3 \n message */
        char *title = cgr_wv_part(c->s, 0), *def = cgr_wv_part(c->s, 1), *can = cgr_wv_part(c->s, 2);
        const char *msg = c->s;
        for (int k = 0; k < 6 && msg; k++) { msg = strchr(msg, '\n'); if (msg) msg++; }
        static const GtkMessageType types[] = { GTK_MESSAGE_INFO, GTK_MESSAGE_QUESTION, GTK_MESSAGE_WARNING, GTK_MESSAGE_ERROR };
        GtkWidget *d = gtk_message_dialog_new(w->win ? GTK_WINDOW(w->win) : NULL, GTK_DIALOG_MODAL | GTK_DIALOG_DESTROY_WITH_PARENT,
                                              types[c->a & 3], GTK_BUTTONS_NONE, "%s", msg ? msg : "");
        gtk_window_set_title(GTK_WINDOW(d), title);
        int nb = 0;
        for (int k = 0; k < 3; k++) {
            char *lab = cgr_wv_part(c->s, 3 + k);
            if (*lab) {
                for (char *q = lab; *q; q++) if (*q == '&') *q = '_';
                gtk_dialog_add_button(GTK_DIALOG(d), lab, k);
                nb = k + 1;
            }
            free(lab);
        }
        if (atoi(def) >= 0 && atoi(def) < nb) gtk_dialog_set_default_response(GTK_DIALOG(d), atoi(def));
        g_object_ref(d);
        int r = gtk_dialog_run(GTK_DIALOG(d));   /* (a nested event loop) */
        if (GTK_IS_WIDGET(d)) gtk_widget_destroy(d);
        g_object_unref(d);
        char num[16];
        snprintf(num, sizeof num, "%d", r >= 0 && r < nb ? r : atoi(can));
        c->res = strdup(num);
        free(title); free(def); free(can);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_ASSETREPLY: {   /* a: the request, b: the status, s: type \n path, data: the body */
        struct cgr_wv_req *r = cgr_wv_takereq(w, c->a);
        {
            char *mt = cgr_wv_part(c->s, 0), *nl = strchr(c->s, '\n');
            if (!*mt) { free(mt); mt = strdup(cgr_wv_mime(nl ? nl + 1 : "")); }
            free(c->s);
            c->s = mt;
        }
        if (r) {
            WebKitURISchemeRequest *req = (WebKitURISchemeRequest *)r->obj;
            uint8_t *body = c->data;
            c->data = NULL;
            GInputStream *st = g_memory_input_stream_new_from_data(body, (gssize)c->len, free);
#if WEBKIT_CHECK_VERSION(2, 36, 0)
            WebKitURISchemeResponse *resp = webkit_uri_scheme_response_new(st, (gint64)c->len);
            webkit_uri_scheme_response_set_status(resp, (guint)c->b, NULL);
            webkit_uri_scheme_response_set_content_type(resp, c->s);
            webkit_uri_scheme_request_finish_with_response(req, resp);
            g_object_unref(resp);
#else
            webkit_uri_scheme_request_finish(req, st, (gint64)c->len, c->s);
#endif
            g_object_unref(st);
            g_object_unref(req);
            free(r);
        }
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_CLIPGET: {
        gchar *t = gtk_clipboard_wait_for_text(gtk_clipboard_get(GDK_SELECTION_CLIPBOARD));   /* (a nested event loop) */
        if (t) { c->res = strdup(*t ? t : "\001"); g_free(t); }
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_CLIPSET: {
        GtkClipboard *cb = gtk_clipboard_get(GDK_SELECTION_CLIPBOARD);
        gtk_clipboard_set_text(cb, c->s, -1);
        gtk_clipboard_set_can_store(cb, NULL, 0);
        cgr_wv_done(c, NULL);
        break;
    }
    case CGR_WV_NEXT:
        cgr_wv_next(w, c);
        break;
    case CGR_WV_WAIT:
        if (atomic_load(&w->closed)) cgr_wv_done(c, NULL);
        else { c->next = w->waiting; w->waiting = c; }
        break;
    }
}

static pthread_mutex_t cgr_wv_mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t cgr_wv_cv = PTHREAD_COND_INITIALIZER;

/* the geometry limits (min and max size) of the window */
static void cgr_wv_hints(cgr_wv_win *w) {
    GdkGeometry g;
    memset(&g, 0, sizeof g);
    int mask = 0;
    if (w->minw || w->minh) { g.min_width = w->minw; g.min_height = w->minh; mask |= GDK_HINT_MIN_SIZE; }
    if (w->maxw || w->maxh) { g.max_width = w->maxw ? w->maxw : 30000; g.max_height = w->maxh ? w->maxh : 30000; mask |= GDK_HINT_MAX_SIZE; }
    gtk_window_set_geometry_hints(GTK_WINDOW(w->win), NULL, &g, (GdkWindowHints)mask);
}

/* window operations (w.center(), cgr.window.maximize(), ...); *res gets bounds as "x y width height" */
static void cgr_wv_winop(cgr_wv_win *w, const char *op, const char *text, int a, int b, char **res) {
    if (atomic_load(&w->closed) || !w->win) return;
    GtkWindow *win = GTK_WINDOW(w->win);
    if (!strcmp(op, "title")) gtk_window_set_title(win, text);
    else if (!strcmp(op, "size")) {
        int mh = w->menubar ? gtk_widget_get_allocated_height(w->menubar) : 0;
        gtk_window_resize(win, a, b + mh);
    } else if (!strcmp(op, "pos")) gtk_window_move(win, a, b);
    else if (!strcmp(op, "center")) {
        GdkDisplay *d = gdk_display_get_default();
        GdkWindow *gw = gtk_widget_get_window(w->win);
        GdkMonitor *m = gw ? gdk_display_get_monitor_at_window(d, gw) : gdk_display_get_primary_monitor(d);
        if (!m) m = gdk_display_get_monitor(d, 0);
        if (m) {
            GdkRectangle r;
            int ww, wh;
            gdk_monitor_get_workarea(m, &r);
            gtk_window_get_size(win, &ww, &wh);
            gtk_window_move(win, r.x + (r.width - ww) / 2, r.y + (r.height - wh) / 2);
        }
    } else if (!strcmp(op, "minsize")) { w->minw = a; w->minh = b; cgr_wv_hints(w); }
    else if (!strcmp(op, "maxsize")) { w->maxw = a; w->maxh = b; cgr_wv_hints(w); }
    else if (!strcmp(op, "maximize")) gtk_window_maximize(win);
    else if (!strcmp(op, "minimize")) gtk_window_iconify(win);
    else if (!strcmp(op, "restore")) { gtk_window_unmaximize(win); gtk_window_unfullscreen(win); gtk_window_deiconify(win); }
    else if (!strcmp(op, "togglemax")) { if (gtk_window_is_maximized(win)) gtk_window_unmaximize(win); else gtk_window_maximize(win); }
    else if (!strcmp(op, "fullscreen")) { if (a) gtk_window_fullscreen(win); else gtk_window_unfullscreen(win); }
    else if (!strcmp(op, "top")) gtk_window_set_keep_above(win, a != 0);
    else if (!strcmp(op, "hide")) gtk_widget_hide(w->win);
    else if (!strcmp(op, "show") || !strcmp(op, "focus")) { gtk_widget_show(w->win); gtk_window_present(win); }
    else if (!strcmp(op, "drag")) {
        GdkDisplay *d = gdk_display_get_default();
        GdkDevice *dev = gdk_seat_get_pointer(gdk_display_get_default_seat(d));
        int x = 0, y = 0;
        gdk_device_get_position(dev, NULL, &x, &y);
        gtk_window_begin_move_drag(win, 1, x, y, GDK_CURRENT_TIME);
    } else if (!strcmp(op, "close")) {   /* as the user: the close hook applies */
        if (w->closehook) cgr_wv_event(w, "cgr:close", "null");
        else gtk_widget_destroy(w->win);
    } else if (!strcmp(op, "closehook")) w->closehook = a != 0;
    else if (!strcmp(op, "ready")) w->wantready = a != 0;
    else if (!strcmp(op, "drop")) w->wantdrop = a != 0;
    else if (!strcmp(op, "console")) w->wantconsole = a != 0;
    else if (!strcmp(op, "assets")) w->assethandler = a != 0;
    else if (!strcmp(op, "theme")) { if (a) cgr_wv_watchtheme(); w->wanttheme = a != 0; }   /* (no event for the theme of now) */
    else if (!strcmp(op, "syscolors")) { if (a) cgr_wv_watchtheme(); w->wantcolors = a != 0; }
    else if (!strcmp(op, "settheme")) {   /* GTK's preference for the program: dark, or not (light and as the system) */
        w->theme = a;
        g_object_set(gtk_settings_get_default(), "gtk-application-prefer-dark-theme", a == 2, NULL);
    }
    else if (!strcmp(op, "second")) { cgr_wv_swin = w; cgr_wv_sflush(); }
    else if (!strcmp(op, "zoom")) webkit_web_view_set_zoom_level(WEBKIT_WEB_VIEW(w->view), atof(text) > 0 ? atof(text) : 1.0);
    else if (!strcmp(op, "getzoom") && res) {
        char buf[32];
        snprintf(buf, sizeof buf, "%g", webkit_web_view_get_zoom_level(WEBKIT_WEB_VIEW(w->view)));
        *res = strdup(buf);
    } else if (!strcmp(op, "background")) {
        int r, g, b, al;
        if (cgr_wv_color(text, &r, &g, &b, &al)) {
            GdkRGBA col = { r / 255.0, g / 255.0, b / 255.0, al / 255.0 };
            webkit_web_view_set_background_color(WEBKIT_WEB_VIEW(w->view), &col);
        }
    } else if (!strcmp(op, "bounds") && res) {
        int x, y;
        gtk_window_get_position(win, &x, &y);
        GtkAllocation al;
        gtk_widget_get_allocation(w->view, &al);
        char buf[96];
        snprintf(buf, sizeof buf, "%d %d %d %d", x, y, al.width, al.height);
        *res = strdup(buf);
    } else if (!strcmp(op, "state") && res) {
        GdkWindow *gw = gtk_widget_get_window(w->win);
        GdkWindowState st = gw ? gdk_window_get_state(gw) : (GdkWindowState)0;
        *res = strdup(!gtk_widget_get_visible(w->win) ? "hidden" : (st & GDK_WINDOW_STATE_ICONIFIED) ? "minimized"
                      : (st & GDK_WINDOW_STATE_FULLSCREEN) ? "fullscreen" : (st & GDK_WINDOW_STATE_MAXIMIZED) ? "maximized" : "normal");
    }
}

static void *cgr_wv_thread(void *arg) {
    (void)arg;
    bool ok = gtk_init_check(NULL, NULL);
    /* gtk_init sets the locale of the environment (LC_ALL), so that its dialogs speak the language of the user; but
       then strtod and printf would read and write "1,5" in Dutch or German (strings.atof, fmt, json, println). Numbers
       stay as in C. */
    setlocale(LC_NUMERIC, "C");
    if (ok) {   /* the assets: cgr://app/... */
        WebKitWebContext *ctx = webkit_web_context_get_default();
        webkit_web_context_register_uri_scheme(ctx, "cgr", cgr_wv_on_scheme, NULL, NULL);
        WebKitSecurityManager *sm = webkit_web_context_get_security_manager(ctx);
        webkit_security_manager_register_uri_scheme_as_secure(sm, "cgr");
        webkit_security_manager_register_uri_scheme_as_cors_enabled(sm, "cgr");
    }
    pthread_mutex_lock(&cgr_wv_mu);
    if (!ok) cgr_wv_starterr = strdup("cannot open a window: there is no display (is DISPLAY or WAYLAND_DISPLAY set?)");
    cgr_wv_state = ok ? 2 : 3;
    pthread_cond_broadcast(&cgr_wv_cv);
    pthread_mutex_unlock(&cgr_wv_mu);
    if (ok) {
        on_exit(cgr_wv_onexit, NULL);
        gtk_main();
    }
    atomic_store(&cgr_wv_ended, true);
    return NULL;
}
static gboolean cgr_wv_quit_cb(gpointer p) {
    (void)p;
    gtk_main_quit();
    return G_SOURCE_REMOVE;
}
static void cgr_wv_quit(void) { g_idle_add_full(G_PRIORITY_HIGH, cgr_wv_quit_cb, NULL, NULL); }
static gboolean cgr_wv_invoke(gpointer p) {
    cgr_wv_exec((cgr_wv_cmd *)p);
    return G_SOURCE_REMOVE;
}
/* (not g_main_context_invoke: that runs the function on the calling thread when nobody holds the context right then,
   such as before the GUI thread has entered gtk_main) */
static void cgr_wv_post(cgr_wv_cmd *c) { g_idle_add_full(G_PRIORITY_DEFAULT, cgr_wv_invoke, c, NULL); }
static gboolean cgr_wv_flush_cb(gpointer p) { (void)p; cgr_wv_sflush(); return G_SOURCE_REMOVE; }
static void cgr_wv_postflush(void) { g_idle_add_full(G_PRIORITY_DEFAULT, cgr_wv_flush_cb, NULL, NULL); }

/* Single instance: a socket in the abstract namespace of Linux, "cgr-<uid>-<id>" (gone with the process). The first
   instance listens on it (a thread of its own); a later one sends its message there and ends. */
#include <sys/un.h>
static void *cgr_wv_slisten(void *arg) {
    int fd = (int)(intptr_t)arg;
    for (;;) {
        int c = accept(fd, NULL, NULL);
        if (c < 0) { if (errno == EINTR) continue; break; }
        size_t cap = 4096, n = 0;
        char *buf = (char *)malloc(cap);
        ssize_t k;
        while (buf && (k = read(c, buf + n, cap - n - 1)) > 0) {
            n += (size_t)k;
            if (n + 1 == cap) { if (cap > (1u << 20)) break; cap *= 2; buf = (char *)realloc(buf, cap); }
        }
        close(c);
        if (!buf) continue;
        buf[n] = 0;
        cgr_wv_sreceived(buf, n);
    }
    return NULL;
}
static int64_t cgr_ext_webview_sysSingle(cgr_str *id, cgr_str *msg) {
    free(cgr_wv_lasterr);
    cgr_wv_lasterr = NULL;
    char *ids = cgr_cstr(id), *m = cgr_cstr(msg);
    struct sockaddr_un a;
    memset(&a, 0, sizeof a);
    a.sun_family = AF_UNIX;
    int len = snprintf(a.sun_path + 1, sizeof a.sun_path - 1, "cgr-%u-%s", (unsigned)getuid(), ids ? ids : "");
    if (len > (int)sizeof a.sun_path - 2) len = (int)sizeof a.sun_path - 2;
    socklen_t al = (socklen_t)(offsetof(struct sockaddr_un, sun_path) + 1 + (size_t)len);
    free(ids);
    int fd = socket(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0);
    int64_t result = -1;
    if (fd < 0) cgr_wv_lasterr = strdup("singleInstance: cannot make a socket");
    else if (bind(fd, (struct sockaddr *)&a, al) == 0 && listen(fd, 8) == 0) {
        pthread_t th;
        pthread_attr_t at;
        pthread_attr_init(&at);
        pthread_attr_setdetachstate(&at, PTHREAD_CREATE_DETACHED);
        if (pthread_create(&th, &at, cgr_wv_slisten, (void *)(intptr_t)fd) == 0) result = 1;
        else cgr_wv_lasterr = strdup("singleInstance: cannot start a thread");
        pthread_attr_destroy(&at);
    } else if (errno == EADDRINUSE) {   /* another instance: hand it the message */
        int c = socket(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0);
        if (c >= 0 && connect(c, (struct sockaddr *)&a, al) == 0) {
            size_t n = m ? strlen(m) : 0, off = 0;
            while (off < n) { ssize_t k = write(c, m + off, n - off); if (k <= 0) break; off += (size_t)k; }
            result = 0;
        } else cgr_wv_lasterr = strdup("singleInstance: another instance holds the name but does not answer");
        if (c >= 0) close(c);
        close(fd);
    } else {
        cgr_wv_lasterr = strdup("singleInstance: cannot listen");
        close(fd);
    }
    free(m);
    return result;
}
#endif

/* Start the GUI thread the first time; NULL, or why it cannot run. */
static const char *cgr_wv_start(void) {
    pthread_mutex_lock(&cgr_wv_mu);
    if (cgr_wv_state == 0) {
        cgr_wv_state = 1;
        if (cgr_wv_dev()) {   /* cgrc app dev shows the output as it comes (also through a pipe) */
#ifdef _WIN32
            setvbuf(stdout, NULL, _IONBF, 0);
#else
            setvbuf(stdout, NULL, _IOLBF, 0);
#endif
        }
        pthread_t th;
        pthread_attr_t at;
        pthread_attr_init(&at);
        pthread_attr_setdetachstate(&at, PTHREAD_CREATE_DETACHED);
        if (pthread_create(&th, &at, cgr_wv_thread, NULL) != 0) {
            cgr_wv_state = 3;
            cgr_wv_starterr = strdup("cannot start the GUI thread");
        }
        pthread_attr_destroy(&at);
    }
    while (cgr_wv_state == 1) pthread_cond_wait(&cgr_wv_cv, &cgr_wv_mu);
    const char *e = cgr_wv_state == 3 ? cgr_wv_starterr : NULL;
    pthread_mutex_unlock(&cgr_wv_mu);
    return e;
}

/* Hand c to the GUI thread and wait until it is done (the other coroutines go on meanwhile); true for success. The
   error and the text result are kept for lastError and lastResult. */
static bool cgr_wv_call(cgr_wv_cmd *c) {
    free(cgr_wv_lasterr); free(cgr_wv_lastres);
    cgr_wv_lasterr = cgr_wv_lastres = NULL;
    const char *e = cgr_wv_start();
    if (!e && pipe(c->fds)) e = "cannot create a pipe";
    if (e) {
        cgr_wv_lasterr = strdup(e);
        atomic_init(&c->refs, 1);
        cgr_wv_unref(c);
        return false;
    }
    atomic_init(&c->refs, 2);
    cgr_netfd *n = cgr_netfd_new(c->fds[0], 3);
    cgr_wv_post(c);
    for (;;) {
        char x;
        ssize_t k = read(c->fds[0], &x, 1);
        if (k == 1) break;
        if (k < 0 && errno == EINTR) continue;
        if (k < 0 && (errno == EAGAIN || errno == EWOULDBLOCK)) {
            if (cgr_net_wait(n, 0, 0)) break;
            continue;
        }
        break;
    }
    cgr_net_forget(n);
    cgr_netfd_free(n);                 /* the pipe itself belongs to c */
    if (atomic_load(&c->released)) atomic_fetch_add(&cgr_wv_resumed, 1);   /* (see cgr_wv_busycheck) */
    bool ok = c->err == NULL;
    if (c->err) cgr_wv_lasterr = strdup(c->err);
    if (c->res) cgr_wv_lastres = strdup(c->res);
    cgr_wv_unref(c);
    return ok;
}

static cgr_wv_cmd *cgr_wv_cmd_new(int op, cgr_wv_win *w, cgr_str *s, int64_t a, int64_t b) {
    cgr_wv_cmd *c = (cgr_wv_cmd *)calloc(1, sizeof *c);
    if (!c) cgr_panic("out of memory", 0);
    c->op = op;
    c->w = w;
    c->fds[0] = c->fds[1] = -1;
    if (s) {
        c->s = cgr_cstr(s);
        if (!c->s) c->s = strdup("");   /* (a 0 byte in the text: the rest is left out) */
    }
    c->a = (int)a;
    c->b = (int)b;
    return c;
}

static int64_t cgr_ext_webview_sysOpen(cgr_str *title, int64_t width, int64_t height, bool fixed, bool devtools, int64_t flags,
                                       int64_t minw, int64_t minh) {
    cgr_wv_win *w = (cgr_wv_win *)calloc(1, sizeof *w);
    if (!w) cgr_panic("out of memory", 0);
    cgr_wv_cmd *c = cgr_wv_cmd_new(CGR_WV_OPEN, w, title, width, height);
    c->fixed = fixed;
    c->devtools = devtools;
    c->flags = (int)flags;
    c->minw = (int)minw;
    c->minh = (int)minh;
    if (!cgr_wv_call(c)) return 0;     /* (w stays: the GUI thread may still have callbacks for it) */
    return (int64_t)(intptr_t)w;
}
static bool cgr_ext_webview_sysCall(int64_t h, int64_t op, cgr_str *s, int64_t a, int64_t b) {
    return cgr_wv_call(cgr_wv_cmd_new((int)op, h ? (cgr_wv_win *)(intptr_t)h : &cgr_wv_appwin, s, a, b));
}
/* a command with bytes: the answer of the asset handler (a: its number, b: the status, s: the type), a tray icon */
static bool cgr_ext_webview_sysCallData(int64_t h, int64_t op, cgr_str *s, int64_t a, int64_t b, cgr_arr *data) {
    cgr_wv_cmd *c = cgr_wv_cmd_new((int)op, h ? (cgr_wv_win *)(intptr_t)h : &cgr_wv_appwin, s, a, b);
    c->len = (size_t)data->len;
    c->data = (uint8_t *)malloc(c->len ? c->len : 1);
    if (!c->data) cgr_panic("out of memory", 0);
    if (c->len) memcpy(c->data, data->data, c->len);
    return cgr_wv_call(c);
}
static bool cgr_ext_webview_sysIsOpen(int64_t h) { return !atomic_load(&((cgr_wv_win *)(intptr_t)h)->closed); }
static cgr_str *cgr_ext_webview_lastError(void) { return cgr_os_cstr(cgr_wv_lasterr ? cgr_wv_lasterr : ""); }
static void cgr_ext_testing_sysCatchHere(void);
static cgr_str *cgr_ext_testing_sysCaught(void);
static void cgr_ext_webview_sysCatch(void) { cgr_ext_testing_sysCatchHere(); }
static cgr_str *cgr_ext_webview_sysCaught(void) { return cgr_ext_testing_sysCaught(); }
static cgr_str *cgr_ext_webview_lastResult(void) { return cgr_os_cstr(cgr_wv_lastres ? cgr_wv_lastres : ""); }
#endif

/* ---- embed: the files of embed.file / embed.text / embed.dir, as static arrays written by the compiler ---- */
/* ---- sqlite: SQLite, bundled with cgrc (runtime/sqlite3): compiled once into sqlite3.o, which a program that uses
   the module is linked with (CGR_SQLITE). Only the functions used here are declared, so no sqlite3.h is needed. ---- */
#ifdef CGR_SQLITE
#include <ctype.h>
typedef struct sqlite3 sqlite3;
typedef struct sqlite3_stmt sqlite3_stmt;
int sqlite3_open_v2(const char *, sqlite3 **, int, const char *);
int sqlite3_close_v2(sqlite3 *);
const char *sqlite3_errmsg(sqlite3 *);
int sqlite3_busy_timeout(sqlite3 *, int);
int sqlite3_exec(sqlite3 *, const char *, int (*)(void *, int, char **, char **), void *, char **);
void sqlite3_free(void *);
int sqlite3_prepare_v2(sqlite3 *, const char *, int, sqlite3_stmt **, const char **);
int sqlite3_bind_parameter_count(sqlite3_stmt *);
int sqlite3_bind_null(sqlite3_stmt *, int);
int sqlite3_bind_int64(sqlite3_stmt *, int, long long);
int sqlite3_bind_double(sqlite3_stmt *, int, double);
int sqlite3_bind_text(sqlite3_stmt *, int, const char *, int, void (*)(void *));
int sqlite3_bind_blob(sqlite3_stmt *, int, const void *, int, void (*)(void *));
int sqlite3_step(sqlite3_stmt *);
int sqlite3_column_count(sqlite3_stmt *);
const char *sqlite3_column_name(sqlite3_stmt *, int);
const char *sqlite3_column_decltype(sqlite3_stmt *, int);
int sqlite3_column_type(sqlite3_stmt *, int);
long long sqlite3_column_int64(sqlite3_stmt *, int);
double sqlite3_column_double(sqlite3_stmt *, int);
const unsigned char *sqlite3_column_text(sqlite3_stmt *, int);
const void *sqlite3_column_blob(sqlite3_stmt *, int);
int sqlite3_column_bytes(sqlite3_stmt *, int);
int sqlite3_finalize(sqlite3_stmt *);
long long sqlite3_changes64(sqlite3 *);
long long sqlite3_last_insert_rowid(sqlite3 *);
sqlite3 *sqlite3_db_handle(sqlite3_stmt *);
const char *sqlite3_libversion(void);
const char *sqlite3_errstr(int);
#define CGR_SQL_TRANSIENT ((void (*)(void *))-1)

static CGR_TLS char *cgr_sql_err = NULL;   /* the message of the last failure (of this thread) */
static void cgr_sql_fail(const char *m) {
    free(cgr_sql_err);
    cgr_sql_err = strdup(m ? m : "unknown error");
}
static cgr_str *cgr_ext_sqlite_sysLastError(void) { return cgr_os_cstr(cgr_sql_err ? cgr_sql_err : ""); }
static cgr_str *cgr_ext_sqlite_sysVersion(void) { return cgr_os_cstr(sqlite3_libversion()); }

static int64_t cgr_ext_sqlite_sysOpen(cgr_str *path, bool readOnly) {
    char *p = cgr_cstr(path);
    if (!p) { cgr_sql_fail("the name of the file contains a 0 byte"); return 0; }
    sqlite3 *db = NULL;
    int rc = sqlite3_open_v2(p, &db, readOnly ? 0x1 : 0x2 | 0x4, NULL);   /* READONLY, or READWRITE | CREATE */
    free(p);
    if (rc != 0) {
        cgr_sql_fail(db ? sqlite3_errmsg(db) : sqlite3_errstr(rc));
        if (db) sqlite3_close_v2(db);
        return 0;
    }
    sqlite3_busy_timeout(db, 5000);
    return (int64_t)(intptr_t)db;
}
static void cgr_ext_sqlite_sysClose(int64_t h) { sqlite3_close_v2((sqlite3 *)(intptr_t)h); }
static bool cgr_ext_sqlite_sysExec(int64_t h, cgr_str *sql) {
    char *q = cgr_cstr(sql), *err = NULL;
    if (!q) { cgr_sql_fail("the SQL contains a 0 byte"); return false; }
    int rc = sqlite3_exec((sqlite3 *)(intptr_t)h, q, NULL, NULL, &err);
    free(q);
    if (rc != 0) { cgr_sql_fail(err ? err : sqlite3_errmsg((sqlite3 *)(intptr_t)h)); sqlite3_free(err); return false; }
    return true;
}
/* one statement (anything after it but white space and comments is an error: several statements go to script) */
static int64_t cgr_ext_sqlite_sysPrepare(int64_t h, cgr_str *sql) {
    sqlite3 *db = (sqlite3 *)(intptr_t)h;
    sqlite3_stmt *st = NULL;
    const char *tail = NULL;
    int rc = sqlite3_prepare_v2(db, (const char *)sql->data, (int)sql->size, &st, &tail);
    if (rc != 0) { cgr_sql_fail(sqlite3_errmsg(db)); return 0; }
    if (!st) { cgr_sql_fail("there is no statement in the SQL"); return 0; }
    const char *end = (const char *)sql->data + sql->size;
    while (tail && tail < end) {
        if (isspace((unsigned char)*tail) || *tail == ';') tail++;
        else if (tail + 1 < end && tail[0] == '-' && tail[1] == '-') { while (tail < end && *tail != '\n') tail++; }
        else if (tail + 1 < end && tail[0] == '/' && tail[1] == '*') {
            const char *c = strstr(tail + 2, "*/");
            tail = c && c < end ? c + 2 : end;
        } else {
            sqlite3_finalize(st);
            cgr_sql_fail("the SQL has more than one statement: use db.script for several (without parameters)");
            return 0;
        }
    }
    return (int64_t)(intptr_t)st;
}
#define CGR_SQL_ST(st) ((sqlite3_stmt *)(intptr_t)(st))
static bool cgr_sql_bound(int64_t st, int rc) {
    if (rc != 0) cgr_sql_fail(sqlite3_errmsg(sqlite3_db_handle(CGR_SQL_ST(st))));
    return rc == 0;
}
static int64_t cgr_ext_sqlite_sysParamCount(int64_t st) { return sqlite3_bind_parameter_count(CGR_SQL_ST(st)); }
static bool cgr_ext_sqlite_sysBindNull(int64_t st, int64_t i) { return cgr_sql_bound(st, sqlite3_bind_null(CGR_SQL_ST(st), (int)i)); }
static bool cgr_ext_sqlite_sysBindInt(int64_t st, int64_t i, int64_t n) { return cgr_sql_bound(st, sqlite3_bind_int64(CGR_SQL_ST(st), (int)i, n)); }
static bool cgr_ext_sqlite_sysBindFloat(int64_t st, int64_t i, double f) { return cgr_sql_bound(st, sqlite3_bind_double(CGR_SQL_ST(st), (int)i, f)); }
static bool cgr_ext_sqlite_sysBindText(int64_t st, int64_t i, cgr_str *s) {
    return cgr_sql_bound(st, sqlite3_bind_text(CGR_SQL_ST(st), (int)i, (const char *)s->data, (int)s->size, CGR_SQL_TRANSIENT));
}
static bool cgr_ext_sqlite_sysBindBlob(int64_t st, int64_t i, cgr_arr *b) {
    return cgr_sql_bound(st, sqlite3_bind_blob(CGR_SQL_ST(st), (int)i, b->len ? b->data : (const void *)"", (int)b->len, CGR_SQL_TRANSIENT));
}
/* 1: a row, 0: done, -1: an error */
static int64_t cgr_ext_sqlite_sysStep(int64_t st) {
    int rc = sqlite3_step(CGR_SQL_ST(st));
    if (rc == 100) return 1;
    if (rc == 101) return 0;
    cgr_sql_fail(sqlite3_errmsg(sqlite3_db_handle(CGR_SQL_ST(st))));
    return -1;
}
static int64_t cgr_ext_sqlite_sysColumnCount(int64_t st) { return sqlite3_column_count(CGR_SQL_ST(st)); }
static cgr_str *cgr_ext_sqlite_sysColumnName(int64_t st, int64_t i) {
    const char *n = sqlite3_column_name(CGR_SQL_ST(st), (int)i);
    return cgr_os_cstr(n ? n : "");
}
static cgr_str *cgr_ext_sqlite_sysColumnDecl(int64_t st, int64_t i) {
    const char *n = sqlite3_column_decltype(CGR_SQL_ST(st), (int)i);
    return cgr_os_cstr(n ? n : "");
}
/* 1 INTEGER, 2 FLOAT, 3 TEXT, 4 BLOB, 5 NULL (as SQLite numbers them) */
static int64_t cgr_ext_sqlite_sysColumnType(int64_t st, int64_t i) { return sqlite3_column_type(CGR_SQL_ST(st), (int)i); }
static int64_t cgr_ext_sqlite_sysColumnInt(int64_t st, int64_t i) { return sqlite3_column_int64(CGR_SQL_ST(st), (int)i); }
static double cgr_ext_sqlite_sysColumnFloat(int64_t st, int64_t i) { return sqlite3_column_double(CGR_SQL_ST(st), (int)i); }
static cgr_str *cgr_ext_sqlite_sysColumnText(int64_t st, int64_t i) {
    const unsigned char *t = sqlite3_column_text(CGR_SQL_ST(st), (int)i);
    int n = sqlite3_column_bytes(CGR_SQL_ST(st), (int)i);
    return cgr_str_from_buf(t ? t : (const unsigned char *)"", t ? n : 0);
}
static cgr_arr *cgr_ext_sqlite_sysColumnBlob(int64_t st, int64_t i) {
    const void *p = sqlite3_column_blob(CGR_SQL_ST(st), (int)i);
    int n = sqlite3_column_bytes(CGR_SQL_ST(st), (int)i);
    cgr_arr *b = cgr_bytes_new(p ? n : 0, 0);
    if (p && n) memcpy(b->data, p, (size_t)n);
    return b;
}
static void cgr_ext_sqlite_sysFinalize(int64_t st) { sqlite3_finalize(CGR_SQL_ST(st)); }
static int64_t cgr_ext_sqlite_sysChanges(int64_t h) { return sqlite3_changes64((sqlite3 *)(intptr_t)h); }
static int64_t cgr_ext_sqlite_sysLastId(int64_t h) { return sqlite3_last_insert_rowid((sqlite3 *)(intptr_t)h); }
#endif

#ifdef CGR_EMBED
static cgr_arr *cgr_ext_embed_sysBlob(int64_t k) {
    cgr_arr *b = cgr_bytes_new(cgr_embed_len[k], 0);
    if (cgr_embed_len[k]) memcpy(b->data, cgr_embed_data[k], (size_t)cgr_embed_len[k]);
    return b;
}
#endif

/* ---- random: xoshiro256** (Blackman and Vigna), one generator per thread (worker). It starts from a seed of the
   system (getrandom), or from random.seed(n), expanded with splitmix64. lib/random.cgr has the same generator in cgr
   for random.new(seed); a test checks that both give the same numbers. ---- */
#ifdef _WIN32
#include <bcrypt.h>
#else
#include <sys/random.h>
#endif
static CGR_TLS uint64_t cgr_rnd_s[4];
static CGR_TLS bool cgr_rnd_ready;
static uint64_t cgr_splitmix(uint64_t *x) {
    uint64_t z = (*x += 0x9e3779b97f4a7c15ULL);
    z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9ULL;
    z = (z ^ (z >> 27)) * 0x94d049bb133111ebULL;
    return z ^ (z >> 31);
}
static void cgr_ext_random_seed(int64_t n) {
    uint64_t x = (uint64_t)n;
    for (int i = 0; i < 4; i++) cgr_rnd_s[i] = cgr_splitmix(&x);
    cgr_rnd_ready = true;
}
/* n bytes from the operating system; getrandom only fails if the system is very old */
static void cgr_os_random(void *p, size_t n) {
#ifdef _WIN32
    if (BCryptGenRandom(NULL, (PUCHAR)p, (ULONG)n, BCRYPT_USE_SYSTEM_PREFERRED_RNG) != 0)
        cgr_panic("the operating system gives no random numbers (BCryptGenRandom)", 0);
#else
    uint8_t *b = (uint8_t *)p;
    while (n > 0) {
        ssize_t k = getrandom(b, n, 0);
        if (k < 0) {
            if (errno == EINTR) continue;
            cgr_panic("the operating system gives no random numbers (getrandom)", 0);
        }
        b += k;
        n -= (size_t)k;
    }
#endif
}
static inline uint64_t cgr_rotl(uint64_t x, int k) { return (x << k) | (x >> (64 - k)); }
static uint64_t cgr_rnd_next(void) {
    if (!cgr_rnd_ready) {
        uint64_t seed;
        cgr_os_random(&seed, sizeof seed);
        cgr_ext_random_seed((int64_t)seed);
    }
    uint64_t *s = cgr_rnd_s;
    uint64_t result = cgr_rotl(s[1] * 5, 7) * 9, t = s[1] << 17;
    s[2] ^= s[0];
    s[3] ^= s[1];
    s[1] ^= s[2];
    s[0] ^= s[3];
    s[2] ^= t;
    s[3] = cgr_rotl(s[3], 45);
    return result;
}
static int64_t cgr_ext_random_next(void) { return (int64_t)cgr_rnd_next(); }
static int64_t cgr_ext_random_secureNext(void) {
    uint64_t v;
    cgr_os_random(&v, sizeof v);
    return (int64_t)v;
}
static cgr_arr *cgr_ext_random_secureBytes(int64_t n) {
    if (n < 0) cgr_panic_lib("random.secureBytes(n) needs n >= 0");
    cgr_arr *b = cgr_bytes_new(n, 0);
    cgr_os_random(b->data, (size_t)n);
    return b;
}
static void cgr_ext_random_fail(cgr_str *msg) {
    char *m = cgr_cstr(msg);
    cgr_panic_lib(m ? m : "random");
}
/* a.shuffle(): Fisher-Yates with the generator of the worker. Swapping elements does not change which objects the
   array holds, so the parents of the elements stay right (an element has the array as parent, not a position). */
static void cgr_arr_shuffle(cgr_arr *a) {
    size_t es = CGR_TYPE(&a->h)->esize;
    uint8_t tmp[64], *d = (uint8_t *)a->data;
    uint8_t *t = es <= sizeof tmp ? tmp : (uint8_t *)malloc(es);
    if (!t) cgr_panic("out of memory", 0);
    for (int64_t i = a->len - 1; i > 0; i--) {
        uint64_t bound = (uint64_t)i + 1, r, lim = UINT64_MAX - UINT64_MAX % bound;
        do r = cgr_rnd_next(); while (r >= lim);
        int64_t j = (int64_t)(r % bound);
        if (j == i) continue;
        memcpy(t, d + (size_t)i * es, es);
        memcpy(d + (size_t)i * es, d + (size_t)j * es, es);
        memcpy(d + (size_t)j * es, t, es);
    }
    if (t != tmp) free(t);
}

/* ---- hash: MD5 (RFC 1321), SHA-1 (FIPS 180-4), SHA-256, SHA-512 and CRC-32 (IEEE) ---- */
static inline uint32_t cgr_rol32(uint32_t x, int k) { return (x << k) | (x >> (32 - k)); }
static inline uint32_t cgr_ror32(uint32_t x, int k) { return (x >> k) | (x << (32 - k)); }
static inline uint64_t cgr_ror64(uint64_t x, int k) { return (x >> k) | (x << (64 - k)); }

/* The message with its padding, as in MD5 and the SHA family: 0x80, zeros, and the length in bits (lenBytes bytes:
   8 or 16, big or little endian) at the end of the last block. The caller frees the result; *total is its length. */
static uint8_t *cgr_hash_pad(const uint8_t *p, size_t n, size_t block, size_t lenBytes, bool big, size_t *total) {
    size_t t = (n + 1 + lenBytes + block - 1) / block * block;
    uint8_t *m = (uint8_t *)calloc(t, 1);
    if (!m) cgr_panic("out of memory", 0);
    if (n) memcpy(m, p, n);
    m[n] = 0x80;
    uint64_t bits = (uint64_t)n * 8;
    for (int i = 0; i < 8; i++) {
        uint8_t b = (uint8_t)(bits >> (8 * i));
        if (big) m[t - 1 - i] = b; else m[t - lenBytes + i] = b;
    }
    *total = t;
    return m;
}

static void cgr_md5(const uint8_t *p, size_t n, uint8_t out[16]) {
    static const uint32_t K[64] = {
        0xd76aa478, 0xe8c7b756, 0x242070db, 0xc1bdceee, 0xf57c0faf, 0x4787c62a, 0xa8304613, 0xfd469501,
        0x698098d8, 0x8b44f7af, 0xffff5bb1, 0x895cd7be, 0x6b901122, 0xfd987193, 0xa679438e, 0x49b40821,
        0xf61e2562, 0xc040b340, 0x265e5a51, 0xe9b6c7aa, 0xd62f105d, 0x02441453, 0xd8a1e681, 0xe7d3fbc8,
        0x21e1cde6, 0xc33707d6, 0xf4d50d87, 0x455a14ed, 0xa9e3e905, 0xfcefa3f8, 0x676f02d9, 0x8d2a4c8a,
        0xfffa3942, 0x8771f681, 0x6d9d6122, 0xfde5380c, 0xa4beea44, 0x4bdecfa9, 0xf6bb4b60, 0xbebfbc70,
        0x289b7ec6, 0xeaa127fa, 0xd4ef3085, 0x04881d05, 0xd9d4d039, 0xe6db99e5, 0x1fa27cf8, 0xc4ac5665,
        0xf4292244, 0x432aff97, 0xab9423a7, 0xfc93a039, 0x655b59c3, 0x8f0ccc92, 0xffeff47d, 0x85845dd1,
        0x6fa87e4f, 0xfe2ce6e0, 0xa3014314, 0x4e0811a1, 0xf7537e82, 0xbd3af235, 0x2ad7d2bb, 0xeb86d391 };
    static const int R[64] = { 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 5, 9, 14, 20, 5, 9, 14, 20,
        5, 9, 14, 20, 5, 9, 14, 20, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 6, 10, 15, 21, 6, 10, 15,
        21, 6, 10, 15, 21, 6, 10, 15, 21 };
    uint32_t h[4] = { 0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476 };
    size_t t;
    uint8_t *m = cgr_hash_pad(p, n, 64, 8, false, &t);
    for (size_t o = 0; o < t; o += 64) {
        uint32_t w[16];
        for (int i = 0; i < 16; i++)
            w[i] = (uint32_t)m[o + 4 * i] | (uint32_t)m[o + 4 * i + 1] << 8 | (uint32_t)m[o + 4 * i + 2] << 16 | (uint32_t)m[o + 4 * i + 3] << 24;
        uint32_t a = h[0], b = h[1], c = h[2], d = h[3];
        for (int i = 0; i < 64; i++) {
            uint32_t f; int g;
            if (i < 16) { f = (b & c) | (~b & d); g = i; }
            else if (i < 32) { f = (d & b) | (~d & c); g = (5 * i + 1) % 16; }
            else if (i < 48) { f = b ^ c ^ d; g = (3 * i + 5) % 16; }
            else { f = c ^ (b | ~d); g = (7 * i) % 16; }
            uint32_t tmp = d;
            d = c;
            c = b;
            b = b + cgr_rol32(a + f + K[i] + w[g], R[i]);
            a = tmp;
        }
        h[0] += a; h[1] += b; h[2] += c; h[3] += d;
    }
    free(m);
    for (int i = 0; i < 16; i++) out[i] = (uint8_t)(h[i / 4] >> (8 * (i % 4)));
}

static void cgr_sha1(const uint8_t *p, size_t n, uint8_t out[20]) {
    uint32_t h[5] = { 0x67452301, 0xEFCDAB89, 0x98BADCFE, 0x10325476, 0xC3D2E1F0 };
    size_t t;
    uint8_t *m = cgr_hash_pad(p, n, 64, 8, true, &t);
    for (size_t o = 0; o < t; o += 64) {
        uint32_t w[80];
        for (int i = 0; i < 16; i++)
            w[i] = (uint32_t)m[o + 4 * i] << 24 | (uint32_t)m[o + 4 * i + 1] << 16 | (uint32_t)m[o + 4 * i + 2] << 8 | m[o + 4 * i + 3];
        for (int i = 16; i < 80; i++) w[i] = cgr_rol32(w[i - 3] ^ w[i - 8] ^ w[i - 14] ^ w[i - 16], 1);
        uint32_t a = h[0], b = h[1], c = h[2], d = h[3], e = h[4];
        for (int i = 0; i < 80; i++) {
            uint32_t f, k;
            if (i < 20) { f = (b & c) | (~b & d); k = 0x5A827999; }
            else if (i < 40) { f = b ^ c ^ d; k = 0x6ED9EBA1; }
            else if (i < 60) { f = (b & c) | (b & d) | (c & d); k = 0x8F1BBCDC; }
            else { f = b ^ c ^ d; k = 0xCA62C1D6; }
            uint32_t tmp = cgr_rol32(a, 5) + f + e + k + w[i];
            e = d; d = c; c = cgr_rol32(b, 30); b = a; a = tmp;
        }
        h[0] += a; h[1] += b; h[2] += c; h[3] += d; h[4] += e;
    }
    free(m);
    for (int i = 0; i < 20; i++) out[i] = (uint8_t)(h[i / 4] >> (24 - 8 * (i % 4)));
}

static void cgr_sha256(const uint8_t *p, size_t n, uint8_t out[32]) {
    static const uint32_t K[64] = {
        0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
        0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
        0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
        0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
        0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
        0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
        0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
        0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2 };
    uint32_t h[8] = { 0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19 };
    size_t t;
    uint8_t *m = cgr_hash_pad(p, n, 64, 8, true, &t);
    for (size_t o = 0; o < t; o += 64) {
        uint32_t w[64];
        for (int i = 0; i < 16; i++)
            w[i] = (uint32_t)m[o + 4 * i] << 24 | (uint32_t)m[o + 4 * i + 1] << 16 | (uint32_t)m[o + 4 * i + 2] << 8 | m[o + 4 * i + 3];
        for (int i = 16; i < 64; i++) {
            uint32_t s0 = cgr_ror32(w[i - 15], 7) ^ cgr_ror32(w[i - 15], 18) ^ (w[i - 15] >> 3);
            uint32_t s1 = cgr_ror32(w[i - 2], 17) ^ cgr_ror32(w[i - 2], 19) ^ (w[i - 2] >> 10);
            w[i] = w[i - 16] + s0 + w[i - 7] + s1;
        }
        uint32_t a = h[0], b = h[1], c = h[2], d = h[3], e = h[4], f = h[5], g = h[6], hh = h[7];
        for (int i = 0; i < 64; i++) {
            uint32_t S1 = cgr_ror32(e, 6) ^ cgr_ror32(e, 11) ^ cgr_ror32(e, 25);
            uint32_t t1 = hh + S1 + ((e & f) ^ (~e & g)) + K[i] + w[i];
            uint32_t S0 = cgr_ror32(a, 2) ^ cgr_ror32(a, 13) ^ cgr_ror32(a, 22);
            uint32_t t2 = S0 + ((a & b) ^ (a & c) ^ (b & c));
            hh = g; g = f; f = e; e = d + t1; d = c; c = b; b = a; a = t1 + t2;
        }
        h[0] += a; h[1] += b; h[2] += c; h[3] += d; h[4] += e; h[5] += f; h[6] += g; h[7] += hh;
    }
    free(m);
    for (int i = 0; i < 32; i++) out[i] = (uint8_t)(h[i / 4] >> (24 - 8 * (i % 4)));
}

static void cgr_sha512(const uint8_t *p, size_t n, uint8_t out[64]) {
    static const uint64_t K[80] = {
        0x428a2f98d728ae22ULL, 0x7137449123ef65cdULL, 0xb5c0fbcfec4d3b2fULL, 0xe9b5dba58189dbbcULL, 0x3956c25bf348b538ULL,
        0x59f111f1b605d019ULL, 0x923f82a4af194f9bULL, 0xab1c5ed5da6d8118ULL, 0xd807aa98a3030242ULL, 0x12835b0145706fbeULL,
        0x243185be4ee4b28cULL, 0x550c7dc3d5ffb4e2ULL, 0x72be5d74f27b896fULL, 0x80deb1fe3b1696b1ULL, 0x9bdc06a725c71235ULL,
        0xc19bf174cf692694ULL, 0xe49b69c19ef14ad2ULL, 0xefbe4786384f25e3ULL, 0x0fc19dc68b8cd5b5ULL, 0x240ca1cc77ac9c65ULL,
        0x2de92c6f592b0275ULL, 0x4a7484aa6ea6e483ULL, 0x5cb0a9dcbd41fbd4ULL, 0x76f988da831153b5ULL, 0x983e5152ee66dfabULL,
        0xa831c66d2db43210ULL, 0xb00327c898fb213fULL, 0xbf597fc7beef0ee4ULL, 0xc6e00bf33da88fc2ULL, 0xd5a79147930aa725ULL,
        0x06ca6351e003826fULL, 0x142929670a0e6e70ULL, 0x27b70a8546d22ffcULL, 0x2e1b21385c26c926ULL, 0x4d2c6dfc5ac42aedULL,
        0x53380d139d95b3dfULL, 0x650a73548baf63deULL, 0x766a0abb3c77b2a8ULL, 0x81c2c92e47edaee6ULL, 0x92722c851482353bULL,
        0xa2bfe8a14cf10364ULL, 0xa81a664bbc423001ULL, 0xc24b8b70d0f89791ULL, 0xc76c51a30654be30ULL, 0xd192e819d6ef5218ULL,
        0xd69906245565a910ULL, 0xf40e35855771202aULL, 0x106aa07032bbd1b8ULL, 0x19a4c116b8d2d0c8ULL, 0x1e376c085141ab53ULL,
        0x2748774cdf8eeb99ULL, 0x34b0bcb5e19b48a8ULL, 0x391c0cb3c5c95a63ULL, 0x4ed8aa4ae3418acbULL, 0x5b9cca4f7763e373ULL,
        0x682e6ff3d6b2b8a3ULL, 0x748f82ee5defb2fcULL, 0x78a5636f43172f60ULL, 0x84c87814a1f0ab72ULL, 0x8cc702081a6439ecULL,
        0x90befffa23631e28ULL, 0xa4506cebde82bde9ULL, 0xbef9a3f7b2c67915ULL, 0xc67178f2e372532bULL, 0xca273eceea26619cULL,
        0xd186b8c721c0c207ULL, 0xeada7dd6cde0eb1eULL, 0xf57d4f7fee6ed178ULL, 0x06f067aa72176fbaULL, 0x0a637dc5a2c898a6ULL,
        0x113f9804bef90daeULL, 0x1b710b35131c471bULL, 0x28db77f523047d84ULL, 0x32caab7b40c72493ULL, 0x3c9ebe0a15c9bebcULL,
        0x431d67c49c100d4cULL, 0x4cc5d4becb3e42b6ULL, 0x597f299cfc657e2aULL, 0x5fcb6fab3ad6faecULL, 0x6c44198c4a475817ULL };
    uint64_t h[8] = { 0x6a09e667f3bcc908ULL, 0xbb67ae8584caa73bULL, 0x3c6ef372fe94f82bULL, 0xa54ff53a5f1d36f1ULL,
        0x510e527fade682d1ULL, 0x9b05688c2b3e6c1fULL, 0x1f83d9abfb41bd6bULL, 0x5be0cd19137e2179ULL };
    size_t t;
    uint8_t *m = cgr_hash_pad(p, n, 128, 16, true, &t);
    for (size_t o = 0; o < t; o += 128) {
        uint64_t w[80];
        for (int i = 0; i < 16; i++) {
            w[i] = 0;
            for (int j = 0; j < 8; j++) w[i] = w[i] << 8 | m[o + 8 * i + j];
        }
        for (int i = 16; i < 80; i++) {
            uint64_t s0 = cgr_ror64(w[i - 15], 1) ^ cgr_ror64(w[i - 15], 8) ^ (w[i - 15] >> 7);
            uint64_t s1 = cgr_ror64(w[i - 2], 19) ^ cgr_ror64(w[i - 2], 61) ^ (w[i - 2] >> 6);
            w[i] = w[i - 16] + s0 + w[i - 7] + s1;
        }
        uint64_t a = h[0], b = h[1], c = h[2], d = h[3], e = h[4], f = h[5], g = h[6], hh = h[7];
        for (int i = 0; i < 80; i++) {
            uint64_t S1 = cgr_ror64(e, 14) ^ cgr_ror64(e, 18) ^ cgr_ror64(e, 41);
            uint64_t t1 = hh + S1 + ((e & f) ^ (~e & g)) + K[i] + w[i];
            uint64_t S0 = cgr_ror64(a, 28) ^ cgr_ror64(a, 34) ^ cgr_ror64(a, 39);
            uint64_t t2 = S0 + ((a & b) ^ (a & c) ^ (b & c));
            hh = g; g = f; f = e; e = d + t1; d = c; c = b; b = a; a = t1 + t2;
        }
        h[0] += a; h[1] += b; h[2] += c; h[3] += d; h[4] += e; h[5] += f; h[6] += g; h[7] += hh;
    }
    free(m);
    for (int i = 0; i < 64; i++) out[i] = (uint8_t)(h[i / 8] >> (56 - 8 * (i % 8)));
}

/* digest(alg, b): 0 MD5, 1 SHA-1, 2 SHA-256, 3 SHA-512 */
static cgr_arr *cgr_ext_hash_digest(int64_t alg, cgr_arr *b) {
    static const int sizes[4] = { 16, 20, 32, 64 };
    uint8_t out[64];
    const uint8_t *p = (const uint8_t *)b->data;
    size_t n = (size_t)b->len;
    switch (alg) {
    case 0: cgr_md5(p, n, out); break;
    case 1: cgr_sha1(p, n, out); break;
    case 2: cgr_sha256(p, n, out); break;
    default: cgr_sha512(p, n, out); alg = 3; break;
    }
    cgr_arr *r = cgr_bytes_new(sizes[alg], 0);
    memcpy(r->data, out, (size_t)sizes[alg]);
    return r;
}

static uint32_t cgr_crc_table[256];
static void cgr_crc_init(void) {
    for (uint32_t i = 0; i < 256; i++) {
        uint32_t c = i;
        for (int k = 0; k < 8; k++) c = c & 1 ? 0xEDB88320u ^ (c >> 1) : c >> 1;
        cgr_crc_table[i] = c;
    }
}
static int64_t cgr_ext_hash_crc32Bytes(cgr_arr *b) {
    static pthread_once_t once = PTHREAD_ONCE_INIT;
    pthread_once(&once, cgr_crc_init);
    uint32_t c = 0xFFFFFFFFu;
    const uint8_t *p = (const uint8_t *)b->data;
    for (int64_t i = 0; i < b->len; i++) c = cgr_crc_table[(c ^ p[i]) & 0xFF] ^ (c >> 8);
    return (int64_t)(c ^ 0xFFFFFFFFu);
}

/* Without fork (Windows) catch runs f in a coroutine of its own that is marked as catching: its panic only stops
   that coroutine, and the message is stored for sysCaught instead of printed; a deadlock is such a panic too (see
   cgr_catchers). CGR_NO_FORK chooses this elsewhere too, to test it. */
static bool cgr_ext_testing_sysCanFork(void) {
#if defined(_WIN32) || defined(CGR_NO_FORK)
    return false;
#else
    return true;
#endif
}
static void cgr_ext_testing_sysCatchHere(void) {
    cgr_cur->catching = true;
    free(cgr_catch_msg);
    cgr_catch_msg = NULL;
    cgr_catcher_add(cgr_cur);
}
static cgr_str *cgr_ext_testing_sysCaught(void) {
    cgr_str *s = cgr_os_cstr(cgr_catch_msg ? cgr_catch_msg : "");
    free(cgr_catch_msg);
    cgr_catch_msg = NULL;
    return s;
}
#ifdef _WIN32
static int64_t cgr_ext_testing_sysFork(void) { cgr_panic("testing.catch: no fork on this system", 0); }
static void cgr_ext_testing_sysChildDone(void) {}
static cgr_str *cgr_ext_testing_sysWait(int64_t pid) { (void)pid; return cgr_os_cstr(""); }
#else
/* ---- testing.catch: run a function in a copy of the process (fork) and see whether it panics ----
   sysFork flushes stdout (otherwise buffered output would be written twice), makes a pipe and forks. The child sends
   its stderr into the pipe and gets 0; the parent gets the pid. sysWait reads what the child wrote to stderr and waits
   for it: "" when it ended normally, otherwise the panic message (without "panic: "), or what ended it. */
#include <sys/wait.h>
static CGR_TLS int cgr_catch_fd = -1;
static int64_t cgr_ext_testing_sysFork(void) {
    fflush(stdout);
    fflush(stderr);
    int p[2];
    if (pipe(p) != 0) cgr_panic("testing.catch: cannot make a pipe", 0);
    pid_t pid = fork();
    if (pid < 0) cgr_panic("testing.catch: cannot start a copy of the process (fork)", 0);
    if (pid == 0) {
        cgr_panic_all = 1;           /* the copy reports its panic to the test and stops */
        close(p[0]);
        dup2(p[1], 2);
        close(p[1]);
        return 0;
    }
    close(p[1]);
    cgr_catch_fd = p[0];
    return (int64_t)pid;
}
static void cgr_ext_testing_sysChildDone(void) {
    fflush(stdout);
    fflush(stderr);
    _exit(0);
}
static cgr_str *cgr_ext_testing_sysWait(int64_t pid) {
    cgr_sb b = {0};
    char buf[4096];
    ssize_t n;
    while ((n = read(cgr_catch_fd, buf, sizeof buf)) > 0 || (n < 0 && errno == EINTR))
        if (n > 0) cgr_sb_put(&b, buf, (size_t)n);
    close(cgr_catch_fd);
    cgr_catch_fd = -1;
    int st = 0;
    while (waitpid((pid_t)pid, &st, 0) < 0 && errno == EINTR) {}
    cgr_sb msg = {0};
    if (WIFEXITED(st) && WEXITSTATUS(st) == 0) {
        /* no panic */
    } else {
        const char *p = b.p ? memmem(b.p, b.n, "panic: ", 7) : NULL;
        if (p && WIFEXITED(st) && WEXITSTATUS(st) == 2) {
            p += 7;
            const char *e = memchr(p, '\n', (size_t)(b.p + b.n - p));
            cgr_sb_put(&msg, p, (size_t)((e ? e : b.p + b.n) - p));
        } else {
            char t[96];
            int k = WIFSIGNALED(st) ? snprintf(t, sizeof t, "killed by signal %d (%s)", WTERMSIG(st), strsignal(WTERMSIG(st)))
                                    : snprintf(t, sizeof t, "exited with status %d", WEXITSTATUS(st));
            cgr_sb_put(&msg, t, (size_t)k);
        }
    }
    free(b.p);
    return cgr_sb_str(&msg);
}

#endif

/* ---- json ---- */
static void cgr_ext_json_fail(cgr_str *msg) {
    char *m = cgr_cstr(msg);
    cgr_panic_lib(m ? m : "json");
}
static void cgr_ext_jsoncodec_fail(cgr_str *msg) { cgr_ext_json_fail(msg); }
static void cgr_ext_grid_fail(cgr_str *msg) { cgr_ext_json_fail(msg); }
static void cgr_ext_bigint_fail(cgr_str *msg) { cgr_ext_json_fail(msg); }

/* ---- strings ---- */
/* The byte offset of character i of s (0 <= i <= nchars), with the cursor of s, as cgr_str_at. */
static int64_t cgr_str_off(cgr_str *s, int64_t i) {
    if (s->nchars == s->size) return i;
    if (i == s->nchars) return s->size;
    cgr_str_at(s, i, 0);
    return s->cb;
}
/* s[lo..hi] in characters (hi INT64_MIN: up to the end). A string is immutable, so the whole string is itself. */
static cgr_str *cgr_str_slice(cgr_str *s, int64_t lo, int64_t hi, int line) {
    if (hi == INT64_MIN) hi = s->nchars;
    if (lo < 0 || hi > s->nchars || lo > hi) cgr_slice_panic(lo, hi, s->nchars, "a string", line);
    if (lo == 0 && hi == s->nchars) return s;
    int64_t a = cgr_str_off(s, lo), b = cgr_str_off(s, hi);
    return cgr_str_lit((const char *)s->data + a, b - a, hi - lo);
}
/* a + t[lo..hi] (hi INT64_MIN: up to the end), appended from t itself: s += t[i..j] and s + t[i..j] make no string
   t[i..j] in between. */
static cgr_str *cgr_str_cats(cgr_str *a, cgr_str *t, int64_t lo, int64_t hi, int line) {
    if (hi == INT64_MIN) hi = t->nchars;
    if (lo < 0 || hi > t->nchars || lo > hi) cgr_slice_panic(lo, hi, t->nchars, "a string", line);
    int64_t x = cgr_str_off(t, lo), y = cgr_str_off(t, hi);
    return cgr_str_append(a, t->data + x, y - x, hi - lo);
}
/* strings.substr: as s[from..to] the whole string is itself (trim, cut and the like often find nothing to cut off). */
static cgr_str *cgr_ext_strings_slice(cgr_str *s, int64_t from, int64_t to) {
    if (from < 0 || to > s->nchars || from > to) cgr_panic_lib("index out of range in strings.substr");
    if (from == 0 && to == s->nchars) return s;
    int64_t a = cgr_str_off(s, from), b = cgr_str_off(s, to);
    return cgr_str_lit((const char *)s->data + a, b - a, to - from);
}
/* Searching on the bytes. A string is valid UTF-8, so equal characters are equal bytes, and a match of a whole
   string (which starts with the first byte of a character) starts at a character too: the positions in characters
   follow from the byte offsets, which the cursor of the string turns into characters cheaply when the search goes
   forward. */
static const uint8_t *cgr_memfind(const uint8_t *h, size_t hn, const uint8_t *n, size_t nn) {
    if (nn == 0) return h;
    if (nn > hn) return NULL;
    const uint8_t *end = h + (hn - nn) + 1;
    for (const uint8_t *q = h; q < end;) {
        q = (const uint8_t *)memchr(q, n[0], (size_t)(end - q));
        if (!q) return NULL;
        if (memcmp(q, n, nn) == 0) return q;
        q++;
    }
    return NULL;
}
/* the character position of byte offset b, counted from character ci at byte cb (cb <= b); it moves the cursor */
static int64_t cgr_str_charpos(cgr_str *s, int64_t ci, int64_t cb, int64_t b) {
    if (s->nchars == s->size) return b;
    for (int64_t k = cb; k < b; k++) ci += (s->data[k] & 0xC0) != 0x80;
    if (b < s->size) { s->ci = ci; s->cb = b; }
    return ci;
}
/* strings.indexFrom: the position of the first sub in s at or after character from, or -1 */
/* strings.itoa and utoa: the digits written backwards into a buffer, and one string made from them. */
static cgr_str *cgr_utoa_sign(uint64_t u, int neg) {
    char b[24], *p = b + sizeof b;
    do {
        *--p = (char)('0' + u % 10);
        u /= 10;
    } while (u);
    if (neg) *--p = '-';
    return cgr_str_lit(p, b + sizeof b - p, b + sizeof b - p);
}
static cgr_str *cgr_ext_strings_itoa(int64_t n) { return cgr_utoa_sign(n < 0 ? 0 - (uint64_t)n : (uint64_t)n, n < 0); }
static cgr_str *cgr_ext_strings_utoa(uint64_t n) { return cgr_utoa_sign(n, 0); }

/* strings.Builder: the builder's text is a string s with a buffer (cgr_strbuf) that only the builder refers to while
   it owns s (see Builder in strings.cgr), so adding to it changes s in place: the bytes go behind it into the buffer
   and s grows, without a new string per add. A string handed out (b.string()) is no longer changed: the next add
   first takes a new string on the same buffer (builderTake), which grows behind the bytes of the old one. */
static cgr_str *cgr_ext_strings_builderTake(cgr_str *s) {
    cgr_str *t = (cgr_str *)cgr_alloc(sizeof(cgr_str), CGR_STR_TID);   /* s is rooted by the caller */
    t->size = s->size;
    t->nchars = s->nchars;
    t->ci = t->cb = 0;
    if (s->buf) {                /* the same bytes in the same buffer: no copy */
        s->buf->refs++;
        t->data = s->data;
        t->buf = s->buf;
        return t;
    }
    int64_t cap = s->size < 32 ? 64 : 2 * s->size;
    cgr_strbuf *nb = (cgr_strbuf *)malloc(sizeof(cgr_strbuf) + (size_t)cap);
    if (!nb) cgr_panic("out of memory", 0);
    nb->refs = 1;
    nb->cap = cap;
    nb->used = s->size;
    memcpy(nb->bytes, s->data, (size_t)s->size);
    t->data = nb->bytes;
    t->buf = nb;
    return t;
}
/* The n bytes at p (nch characters) behind the string s of a builder, in place. If s does not end where the used part
   of its buffer ends (another string was made behind it), its buffer is full, or it has none (a builder that came
   through a link or a deep clone, which copy the string with its bytes inline), its bytes move to a new buffer with
   room for as much again first. */
static void cgr_builder_put(cgr_str *s, const uint8_t *p, int64_t n, int64_t nch) {
    cgr_strbuf *b = s->buf;
    if (!b || b->bytes + b->used != s->data + s->size || b->cap - b->used < n) {
        int64_t size = s->size + n;
        if ((uint64_t)size > SIZE_MAX / 4) cgr_panic("out of memory", 0);
        int64_t cap = size < (1 << 24) ? 2 * size : size + size / 4;
        if (cap < 64) cap = 64;
        cgr_strbuf *nb = (cgr_strbuf *)malloc(sizeof(cgr_strbuf) + (size_t)cap);
        if (!nb) cgr_panic("out of memory", 0);
        nb->refs = 1;
        nb->cap = cap;
        nb->used = s->size;
        memcpy(nb->bytes, s->data, (size_t)s->size);
        if (b && --b->refs == 0) free(b);
        b = nb;
        s->data = nb->bytes;
        s->buf = nb;
    }
    memcpy(b->bytes + b->used, p, (size_t)n);
    b->used += n;
    s->size += n;
    s->nchars += nch;
}
static void cgr_ext_strings_builderAdd(cgr_str *s, cgr_str *x) { cgr_builder_put(s, x->data, x->size, x->nchars); }
static void cgr_ext_strings_builderAddPart(cgr_str *s, cgr_str *x, int64_t from, int64_t to) {
    if (from < 0 || to > x->nchars || from > to) cgr_panic_lib("index out of range in strings.Builder.addPart");
    int64_t a = cgr_str_off(x, from), b = cgr_str_off(x, to);
    cgr_builder_put(s, x->data + a, b - a, to - from);
}
static void cgr_ext_strings_builderAddChar(cgr_str *s, int32_t c) {
    uint8_t e[4];
    cgr_builder_put(s, e, cgr_utf8_enc(cgr_char_from_int(c), e), 1);
}
static void cgr_ext_strings_builderAddInt(cgr_str *s, int64_t n) {
    uint64_t u = n < 0 ? 0 - (uint64_t)n : (uint64_t)n;
    uint8_t d[24], *q = d + sizeof d;
    do {
        *--q = (uint8_t)('0' + u % 10);
        u /= 10;
    } while (u);
    if (n < 0) *--q = '-';
    cgr_builder_put(s, q, d + sizeof d - q, d + sizeof d - q);
}

/* hashOf of a string (strHash of the module hashof, see cgrc/check/hash.cgr): FNV-1a over the characters, the value
   that h := -3750763034362895579 and h = (h ^ int(c)) * 1099511628211 for every character c give in cgr (with
   wrapping), but byte by byte for ASCII. (A string is valid UTF-8: the other characters decode as range does.) */
static int64_t cgr_ext_hashof_strHash(cgr_str *s) {
    uint64_t h = (uint64_t)INT64_C(-3750763034362895579);
    const uint8_t *p = s->data;
    int64_t n = s->size;
    for (int64_t i = 0; i < n; ) {
        uint8_t b = p[i];
        if (b < 0x80) {
            h = (h ^ b) * UINT64_C(1099511628211);
            i++;
        } else {
            int l;
            int32_t c = cgr_utf8_dec(p + i, n - i, &l);
            h = (h ^ (uint64_t)(int64_t)c) * UINT64_C(1099511628211);
            i += l;
        }
    }
    return (int64_t)h;
}

static int64_t cgr_ext_strings_indexFrom(cgr_str *s, cgr_str *sub, int64_t from) {
    if (from < 0) from = 0;
    if (from > s->nchars) return -1;
    int64_t a = cgr_str_off(s, from);
    const uint8_t *q = cgr_memfind(s->data + a, (size_t)(s->size - a), sub->data, (size_t)sub->size);
    if (!q) return -1;
    return cgr_str_charpos(s, from, a, q - s->data);
}
/* strings.lastIndex: the position of the last sub in s, or -1 */
static int64_t cgr_ext_strings_lastIndex(cgr_str *s, cgr_str *sub) {
    if (sub->size > s->size) return -1;
    for (int64_t b = s->size - sub->size; b >= 0; b--)
        if ((sub->size == 0 || s->data[b] == sub->data[0]) && memcmp(s->data + b, sub->data, (size_t)sub->size) == 0) {
            if (s->nchars == s->size) return b;
            int64_t n = 0;   /* (characters before b: counted from the start, as the cursor moves forward only) */
            for (int64_t k = 0; k < b; k++) n += (s->data[k] & 0xC0) != 0x80;
            return n;
        }
    return -1;
}
static bool cgr_ext_strings_hasPrefix(cgr_str *s, cgr_str *prefix) {
    return prefix->size <= s->size && memcmp(s->data, prefix->data, (size_t)prefix->size) == 0;
}
static bool cgr_ext_strings_hasSuffix(cgr_str *s, cgr_str *suffix) {
    return suffix->size <= s->size && memcmp(s->data + (s->size - suffix->size), suffix->data, (size_t)suffix->size) == 0;
}
